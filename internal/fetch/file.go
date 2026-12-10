package fetch

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"proxyprobe/internal/parse"
)

const (
	// maxLine is the longest line parsed as a proxy; longer lines are rejected.
	maxLine = 4 << 10
	// sniffLen is how much of a file is inspected to decide it is text.
	sniffLen = 512
	// badPrefix bounds how much of an oversized line is kept for reporting.
	badPrefix = 200
)

// ReadList streams r through the extractor: BOM stripped, \r stripped, lines
// over 4 KiB go to Bad without aborting. It sniffs the first 512 bytes with
// http.DetectContentType, which must start with "text/plain"; otherwise
// ErrNotText. Input beyond MaxBytes yields ErrTooLarge.
func ReadList(r io.Reader, limit int) (parse.Result, error) {
	return readLines(r, limit, true)
}

// capReader fails with ErrTooLarge once more than MaxBytes have been read.
type capReader struct {
	r io.Reader
	n int
}

func (c *capReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	if c.n > MaxBytes {
		return 0, ErrTooLarge
	}
	return n, err
}

// readLines feeds every line of r to an extractor. Lines that do not fit the
// read buffer are discarded up to the newline and recorded as truncated Bad
// entries, so one huge line cannot abort the run or exhaust memory.
func readLines(r io.Reader, limit int, sniff bool) (parse.Result, error) {
	br := bufio.NewReaderSize(&capReader{r: r}, maxLine)
	if sniff {
		head, err := br.Peek(sniffLen)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
			return parse.Result{}, err
		}
		if !strings.HasPrefix(http.DetectContentType(head), "text/plain") {
			return parse.Result{}, ErrNotText
		}
	}

	ex := parse.NewExtractor(limit)
	var oversized []string
	for {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			oversized = append(oversized, truncate(line))
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
		} else if len(line) > 0 {
			ex.Line(string(line))
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return parse.Result{}, err
		}
	}
	res := ex.Result()
	res.Bad = append(res.Bad, oversized...)
	return res, nil
}

// truncate keeps a short valid-UTF-8 prefix of an oversized line.
func truncate(b []byte) string {
	if len(b) > badPrefix {
		b = b[:badPrefix]
	}
	s := string(b)
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
