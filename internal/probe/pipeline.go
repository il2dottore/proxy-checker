package probe

import (
	"context"
	"log/slog"
	"net/netip"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/intel/blacklist"
	"proxyprobe/internal/intel/geo"
	"proxyprobe/internal/intel/iptype"
	"proxyprobe/internal/metrics"
	"proxyprobe/internal/rating"
	"proxyprobe/internal/store"
	"proxyprobe/internal/store/pg"
)

// defaultTimeout applies when a check carries no usable timeout.
const defaultTimeout = 10 * time.Second

// displayOrder is the protocol priority for the displayed protocol.
var displayOrder = []string{"socks5", "socks4", "https", "http"}

// Intel bundles the lookups the pipeline needs after the protocol probes.
type Intel struct {
	Geo       func(netip.Addr) geo.Info
	Type      iptype.Classifier
	Blacklist func(netip.Addr) blacklist.Result
}

// Job is one stored item to check.
type Job struct {
	CheckID  string
	Run      int
	Item     store.Item
	Settings store.Settings
	Services []pg.ServiceTarget // the enabled catalogue, in order
}

// probed pairs a protocol result with the target that produced it.
type probed struct {
	res ProtocolResult
	tgt Target
}

// Run takes one item through every stage. It calls emit for the partial row
// (alive proxies only) and then for the final row.
func (e *Env) Run(ctx context.Context, j Job, in Intel, th Throttle, emit func(Row) error) error {
	timeout := defaultTimeout
	if j.Settings.TimeoutSec > 0 {
		timeout = time.Duration(j.Settings.TimeoutSec) * time.Second
	}
	withTimeout := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, timeout) }
	mode := j.Settings.Mode
	proxy := j.Item.Proxy

	row := Row{
		Type: "result", ID: j.Item.ID, Run: j.Run, Proxy: proxy.HostPort(),
		Stage: StageProtocols, Protocols: map[string]ProtocolOut{},
	}

	// Protocol probes, all in parallel.
	targets := protocolTargets(j)
	results := make([]probed, len(targets))
	var wg sync.WaitGroup
	for i, tg := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Runs before the deferred release and cancel above, which
			// still run while the panic unwinds.
			defer func() {
				if recover() != nil {
					notePanic(j, "protocol")
					results[i] = probed{res: panickedProtocol(tg), tgt: tg}
				}
			}()
			release, err := e.slot(ctx)
			if err != nil {
				results[i] = probed{res: failedProtocol(ctx, tg, err), tgt: tg}
				return
			}
			defer release()
			pctx, cancel := withTimeout()
			defer cancel()
			if e.beforeProbe != nil {
				e.beforeProbe()
			}
			results[i] = probed{res: e.ProbeProtocol(pctx, tg, j.Settings.UseHTTP2), tgt: tg}
		}()
	}
	wg.Wait()

	// A cancelled item has no verdict: every probe would only look failed.
	if err := ctx.Err(); err != nil {
		return err
	}

	byName := map[string]probed{}
	for _, p := range results {
		byName[p.res.Protocol] = p
		if p.res.TLSIntercepted {
			row.TLSIntercepted = true
		}
		if p.res.OK {
			row.Alive = true
		}
	}

	if !row.Alive {
		for name, p := range byName {
			row.Protocols[name] = protocolOut(p.res, nil, "")
		}
		row.Stage = StageDone
		slog.Debug("item checked", "check", j.CheckID, "proxy", proxy, "alive", false)
		return emit(row)
	}

	best, shown := pickBest(byName), displayed(byName)
	dn := shown.res.Protocol
	row.DisplayProtocol = &dn
	for name, p := range byName {
		row.Protocols[name] = protocolOut(p.res, nil, "")
	}
	if err := emit(row); err != nil {
		return err
	}
	// The emitted partial row keeps its own map; the final row gets a fresh one.
	row.Protocols = make(map[string]ProtocolOut, len(byName))
	for name, p := range byName {
		row.Protocols[name] = protocolOut(p.res, nil, "")
	}

	// Geo and type once per distinct exit IP.
	type intel struct {
		geo *GeoOut
		typ rating.IPType
	}
	memo := map[netip.Addr]intel{}
	lookup := func(ip netip.Addr) intel {
		if v, ok := memo[ip]; ok {
			return v
		}
		var info geo.Info
		if in.Geo != nil {
			info = in.Geo(ip)
		}
		v := intel{geo: &GeoOut{
			CountryCode: info.CountryCode, Country: info.Country, Region: info.Region,
			City: info.City, ASN: info.ASN, Org: info.Org,
		}}
		if in.Type != nil {
			v.typ = in.Type.Classify(ip, info)
		}
		memo[ip] = v
		return v
	}
	for name, p := range byName {
		if !p.res.OK {
			continue
		}
		v := lookup(p.res.ExitIP)
		row.Protocols[name] = protocolOut(p.res, v.geo, string(v.typ))
	}
	sv := lookup(shown.res.ExitIP)
	row.Geo = sv.geo
	typ := string(sv.typ)
	row.IPType = &typ

	// Exit addresses by family.
	full := mode == rating.Full || mode == rating.Custom
	if full {
		var v4, v6 netip.Addr
		var err6 error
		var ew sync.WaitGroup
		echoVia := func(url string, out *netip.Addr, errOut *error) {
			defer ew.Done()
			if url == "" {
				return
			}
			release, err := e.slot(ctx)
			if err != nil {
				if errOut != nil {
					*errOut = err
				}
				return
			}
			defer release()
			c, cancel := withTimeout()
			defer cancel()
			ip, err := e.EchoVia(c, best.tgt, url, j.Settings.UseHTTP2)
			if err == nil {
				*out = ip
			}
			if errOut != nil {
				*errOut = err
			}
		}
		ew.Add(2)
		go echoVia(e.EchoURLV4, &v4, nil)
		go echoVia(e.EchoURLV6, &v6, &err6)
		ew.Wait()
		if v4.IsValid() && v4.Is4() {
			s := v4.String()
			row.ExitIPV4 = &s
		}
		if v6.IsValid() && v6.Is6() {
			s := v6.String()
			row.ExitIPV6 = &s
		}
		row.IPv6Capable = e.EchoURLV6 != "" && err6 == nil
	} else {
		s := shown.res.ExitIP.String()
		if shown.res.ExitIP.Is4() {
			row.ExitIPV4 = &s
		} else {
			row.ExitIPV6 = &s
		}
	}

	// Blacklist: the IPv4 exit when known, else the displayed exit IP.
	blIP := shown.res.ExitIP
	if row.ExitIPV4 != nil {
		blIP = netip.MustParseAddr(*row.ExitIPV4)
	}
	var bl blacklist.Result
	if in.Blacklist != nil {
		bl = in.Blacklist(blIP)
	}
	if !bl.IP.IsValid() {
		bl.IP = blIP
	}
	row.Blacklists = &BlacklistOut{
		Count: len(bl.Hits), Lists: make([]BlacklistHit, 0, len(bl.Hits)),
		IP: bl.IP.String(), LimitedData: bl.LimitedData,
	}
	for _, h := range bl.Hits {
		row.Blacklists.Lists = append(row.Blacklists.Lists, BlacklistHit{Name: h.Name, Category: h.Category})
	}

	// Service probes through the best protocol.
	var okServices, selected int
	if full {
		svcs := selectServices(j)
		out := make([]ServiceResult, len(svcs))
		for i, svc := range svcs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() {
					if recover() != nil {
						notePanic(j, "service")
						ei := ErrorFor(dialer.CodeConnError)
						out[i] = ServiceResult{Code: svc.Code, Err: &ei}
					}
				}()
				release, err := e.slot(ctx)
				if err != nil {
					ei := ErrorFor(Classify(ctx, err))
					out[i] = ServiceResult{Code: svc.Code, Err: &ei}
					return
				}
				defer release()
				c, cancel := withTimeout()
				defer cancel()
				if e.beforeProbe != nil {
					e.beforeProbe()
				}
				out[i] = e.ProbeService(c, best.tgt, svc, j.Settings.UseHTTP2, th)
			}()
		}
		wg.Wait()
		row.Services = &ServicesOut{Total: len(svcs), Items: make([]ServiceItem, 0, len(svcs))}
		for _, r := range out {
			if r.OK {
				row.Services.OK++
			}
			row.Services.Items = append(row.Services.Items, ServiceItem{
				Code: r.Code, OK: r.OK, LatencyMs: r.LatencyMs, Status: r.Status,
			})
		}
		okServices, selected = row.Services.OK, row.Services.Total
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	row.Score, row.ScoreBreakdown = rating.Score(mode, sv.typ, row.Blacklists.Count, okServices, selected)
	row.Stage = StageDone
	slog.Debug("item checked", "check", j.CheckID, "proxy", proxy, "alive", true)
	return emit(row)
}

// notePanic counts and logs a panic recovered in a probe goroutine, which the
// item's own recover cannot see and which would otherwise end the process. It
// logs neither the panic value nor the proxy, either of which may carry
// credentials; the stack holds only code locations and raw words.
func notePanic(j Job, kind string) {
	metrics.ItemPanics.Inc()
	slog.Error("probe: "+kind+" probe panicked", "check", j.CheckID, "run", j.Run, "stack", string(debug.Stack()))
}

// panickedProtocol is the result of a protocol probe that panicked.
func panickedProtocol(t Target) ProtocolResult {
	res := ProtocolResult{Protocol: t.Scheme.String()}
	if t.Scheme == dialer.SOCKS4A {
		res.Protocol, res.SOCKS4a = "socks4", true
	}
	info := ErrorFor(dialer.CodeConnError)
	res.Err = &info
	return res
}

// slot takes one probe slot from e.Acquire; without a hook it is free.
func (e *Env) slot(ctx context.Context) (func(), error) {
	if e.Acquire == nil {
		return func() {}, nil
	}
	return e.Acquire(ctx)
}

// failedProtocol is the result of a protocol probe that never ran because no
// slot could be taken.
func failedProtocol(ctx context.Context, t Target, err error) ProtocolResult {
	res := ProtocolResult{Protocol: t.Scheme.String()}
	if t.Scheme == dialer.SOCKS4A {
		res.Protocol, res.SOCKS4a = "socks4", true
	}
	info := ErrorFor(Classify(ctx, err))
	res.Err = &info
	return res
}

// protocolTargets lists what to probe: the explicit scheme only, else all four.
func protocolTargets(j Job) []Target {
	p := j.Item.Proxy
	mk := func(s dialer.Scheme) Target { return Target{Proxy: p, Scheme: s} }
	switch p.Scheme {
	case "http":
		return []Target{mk(dialer.HTTP)}
	case "https":
		return []Target{mk(dialer.HTTPS)}
	case "socks4":
		return []Target{mk(dialer.SOCKS4)}
	case "socks4a":
		return []Target{mk(dialer.SOCKS4A)}
	case "socks5":
		return []Target{mk(dialer.SOCKS5)}
	}
	return []Target{mk(dialer.HTTP), mk(dialer.HTTPS), mk(dialer.SOCKS4), mk(dialer.SOCKS5)}
}

// pickBest returns the OK result with the lowest latency, ties going to the
// higher display priority.
func pickBest(byName map[string]probed) probed {
	var best probed
	found := false
	for _, name := range displayOrder {
		p, ok := byName[name]
		if !ok || !p.res.OK {
			continue
		}
		if !found || p.res.LatencyMs < best.res.LatencyMs {
			best, found = p, true
		}
	}
	return best
}

// displayed returns the OK result with the highest display priority.
func displayed(byName map[string]probed) probed {
	for _, name := range displayOrder {
		if p, ok := byName[name]; ok && p.res.OK {
			return p
		}
	}
	return probed{}
}

// selectServices returns the service targets to probe for j, in catalogue order.
func selectServices(j Job) []pg.ServiceTarget {
	if j.Settings.Mode != rating.Custom {
		return j.Services
	}
	var out []pg.ServiceTarget
	for _, s := range j.Services {
		if slices.Contains(j.Settings.Services, s.Code) {
			out = append(out, s)
		}
	}
	return out
}

// protocolOut converts a probe result to its row form.
func protocolOut(r ProtocolResult, g *GeoOut, typ string) ProtocolOut {
	out := ProtocolOut{
		OK: r.OK, LatencyMs: r.LatencyMs, HTTPVersion: r.HTTPVersion,
		SOCKS4a: r.SOCKS4a, Error: r.Err, Geo: g, IPType: typ,
	}
	if r.OK {
		s := r.ExitIP.String()
		out.ExitIP = &s
	}
	return out
}
