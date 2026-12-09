package cloud

import (
	"bufio"
	"encoding/json"
	"io"
	"net/netip"
	"strings"
)

// parsePrefix parses "1.2.3.4" or "10.0.0.0/8", unmapping IPv4-mapped IPv6.
func parsePrefix(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if strings.IndexByte(s, '/') >= 0 {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
		}
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}

func collect(out []netip.Prefix, vals ...string) []netip.Prefix {
	for _, v := range vals {
		if v == "" {
			continue
		}
		if p, ok := parsePrefix(v); ok {
			out = append(out, p)
		}
	}
	return out
}

// parseAWS reads prefixes[].ip_prefix and ipv6_prefixes[].ipv6_prefix.
func parseAWS(r io.Reader) ([]netip.Prefix, error) {
	var doc struct {
		Prefixes []struct {
			P string `json:"ip_prefix"`
		} `json:"prefixes"`
		V6 []struct {
			P string `json:"ipv6_prefix"`
		} `json:"ipv6_prefixes"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, e := range doc.Prefixes {
		out = collect(out, e.P)
	}
	for _, e := range doc.V6 {
		out = collect(out, e.P)
	}
	return out, nil
}

// parseGCP reads prefixes[].ipv4Prefix and ipv6Prefix.
func parseGCP(r io.Reader) ([]netip.Prefix, error) {
	var doc struct {
		Prefixes []struct {
			V4 string `json:"ipv4Prefix"`
			V6 string `json:"ipv6Prefix"`
		} `json:"prefixes"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, e := range doc.Prefixes {
		out = collect(out, e.V4, e.V6)
	}
	return out, nil
}

// parseOracle reads regions[].cidrs[].cidr.
func parseOracle(r io.Reader) ([]netip.Prefix, error) {
	var doc struct {
		Regions []struct {
			Cidrs []struct {
				Cidr string `json:"cidr"`
			} `json:"cidrs"`
		} `json:"regions"`
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, reg := range doc.Regions {
		for _, c := range reg.Cidrs {
			out = collect(out, c.Cidr)
		}
	}
	return out, nil
}

// parseCSVFirstCol takes the text before the first comma of each line;
// lines whose first column is not an IP or CIDR are skipped.
func parseCSVFirstCol(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		col, _, _ := strings.Cut(sc.Text(), ",")
		out = collect(out, col)
	}
	return out, sc.Err()
}

// parseNetset reads one IP or CIDR per line; '#' and ';' start comments.
func parseNetset(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		if f := strings.Fields(line); len(f) > 0 {
			out = collect(out, f[0])
		}
	}
	return out, sc.Err()
}
