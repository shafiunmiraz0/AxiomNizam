package modules

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// SecurityTXT discovers and parses security.txt files.
type SecurityTXT struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
}

// NewSecurityTXT creates the security.txt module.
func NewSecurityTXT() *SecurityTXT {
	return &SecurityTXT{
		Info: module.Info{
			Name_:                  "securitytxt",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.EmailAddress, event.URLUnverified},
			Flags_:                 []string{"safe", "subdomain-enum", "cloud-enum", "active", "web"},
			ScopeDistanceModifier_: 1,
			Priority_:              4,
		},
		queried: make(map[string]bool),
	}
}

// Handle fetches .well-known/security.txt for the event host.
func (m *SecurityTXT) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || util.IsIP(host) || strings.Contains(host, "_wildcard") {
		return nil, nil
	}
	parent := util.ParentDomain(host)
	m.mu.Lock()
	if m.queried[parent] {
		m.mu.Unlock()
		return nil, nil
	}
	m.queried[parent] = true
	m.mu.Unlock()

	target := "https://" + host + "/.well-known/security.txt"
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
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "contact:") && !strings.Contains(lower, "expires:") {
		return nil, nil
	}

	var out []*event.Event
	seenEmail := make(map[string]bool)
	seenURL := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		_ = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		for _, raw := range emailRe.FindAllString(value, -1) {
			email := strings.ToLower(strings.TrimRight(raw, ".,;:"))
			if !util.IsEmail(email) || seenEmail[email] {
				continue
			}
			seenEmail[email] = true
			child, err := m.New(email, event.EmailAddress, ev)
			if err != nil {
				continue
			}
			child.AddTag("securitytxt-policy")
			out = append(out, child)
		}
		for _, raw := range fullURLRe.FindAllString(value, -1) {
			raw = strings.TrimRight(raw, ".,;:!?)]}\"'")
			normalized, err := util.NormalizeURL(raw)
			if err != nil || normalized.String() == target || seenURL[normalized.String()] {
				continue
			}
			seenURL[normalized.String()] = true
			child, err := m.New(normalized.String(), event.URLUnverified, ev)
			if err != nil {
				continue
			}
			child.AddTag("securitytxt-policy")
			out = append(out, child)
		}
	}
	return out, nil
}
