// 本文件改编自 bililive-go 的 src/pkg/parser/native/flv (GPL-3.0).
// 仅保留 RecGram 所需的原生 FLV 解析录制逻辑.
package stream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	audioTag      uint8 = 8
	videoTag      uint8 = 9
	scriptTag     uint8 = 18
	maxFLVTagSize       = 0xFFFFFF + 15
)

var (
	flvSign = []byte{0x46, 0x4c, 0x56, 0x01}

	errNotFLVStream = errors.New("不是有效的 FLV 流")
	errUnknownTag   = errors.New("未知的 FLV 标签类型")
)

// recordFLV 从直播流地址拉取 FLV 数据, 接近上限时优先在关键帧处分片.
func recordFLV(ctx context.Context, source Source, basePath string, partSizeLimit int64, onStart func(path string)) ([]string, error) {
	if source.URL == nil {
		return nil, errors.New("直播流地址为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.URL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	for k, v := range source.Headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("拉取直播流失败: HTTP %d", resp.StatusCode)
	}
	input := bufio.NewReader(resp.Body)
	header := make([]byte, 9)
	if _, err := io.ReadFull(input, header); err != nil {
		return nil, err
	}
	if !bytes.Equal(header[:4], flvSign) {
		return nil, errNotFLVStream
	}
	if binary.BigEndian.Uint32(header[5:]) != 9 {
		return nil, errNotFLVStream
	}
	previousTagSize := make([]byte, 4)
	if _, err := io.ReadFull(input, previousTagSize); err != nil {
		return nil, err
	}

	writer := newRollingFile(basePath, ".flv", partSizeLimit, onStart)
	defer writer.close()
	fileHeader := append(append([]byte(nil), header...), 0, 0, 0, 0)
	if err := writer.openNew(); err != nil {
		return nil, err
	}
	parser := &flvParser{
		input:      input,
		writer:     writer,
		fileHeader: fileHeader,
	}
	if err := parser.writePartHeader(); err != nil {
		return writer.Paths(), err
	}
	err = parser.parse(ctx)
	if err != nil && ctx.Err() != nil {
		return writer.Paths(), nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return writer.Paths(), nil
	}
	return writer.Paths(), err
}

type flvParser struct {
	input        *bufio.Reader
	writer       *rollingFile
	fileHeader   []byte
	metaTag      []byte
	videoSeqTag  []byte
	videoConfig  []byte
	audioSeqTag  []byte
	partHasVideo bool
}

func (p *flvParser) writePartHeader() error {
	for _, part := range [][]byte{p.fileHeader, p.metaTag, p.audioSeqTag, p.videoSeqTag} {
		if len(part) == 0 {
			continue
		}
		if err := p.writer.write(part); err != nil {
			return err
		}
	}
	return nil
}

func (p *flvParser) rotatePart() error {
	if err := p.writer.openNew(); err != nil {
		return err
	}
	p.partHasVideo = false
	return p.writePartHeader()
}

func (p *flvParser) resetCurrentPart() error {
	if err := p.writer.truncateCurrent(); err != nil {
		return err
	}
	p.partHasVideo = false
	return p.writePartHeader()
}

func avcSequenceConfig(payload []byte) []byte {
	start := 2
	if len(payload) >= 5 {
		start = 5
	}
	return payload[start:]
}

func (p *flvParser) parse(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := p.parseTag(); err != nil {
			return err
		}
	}
}

func (p *flvParser) parseTag() error {
	header := make([]byte, 11)
	if _, err := io.ReadFull(p.input, header); err != nil {
		return err
	}
	tagType := header[0]
	length := int(header[1])<<16 | int(header[2])<<8 | int(header[3])
	payload := make([]byte, length)
	if _, err := io.ReadFull(p.input, payload); err != nil {
		return err
	}
	trailer := make([]byte, 4)
	if _, err := io.ReadFull(p.input, trailer); err != nil {
		return err
	}
	wire := make([]byte, 0, len(header)+len(payload)+len(trailer))
	wire = append(wire, header...)
	wire = append(wire, payload...)
	wire = append(wire, trailer...)

	isKeyframe := false
	isVideoFrame := false
	writeWire := true
	videoConfigChanged := false
	switch tagType {
	case audioTag:
		if length < 1 {
			return fmt.Errorf("音频标签长度无效: %d", length)
		}
		if length >= 2 && payload[0]>>4 == 10 && payload[1] == 0 {
			p.audioSeqTag = append([]byte(nil), wire...)
		}
	case videoTag:
		if length < 1 {
			return fmt.Errorf("视频标签长度无效: %d", length)
		}
		isKeyframe = false
		codecID := payload[0] & 0x0f
		if codecID == 7 {
			if length < 2 {
				return fmt.Errorf("视频标签长度无效: %d", length)
			}
			packetType := payload[1]
			switch packetType {
			case 1:
				if length < 5 {
					return fmt.Errorf("视频标签长度无效: %d", length)
				}
				isKeyframe = payload[0]>>4 == 1
				isVideoFrame = true
			case 0:
				config := avcSequenceConfig(payload)
				if p.videoConfig == nil {
					p.videoConfig = append([]byte(nil), config...)
					p.videoSeqTag = append([]byte(nil), wire...)
				} else if bytes.Equal(p.videoConfig, config) {
					writeWire = false
				} else {
					p.videoConfig = append([]byte(nil), config...)
					p.videoSeqTag = append([]byte(nil), wire...)
					videoConfigChanged = true
				}
			}
		} else {
			isKeyframe = payload[0]>>4 == 1
			isVideoFrame = true
		}
	case scriptTag:
		if p.metaTag == nil {
			p.metaTag = append([]byte(nil), wire...)
		}
	default:
		return errUnknownTag
	}

	if !writeWire {
		return nil
	}
	if videoConfigChanged {
		if p.partHasVideo {
			return p.rotatePart()
		}
		return p.resetCurrentPart()
	}
	rotate := p.writer.size+int64(len(wire)) > p.writer.limit
	if isKeyframe && p.writer.limit > maxFLVTagSize && p.writer.size >= p.writer.limit-maxFLVTagSize {
		rotate = true
	}
	if rotate {
		if err := p.rotatePart(); err != nil {
			return err
		}
		included := false
		for _, cached := range [][]byte{p.metaTag, p.audioSeqTag, p.videoSeqTag} {
			if len(cached) > 0 && bytes.Equal(cached, wire) {
				included = true
				break
			}
		}
		if !included {
			if err := p.writer.write(wire); err != nil {
				return err
			}
			if isVideoFrame {
				p.partHasVideo = true
			}
		}
		return nil
	}
	if err := p.writer.write(wire); err != nil {
		return err
	}
	if isVideoFrame {
		p.partHasVideo = true
	}
	return nil
}
