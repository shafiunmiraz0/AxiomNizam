package modules

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Robots fetches and parses robots.txt, emitting the disallowed paths as
// unverified URLs for the web modules to visit.
type Robots struct {
	module.Info
	mu   sync.Mutex
	seen map[string]bool
}

// NewRobots creates the robots.txt module.
func NewRobots() *Robots {
	return &Robots{
		Info: module.Info{
			Name_:                  "robots",
			WatchedEvents:          []event.Type{event.URL},
			ProducedEvents:         []event.Type{event.URLUnverified},
			Flags_:                 []string{"safe", "active", "web"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              3,
		},
		seen: make(map[string]bool),
	}
}

// Handle fetches robots.txt for the URL's host.
func (m *Robots) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	raw := ev.URL()
	if raw == "" || (ev.Type != event.URL && ev.Type != event.URLUnverified) {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, nil
	}
	origin := u.Scheme + "://" + u.Host
	m.mu.Lock()
	if m.seen[origin] {
		m.mu.Unlock()
		return nil, nil
	}
	m.seen[origin] = true
	m.mu.Unlock()

	target := origin + "/robots.txt"
	client := buildScanClient(cfg)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("User-Agent", userAgent(cfg))
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	text := string(body)
	if !strings.Contains(strings.ToLower(text), "user-agent") {
		return nil, nil
	}

	var out []*event.Event
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		var candidate string
		switch key {
		case "allow", "disallow":
			candidate = origin + "/" + strings.TrimLeft(value, "/")
		case "sitemap":
			// Sitemaps are off by default in BBOT; skip unless explicitly a
			// same-origin URL.
			if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
				continue
			}
			candidate = value
		default:
			continue
		}
		candidate = strings.ReplaceAll(candidate, "*", util.RandomString(4))
		candidate = strings.TrimRight(candidate, ".,;:!?)]}\"'")
		normalized, err := util.NormalizeURL(candidate)
		if err != nil {
			continue
		}
		child, err := m.New(normalized.String(), event.URLUnverified, ev)
		if err != nil {
			continue
		}
		child.AddTags("spider-danger", "robots")
		out = append(out, child)
	}
	return out, nil
}
