package modules

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Wayback queries the Wayback Machine CDX API for historical URLs and
// subdomains. It is the Go port of bbot/modules/wayback.py (CDX subset).
type Wayback struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
}

// NewWayback creates the Wayback Machine module.
func NewWayback() *Wayback {
	return &Wayback{
		Info: module.Info{
			Name_:                  "wayback",
			WatchedEvents:          []event.Type{event.DNSName, event.URL},
			ProducedEvents:         []event.Type{event.URLUnverified, event.DNSName},
			Flags_:                 []string{"safe", "passive", "subdomain-enum"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              3,
		},
		queried: make(map[string]bool),
	}
}

// Handle queries the CDX API once per registrable domain.
func (m *Wayback) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	host := ev.Host
	if host == "" {
		host = util.HostFromURL(ev.URL())
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || util.IsIP(host) {
		return nil, nil
	}
	domain := util.ParentDomain(host)
	if domain == "" {
		return nil, nil
	}
	m.mu.Lock()
	if m.queried[domain] {
		m.mu.Unlock()
		return nil, nil
	}
	m.queried[domain] = true
	m.mu.Unlock()

	limit := cfg.WaybackMaxRecords
	if limit <= 0 {
		limit = 1000
	}
	if limit > 50000 {
		limit = 50000
	}

	q := url.Values{}
	q.Set("url", domain+"/*")
	q.Set("output", "json")
	q.Set("fl", "original")
	q.Set("collapse", "urlkey")
	q.Set("limit", strconv.Itoa(limit))
	endpoint := "http://web.archive.org/cdx/search/cdx?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("User-Agent", userAgent(cfg))
	client := buildScanClient(cfg)
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, nil
	}

	var rows [][]string
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, nil
	}
	if len(rows) > 1 {
		rows = rows[1:] // header row
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}

	var out []*event.Event
	seenHosts := make(map[string]bool)
	seenURLs := make(map[string]bool)
	for _, row := range rows {
		if len(row) == 0 || row[0] == "" {
			continue
		}
		raw := row[0]
		if strings.Contains(raw, "_Incapsula_Resource") || strings.Contains(raw, "/cdn-cgi/") {
			continue
		}
		if len(raw) > 2000 {
			continue
		}
		if util.IsBlacklistedExtension(raw) {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		hostname := strings.ToLower(u.Hostname())
		if hostname == "" || !util.IsSubdomainOf(hostname, domain) || !m.RT.InScope(hostname) {
			continue
		}

		if cfg.WaybackURLs {
			normalized, err := util.NormalizeURL(raw)
			if err != nil || seenURLs[normalized.String()] {
				continue
			}
			seenURLs[normalized.String()] = true
			child, err := m.New(normalized.String(), event.URLUnverified, ev)
			if err != nil {
				continue
			}
			child.AddTag("wayback")
			out = append(out, child)
			continue
		}

		if hostname == strings.ToLower(ev.Host) || seenHosts[hostname] {
			continue
		}
		seenHosts[hostname] = true
		child, err := m.New(hostname, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTag("wayback")
		out = append(out, child)
	}
	return out, nil
}
