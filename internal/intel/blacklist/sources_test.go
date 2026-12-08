package blacklist

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeYAML(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bl.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

const goodSrc = `sources:
  - name: a
    url: https://example.org/a.netset
    format: netset
    category: attacks
    licence: https://example.org/terms
`

func TestLoadSources(t *testing.T) {
	s, err := LoadSources(writeYAML(t, goodSrc))
	require.NoError(t, err)
	assert.Equal(t, []Source{{Name: "a", URL: "https://example.org/a.netset", Format: "netset", Category: "attacks", Licence: "https://example.org/terms"}}, s)
}

func TestLoadSourcesValidation(t *testing.T) {
	bad := map[string]string{
		"format":   `sources: [{name: a, url: "https://x/a", format: csv, category: spam, licence: x}]`,
		"category": `sources: [{name: a, url: "https://x/a", format: netset, category: malware, licence: x}]`,
		"licence":  `sources: [{name: a, url: "https://x/a", format: netset, category: spam, licence: ""}]`,
		"name":     `sources: [{name: "", url: "https://x/a", format: netset, category: spam, licence: x}]`,
		"url":      `sources: [{name: a, url: "ftp://x/a", format: netset, category: spam, licence: x}]`,
		"dup":      `sources: [{name: a, url: "https://x/a", format: netset, category: spam, licence: x}, {name: a, url: "https://x/b", format: netset, category: spam, licence: x}]`,
		"empty":    `sources: []`,
	}
	for name, body := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := LoadSources(writeYAML(t, body))
			require.Error(t, err)
		})
	}
}

func TestRepoSourcesFile(t *testing.T) {
	s, err := LoadSources("../../../data/blacklists.yaml")
	require.NoError(t, err)
	assert.Len(t, s, 10)
}
