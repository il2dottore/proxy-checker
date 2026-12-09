// Package parse extracts, validates and de-duplicates proxies from free-form
// text, one proxy per line, in several mixed formats.
package parse

import (
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// MaxProxies is the number of proxies accepted per check.
const MaxProxies = 30000

// Proxy is one normalised proxy entry.
type Proxy struct {
	Scheme   string // "" | http | https | socks4 | socks4a | socks5 ("socks5h" is stored as socks5)
	Host     string // lower-case; IPv6 without brackets; ::ffff:a.b.c.d unmapped to IPv4
	Port     uint16
	Username string
	Password string
}

// HostPort renders host:port, bracketing IPv6 hosts.
func (p Proxy) HostPort() string {
	port := strconv.Itoa(int(p.Port))
	if strings.Contains(p.Host, ":") {
		return "[" + p.Host + "]:" + port
	}
	return p.Host + ":" + port
}

// Key is the dedupe key: scheme, credentials, host and port.
func (p Proxy) Key() string {
	return p.Scheme + "\x00" + p.Username + "\x00" + p.Password + "\x00" + p.Host + "\x00" + strconv.Itoa(int(p.Port))
}

// HasAuth reports whether credentials are present.
func (p Proxy) HasAuth() bool { return p.Username != "" || p.Password != "" }

// LogValue exposes only the scheme and address so credentials never reach logs.
func (p Proxy) LogValue() slog.Value {
	return slog.GroupValue(slog.String("scheme", p.Scheme), slog.String("addr", p.HostPort()))
}

// Result is the outcome of parsing a proxy list.
type Result struct {
	Valid   []Proxy
	Bad     []string
	Skipped int
}

// Extractor parses lines incrementally, de-duplicating and enforcing a cap.
type Extractor struct {
	seen  map[string]struct{}
	valid []Proxy
	bad   []string
	skip  int
	limit int
}

// NewExtractor returns an Extractor that keeps at most limit valid proxies.
func NewExtractor(limit int) *Extractor {
	return &Extractor{seen: make(map[string]struct{}), limit: limit}
}

// Line feeds one raw line.
func (e *Extractor) Line(line string) {
	line = strings.TrimSpace(line)
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	p, ok := parseLine(line)
	if !ok {
		e.bad = append(e.bad, line)
		return
	}
	k := p.Key()
	if _, dup := e.seen[k]; dup {
		return
	}
	e.seen[k] = struct{}{}
	if len(e.valid) >= e.limit {
		e.skip++
		return
	}
	e.valid = append(e.valid, p)
}

// Result returns what has been collected so far.
func (e *Extractor) Result() Result {
	return Result{Valid: e.valid, Bad: e.bad, Skipped: e.skip}
}

// Extract parses a whole text, splitting on newlines.
func Extract(text string, limit int) Result {
	e := NewExtractor(limit)
	for _, l := range strings.Split(text, "\n") {
		e.Line(l)
	}
	return e.Result()
}

var schemes = map[string]string{
	"http": "http", "https": "https", "socks4": "socks4", "socks4a": "socks4a",
	"socks5": "socks5", "socks5h": "socks5",
}

// parseLine handles one trimmed, non-empty line. The whole line must match.
func parseLine(line string) (Proxy, bool) {
	if strings.ContainsFunc(line, isSpace) {
		return Proxy{}, false
	}
	var p Proxy
	rest := line
	if i := strings.Index(rest, "://"); i >= 0 && isAlnum(rest[:i]) {
		s, ok := schemes[strings.ToLower(rest[:i])]
		if !ok {
			return Proxy{}, false
		}
		p.Scheme = s
		rest = rest[i+3:]
	}

	var hostPort string
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		// Credentials end at the last '@'; the user stops at the first ':',
		// so the password may itself contain '@' and ':'.
		cred := rest[:at]
		hostPort = rest[at+1:]
		colon := strings.IndexByte(cred, ':')
		if colon <= 0 || colon == len(cred)-1 || strings.IndexByte(cred[:colon], '@') >= 0 {
			return Proxy{}, false
		}
		p.Username, p.Password = cred[:colon], cred[colon+1:]
	} else if !strings.HasPrefix(rest, "[") && strings.Count(rest, ":") >= 3 {
		parts := strings.SplitN(rest, ":", 4)
		if parts[2] == "" || parts[3] == "" {
			return Proxy{}, false
		}
		hostPort = parts[0] + ":" + parts[1]
		p.Username, p.Password = parts[2], parts[3]
	} else {
		hostPort = rest
	}

	host, port, ok := splitHostPort(hostPort)
	if !ok {
		return Proxy{}, false
	}
	p.Host, p.Port = host, port
	return p, true
}

// splitHostPort validates "host:port" and returns the normalised host.
func splitHostPort(s string) (string, uint16, bool) {
	var host, portStr string
	if strings.HasPrefix(s, "[") {
		end := strings.Index(s, "]:")
		if end < 0 {
			return "", 0, false
		}
		inner := s[1:end]
		portStr = s[end+2:]
		a, err := netip.ParseAddr(inner)
		if err != nil || a.Zone() != "" || !a.Is6() {
			return "", 0, false
		}
		host = a.Unmap().String()
	} else {
		colon := strings.LastIndexByte(s, ':')
		if colon < 0 {
			return "", 0, false
		}
		host, portStr = s[:colon], s[colon+1:]
		var ok bool
		if host, ok = normHost(host); !ok {
			return "", 0, false
		}
	}
	if len(portStr) == 0 || len(portStr) > 5 {
		return "", 0, false
	}
	for i := 0; i < len(portStr); i++ {
		if portStr[i] < '0' || portStr[i] > '9' {
			return "", 0, false
		}
	}
	n, _ := strconv.Atoi(portStr)
	if n < 1 || n > 65535 {
		return "", 0, false
	}
	return host, uint16(n), true
}

// normHost validates an unbracketed IPv4 address or domain name.
func normHost(h string) (string, bool) {
	if h == "" || len(h) > 253 {
		return "", false
	}
	numeric := true
	for i := 0; i < len(h); i++ {
		c := h[i]
		switch {
		case c >= '0' && c <= '9', c == '.':
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '-':
			numeric = false
		default:
			return "", false
		}
	}
	if numeric {
		// Digits and dots only must be a canonical IPv4 address.
		a, err := netip.ParseAddr(h)
		if err != nil || !a.Is4() {
			return "", false
		}
		return a.String(), true
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 {
			return "", false
		}
	}
	return strings.ToLower(h), true
}

func isSpace(r rune) bool { return unicode.IsSpace(r) }

func isAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}
