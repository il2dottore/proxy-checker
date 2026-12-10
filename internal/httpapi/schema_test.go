package httpapi_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"proxyprobe/internal/probe"
	"proxyprobe/internal/rating"
)

// strictSchema compiles a component schema of api/openapi.yaml with every
// object closed to undeclared properties, so a field the code emits but the
// contract omits fails as surely as a missing or mistyped one.
func strictSchema(t *testing.T, name string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, s := range schemas {
		obj := s.(map[string]any)
		if _, ok := obj["properties"]; ok && obj["additionalProperties"] == nil {
			obj["additionalProperties"] = false
		}
	}
	// Round-trip through JSON so the validator sees plain JSON values.
	js, err := json.Marshal(doc)
	require.NoError(t, err)
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
	require.NoError(t, err)
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	require.NoError(t, c.AddResource("file:///openapi.json", v))
	sch, err := c.Compile("file:///openapi.json#/components/schemas/" + name)
	require.NoError(t, err)
	return sch
}

func requireValid(t *testing.T, sch *jsonschema.Schema, v any) {
	t.Helper()
	js, err := json.Marshal(v)
	require.NoError(t, err)
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
	require.NoError(t, err)
	require.NoError(t, sch.Validate(inst), "%s", js)
}

func ptr[T any](v T) *T { return &v }

func TestResultLineSchemaMatchesRow(t *testing.T) {
	sch := strictSchema(t, "ResultLine")
	geo := &probe.GeoOut{CountryCode: "MX", Country: "Mexico", Region: "Jalisco", City: "Guadalajara", ASN: 12345, Org: "Example"}

	alive := probe.Row{
		Type: "result", ID: "9f1c", Run: 1, Proxy: "1.2.3.4:8080", Stage: probe.StageDone, Alive: true,
		Score: ptr(4.3),
		Protocols: map[string]probe.ProtocolOut{
			"http":   {OK: true, LatencyMs: 1590, HTTPVersion: "HTTP/2.0", ExitIP: ptr("130.41.173.156"), Geo: geo, IPType: "residential"},
			"socks4": {OK: true, LatencyMs: 700, SOCKS4a: true, ExitIP: ptr("130.41.173.156")},
			"socks5": {OK: false, LatencyMs: 740, Error: &probe.ErrorInfo{Code: "protocol_mismatch", Text: "Protocol error"}},
		},
		DisplayProtocol: ptr("http"),
		ExitIPV4:        ptr("130.41.173.156"),
		ExitIPV6:        ptr("2001:db8::1"),
		IPv6Capable:     true,
		TLSIntercepted:  false,
		Geo:             geo,
		IPType:          ptr("residential"),
		Blacklists: &probe.BlacklistOut{Count: 1, IP: "130.41.173.156", LimitedData: false,
			Lists: []probe.BlacklistHit{{Name: "firehol_level1", Category: "attacks"}}},
		Services: &probe.ServicesOut{OK: 1, Total: 2, Items: []probe.ServiceItem{
			{Code: "google", OK: true, LatencyMs: 700, Status: 200},
			{Code: "x", OK: false, LatencyMs: 2100, Status: 403},
		}},
		ScoreBreakdown: &rating.Breakdown{Type: 0.5, Reputation: 2.0, Services: 1.8},
	}
	requireValid(t, sch, alive)

	stage := alive
	stage.Stage, stage.Score, stage.Services, stage.ScoreBreakdown = probe.StageProtocols, nil, nil, nil
	requireValid(t, sch, stage)

	dead := probe.Row{
		Type: "result", ID: "a1b2", Run: 2, Proxy: "[2001:db8::1]:1080", Stage: probe.StageDone,
		Protocols: map[string]probe.ProtocolOut{
			"socks5": {LatencyMs: 10000, Error: &probe.ErrorInfo{Code: "timeout", Text: "Timeout expired"}},
		},
	}
	requireValid(t, sch, dead)
}
