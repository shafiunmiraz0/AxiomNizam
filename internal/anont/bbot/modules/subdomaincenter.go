package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// SubdomainCenter queries the subdomain.center API.
type SubdomainCenter struct {
	module.Info
	helper subdomainEnumHelper
}

// NewSubdomainCenter creates the subdomaincenter module.
func NewSubdomainCenter() *SubdomainCenter {
	return &SubdomainCenter{
		Info: module.Info{
			Name_:                  "subdomaincenter",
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

// Handle queries subdomain.center for the event's registrable domain.
func (m *SubdomainCenter) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://api.subdomain.center/?domain=" + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var names []string
	if err := json.Unmarshal(body, &names); err != nil {
		return nil, nil
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "subdomaincenter"), nil
}
