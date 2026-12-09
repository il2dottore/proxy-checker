package probe

import (
	"proxyprobe/internal/rating"
)

// Row is one streamed result line. Nil pointer fields are emitted as null.
type Row struct {
	Type            string                 `json:"type"`
	ID              string                 `json:"id"`
	Run             int                    `json:"run"`
	Proxy           string                 `json:"proxy"` // host:port only, never credentials
	Stage           string                 `json:"stage"`
	Alive           bool                   `json:"alive"`
	Score           *float64               `json:"score"`
	Protocols       map[string]ProtocolOut `json:"protocols"`
	DisplayProtocol *string                `json:"displayProtocol"`
	ExitIPV4        *string                `json:"exitIpV4"`
	ExitIPV6        *string                `json:"exitIpV6"`
	IPv6Capable     bool                   `json:"ipv6Capable"`
	TLSIntercepted  bool                   `json:"tlsIntercepted"`
	Geo             *GeoOut                `json:"geo"`
	IPType          *string                `json:"ipType"`
	Blacklists      *BlacklistOut          `json:"blacklists"`
	Services        *ServicesOut           `json:"services"`
	ScoreBreakdown  *rating.Breakdown      `json:"scoreBreakdown"`
}

// Stage values of a row.
const (
	StageProtocols = "protocols"
	StageDone      = "done"
)

// ProtocolOut is one probed protocol in a row.
type ProtocolOut struct {
	OK          bool       `json:"ok"`
	LatencyMs   int        `json:"latencyMs"`
	HTTPVersion string     `json:"httpVersion,omitempty"`
	SOCKS4a     bool       `json:"socks4a,omitempty"`
	ExitIP      *string    `json:"exitIp"`
	Error       *ErrorInfo `json:"error"`
	Geo         *GeoOut    `json:"geo,omitempty"`
	IPType      string     `json:"ipType,omitempty"`
}

// GeoOut is the geo and ASN data of an exit IP.
type GeoOut struct {
	CountryCode string `json:"countryCode"`
	Country     string `json:"country"`
	Region      string `json:"region"`
	City        string `json:"city"`
	ASN         uint32 `json:"asn"`
	Org         string `json:"org"`
}

// BlacklistOut is the blacklist verdict for the looked-up IP.
type BlacklistOut struct {
	Count       int            `json:"count"`
	Lists       []BlacklistHit `json:"lists"`
	IP          string         `json:"ip"`
	LimitedData bool           `json:"limitedData"`
}

// BlacklistHit is one list that contains the IP.
type BlacklistHit struct {
	Name     string `json:"name"`
	Category string `json:"category"`
}

// ServicesOut summarises the service probes.
type ServicesOut struct {
	OK    int           `json:"ok"`
	Total int           `json:"total"`
	Items []ServiceItem `json:"items"`
}

// ServiceItem is one service probe outcome.
type ServiceItem struct {
	Code      string `json:"code"`
	OK        bool   `json:"ok"`
	LatencyMs int    `json:"latencyMs"`
	Status    int    `json:"status"`
}
