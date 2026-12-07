package modules

import (
	"context"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// DNSTLSRPT checks for SMTP TLS Reporting (TLS-RPT) records.
type DNSTLSRPT struct {
	module.Info
	mu      sync.Mutex
	queried map[string]bool
}

// NewDNSTLSRPT creates the dnstlsrpt module.
func NewDNSTLSRPT() *DNSTLSRPT {
	return &DNSTLSRPT{
		Info: module.Info{
			Name_:                  "dnstlsrpt",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.EmailAddress, event.URLUnverified, event.RawDNSRecord},
			Flags_:                 []string{"safe", "subdomain-enum", "cloud-enum", "email-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		queried: make(map[string]bool),
	}
}

// Handle queries the _smtp._tls TXT record and emits reporting endpoints.
func (m *DNSTLSRPT) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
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
	hostname := "_smtp._tls." + host
	records, err := txtLookup(ctx, cfg, hostname)
	if err != nil {
		return nil, nil
	}
	var out []*event.Event
	tags := []string{"tlsrpt-record"}
	for _, record := range records {
		record = strings.TrimSpace(record)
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
		lower := strings.ToLower(record)
		if !strings.HasPrefix(lower, "v=tlsrptv1") {
			continue
		}
		for _, part := range strings.Split(record, ";") {
			part = strings.TrimSpace(part)
			key, value, ok := strings.Cut(part, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "rua") {
				continue
			}
			for _, uri := range strings.Split(value, ",") {
				uri = strings.TrimSpace(uri)
				if uri == "" {
					continue
				}
				for _, email := range emailRe.FindAllString(uri, -1) {
					child, err := m.New(strings.ToLower(email), event.EmailAddress, ev)
					if err == nil {
						child.AddTags(tags...)
						child.AddTag("tlsrpt-record-rua")
						out = append(out, child)
					}
				}
				for _, rawURL := range fullURLRe.FindAllString(uri, -1) {
					child, err := m.New(strings.Trim(rawURL, `"' `), event.URLUnverified, ev)
					if err == nil {
						child.AddTags(tags...)
						child.AddTag("tlsrpt-record-rua")
						out = append(out, child)
					}
				}
			}
		}
	}
	return out, nil
}
