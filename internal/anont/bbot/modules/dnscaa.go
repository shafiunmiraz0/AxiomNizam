package modules

import (
	"context"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// DNSCAA checks CAA records for certificate authority authorization data.
type DNSCAA struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
}

// NewDNSCAA creates the dnscaa module.
func NewDNSCAA() *DNSCAA {
	return &DNSCAA{
		Info: module.Info{
			Name_:                  "dnscaa",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName, event.EmailAddress, event.URLUnverified},
			Flags_:                 []string{"safe", "subdomain-enum", "email-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 2,
			Priority_:              3,
		},
		queried: make(map[string]bool),
	}
}

// Handle resolves and parses CAA records for the event host.
func (m *DNSCAA) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName || ev.Host == "" {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSuffix(ev.Host, "."))
	if util.IsIP(host) || strings.Contains(host, "_wildcard") {
		return nil, nil
	}
	m.mu.Lock()
	if m.queried[host] {
		m.mu.Unlock()
		return nil, nil
	}
	m.queried[host] = true
	m.mu.Unlock()

	records, err := caaLookup(ctx, m.RT.Config(), host)
	if err != nil || len(records) == 0 {
		return nil, nil
	}
	tags := []string{"caa-record"}
	var out []*event.Event
	emit := func(data string, typ event.Type, extra ...string) {
		child, err := m.New(data, typ, ev)
		if err != nil {
			return
		}
		child.AddTags(tags...)
		child.AddTags(extra...)
		out = append(out, child)
	}

	for _, record := range records {
		value := strings.TrimSpace(record.Value)
		switch {
		case record.Tag == "iodef":
			for _, email := range emailRe.FindAllString(value, -1) {
				emit(strings.ToLower(email), event.EmailAddress)
			}
			for _, raw := range fullURLRe.FindAllString(value, -1) {
				emit(strings.Trim(raw, `"' `), event.URLUnverified)
			}
		case record.Tag == "contactemail":
			for _, email := range emailRe.FindAllString(value, -1) {
				emit(strings.ToLower(email), event.EmailAddress)
			}
		case strings.HasPrefix(record.Tag, "issue"):
			// "letsencrypt.org" / "digicert.com; cansignhttpexchanges=yes".
			// A leading semicolon is an explicit denial of issuance.
			issuer := strings.TrimSpace(strings.SplitN(value, ";", 2)[0])
			if issuer == "" || issuer == "." {
				continue
			}
			for _, name := range util.ExtractHostnames(issuer) {
				emit(name, event.DNSName)
			}
		}
	}
	return out, nil
}
