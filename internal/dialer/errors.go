package dialer

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
)

// Code is a proxy check error code.
type Code string

// Error codes.
const (
	CodeTimeout            Code = "timeout"
	CodeConnRefused        Code = "conn_refused"
	CodeAuthRequired       Code = "auth_required"
	CodeAuthFailed         Code = "auth_failed"
	CodeForbidden          Code = "forbidden"
	CodeProtocolMismatch   Code = "protocol_mismatch"
	CodeUnsupportedAddress Code = "unsupported_address"
	CodeProxyRefused       Code = "proxy_refused"
	CodeConnError          Code = "conn_error"
)

// Stage is the handshake step an Error happened in.
type Stage string

// Handshake stages.
const (
	StageDial     Stage = "dial"
	StageTLS      Stage = "tls"
	StageGreeting Stage = "greeting"
	StageAuth     Stage = "auth"
	StageConnect  Stage = "connect"
)

// Error is the typed error every DialContext failure returns.
//
// Error() is built only from Scheme, Stage and Code, so credentials, proxy
// addresses and raw library text never reach a log line through it. Err keeps the cause for errors.Is/As; never show it to users.
type Error struct {
	Scheme Scheme
	Stage  Stage
	Code   Code
	Err    error
}

func (e *Error) Error() string {
	return e.Scheme.String() + " " + string(e.Stage) + ": " + string(e.Code)
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Err }

func newErr(p Proxy, st Stage, code Code, err error) *Error {
	return &Error{Scheme: p.Scheme, Stage: st, Code: code, Err: err}
}

// Classify maps a Go error to an error code. The context is checked
// first: a cancelled check is a conn_error, an expired one a timeout.
func Classify(ctx context.Context, err error) Code {
	if ctx != nil {
		switch ctx.Err() {
		case context.Canceled:
			return CodeConnError
		case context.DeadlineExceeded:
			return CodeTimeout
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return CodeTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return CodeTimeout
	}
	if isConnRefused(err) {
		return CodeConnRefused
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return CodeProtocolMismatch
	}
	var rh tls.RecordHeaderError
	if errors.As(err, &rh) {
		return CodeProtocolMismatch
	}
	return CodeConnError
}
