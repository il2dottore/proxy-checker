package rating

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScoreSpecTable(t *testing.T) {
	// Full mode, 11 services selected. Columns: type, blacklist hits, services ok, expected score.
	cases := []struct {
		name      string
		typ       IPType
		hits      int
		ok        int
		score     float64
		breakdown Breakdown
	}{
		{"corporate 6 hits 11/11", Corporate, 6, 11, 2.8, Breakdown{Type: 0, Reputation: 0.8, Services: 2.0}},
		{"residential 2 hits 1/11", Residential, 2, 1, 2.1, Breakdown{Type: 0.5, Reputation: 1.6, Services: 0.0}},
		{"corporate 23 hits 11/11", Corporate, 23, 11, 2.0, Breakdown{Type: 0, Reputation: 0, Services: 2.0}},
		{"residential 6 hits 0/11", Residential, 6, 0, 1.3, Breakdown{Type: 0.5, Reputation: 0.8, Services: 0}},
		{"corporate 8 hits 10/11", Corporate, 8, 10, 2.2, Breakdown{Type: 0, Reputation: 0.4, Services: 1.8}},
		{"residential 0 hits 10/11", Residential, 0, 10, 4.3, Breakdown{Type: 0.5, Reputation: 2.0, Services: 1.8}},
		{"residential 18 hits 10/11", Residential, 18, 10, 2.3, Breakdown{Type: 0.5, Reputation: 0, Services: 1.8}},
		{"residential 3 hits 0/11", Residential, 3, 0, 1.9, Breakdown{Type: 0.5, Reputation: 1.4, Services: 0}},
		{"corporate 13 hits 0/11", Corporate, 13, 0, 0.0, Breakdown{Type: 0, Reputation: 0, Services: 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			score, b := Score(Full, tc.typ, tc.hits, tc.ok, 11)
			require.NotNil(t, score)
			require.NotNil(t, b)
			require.InDelta(t, tc.score, *score, 1e-9)
			require.InDelta(t, tc.breakdown.Type, b.Type, 1e-9)
			require.InDelta(t, tc.breakdown.Reputation, b.Reputation, 1e-9)
			require.InDelta(t, tc.breakdown.Services, b.Services, 1e-9)
		})
	}
}

func TestScoreCustom(t *testing.T) {
	score, b := Score(Custom, Residential, 0, 2, 3)
	require.NotNil(t, score)
	require.NotNil(t, b)
	require.InDelta(t, 1.3, b.Services, 1e-9)
	require.InDelta(t, 3.8, *score, 1e-9)
}

func TestScoreLight(t *testing.T) {
	score, b := Score(Light, Mobile, 0, 11, 11)
	require.Nil(t, score)
	require.Nil(t, b)
}

func TestTypePoints(t *testing.T) {
	require.Equal(t, 1.0, TypePoints(Mobile))
	require.Equal(t, 0.5, TypePoints(Residential))
	require.Equal(t, 0.0, TypePoints(Corporate))
}
