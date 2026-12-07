package modules

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// CRT enumerates subdomains through the crt.sh certificate transparency API.
type CRT struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
	seenIDs map[int64]bool
}

// NewCRT creates the crt.sh module.
func NewCRT() *CRT {
	return &CRT{
		Info: module.Info{
			Name_:                  "crt",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"safe", "subdomain-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              3,
		},
		queried: make(map[string]bool),
		seenIDs: make(map[int64]bool),
	}
}

type crtRecord struct {
	ID        int64  `json:"id"`
	NameValue string `json:"name_value"`
}

// Handle queries crt.sh for the event's registrable domain.
func (m *CRT) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	if ev.Type != event.DNSName || ev.Host == "" {
		return nil, nil
	}
	host := strings.ToLower(ev.Host)
	if util.IsIP(host) || strings.HasPrefix(host, "_") {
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

	q := url.Values{}
	q.Set("q", "%."+domain)
	q.Set("output", "json")
	endpoint := "https://crt.sh/?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("User-Agent", userAgent(cfg))
	req.Header.Set("Accept", "application/json")
	client := buildScanClient(cfg)
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, nil
	}

	var records []crtRecord
	if err := json.Unmarshal(body, &records); err != nil {
		return nil, nil
	}
	if len(records) > 5000 {
		records = records[:5000]
	}

	names := make([]string, 0, len(records))
	seen := make(map[string]bool)
	for _, record := range records {
		if record.ID != 0 {
			m.mu.Lock()
			if m.seenIDs[record.ID] {
				m.mu.Unlock()
				continue
			}
			m.seenIDs[record.ID] = true
			m.mu.Unlock()
		}
		for _, raw := range strings.Split(record.NameValue, "\n") {
			name := strings.ToLower(strings.TrimSpace(raw))
			name = strings.TrimPrefix(name, "*.")
			name = strings.TrimSuffix(name, ".")
			if name == "" || name == host || seen[name] {
				continue
			}
			if !util.IsHostname(name) {
				continue
			}
			if !util.IsSubdomainOf(name, domain) {
				continue
			}
			if !m.RT.InScope(name) {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}

	out := make([]*event.Event, 0, len(names))
	for _, name := range names {
		child, err := m.New(name, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTag("crt")
		out = append(out, child)
	}
	return out, nil
}
