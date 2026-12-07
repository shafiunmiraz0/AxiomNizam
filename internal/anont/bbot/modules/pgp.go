package modules

import (
	"context"
	"net/url"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var pgpKeyservers = []string{
	"https://keyserver.ubuntu.com/pks/lookup?fingerprint=on&op=vindex&search=",
	"http://the.earth.li:11371/pks/lookup?fingerprint=on&op=vindex&search=",
	"https://pgpkeys.eu/pks/lookup?search=<q>&op=index",
	"https://pgp.mit.edu/pks/lookup?search=<q>&op=index",
}

// PGP queries common PGP keyservers for email addresses belonging to the
// target domain. It is the Go port of bbot/modules/pgp.py.
type PGP struct {
	module.Info
	mu      sync.Mutex
	queried map[string]struct{}
}

// NewPGP creates the pgp email-enum module.
func NewPGP() *PGP {
	return &PGP{
		Info: module.Info{
			Name_:                  "pgp",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.EmailAddress},
			Flags_:                 []string{"safe", "passive", "email-enum"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		queried: make(map[string]struct{}),
	}
}

// Handle queries each keyserver once per registrable domain.
func (m *PGP) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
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

	seen := make(map[string]struct{})
	out := make([]*event.Event, 0, 4)
	for _, raw := range pgpKeyservers {
		endpoint := strings.ReplaceAll(raw, "<q>", url.QueryEscape(domain))
		body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
		if err != nil || status != 200 {
			continue
		}
		for _, email := range emailRe.FindAllString(string(body), -1) {
			email = strings.ToLower(strings.TrimRight(email, ".,;:>)"))
			if !util.IsEmail(email) || !strings.HasSuffix(email, domain) {
				continue
			}
			if _, ok := seen[email]; ok {
				continue
			}
			seen[email] = struct{}{}
			child, err := m.New(email, event.EmailAddress, ev)
			if err != nil {
				continue
			}
			child.AddTag("pgp")
			out = append(out, child)
		}
	}
	return out, nil
}
