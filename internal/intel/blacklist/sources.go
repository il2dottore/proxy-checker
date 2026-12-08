// Package blacklist syncs open IP blacklists into one in-memory prefix table
// per list and looks IPs up in them (§4.7, T2.10).
package blacklist

import (
	"errors"
	"fmt"
	"net/url"
	"os"

	"go.yaml.in/yaml/v3"
)

// Source is one blacklist feed (data/blacklists.yaml).
type Source struct {
	Name     string `yaml:"name"`
	URL      string `yaml:"url"`
	Format   string `yaml:"format"`   // netset | spamhaus_json | sfs_zip
	Category string `yaml:"category"` // spam | attacks | fraud | anonymiser (§4.7)
	Licence  string `yaml:"licence"`  // terms URL or licence line (T2.10)
}

var (
	formats    = map[string]bool{"netset": true, "spamhaus_json": true, "sfs_zip": true}
	categories = map[string]bool{"spam": true, "attacks": true, "fraud": true, "anonymiser": true}
)

// LoadSources reads and validates a sources YAML file.
func LoadSources(path string) ([]Source, error) {
	b, err := os.ReadFile(path) //nolint:gosec // operator-supplied config path
	if err != nil {
		return nil, err
	}
	var doc struct {
		Sources []Source `yaml:"sources"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("blacklist: %s: %w", path, err)
	}
	if len(doc.Sources) == 0 {
		return nil, errors.New("blacklist: no sources")
	}
	seen := map[string]bool{}
	for i, s := range doc.Sources {
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("blacklist: source %d (%q): %w", i, s.Name, err)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("blacklist: duplicate source %q", s.Name)
		}
		seen[s.Name] = true
	}
	return doc.Sources, nil
}

func (s Source) validate() error {
	if s.Name == "" {
		return errors.New("empty name")
	}
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("url must be http(s)")
	}
	if !formats[s.Format] {
		return fmt.Errorf("unknown format %q", s.Format)
	}
	if !categories[s.Category] {
		return fmt.Errorf("unknown category %q", s.Category)
	}
	if s.Licence == "" {
		return errors.New("empty licence")
	}
	return nil
}
