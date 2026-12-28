package stream

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	tsPacketSize        int64 = 188
	maxSegmentWriteSize       = 8 << 20
)

type rollingFile struct {
	basePath string
	ext      string
	limit    int64
	onStart  func(string)
	index    int
	file     *os.File
	size     int64
	paths    []string
}

func newRollingFile(basePath, ext string, limit int64, onStart func(string)) *rollingFile {
	return &rollingFile{
		basePath: basePath,
		ext:      ext,
		limit:    limit,
		onStart:  onStart,
	}
}

func (w *rollingFile) partPath(index int) string {
	if index <= 1 {
		return w.basePath + w.ext
	}
	return fmt.Sprintf("%s_%d%s", w.basePath, index, w.ext)
}

func (w *rollingFile) openNew() error {
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			w.file = nil
			return err
		}
		w.file = nil
	}
	w.index++
	path := w.partPath(w.index)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	w.file = file
	w.size = 0
	w.paths = append(w.paths, path)
	if w.onStart != nil {
		w.onStart(path)
	}
	return nil
}

func (w *rollingFile) truncateCurrent() error {
	if w.file == nil {
		return os.ErrClosed
	}
	if err := w.file.Truncate(0); err != nil {
		return err
	}
	if _, err := w.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w.size = 0
	return nil
}

func (w *rollingFile) write(data []byte) error {
	if w.file == nil {
		return os.ErrClosed
	}
	if int64(len(data)) > w.limit-w.size {
		return fmt.Errorf("录制分片超过大小上限 %d", w.limit)
	}
	left := len(data)
	for left > 0 {
		n, err := w.file.Write(data[len(data)-left:])
		w.size += int64(n)
		left -= n
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func (w *rollingFile) close() error {
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *rollingFile) Paths() []string {
	return append([]string(nil), w.paths...)
}

type segmentWriter struct {
	rf     *rollingFile
	header []byte
}

func newSegmentWriter(basePath, ext string, limit int64, onStart func(string)) *segmentWriter {
	return &segmentWriter{rf: newRollingFile(basePath, ext, limit, onStart)}
}

func (s *segmentWriter) startPart() error {
	if err := s.rf.openNew(); err != nil {
		return err
	}
	if len(s.header) > 0 {
		return s.rf.write(s.header)
	}
	return nil
}

func (s *segmentWriter) Write(data []byte) error {
	return s.WriteFrom(bytes.NewReader(data), int64(len(data)))
}

func (s *segmentWriter) WriteFile(path string, size int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return s.WriteFrom(file, size)
}

func (s *segmentWriter) WriteFrom(reader io.Reader, size int64) error {
	if size < 0 {
		return errors.New("HLS 媒体分片大小无效")
	}
	if size == 0 {
		return nil
	}
	available := s.rf.limit - int64(len(s.header))
	if available < 0 {
		return fmt.Errorf("HLS 初始化分片超过大小上限 %d", s.rf.limit)
	}
	if size > available {
		if s.rf.ext != ".ts" {
			return fmt.Errorf("HLS 媒体分片超过大小上限 %d", s.rf.limit)
		}
		return s.writeLargeTS(reader, size, available)
	}
	if s.rf.file == nil || s.rf.size+size > s.rf.limit {
		if err := s.startPart(); err != nil {
			return err
		}
	}
	return writeReader(s.rf, reader, size)
}

func (s *segmentWriter) writeLargeTS(reader io.Reader, size, available int64) error {
	if size%tsPacketSize != 0 {
		return errors.New("超大 HLS TS 媒体分片长度未对齐 TS 包")
	}
	chunkSize := int64(maxSegmentWriteSize)
	if chunkSize > available {
		chunkSize = available
	}
	chunkSize -= chunkSize % tsPacketSize
	if chunkSize == 0 {
		return errors.New("HLS 分片上限不足以容纳一个 TS 包")
	}
	if err := s.startPart(); err != nil {
		return err
	}
	for remaining := size; remaining > 0; {
		currentSize := chunkSize
		if currentSize > remaining {
			currentSize = remaining
		}
		partRemaining := s.rf.limit - s.rf.size
		partRemaining -= partRemaining % tsPacketSize
		if partRemaining == 0 {
			if err := s.startPart(); err != nil {
				return err
			}
			continue
		}
		if currentSize > partRemaining {
			currentSize = partRemaining
		}
		buffer := make([]byte, int(currentSize))
		if _, err := io.ReadFull(reader, buffer); err != nil {
			return err
		}
		if err := s.rf.write(buffer); err != nil {
			return err
		}
		remaining -= currentSize
	}
	return nil
}

func writeReader(writer *rollingFile, reader io.Reader, size int64) error {
	bufferSize := maxSegmentWriteSize
	if int64(bufferSize) > size {
		bufferSize = int(size)
	}
	buffer := make([]byte, bufferSize)
	for remaining := size; remaining > 0; {
		chunkSize := int64(len(buffer))
		if chunkSize > remaining {
			chunkSize = remaining
		}
		chunk := buffer[:int(chunkSize)]
		if _, err := io.ReadFull(reader, chunk); err != nil {
			return err
		}
		if err := writer.write(chunk); err != nil {
			return err
		}
		remaining -= chunkSize
	}
	return nil
}

func (s *segmentWriter) SetHeader(data []byte) error {
	if bytes.Equal(s.header, data) {
		return nil
	}
	s.header = append([]byte(nil), data...)
	if s.rf.file == nil {
		return nil
	}
	if int64(len(data)) > s.rf.limit {
		return fmt.Errorf("HLS 初始化分片超过大小上限 %d", s.rf.limit)
	}
	if s.rf.size == 0 {
		return s.rf.write(data)
	}
	return s.startPart()
}

func (s *segmentWriter) Close() error {
	return s.rf.close()
}

func (s *segmentWriter) Paths() []string {
	return s.rf.Paths()
}
