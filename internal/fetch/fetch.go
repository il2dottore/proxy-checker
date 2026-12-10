// Package fetch loads proxy lists from URLs and uploaded files.
package fetch

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"proxyprobe/internal/netguard"
	"proxyprobe/internal/parse"
)

// MaxBytes caps a fetched body or uploaded file, after decompression.
const MaxBytes = 5 << 20

const (
	fetchTimeout = 10 * time.Second
	maxRedirects = 3
)

var (
	// ErrInvalidContent means the URL served HTML or JSON, not a proxy list.
	// API detail: "URL returned invalid content (HTML/JSON instead of proxy list)".
	ErrInvalidContent = errors.New("fetch: HTML/JSON instead of proxy list")
	// ErrNotText means an uploaded file does not look like plain text.
	ErrNotText = errors.New("fetch: file is not plain text")
	// ErrTooLarge means the content exceeds MaxBytes.
	ErrTooLarge = errors.New("fetch: content too large")
	// ErrBadURL means the URL is malformed or not http/https.
	ErrBadURL = errors.New("fetch: invalid URL")
	// ErrFetch marks a transport failure; it wraps the cause for logs only
	// and is never shown to users.
	ErrFetch = errors.New("fetch: request failed")
)

// fetchError carries the underlying cause for logs. The cause has the request
// URL stripped, so credentials in the URL never reach an error string.
type fetchError struct{ cause error }

func (e *fetchError) Error() string        { return ErrFetch.Error() + ": " + e.cause.Error() }
func (e *fetchError) Unwrap() error        { return e.cause }
func (e *fetchError) Is(target error) bool { return target == ErrFetch }

func wrapFetch(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &fetchError{cause: err}
}

// Fetcher downloads proxy lists with every connection, redirects included,
// filtered by the guard after DNS resolution.
type Fetcher struct {
	client    *http.Client
	userAgent string
}

// NewFetcher builds a Fetcher whose dialer is the guard's.
func NewFetcher(g *netguard.Guard, userAgent string) *Fetcher {
	tr := &http.Transport{
		DialContext:       g.Dialer().DialContext,
		DisableKeepAlives: true,
		// Compression is negotiated by hand so the size cap applies to the
		// decompressed bytes.
		DisableCompression:  true,
		TLSHandshakeTimeout: fetchTimeout,
	}
	return &Fetcher{
		userAgent: userAgent,
		client: &http.Client{
			Transport: tr,
			Timeout:   fetchTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > maxRedirects {
					return fmt.Errorf("stopped after %d redirects", maxRedirects)
				}
				if !validScheme(req.URL) {
					return ErrBadURL
				}
				return nil
			},
		},
	}
}

func validScheme(u *url.URL) bool {
	return u.Scheme == "http" || u.Scheme == "https"
}

// Fetch downloads rawURL and extracts up to limit proxies from the body.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string, limit int) (parse.Result, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !validScheme(u) || u.Hostname() == "" {
		return parse.Result{}, ErrBadURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return parse.Result{}, ErrBadURL
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBadURL) {
			return parse.Result{}, ErrBadURL
		}
		return parse.Result{}, wrapFetch(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return parse.Result{}, &fetchError{cause: fmt.Errorf("unexpected status %d", resp.StatusCode)}
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/json") {
		return parse.Result{}, ErrInvalidContent
	}

	// The compressed stream is capped too, so a hostile server cannot make
	// us buffer more than MaxBytes of input either way.
	var body io.Reader = &capReader{r: resp.Body}
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		zr, err := gzip.NewReader(body)
		if err != nil {
			if errors.Is(err, ErrTooLarge) {
				return parse.Result{}, ErrTooLarge
			}
			return parse.Result{}, wrapFetch(err)
		}
		defer func() { _ = zr.Close() }()
		body = zr
	}
	res, err := readLines(body, limit, false)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return parse.Result{}, ErrTooLarge
		}
		return parse.Result{}, wrapFetch(err)
	}
	return res, nil
}
