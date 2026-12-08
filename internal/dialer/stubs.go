package dialer

import (
	"context"
	"errors"
	"net"
)

var errNotYet = errors.New("dialer: not implemented")

func dialSOCKSStub(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	conn, err := connectProxy(ctx, p, o)
	if err != nil {
		return nil, err
	}
	_ = conn.Close()
	return nil, newErr(p, StageConnect, CodeConnError, errNotYet)
}

func dialSOCKS4(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	return dialSOCKSStub(ctx, p, o, host, port)
}

func dialSOCKS5(ctx context.Context, p Proxy, o Options, host string, port uint16) (net.Conn, error) {
	return dialSOCKSStub(ctx, p, o, host, port)
}
