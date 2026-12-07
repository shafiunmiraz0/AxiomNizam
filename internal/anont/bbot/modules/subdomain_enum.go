package modules

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// subdomainEnumHelper implements the shared behavior of BBOT's
// modules/templates/subdomain_enum.py: resolve the query domain once, fetch
// results from an API, and emit only in-scope subdomains of that domain.
type subdomainEnumHelper struct {
	mu      sync.Mutex
	queried map[string]struct{}
}

func newSubdomainEnumHelper() subdomainEnumHelper {
	return subdomainEnumHelper{queried: make(map[string]struct{})}
}

// query returns the registrable domain for an event exactly once. Later
// events beneath the same domain are skipped.
func (h *subdomainEnumHelper) query(ev *event.Event) (string, bool) {
	if ev == nil {
		return "", false
	}
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" && ev.Type == event.DNSName {
		host = strings.ToLower(strings.TrimSpace(ev.Data))
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || util.IsIP(host) || strings.HasPrefix(host, "_") || strings.Contains(host, "_wildcard") {
		return "", false
	}
	domain := util.ParentDomain(host)
	if domain == "" {
		return "", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.queried[domain]; ok {
		return "", false
	}
	h.queried[domain] = struct{}{}
	return domain, true
}

// events converts raw hostnames into DNS_NAME events, filtering out anything
// that is not a real subdomain of the query and not in scope.
func subdomainEvents(m *module.Info, ev *event.Event, domain string, names []string, tag string) []*event.Event {
	if len(names) == 0 {
		return nil
	}
	self := strings.ToLower(strings.TrimSpace(ev.Data))
	seen := make(map[string]struct{}, len(names))
	out := make([]*event.Event, 0, len(names))
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		name = strings.TrimSuffix(name, ".")
		name = strings.TrimPrefix(name, "*.")
		name = strings.TrimPrefix(name, ".")
		if name == "" || name == self || !util.IsHostname(name) {
			continue
		}
		if !util.IsSubdomainOf(name, domain) {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		if !m.RT.InScope(name) {
			continue
		}
		child, err := m.New(name, event.DNSName, ev)
		if err != nil {
			continue
		}
		if tag != "" {
			child.AddTag(tag)
		}
		seen[name] = struct{}{}
		out = append(out, child)
	}
	return out
}

// apiGet performs a GET against a passive data source with the scan's
// user agent and timeout. maxBytes caps the response body.
func apiGet(ctx context.Context, m *module.Info, endpoint string, headers map[string]string, maxBytes int64) ([]byte, int, error) {
	body, status, _, err := apiRequest(ctx, m, http.MethodGet, endpoint, headers, nil, maxBytes)
	return body, status, err
}
