package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// OTX queries AlienVault OTX's passive DNS API. It is a no-op unless an API
// key is configured, matching BBOT's mandatory-key behavior.
type OTX struct {
	module.Info
	helper subdomainEnumHelper
}

// NewOTX creates the otx module.
func NewOTX() *OTX {
	return &OTX{
		Info: module.Info{
			Name_:                  "otx",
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

type otxResponse struct {
	PassiveDNS []struct {
		Hostname string `json:"hostname"`
	} `json:"passive_dns"`
}

// Handle queries OTX for the event's registrable domain.
func (m *OTX) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	cfg := m.RT.Config()
	key := cfg.APIKeys["otx"]
	if key == "" {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://otx.alienvault.com/api/v1/indicators/domain/" + url.PathEscape(domain) + "/passive_dns"
	body, status, err := apiGet(ctx, &m.Info, endpoint, map[string]string{"X-OTX-API-KEY": key}, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var parsed otxResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil
	}
	names := make([]string, 0, len(parsed.PassiveDNS))
	for _, entry := range parsed.PassiveDNS {
		if entry.Hostname != "" {
			names = append(names, entry.Hostname)
		}
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "otx"), nil
}
