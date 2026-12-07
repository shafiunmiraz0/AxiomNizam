package modules

import (
	"context"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// RapidDNS scrapes rapiddns.io for subdomains.
type RapidDNS struct {
	module.Info
	helper subdomainEnumHelper
}

// NewRapidDNS creates the rapiddns module.
func NewRapidDNS() *RapidDNS {
	return &RapidDNS{
		Info: module.Info{
			Name_:                  "rapiddns",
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

// Handle fetches rapiddns.io results and extracts in-scope hostnames.
func (m *RapidDNS) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://rapiddns.io/subdomain/" + url.PathEscape(domain) + "?full=1"
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	names := util.ExtractHostnames(string(body))
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "rapiddns"), nil
}
