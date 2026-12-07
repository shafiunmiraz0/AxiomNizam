package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// CertSpotter queries the Cert Spotter certificate transparency API.
type CertSpotter struct {
	module.Info
	helper subdomainEnumHelper
}

// NewCertSpotter creates the certspotter module.
func NewCertSpotter() *CertSpotter {
	return &CertSpotter{
		Info: module.Info{
			Name_:                  "certspotter",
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

type certSpotterIssuance struct {
	ID       string   `json:"id"`
	DNSNames []string `json:"dns_names"`
}

// Handle queries Cert Spotter for certificates covering the domain.
func (m *CertSpotter) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	q := url.Values{}
	q.Set("domain", domain)
	q.Set("include_subdomains", "true")
	q.Set("expand", "dns_names")
	endpoint := "https://api.certspotter.com/v1/issuances?" + q.Encode()

	cfg := m.RT.Config()
	headers := map[string]string{}
	if cfg.APIKeys["certspotter"] != "" {
		headers["Authorization"] = "Bearer " + cfg.APIKeys["certspotter"]
	}
	body, status, err := apiGet(ctx, &m.Info, endpoint, headers, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var issuances []certSpotterIssuance
	if err := json.Unmarshal(body, &issuances); err != nil {
		return nil, nil
	}
	names := make([]string, 0, len(issuances)*2)
	for _, issuance := range issuances {
		for _, name := range issuance.DNSNames {
			name = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(name), "*."), ".")
			if name != "" {
				names = append(names, name)
			}
		}
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "certspotter"), nil
}
