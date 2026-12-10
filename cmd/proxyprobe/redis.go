package main

import (
	"crypto/x509"
	"errors"
	"os"

	"github.com/redis/go-redis/v9"
)

// redisOptions parses the Redis URL. For a rediss:// URL, caFile (optional)
// adds a root certificate to the system roots, for servers whose certificate
// comes from the operator's own CA. Errors never contain the URL, which may
// hold a password.
func redisOptions(url, caFile string) (*redis.Options, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("REDIS_URL is not a valid Redis URL")
	}
	if caFile == "" {
		return opts, nil
	}
	if opts.TLSConfig == nil {
		return nil, errors.New("REDIS_CA_FILE needs a rediss:// REDIS_URL")
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	pem, err := os.ReadFile(caFile) //nolint:gosec // operator-supplied config path
	if err != nil {
		return nil, errors.New("REDIS_CA_FILE: cannot read the file")
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("REDIS_CA_FILE: no PEM certificate found")
	}
	opts.TLSConfig.RootCAs = pool
	return opts, nil
}
