package modules

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// bimiRe mirrors BBOT's BIMI TXT record parser. It accepts the common
// conformant and non-conformant forms seen in the wild.
var bimiRe = regexp.MustCompile(`(?i)^v=(?P<v>BIMI1);\s?(?:l=(?P<l>https?://[^;\s]{1,255})?)?;?(?:\s?a=(?P<a>https://[^;\s]{1,255})?;?)?$`)

// DNSBIMI inspects BIMI records for logo and certificate-authority URLs.
type DNSBIMI struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
}

// NewDNSBIMI creates the dnsbimi module.
func NewDNSBIMI() *DNSBIMI {
	return &DNSBIMI{
		Info: module.Info{
			Name_:                  "dnsbimi",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.URLUnverified, event.RawDNSRecord},
			Flags_:                 []string{"safe", "subdomain-enum", "cloud-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		queried: make(map[string]bool),
	}
}

func (m *DNSBIMI) selectors() []string {
	return []string{"default", "email", "mail", "bimi"}
}

// Handle queries BIMI TXT records for the event's parent domain.
func (m *DNSBIMI) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName || ev.Host == "" {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSuffix(ev.Host, "."))
	if util.IsIP(host) || strings.Contains(host, "_wildcard") || strings.HasPrefix(host, "_") {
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

	cfg := m.RT.Config()
	var out []*event.Event
	for _, selector := range m.selectors() {
		hostname := selector + "._bimi." + domain
		records, err := txtLookup(ctx, cfg, hostname)
		if err != nil {
			continue
		}
		for _, record := range records {
			record = strings.TrimSpace(record)
			tags := []string{"bimi-record", "bimi-" + selector}
			if cfg.EmitRawDNSRecords {
				raw, err := m.NewJSON(event.RawDNSRecord, map[string]any{
					"host":   hostname,
					"type":   "TXT",
					"answer": record,
				}, ev)
				if err == nil {
					raw.AddTags(tags...)
					raw.AddTag("txt-record")
					out = append(out, raw)
				}
			}
			match := bimiRe.FindStringSubmatch(record)
			if match == nil {
				continue
			}
			groups := make(map[string]string, len(match))
			for i, name := range bimiRe.SubexpNames() {
				if name != "" && i < len(match) {
					groups[name] = match[i]
				}
			}
			if !strings.EqualFold(groups["v"], "BIMI1") {
				continue
			}
			if location := groups["l"]; location != "" {
				child, err := m.New(location, event.URLUnverified, ev)
				if err == nil {
					child.AddTags(tags...)
					child.AddTag("bimi-location")
					out = append(out, child)
				}
			}
			if authority := groups["a"]; authority != "" {
				child, err := m.New(authority, event.URLUnverified, ev)
				if err == nil {
					child.AddTags(tags...)
					child.AddTag("bimi-authority")
					out = append(out, child)
				}
			}
		}
	}
	return out, nil
}
