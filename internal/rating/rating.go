// Package rating computes the 0–5 proxy score from the IP type, the
// blacklist hits on the exit address and the service probe results.
package rating

import "math"

// Mode selects how service results contribute to the score.
type Mode string

const (
	// Light skips scoring entirely.
	Light Mode = "light"
	// Full awards points per service that passed out of the full set.
	Full Mode = "full"
	// Custom awards points in proportion to the services the user selected.
	Custom Mode = "custom"
)

// IPType is the classification of a proxy's exit address.
type IPType string

const (
	Mobile      IPType = "mobile"
	Residential IPType = "residential"
	Corporate   IPType = "corporate"
)

// Breakdown holds the component points, each rounded to one decimal.
type Breakdown struct {
	Type       float64 `json:"type"`
	Reputation float64 `json:"reputation"`
	Services   float64 `json:"services"`
}

// TypePoints returns the points awarded for the IP type.
func TypePoints(t IPType) float64 {
	switch t {
	case Mobile:
		return 1.0
	case Residential:
		return 0.5
	default:
		return 0.0
	}
}

// Score returns the rounded total and its breakdown. Light mode returns nil
// for both. The caller must not pass a dead proxy here.
func Score(mode Mode, t IPType, blacklistHits, okServices, selectedServices int) (score *float64, b *Breakdown) {
	if mode == Light {
		return nil, nil
	}

	typeRaw := TypePoints(t)
	repRaw := math.Max(0, 2.0-0.2*float64(blacklistHits))

	var servicesRaw float64
	if selectedServices > 0 {
		switch mode {
		case Custom:
			servicesRaw = 2.0 * float64(okServices) / float64(selectedServices)
		default:
			failed := selectedServices - okServices
			servicesRaw = math.Max(0, 2.0-0.2*float64(failed))
		}
	}

	total := round1(typeRaw + repRaw + servicesRaw)
	bd := &Breakdown{
		Type:       round1(typeRaw),
		Reputation: round1(repRaw),
		Services:   round1(servicesRaw),
	}
	return &total, bd
}

// round1 rounds half away from zero to one decimal place.
func round1(x float64) float64 {
	return math.Round(x*10) / 10
}
