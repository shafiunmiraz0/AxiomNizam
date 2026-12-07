package modules

import (
	"context"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// SSLCert extracts hostnames and email addresses from TLS certificates seen
// in HTTP responses.
type SSLCert struct {
	module.Info
	mu   sync.Mutex
	seen map[string]bool
}

// NewSSLCert creates the TLS certificate extraction module.
func NewSSLCert() *SSLCert {
	return &SSLCert{
		Info: module.Info{
			Name_:                  "sslcert",
			WatchedEvents:          []event.Type{event.HTTPResponse},
			ProducedEvents:         []event.Type{event.DNSName, event.EmailAddress},
			Flags_:                 []string{"safe", "affiliates", "subdomain-enum", "email-enum", "active", "web"},
			ScopeDistanceModifier_: 1,
			Priority_:              2,
		},
		seen: make(map[string]bool),
	}
}

const (
	inScopeSANThreshold  = 50
	outScopeSANThreshold = 10
)

// Handle emits certificate-derived names.
func (m *SSLCert) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.HTTPResponse {
		return nil, nil
	}
	var cert *event.CertInfo
	if ev.CertInfo != nil {
		cert = ev.CertInfo
	} else if ev.DataJSON != nil {
		cert = event.CertInfoFromMap(ev.DataJSON["cert_info"])
	}
	if cert == nil {
		return nil, nil
	}

	key := util.MakeNetloc(ev.Host, ev.Port)
	m.mu.Lock()
	if m.seen[key] {
		m.mu.Unlock()
		return nil, nil
	}
	m.seen[key] = true
	m.mu.Unlock()

	names := make([]string, 0, 1+len(cert.SANs))
	seen := make(map[string]bool)
	addName := func(raw string) {
		name := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "*."), "."))
		if name == "" || name == "." || seen[name] || !util.IsHostname(name) {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	addName(cert.CommonName)
	for _, san := range cert.SANs {
		addName(san)
	}

	threshold := outScopeSANThreshold
	if ev.InScope || ev.ScopeDistance == 0 {
		threshold = inScopeSANThreshold
	}
	if len(names) > threshold {
		kept := names[:1]
		for _, name := range names[1:] {
			if m.RT.InScope(name) {
				kept = append(kept, name)
			}
		}
		names = kept
	}

	var out []*event.Event
	for _, name := range names {
		if name == strings.ToLower(ev.Host) {
			continue
		}
		child, err := m.New(name, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTag("certificate")
		if ev.InScope {
			child.AddTag("affiliate")
		}
		out = append(out, child)
	}
	for _, email := range cert.Emails {
		email = strings.ToLower(strings.TrimSpace(email))
		if email == "" || !util.IsEmail(email) {
			continue
		}
		child, err := m.New(email, event.EmailAddress, ev)
		if err != nil {
			continue
		}
		child.AddTag("certificate")
		out = append(out, child)
	}
	return out, nil
}
