package blacklist

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"strings"

	"proxyprobe/internal/intel/netparse"
)

// parseNetset reads one IP or CIDR per line; '#' and ';' start comments;
// only the first whitespace-separated token counts; invalid lines are skipped.
func parseNetset(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if p, ok := netparse.Prefix(f[0]); ok {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

// parseSpamhausJSON reads Spamhaus DROP NDJSON; lines without "cidr" (the
// metadata line) are skipped.
func parseSpamhausJSON(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec struct {
			CIDR string `json:"cidr"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) != nil || rec.CIDR == "" {
			continue
		}
		if p, ok := netparse.Prefix(rec.CIDR); ok {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

var errNoTxt = errors.New("blacklist: no .txt entry in zip")

// parseSFSZip reads the first .txt entry of a StopForumSpam zip, one IP per
// line. Decompressed size is capped at maxBody.
func parseSFSZip(data []byte) ([]netip.Prefix, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".txt") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		b, err := readCapped(rc)
		if err != nil {
			return nil, err
		}
		return parseNetset(bytes.NewReader(b))
	}
	return nil, errNoTxt
}
