// Package probe runs the checks that go through a proxy: the protocol probe
// against our own echo and the service reachability probes.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"

	"proxyprobe/internal/dialer"
)

// ErrorInfo is the only error detail that leaves a probe: a code and its
// fixed UI text. It never carries addresses, URLs or credentials.
type ErrorInfo struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

var errorText = map[dialer.Code]string{
	dialer.CodeTimeout:            "Timeout expired",
	dialer.CodeConnRefused:        "Connection refused",
	dialer.CodeAuthRequired:       "Authorization required",
	dialer.CodeAuthFailed:         "Wrong credentials",
	dialer.CodeForbidden:          "Access denied",
	dialer.CodeProtocolMismatch:   "Protocol error",
	dialer.CodeUnsupportedAddress: "Address type not supported",
	dialer.CodeProxyRefused:       "Proxy refused the request",
	dialer.CodeConnError:          "Connection error",
}

// ErrorFor returns the fixed UI text for code; an unknown code is reported as
// a connection error.
func ErrorFor(code dialer.Code) ErrorInfo {
	text, ok := errorText[code]
	if !ok {
		code, text = dialer.CodeConnError, errorText[dialer.CodeConnError]
	}
	return ErrorInfo{Code: string(code), Text: text}
}

// Classify maps err to an error code. A *dialer.Error keeps its own code, a
// certificate verification failure is a protocol mismatch (something between
// us and the echo is not what it claims to be), and anything else is left to
// the dialer's rules.
func Classify(ctx context.Context, err error) dialer.Code {
	var de *dialer.Error
	if errors.As(err, &de) {
		return de.Code
	}
	if isCertError(err) {
		return dialer.CodeProtocolMismatch
	}
	return dialer.Classify(ctx, err)
}

// isCertError reports whether err is a TLS certificate verification failure.
func isCertError(err error) bool {
	var (
		ua  x509.UnknownAuthorityError
		he  x509.HostnameError
		ci  x509.CertificateInvalidError
		cve *tls.CertificateVerificationError
	)
	return errors.As(err, &ua) || errors.As(err, &he) || errors.As(err, &ci) || errors.As(err, &cve)
}
