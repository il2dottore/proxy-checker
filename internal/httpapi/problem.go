package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/httpapi/gen"
	"proxyprobe/internal/store"
)

// problemPrefix starts the type URI of every problem this API returns.
const problemPrefix = "urn:proxyprobe:problem:"

// problem is an RFC 7807 error response. Handlers return it as an error so
// that every failure path ends in the same writer.
type problem struct {
	status     int
	slug       string
	title      string
	detail     string
	errors     []gen.ProblemFieldError
	retryAfter int // seconds; sent as Retry-After when positive
}

func (p *problem) Error() string { return p.slug }

// Fixed problems. Their texts are what users see, so they never carry a
// library error.
var (
	errMalformed = &problem{status: http.StatusBadRequest, slug: "malformed-request",
		title: "Malformed request", detail: "The request body could not be read as JSON"}
	errTooLarge = &problem{status: http.StatusRequestEntityTooLarge, slug: "too-large",
		title: "Request too large", detail: "The request body or file is larger than allowed"}
	errNotMultipart = &problem{status: http.StatusUnsupportedMediaType, slug: "unsupported-media-type",
		title: "Unsupported media type", detail: "Send the file as multipart/form-data"}
	errNoProxies = &problem{status: http.StatusUnprocessableEntity, slug: "no-valid-proxies",
		title: "No valid proxies found", detail: "No valid proxies found"}
	errInvalidContent = &problem{status: http.StatusUnprocessableEntity, slug: "invalid-content",
		title: "Invalid content", detail: "URL returned invalid content (HTML/JSON instead of proxy list)"}
	errFetchFailed = &problem{status: http.StatusUnprocessableEntity, slug: "fetch-failed",
		title: "Fetch failed", detail: "Could not fetch the URL"}
	errInvalidFile = &problem{status: http.StatusUnprocessableEntity, slug: "invalid-file",
		title: "Invalid file", detail: "The file is not a plain-text proxy list"}
	errExists = &problem{status: http.StatusConflict, slug: "check-exists",
		title: "Check ID already used", detail: "A check with this ID already exists"}
	errStarted = &problem{status: http.StatusConflict, slug: "check-started",
		title: "Check already started", detail: "Proxies can only be added before the check starts"}
	errState = &problem{status: http.StatusConflict, slug: "check-state",
		title: "Check is in the wrong state", detail: "The check's status does not allow this request"}
	errExpired = &problem{status: http.StatusGone, slug: "check-expired",
		title: "Check expired", detail: "This check has expired"}
	errNotFound = &problem{status: http.StatusNotFound, slug: "check-not-found",
		title: "Check not found", detail: "No check with this ID exists"}
	errUnavailable = &problem{status: http.StatusServiceUnavailable, slug: "unavailable",
		title: "Service unavailable", detail: "The checking service is temporarily unavailable"}
	errInternal = &problem{status: http.StatusInternalServerError, slug: "internal",
		title: "Internal error", detail: "Something went wrong on our side"}
	errRouteNotFound = &problem{status: http.StatusNotFound, slug: "not-found",
		title: "Not found", detail: "No such endpoint"}
	errMethod = &problem{status: http.StatusMethodNotAllowed, slug: "method-not-allowed",
		title: "Method not allowed", detail: "This endpoint does not support the request method"}
)

// fieldErrs collects validation failures by field.
type fieldErrs []gen.ProblemFieldError

func (f *fieldErrs) add(field, message string) {
	*f = append(*f, gen.ProblemFieldError{Field: field, Message: message})
}

// err returns the validation problem, or nil when nothing failed.
func (f fieldErrs) err() error {
	if len(f) == 0 {
		return nil
	}
	return &problem{status: http.StatusUnprocessableEntity, slug: "validation",
		title: "Invalid request", detail: "One or more fields are invalid", errors: f}
}

func validation(field, message string) *problem {
	return &problem{status: http.StatusUnprocessableEntity, slug: "validation",
		title: "Invalid request", detail: "One or more fields are invalid",
		errors: fieldErrs{{Field: field, Message: message}}}
}

func rateLimited(retryAfter int) error {
	return &problem{status: http.StatusTooManyRequests, slug: "rate-limited",
		title: "Too many requests", detail: "Rate limit exceeded; try again later", retryAfter: retryAfter}
}

// writeProblem writes p as application/problem+json.
func writeProblem(w http.ResponseWriter, p *problem) {
	body := gen.Problem{Type: problemPrefix + p.slug, Title: p.title, Status: p.status}
	if p.detail != "" {
		body.Detail = &p.detail
	}
	if len(p.errors) > 0 {
		errs := []gen.ProblemFieldError(p.errors)
		body.Errors = &errs
	}
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	if p.retryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(p.retryAfter))
	}
	w.WriteHeader(p.status)
	_ = json.NewEncoder(w).Encode(body)
}

// fail answers a handler error. Store errors become their problems; a
// backend that cannot be reached becomes 503 and anything else 500. Only
// those two are logged, and the error text then comes from the store,
// queue or database layers, which never include proxies or credentials.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var p *problem
	switch {
	case errors.As(err, &p):
	case errors.Is(err, store.ErrExists):
		p = errExists
	case errors.Is(err, store.ErrStarted):
		p = errStarted
	case errors.Is(err, store.ErrNotDone):
		p = errState
	case errors.Is(err, store.ErrExpired):
		p = errExpired
	case errors.Is(err, store.ErrNotFound):
		p = errNotFound
	case errors.Is(err, store.ErrNoItems):
		p = errNoProxies
	case unavailable(err):
		if r.Context().Err() == nil {
			s.d.Log.Warn("backend unavailable", "path", r.URL.Path, "err", err)
		}
		p = errUnavailable
	default:
		s.d.Log.Error("request failed", "path", r.URL.Path, "err", err)
		p = errInternal
	}
	writeProblem(w, p)
}

// unavailable reports whether err means Redis or Postgres could not be
// reached, as opposed to a bug.
func unavailable(err error) bool {
	var ne net.Error
	var ce *pgconn.ConnectError
	return errors.As(err, &ne) || errors.As(err, &ce) ||
		errors.Is(err, redis.ErrClosed) || errors.Is(err, redis.ErrPoolTimeout) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
