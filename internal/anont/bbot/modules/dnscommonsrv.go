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

// commonSRVs is the top of BBOT's surveyed common SRV record list.
var commonSRVs = []string{
	"_sipfederationtls._tcp", "_sip._tls", "_autodiscover._tcp", "_xmpp-server._tcp",
	"_sip._tcp", "_sips._tcp", "_caldavs._tcp", "_carddavs._tcp", "_caldav._tcp",
	"_carddav._tcp", "_sip._udp", "_imaps._tcp", "_submission._tcp", "_h323cs._tcp",
	"_h323ls._udp", "_xmpp-client._tcp", "_pop3s._tcp", "_jabber._tcp", "_imap._tcp",
	"_turn._udp", "_pop3._tcp", "_ldap._tcp", "_smtps._tcp", "_sipinternaltls._tcp",
	"_vlmcs._tcp", "_kerberos._udp", "_kerberos._tcp", "_kpasswd._udp", "_kpasswd._tcp",
	"_ntp._udp", "_gc._tcp", "_matrix._tcp", "_smtp._tcp", "_stun._udp", "_http._tcp",
}

// DNSCommonSRV checks common SRV records.
type DNSCommonSRV struct {
	module.Info
	mu     sync.Mutex
	bruted map[string]bool
}

// NewDNSCommonSRV creates the SRV enumeration module.
func NewDNSCommonSRV() *DNSCommonSRV {
	return &DNSCommonSRV{
		Info: module.Info{
			Name_:                  "dnscommonsrv",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"safe", "subdomain-enum", "active"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		bruted: make(map[string]bool),
	}
}

// Handle queries common SRV records for a host.
func (m *DNSCommonSRV) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	if ev.Type != event.DNSName || ev.Host == "" || ev.HasTag("unresolved") {
		return nil, nil
	}
	host := strings.ToLower(ev.Host)
	if net.ParseIP(host) != nil || util.SubdomainDepth(host) > cfg.DNSCommonSRVMaxDepth {
		return nil, nil
	}
	m.mu.Lock()
	if m.bruted[host] {
		m.mu.Unlock()
		return nil, nil
	}
	m.bruted[host] = true
	m.mu.Unlock()

	timeout := cfg.DNSTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	resolver := net.DefaultResolver
	type result struct {
		target string
		prefix string
	}
	results := make(chan result, len(commonSRVs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10)
	for _, prefix := range commonSRVs {
		prefix := prefix
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			lookupCtx, cancel := context.WithTimeout(ctx, timeout)
			_, srvs, err := resolver.LookupSRV(lookupCtx, "", "", prefix+"."+host)
			cancel()
			if err != nil {
				return
			}
			for _, srv := range srvs {
				target := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(srv.Target)), ".")
				if target == "" || target == "." {
					continue
				}
				select {
				case results <- result{target: target, prefix: prefix}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	var out []*event.Event
	for r := range results {
		child, err := m.New(r.target, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTags("srv", "affiliate")
		out = append(out, child)
	}
	return out, nil
}
