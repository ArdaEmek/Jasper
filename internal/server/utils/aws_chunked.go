package utils

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

var ErrBadChunk = errors.New("malformed aws-chunked body")

type ChunkedReader struct {
	reader  *bufio.Reader
	left    int64
	done    bool
	Trailer http.Header
}

func NewChunkedReader(r io.Reader) *ChunkedReader {
	return &ChunkedReader{reader: bufio.NewReaderSize(r, 64<<10), Trailer: http.Header{}}
}

func (cr *ChunkedReader) Read(p []byte) (int, error) {
	if cr.done {
		return 0, io.EOF
	}

	if cr.left == 0 {
		line, err := cr.line()
		if err != nil {
			return 0, err
		}

		// shortcut: chunk signatures are not verified, add with payload hash checks
		sizeHex, _, _ := strings.Cut(line, ";")
		size, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil || size < 0 {
			return 0, ErrBadChunk
		}

		if size == 0 {
			return 0, cr.readTrailer()
		}

		cr.left = size
	}

	if int64(len(p)) > cr.left {
		p = p[:cr.left]
	}

	n, err := cr.reader.Read(p)
	cr.left -= int64(n)
	if err == io.EOF {
		return n, io.ErrUnexpectedEOF
	}

	if err == nil && cr.left == 0 {
		if l, e := cr.line(); e != nil {
			return n, e
		} else if l != "" {
			return n, ErrBadChunk
		}
	}

	return n, err
}

// line reads one CRLF line
func (cr *ChunkedReader) line() (string, error) {
	b, err := cr.reader.ReadSlice('\n')
	switch {
	case err == io.EOF:
		return "", io.ErrUnexpectedEOF
	case errors.Is(err, bufio.ErrBufferFull):
		return "", ErrBadChunk
	case err != nil:
		return "", err // keep network/idle errors so ClientGone still matches
	}

	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

func (cr *ChunkedReader) readTrailer() error {
	for n := 0; ; n++ {
		// real clients send 1–2 trailers, cap memory per request
		if n > 16 {
			return ErrBadChunk
		}

		line, err := cr.line()
		if err != nil {
			return err
		}

		if line == "" {
			cr.done = true
			return io.EOF
		}

		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return ErrBadChunk
		}

		cr.Trailer.Set(strings.TrimSpace(k), strings.TrimSpace(v))
	}
}
