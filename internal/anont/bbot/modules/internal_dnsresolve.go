package modules

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// DNSResolve is the Go port of bbot/modules/internal/dnsresolve.py.
type DNSResolve struct {
	module.Info
	mu    sync.Mutex
	cache map[string]*dnsLookup
}

type dnsLookup struct {
	ips    []string
	cnames []string
	mx     []string
	ns     []string
	txt    []string
	ptr    []string
}

// NewDNSResolve creates the DNS resolution module.
func NewDNSResolve() *DNSResolve {
	return &DNSResolve{
		Info: module.Info{
			Name_:                  "dnsresolve",
			WatchedEvents:          []event.Type{"*"},
			ProducedEvents:         []event.Type{event.DNSName, event.IPAddress, event.IPRange, event.RawDNSRecord},
			ScopeDistanceModifier_: -1,
			Priority_:              1,
		},
		cache: make(map[string]*dnsLookup),
	}
}

// Handle resolves A/AAAA/CNAME/PTR/MX/NS/TXT records for the event host.
func (m *DNSResolve) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	if cfg.DNSDisabled || ev.Host == "" || ev.Type == event.IPRange {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || strings.HasPrefix(host, "_wildcard.") {
		return nil, nil
	}

	resolver := m.resolver(cfg.DNSNameservers)
	result := m.lookup(ctx, resolver, host, cfg.DNSTimeout, cfg.DNSMinimal, ev.InScope || ev.ScopeDistance <= 1)
	if result == nil {
		return nil, nil
	}

	var out []*event.Event
	emit := func(data string, typ event.Type, tags ...string) {
		child, err := m.New(data, typ, ev)
		if err != nil {
			return
		}
		child.AddTags(tags...)
		out = append(out, child)
	}

	// PTR for IP events.
	if ip := net.ParseIP(host); ip != nil {
		for _, name := range result.ptr {
			if name == "" {
				continue
			}
			emit(name, event.DNSName, "ptr", "affiliate")
		}
		return out, nil
	}

	for _, ip := range result.ips {
		emit(ip, event.IPAddress)
		if parsed := net.ParseIP(ip); parsed != nil {
			if parsed.To4() != nil {
				ev.AddTag("a-record")
			} else {
				ev.AddTag("aaaa-record")
			}
			if parsed.IsPrivate() {
				ev.AddTag("private-ip")
			}
		}
	}
	if len(result.ips) > 0 {
		ev.ResolvedHosts = append([]string(nil), result.ips...)
		ev.AddTag("resolved")
	}

	for _, cname := range result.cnames {
		if strings.EqualFold(cname, host) {
			continue
		}
		ev.AddTag("cname-record")
		emit(cname, event.DNSName, "cname", "affiliate")
	}
	for _, mx := range result.mx {
		ev.AddTag("mx-record")
		emit(mx, event.DNSName, "mx", "affiliate")
	}
	for _, ns := range result.ns {
		ev.AddTag("ns-record")
		emit(ns, event.DNSName, "ns", "affiliate")
	}
	for _, txt := range result.txt {
		ev.AddTag("txt-record")
		raw, err := m.NewJSON(event.RawDNSRecord, map[string]any{
			"record_type": "TXT",
			"answer":      txt,
			"host":        host,
		}, ev)
		if err == nil {
			raw.AddTag("txt")
			out = append(out, raw)
		}
		for _, name := range util.ExtractHostnames(txt) {
			emit(name, event.DNSName, "txt", "affiliate")
		}
		for _, token := range strings.Fields(txt) {
			token = strings.TrimSpace(token)
			switch {
			case strings.HasPrefix(token, "ip4:"), strings.HasPrefix(token, "ip6:"):
				value := token[strings.IndexByte(token, ':')+1:]
				if net.ParseIP(value) != nil {
					emit(value, event.IPAddress, "txt")
				} else if _, _, err := net.ParseCIDR(value); err == nil {
					emit(value, event.IPRange, "txt")
				}
			}
		}
	}

	if len(result.ips) == 0 && len(result.cnames) == 0 && len(result.ptr) == 0 {
		if ev.Type == event.DNSName && !ev.HasTag("seed") {
			ev.AddTag("unresolved")
			ev.Type = event.DNSNameUnresolved
		} else {
			ev.AddTag("unresolved")
		}
	}

	return out, nil
}

func (m *DNSResolve) resolver(nameservers []string) *net.Resolver {
	var servers []string
	for _, ns := range nameservers {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(ns); err != nil {
			ns = net.JoinHostPort(ns, "53")
		}
		servers = append(servers, ns)
	}
	if len(servers) == 0 {
		return net.DefaultResolver
	}
	var idx int
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			m.mu.Lock()
			server := servers[idx%len(servers)]
			idx++
			m.mu.Unlock()
			d := net.Dialer{Timeout: 5 * time.Second}
			return d.DialContext(ctx, "udp", server)
		},
	}
}

func (m *DNSResolve) lookup(ctx context.Context, resolver *net.Resolver, host string, timeout time.Duration, minimal bool, extended bool) *dnsLookup {
	m.mu.Lock()
	if cached, ok := m.cache[host]; ok {
		m.mu.Unlock()
		return cached
	}
	m.mu.Unlock()

	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	result := &dnsLookup{}
	if ip := net.ParseIP(host); ip != nil {
		if names, err := resolver.LookupAddr(lookupCtx, host); err == nil {
			result.ptr = cleanNames(names)
		}
	} else {
		if ips, err := resolver.LookupHost(lookupCtx, host); err == nil {
			result.ips = cleanIPs(ips)
		}
		if cname, err := resolver.LookupCNAME(lookupCtx, host); err == nil {
			cname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cname)), ".")
			if cname != "" && cname != strings.ToLower(host) {
				result.cnames = append(result.cnames, cname)
			}
		}
		if extended && !minimal {
			if mxs, err := resolver.LookupMX(lookupCtx, host); err == nil {
				for _, mx := range mxs {
					name := strings.TrimSuffix(strings.ToLower(mx.Host), ".")
					if name != "" {
						result.mx = append(result.mx, name)
					}
				}
			}
			if nss, err := resolver.LookupNS(lookupCtx, host); err == nil {
				for _, ns := range nss {
					name := strings.TrimSuffix(strings.ToLower(ns.Host), ".")
					if name != "" {
						result.ns = append(result.ns, name)
					}
				}
			}
			if txts, err := resolver.LookupTXT(lookupCtx, host); err == nil {
				result.txt = append(result.txt, txts...)
			}
		}
	}

	m.mu.Lock()
	m.cache[host] = result
	m.mu.Unlock()
	return result
}

func cleanIPs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, ip := range in {
		if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
			out = append(out, parsed.String())
		}
	}
	return util.UniqueStrings(out)
}

func cleanNames(in []string) []string {
	out := make([]string, 0, len(in))
	for _, name := range in {
		name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
		if util.IsHostname(name) {
			out = append(out, name)
		}
	}
	return util.UniqueStrings(out)
}
