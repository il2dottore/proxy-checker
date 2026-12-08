package dialer

import (
	"bytes"
	"testing"
)

func FuzzReadSOCKS4Reply(f *testing.F) {
	f.Add([]byte{0x00, 0x5A, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0x04, 0x5B, 0, 0, 0, 0, 0, 0})
	f.Add([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	f.Add([]byte{0x00})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := bytes.NewReader(data)
		_ = readSOCKS4Reply(r)
		if read := len(data) - r.Len(); read > 8 {
			t.Fatalf("read %d bytes", read)
		}
	})
}
