package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// AzureTenant queries azmap.dev for Azure AD tenant information. This is a
// compact port of bbot/modules/azure_tenant.py. The additional Microsoft
// endpoints (ODC/OpenID/GetCredentialType/MTA-STS/directory-sync) can be
// layered on later without changing the event shape.
type AzureTenant struct {
	module.Info
	mu      sync.Mutex
	queried map[string]struct{}
}

// NewAzureTenant creates the azure_tenant module.
func NewAzureTenant() *AzureTenant {
	return &AzureTenant{
		Info: module.Info{
			Name_:                  "azure_tenant",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName, event.AzureTenant, event.Finding},
			Flags_:                 []string{"safe", "affiliates", "subdomain-enum", "cloud-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		queried: make(map[string]struct{}),
	}
}

type azmapResponse struct {
	TenantName   string   `json:"tenant_name"`
	TenantID     string   `json:"tenant_id"`
	EmailDomains []string `json:"email_domains"`
}

// Handle queries azmap.dev once per registrable domain.
func (m *AzureTenant) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || util.IsIP(host) {
		return nil, nil
	}
	domain := util.ParentDomain(host)
	m.mu.Lock()
	if _, ok := m.queried[domain]; ok {
		m.mu.Unlock()
		return nil, nil
	}
	m.queried[domain] = struct{}{}
	m.mu.Unlock()

	endpoint := "https://azmap.dev/api/tenant?domain=" + url.QueryEscape(domain) + "&extract=true"
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var parsed azmapResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil
	}

	tenantNames := make([]string, 0, len(parsed.EmailDomains)+1)
	if parsed.TenantName != "" {
		tenantNames = append(tenantNames, parsed.TenantName)
	}
	domains := make([]string, 0, len(parsed.EmailDomains))
	for _, raw := range parsed.EmailDomains {
		d := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(raw, ".")))
		if d == "" {
			continue
		}
		domains = append(domains, d)
		if strings.HasSuffix(d, ".onmicrosoft.com") {
			name, _, _ := strings.Cut(d, ".")
			if name != "" && !containsString(tenantNames, name) {
				tenantNames = append(tenantNames, name)
			}
		}
	}
	if len(domains) == 0 && parsed.TenantID == "" {
		return nil, nil
	}

	tenants, err := m.NewJSON(event.AzureTenant, map[string]any{
		"host":         domain,
		"tenant-names": tenantNames,
		"domains":      domains,
		"tenant-id":    parsed.TenantID,
	}, ev)
	if err != nil {
		return nil, nil
	}
	tenants.AddTag("azure")
	out := []*event.Event{tenants}

	seen := map[string]struct{}{host: {}, domain: {}}
	for _, d := range domains {
		if _, ok := seen[d]; ok || !util.IsHostname(d) {
			continue
		}
		seen[d] = struct{}{}
		child, err := m.New(d, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTag("azure-tenant")
		out = append(out, child)
	}
	return out, nil
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
