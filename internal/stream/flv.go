// 本文件改编自 bililive-go 的 src/pkg/parser/native/flv (GPL-3.0).
// 仅保留 RecGram 所需的原生 FLV 解析录制逻辑.
package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
)

const (
	audioTag  uint8 = 8
	videoTag  uint8 = 9
	scriptTag uint8 = 18

	ioRetryCount = 3
)

var (
	flvSign = []byte{0x46, 0x4c, 0x56, 0x01}

	errNotFLVStream = errors.New("不是有效的 FLV 流")
	errUnknownTag   = errors.New("未知的 FLV 标签类型")
)

// recordFLV 从直播流地址拉取 FLV 数据并写入指定文件.
func recordFLV(ctx context.Context, source Source, filePath string) error {
	if source.URL == nil {
		return errors.New("直播流地址为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.URL.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	for k, v := range source.Headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("拉取直播流失败: HTTP %d", resp.StatusCode)
	}
	input := newBufferedReader(resp.Body)
	defer input.Free()
	output, err := os.OpenFile(filePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer output.Close()

	parser := &flvParser{input: input, output: output}
	err = parser.parse(ctx)
	if err != nil && ctx.Err() != nil {
		return nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}

type flvParser struct {
	input          *bufferedReader
	output         io.Writer
	avcHeaderCount uint8
	tagCount       uint32
}

func (p *flvParser) parse(ctx context.Context) error {
	header, err := p.input.ReadN(9)
	if err != nil {
		return err
	}
	if !bytes.Equal(header[:4], flvSign) {
		return errNotFLVStream
	}
	if binary.BigEndian.Uint32(header[5:]) != 9 {
		return errNotFLVStream
	}
	if err := p.writeAll(p.input.AllBytes()); err != nil {
		return err
	}
	p.input.Reset()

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
	p.tagCount++
	header, err := p.input.ReadN(15)
	if err != nil {
		return err
	}
	tagType := header[4]
	length := uint32(header[5])<<16 | uint32(header[6])<<8 | uint32(header[7])
	switch tagType {
	case audioTag:
		return p.parseAudioTag(length)
	case videoTag:
		return p.parseVideoTag(length)
	case scriptTag:
		return p.parseScriptTag(length)
	default:
		return errUnknownTag
	}
}

func (p *flvParser) parseAudioTag(length uint32) error {
	if length < 1 {
		return fmt.Errorf("音频标签长度无效: %d", length)
	}
	_, err := p.input.ReadByte()
	if err != nil {
		return err
	}
	remaining := length - 1
	if err := p.writeAll(p.input.AllBytes()); err != nil {
		return err
	}
	p.input.Reset()
	if remaining > 0 {
		return p.copyN(remaining)
	}
	return nil
}

func (p *flvParser) parseVideoTag(length uint32) error {
	if length < 1 {
		return fmt.Errorf("视频标签长度无效: %d", length)
	}
	b, err := p.input.ReadByte()
	if err != nil {
		return err
	}
	remaining := length - 1
	codeID := b & 0x0f
	if codeID == 7 {
		packetType, err := p.input.ReadByte()
		if err != nil {
			return err
		}
		remaining--
		if packetType == 1 {
			if _, err := p.input.ReadN(3); err != nil {
				return err
			}
			remaining -= 3
		} else if packetType == 0 {
			p.avcHeaderCount++
			if p.avcHeaderCount > 1 {
				return errors.New("检测到新的 SPS/PPS 序列头")
			}
		}
	}
	if err := p.writeAll(p.input.AllBytes()); err != nil {
		return err
	}
	p.input.Reset()
	if remaining > 0 {
		return p.copyN(remaining)
	}
	return nil
}

func (p *flvParser) parseScriptTag(length uint32) error {
	if err := p.writeAll(p.input.AllBytes()); err != nil {
		return err
	}
	p.input.Reset()
	return p.copyN(length)
}

func (p *flvParser) copyN(n uint32) error {
	if n == 0 {
		return nil
	}
	written, err := io.CopyN(p.output, p.input, int64(n))
	if err != nil {
		if err == io.EOF && written == int64(n) {
			return nil
		}
		return err
	}
	if written != int64(n) {
		return fmt.Errorf("复制直播流数据不完整: 期望 %d, 实际 %d", n, written)
	}
	return nil
}

func (p *flvParser) writeAll(data []byte) error {
	left := len(data)
	for retry := ioRetryCount; retry > 0 && left > 0; retry-- {
		written, err := p.output.Write(data[len(data)-left:])
		left -= written
		if err != nil {
			return err
		}
	}
	if left != 0 {
		return fmt.Errorf("写入 FLV 数据失败: 剩余 %d 字节", left)
	}
	return nil
}
