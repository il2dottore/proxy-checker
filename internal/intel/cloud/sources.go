// Package cloud syncs published cloud-provider IP ranges into one merged
// in-memory prefix table and answers whether an IP falls inside any of them.
package cloud

import (
	"errors"
	"fmt"
	"net/url"
	"os"

	"go.yaml.in/yaml/v3"
)

// Source is one cloud-range feed (data/cloud_ranges.yaml).
type Source struct {
	Name    string `yaml:"name"`
	URL     string `yaml:"url"`
	Format  string `yaml:"format"`  // aws_json | gcp_json | oracle_json | csv_first_col | netset
	Licence string `yaml:"licence"` // terms URL or licence line
}

var formats = map[string]bool{
	"aws_json": true, "gcp_json": true, "oracle_json": true, "csv_first_col": true, "netset": true,
}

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
		return nil, fmt.Errorf("cloud: %s: %w", path, err)
	}
	if len(doc.Sources) == 0 {
		return nil, errors.New("cloud: no sources")
	}
	seen := map[string]bool{}
	for i, s := range doc.Sources {
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("cloud: source %d (%q): %w", i, s.Name, err)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("cloud: duplicate source %q", s.Name)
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
	if s.Licence == "" {
		return errors.New("empty licence")
	}
	return nil
}
