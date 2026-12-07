package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// URLScan queries urlscan.io's public search API for domains and URLs.
type URLScan struct {
	module.Info
	helper subdomainEnumHelper
}

// NewURLScan creates the urlscan module.
func NewURLScan() *URLScan {
	return &URLScan{
		Info: module.Info{
			Name_:                  "urlscan",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName, event.URLUnverified},
			Flags_:                 []string{"safe", "subdomain-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		helper: newSubdomainEnumHelper(),
	}
}

type urlScanSearchResponse struct {
	Results []struct {
		Task struct {
			Domain string `json:"domain"`
			URL    string `json:"url"`
		} `json:"task"`
		Page struct {
			Domain string `json:"domain"`
			URL    string `json:"url"`
		} `json:"page"`
	} `json:"results"`
}

// Handle queries urlscan.io and emits discovered hostnames (and optionally
// URLs when ANONT_URLSCAN_URLS is enabled).
func (m *URLScan) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://urlscan.io/api/v1/search/?q=" + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var parsed urlScanSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil
	}
	cfg := m.RT.Config()
	names := make([]string, 0, len(parsed.Results)*2)
	urls := make([]string, 0, len(parsed.Results))
	for _, result := range parsed.Results {
		if result.Task.Domain != "" {
			names = append(names, result.Task.Domain)
		}
		if result.Page.Domain != "" {
			names = append(names, result.Page.Domain)
		}
		if result.Task.URL != "" {
			urls = append(urls, result.Task.URL)
		}
		if result.Page.URL != "" {
			urls = append(urls, result.Page.URL)
		}
	}
	names = filterEnumNames(names, domain, 0, 5000)
	out := subdomainEvents(&m.Info, ev, domain, names, "urlscan")

	if cfg.URLScanURLs {
		seen := make(map[string]struct{}, len(urls))
		for _, raw := range urls {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			u, err := util.NormalizeURL(raw)
			if err != nil || !util.IsSubdomainOf(strings.ToLower(u.Hostname()), domain) {
				continue
			}
			key := u.String()
			if _, ok := seen[key]; ok {
				continue
			}
			if !m.RT.InScope(u.Hostname()) {
				continue
			}
			child, err := m.New(key, event.URLUnverified, ev)
			if err != nil {
				continue
			}
			child.AddTag("urlscan")
			seen[key] = struct{}{}
			out = append(out, child)
		}
	}
	return out, nil
}
