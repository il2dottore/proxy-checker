package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRunNoArgs(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 2, run(nil, &out, &errb))
	assert.Contains(t, errb.String(), "usage: proxyprobe <api|worker|scheduler|echo|judge>")
}

func TestRunUnknown(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 2, run([]string{"nope"}, &out, &errb))
}

func TestRunStubs(t *testing.T) {
	for _, cmd := range []string{"api", "worker", "scheduler", "judge"} {
		t.Run(cmd, func(t *testing.T) {
			var out, errb bytes.Buffer
			assert.Equal(t, 2, run([]string{cmd}, &out, &errb))
			assert.Contains(t, errb.String(), "not implemented yet")
		})
	}
}

func TestRunEchoBadTrustedProxies(t *testing.T) {
	t.Setenv("ECHO_TRUSTED_PROXIES", "not-a-cidr")
	var out, errb bytes.Buffer
	assert.Equal(t, 1, run([]string{"echo"}, &out, &errb))
	assert.Contains(t, errb.String(), "not-a-cidr")
}

func TestRunHelp(t *testing.T) {
	for _, arg := range []string{"--help", "-help", "-h", "help"} {
		t.Run(arg, func(t *testing.T) {
			var out, errb bytes.Buffer
			assert.Equal(t, 0, run([]string{arg}, &out, &errb))
			assert.Contains(t, out.String(), "usage: proxyprobe <api|worker|scheduler|echo|judge>")
			assert.Empty(t, errb.String())
		})
	}
}
