// 本文件改编自 bililive-go 的 src/pkg/reader/reader.go (GPL-3.0).
package stream

import (
	"errors"
	"io"
	"sync"
)

const defaultBufferSize = 1024

var (
	errOutOfBuffer = errors.New("n is bigger than len of buffer")

	readerPool = sync.Pool{New: func() any { return make([]byte, defaultBufferSize) }}
)

type bufferedReader struct {
	io.Reader
	buf  []byte
	l, r int
}

func newBufferedReader(rd io.Reader) *bufferedReader {
	return &bufferedReader{
		Reader: rd,
		buf:    readerPool.Get().([]byte),
	}
}

func (b *bufferedReader) ReadN(n int) ([]byte, error) {
	if n > len(b.buf)-b.r {
		return nil, errOutOfBuffer
	}
	b.l = b.r
	return b.readN(n, b.l)
}

func (b *bufferedReader) readN(n, l int) ([]byte, error) {
	c, err := b.Read(b.buf[l : l+n])
	b.r += c
	if err != nil {
		return nil, err
	}
	if c < n {
		return b.readN(n-c, b.r)
	}
	return b.buf[b.l:b.r], nil
}

func (b *bufferedReader) ReadByte() (byte, error) {
	buf, err := b.ReadN(1)
	if err != nil {
		return 0, err
	}
	return buf[0], nil
}

func (b *bufferedReader) Reset() {
	b.l = 0
	b.r = 0
}

func (b *bufferedReader) AllBytes() []byte {
	return b.buf[:b.r]
}

func (b *bufferedReader) Free() {
	b.Reset()
	//nolint:staticcheck
	readerPool.Put(b.buf)
	b.buf = nil
}
