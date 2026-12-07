package modules

import (
	"context"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// HackerTarget queries the hackertarget.com hostsearch API.
type HackerTarget struct {
	module.Info
	helper subdomainEnumHelper
}

// NewHackerTarget creates the hackertarget module.
func NewHackerTarget() *HackerTarget {
	return &HackerTarget{
		Info: module.Info{
			Name_:                  "hackertarget",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"safe", "subdomain-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		helper: newSubdomainEnumHelper(),
	}
}

// Handle queries hackertarget for the event's registrable domain.
func (m *HackerTarget) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://api.hackertarget.com/hostsearch/?q=" + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var names []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "error") || strings.HasPrefix(line, "API count") {
			continue
		}
		host := strings.TrimSpace(strings.SplitN(line, ",", 2)[0])
		if host != "" {
			names = append(names, host)
		}
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "hackertarget"), nil
}
