package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"proxyprobe/internal/fetch"
	"proxyprobe/internal/httpapi/gen"
	"proxyprobe/internal/parse"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

const (
	// maxJSONBody caps a create or add request body.
	maxJSONBody = 8 << 20
	// multipartOverhead is what a file upload may carry beyond the file:
	// part headers and the settings fields.
	multipartOverhead = 64 << 10
	// maxFormField caps one settings field of a file upload.
	maxFormField = 1 << 10
	// maxInvalidLines and invalidLineLen bound the bad lines echoed back.
	maxInvalidLines = 1000
	invalidLineLen  = 200

	defaultTimeoutSec = 10
	defaultLocale     = "en"
)

// Values of store.Settings.Source.
const (
	sourcePaste = "paste"
	sourceURL   = "url"
	sourceFile  = "file"
)

var localeRe = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

// formFields are the settings fields a file upload may carry.
var formFields = map[string]bool{
	"mode": true, "services": true, "timeoutSec": true, "useHttp2": true, "publish": true, "locale": true,
}

// settingsInput holds the optional settings shared by JSON and file creates.
type settingsInput struct {
	Mode       *string
	Services   *[]string
	TimeoutSec *int
	UseHTTP2   *bool
	Publish    *bool
	Locale     *string
}

// settings validates in and fills the defaults. Full checks record every
// enabled service, custom checks the chosen ones in catalogue order and
// light checks none. Failures are added to errs; a returned error means
// the catalogue could not be read.
func (s *server) settings(ctx context.Context, in settingsInput, errs *fieldErrs) (store.Settings, error) {
	set := store.Settings{Mode: rating.Full, TimeoutSec: defaultTimeoutSec, Locale: defaultLocale}
	if in.Mode != nil {
		switch m := rating.Mode(*in.Mode); m {
		case rating.Light, rating.Full, rating.Custom:
			set.Mode = m
		default:
			errs.add("mode", "must be light, full or custom")
		}
	}
	if in.TimeoutSec != nil {
		if *in.TimeoutSec < 1 || *in.TimeoutSec > 60 {
			errs.add("timeoutSec", "must be between 1 and 60")
		} else {
			set.TimeoutSec = *in.TimeoutSec
		}
	}
	if in.UseHTTP2 != nil {
		set.UseHTTP2 = *in.UseHTTP2
	}
	if in.Publish != nil {
		set.Publish = *in.Publish
	}
	if in.Locale != nil {
		if !localeRe.MatchString(*in.Locale) {
			errs.add("locale", "must be a language code such as en or pt-BR")
		} else {
			set.Locale = *in.Locale
		}
	}
	if set.Mode == rating.Light {
		return set, nil
	}
	if set.Mode == rating.Custom && (in.Services == nil || len(*in.Services) == 0) {
		errs.add("services", "must list at least one service for a custom check")
		return set, nil
	}
	catalog, err := s.d.Services.Enabled(ctx)
	if err != nil {
		return set, err
	}
	if set.Mode == rating.Full {
		for _, c := range catalog {
			set.Services = append(set.Services, c.Code)
		}
		return set, nil
	}
	want := *in.Services
	for _, code := range want {
		if !slices.ContainsFunc(catalog, func(c pg.ServiceTarget) bool { return c.Code == code }) {
			errs.add("services", "unknown service: "+clip(code, 40))
			return set, nil
		}
	}
	for _, c := range catalog {
		if slices.Contains(want, c.Code) {
			set.Services = append(set.Services, c.Code)
		}
	}
	return set, nil
}

// decodeJSON reads a capped JSON body into v.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	body := http.MaxBytesReader(w, r.Body, maxJSONBody)
	err := json.NewDecoder(body).Decode(v)
	if err == nil {
		return nil
	}
	var mbe *http.MaxBytesError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &mbe):
		return errTooLarge
	case errors.As(err, &te) && te.Field != "":
		return validation(te.Field, "has the wrong type")
	}
	return errMalformed
}

// invalidLines returns the first bad lines, each cut short, for the
// response. These are the submitter's own lines and may hold credentials,
// so they are returned to the submitter only and never logged.
func invalidLines(bad []string) []string {
	out := make([]string, 0, min(len(bad), maxInvalidLines))
	for _, l := range bad[:min(len(bad), maxInvalidLines)] {
		out = append(out, clip(l, invalidLineLen))
	}
	return out
}

// clip cuts s to at most n bytes without splitting a UTF-8 sequence.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// CreateCheck creates a check from a JSON list or a source URL.
func (s *server) CreateCheck(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := s.createCheck(w, r, id); err != nil {
		s.fail(w, r, err)
	}
}

func (s *server) createCheck(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	if err := checkID(id); err != nil {
		return err
	}
	var req gen.CreateCheckRequest
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	var errs fieldErrs
	in := settingsInput{Services: req.Services, TimeoutSec: req.TimeoutSec, UseHTTP2: req.UseHttp2, Publish: req.Publish, Locale: req.Locale}
	if req.Mode != nil {
		m := string(*req.Mode)
		in.Mode = &m
	}
	set, err := s.settings(r.Context(), in, &errs)
	if err != nil {
		return err
	}
	switch {
	case req.Proxies != nil && req.SourceUrl != nil:
		errs.add("sourceUrl", "give either proxies or sourceUrl, not both")
	case req.Proxies == nil && req.SourceUrl == nil:
		errs.add("proxies", "give proxies or sourceUrl")
	case req.SourceUrl != nil:
		u, err := url.Parse(*req.SourceUrl)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			errs.add("sourceUrl", "must be an http or https URL")
		}
	}
	if err := errs.err(); err != nil {
		return err
	}

	client := s.clientKey(r)
	set.ClientIPHash = client
	if err := s.idFree(r.Context(), id); err != nil {
		return err
	}
	// The URL budget is checked first, so a URL rejection costs no check.
	if req.SourceUrl != nil {
		if err := s.allow(r.Context(), kindURLs, client, 1); err != nil {
			return err
		}
	}
	if err := s.allow(r.Context(), kindChecks, client, 1); err != nil {
		return err
	}
	var res parse.Result
	if req.SourceUrl != nil {
		set.Source = sourceURL
		if res, err = s.d.Fetcher.Fetch(r.Context(), *req.SourceUrl, parse.MaxProxies); err != nil {
			// The URL may carry credentials, so neither it nor the
			// fetch error is logged or returned.
			if errors.Is(err, fetch.ErrInvalidContent) {
				return errInvalidContent
			}
			return errFetchFailed
		}
	} else {
		set.Source = sourcePaste
		res = parse.Extract(strings.Join(*req.Proxies, "\n"), parse.MaxProxies)
	}
	start := req.Start == nil || *req.Start
	return s.create(w, r, id, set, res, start, client)
}

// idFree checks, before any budget is spent, that no check ever used id. A
// retried create therefore costs nothing. An expired id is still used, as
// Store.Create would also report. Create stays the authority: a concurrent
// create of the same id is still refused there.
func (s *server) idFree(ctx context.Context, id uuid.UUID) error {
	_, err := s.d.Store.Get(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err == nil, errors.Is(err, store.ErrExpired):
		return store.ErrExists
	}
	return err
}

// create stores a parsed list as a new check and starts it if asked. A
// check that would start without a single valid proxy is not stored, so
// its id stays free for a corrected retry.
func (s *server) create(w http.ResponseWriter, r *http.Request, id uuid.UUID, set store.Settings, res parse.Result, start bool, client string) error {
	if start && len(res.Valid) == 0 {
		return errNoProxies
	}
	if err := s.allow(r.Context(), kindProxies, client, len(res.Valid)); err != nil {
		return err
	}
	meta, added, err := s.d.Store.Create(r.Context(), id, set, res.Valid, res.Skipped, len(res.Bad))
	if err != nil {
		return err
	}
	if start {
		if meta, err = s.d.Store.Start(r.Context(), id); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusCreated, gen.CreateCheckResponse{
		CheckId:      id,
		Status:       gen.CheckStatus(meta.Status),
		Accepted:     added.Accepted,
		Skipped:      added.Skipped,
		Invalid:      invalidLines(res.Bad),
		InvalidCount: len(res.Bad),
		Limit:        parse.MaxProxies,
		ExpiresAt:    meta.ExpiresAt,
		ResultsUrl:   "/results/" + id.String(),
	})
	return nil
}

// CreateCheckFromFile creates and starts a check from an uploaded file.
func (s *server) CreateCheckFromFile(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := s.createFromFile(w, r, id); err != nil {
		s.fail(w, r, err)
	}
}

func (s *server) createFromFile(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	if err := checkID(id); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, fetch.MaxBytes+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return errNotMultipart
	}
	var (
		errs     fieldErrs
		in       settingsInput
		services []string
		res      parse.Result
		haveFile bool
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return bodyErr(err)
		}
		name := part.FormName()
		if name == "file" {
			if haveFile {
				errs.add("file", "send exactly one file")
				continue
			}
			haveFile = true
			if res, err = fetch.ReadList(part, parse.MaxProxies); err != nil {
				switch {
				case errors.Is(err, fetch.ErrNotText):
					return errInvalidFile
				case errors.Is(err, fetch.ErrTooLarge):
					return errTooLarge
				}
				return bodyErr(err)
			}
			continue
		}
		if !formFields[name] {
			continue // NextPart discards what is left of an unknown part
		}
		val, err := formValue(part)
		if err != nil {
			return err
		}
		switch name {
		case "mode":
			in.Mode = &val
		case "services":
			services = append(services, val)
		case "timeoutSec":
			n, err := strconv.Atoi(val)
			if err != nil {
				errs.add("timeoutSec", "must be a whole number")
				continue
			}
			in.TimeoutSec = &n
		case "useHttp2":
			in.UseHTTP2 = formBool(val, "useHttp2", &errs)
		case "publish":
			in.Publish = formBool(val, "publish", &errs)
		case "locale":
			in.Locale = &val
		}
	}
	if services != nil {
		in.Services = &services
	}
	set, err := s.settings(r.Context(), in, &errs)
	if err != nil {
		return err
	}
	if !haveFile {
		errs.add("file", "a proxy list file is required")
	}
	if err := errs.err(); err != nil {
		return err
	}
	client := s.clientKey(r)
	set.ClientIPHash = client
	set.Source = sourceFile
	if err := s.idFree(r.Context(), id); err != nil {
		return err
	}
	if err := s.allow(r.Context(), kindChecks, client, 1); err != nil {
		return err
	}
	return s.create(w, r, id, set, res, true, client)
}

// bodyErr maps a failure to read the request body.
func bodyErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return errTooLarge
	}
	return errMalformed
}

// formValue reads a small settings field of a multipart form.
func formValue(part *multipart.Part) (string, error) {
	b, err := io.ReadAll(io.LimitReader(part, maxFormField+1))
	if err != nil {
		return "", bodyErr(err)
	}
	if len(b) > maxFormField {
		return "", validation(part.FormName(), "is too long")
	}
	return string(b), nil
}

func formBool(val, field string, errs *fieldErrs) *bool {
	b, err := strconv.ParseBool(val)
	if err != nil {
		errs.add(field, "must be true or false")
		return nil
	}
	return &b
}

// AddProxies adds a chunk of proxies to a pending check.
func (s *server) AddProxies(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := s.addProxies(w, r, id); err != nil {
		s.fail(w, r, err)
	}
}

func (s *server) addProxies(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	if err := checkID(id); err != nil {
		return err
	}
	// A pointer tells a missing list from an empty one.
	var req struct {
		Proxies *[]string `json:"proxies"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	if req.Proxies == nil {
		return validation("proxies", "is required")
	}
	// Only a chunk the check can still take spends budget.
	m, err := s.d.Store.Get(r.Context(), id)
	if err != nil {
		return err
	}
	if m.Status != store.StatusPending {
		return store.ErrStarted
	}
	res := parse.Extract(strings.Join(*req.Proxies, "\n"), parse.MaxProxies)
	if err := s.allow(r.Context(), kindProxies, s.clientKey(r), len(res.Valid)); err != nil {
		return err
	}
	added, err := s.d.Store.Add(r.Context(), id, res.Valid, res.Skipped, len(res.Bad))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, gen.AddProxiesResponse{
		Accepted:     added.Accepted,
		Skipped:      added.Skipped,
		Invalid:      invalidLines(res.Bad),
		InvalidCount: len(res.Bad),
		Limit:        parse.MaxProxies,
	})
	return nil
}

// StartCheck starts a pending check.
func (s *server) StartCheck(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := checkID(id); err != nil {
		s.fail(w, r, err)
		return
	}
	meta, err := s.d.Store.Start(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, gen.StartResponse{Status: gen.CheckStatus(meta.Status)})
}

// RecheckCheck re-runs a done check.
func (s *server) RecheckCheck(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := s.recheck(w, r, id); err != nil {
		s.fail(w, r, err)
	}
}

// recheck charges a re-run like a new check of the same size: one check and
// every proxy in it, from the caller's budgets. Only a done check, which
// Store.Recheck would accept, spends budget; an unknown, expired or busy
// check is left for Store.Recheck to refuse.
func (s *server) recheck(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	if err := checkID(id); err != nil {
		return err
	}
	m, err := s.d.Store.Get(r.Context(), id)
	if err != nil {
		return err
	}
	if m.Status == store.StatusDone {
		client := s.clientKey(r)
		if err := s.allow(r.Context(), kindChecks, client, 1); err != nil {
			return err
		}
		if err := s.allow(r.Context(), kindProxies, client, m.Total); err != nil {
			return err
		}
	}
	meta, err := s.d.Store.Recheck(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, gen.RecheckResponse{Status: gen.CheckStatus(meta.Status), Run: meta.Run})
	return nil
}

// GetCheck returns a check's settings and counters.
func (s *server) GetCheck(w http.ResponseWriter, r *http.Request, id gen.CheckId) {
	if err := checkID(id); err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.d.Store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services := m.Services
	if services == nil {
		services = []string{}
	}
	writeJSON(w, http.StatusOK, gen.Check{
		CheckId: id, Mode: gen.Mode(m.Mode), Services: services,
		TimeoutSec: m.TimeoutSec, UseHttp2: m.UseHTTP2, Publish: m.Publish,
		Status: gen.CheckStatus(m.Status), Run: m.Run,
		Total: m.Total, Checked: m.Checked, Alive: m.Alive, Rated: m.Rated,
		CreatedAt: m.CreatedAt, ExpiresAt: m.ExpiresAt,
	})
}

// ListServices returns the enabled services in display order.
func (s *server) ListServices(w http.ResponseWriter, r *http.Request) {
	catalog, err := s.d.Services.Enabled(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]gen.Service, 0, len(catalog))
	for _, c := range catalog {
		out = append(out, gen.Service{Code: c.Code, DisplayName: c.DisplayName})
	}
	writeJSON(w, http.StatusOK, out)
}
