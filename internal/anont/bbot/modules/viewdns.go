package modules

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var (
	viewDNSDateRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	viewDNSCellRe = regexp.MustCompile(`(?is)<td[^>]*>(.*?)</td>`)
	viewDNSTagRe  = regexp.MustCompile(`(?is)<[^>]+>`)
	viewDNSHostRe = regexp.MustCompile(`(?i)(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z]{2,24}`)
)

// ViewDNS performs reverse-whois lookups to discover affiliated domains.
// Port of bbot/modules/viewdns.py.
type ViewDNS struct {
	module.Info
	mu      sync.Mutex
	queried map[string]struct{}
}

// NewViewDNS creates the viewdns module.
func NewViewDNS() *ViewDNS {
	return &ViewDNS{
		Info: module.Info{
			Name_:                  "viewdns",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"safe", "affiliates", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 2,
			Priority_:              3,
		},
		queried: make(map[string]struct{}),
	}
}

// Handle queries reverse whois once per registrable domain.
func (m *ViewDNS) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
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

	endpoint := "https://viewdns.info/reversewhois/?q=" + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 16<<20)
	if err != nil || status != 200 {
		return nil, nil
	}

	seen := map[string]struct{}{domain: {}}
	var out []*event.Event
	for _, row := range regexp.MustCompile(`(?is)<tr[^>]*>(.*?)</tr>`).FindAllStringSubmatch(string(body), -1) {
		cells := viewDNSCellRe.FindAllStringSubmatch(row[1], -1)
		if len(cells) < 2 {
			continue
		}
		date := strings.TrimSpace(viewDNSTagRe.ReplaceAllString(cells[1][1], ""))
		if !viewDNSDateRe.MatchString(date) {
			continue
		}
		first := viewDNSTagRe.ReplaceAllString(cells[0][1], " ")
		for _, found := range viewDNSHostRe.FindAllString(first, -1) {
			found = strings.ToLower(strings.TrimSuffix(found, "."))
			if found == domain || !util.IsHostname(found) {
				continue
			}
			if _, ok := seen[found]; ok {
				continue
			}
			seen[found] = struct{}{}
			child, err := m.New(found, event.DNSName, ev)
			if err != nil {
				continue
			}
			child.AddTag("affiliate")
			child.AddTag("viewdns")
			out = append(out, child)
		}
	}
	return out, nil
}
