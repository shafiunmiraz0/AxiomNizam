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

// AnubisDB queries anubisdb.com for subdomains.
type AnubisDB struct {
	module.Info
	helper subdomainEnumHelper
}

// NewAnubisDB creates the anubisdb module.
func NewAnubisDB() *AnubisDB {
	return &AnubisDB{
		Info: module.Info{
			Name_:                  "anubisdb",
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

// Handle queries anubisdb for the event's registrable domain.
func (m *AnubisDB) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	endpoint := "https://anubisdb.com/anubis/subdomains/" + url.PathEscape(domain)
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var names []string
	if err := json.Unmarshal(body, &names); err != nil {
		return nil, nil
	}
	names = filterEnumNames(names, domain, 5, 1000)
	return subdomainEvents(&m.Info, ev, domain, names, "anubisdb"), nil
}

// filterEnumNames removes PTR-style names, names with too many labels, and
// duplicates, and caps the result count. maxLabels mirrors BBOT's
// dns_abort_depth counting (hostname.count(".") + 1); zero disables it. The
// query domain itself is never emitted.
func filterEnumNames(names []string, domain string, maxLabels, limit int) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(raw, ".")))
		if name == "" || name == domain || !util.IsHostname(name) || !util.IsSubdomainOf(name, domain) {
			continue
		}
		if maxLabels > 0 && strings.Count(name, ".")+1 > maxLabels {
			continue
		}
		if isPTRStyleName(name) {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func isPTRStyleName(name string) bool {
	labels := strings.Split(name, ".")
	if len(labels) < 4 {
		return false
	}
	for _, label := range labels[:len(labels)-2] {
		if label != "ip" && label != "ptr" {
			return false
		}
	}
	return true
}
