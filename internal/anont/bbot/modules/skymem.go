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

var skymemDomainIDRe = regexp.MustCompile(`(?i)<a href="/domain/([a-z0-9]+)\?p=`)

// SkyMem queries skymem.info for email addresses. Port of
// bbot/modules/skymem.py.
type SkyMem struct {
	module.Info
	mu      sync.Mutex
	queried map[string]struct{}
}

// NewSkyMem creates the skymem module.
func NewSkyMem() *SkyMem {
	return &SkyMem{
		Info: module.Info{
			Name_:                  "skymem",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.EmailAddress},
			Flags_:                 []string{"safe", "passive", "email-enum"},
			InScopeOnly_:           false,
			ScopeDistanceModifier_: 1,
			Priority_:              3,
		},
		queried: make(map[string]struct{}),
	}
}

// Handle pages through skymem's results once per registrable domain.
func (m *SkyMem) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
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

	first, status, err := apiGet(ctx, &m.Info, "https://www.skymem.info/srch?q="+url.QueryEscape(domain), nil, 8<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	pages := [][]byte{first}
	if match := skymemDomainIDRe.FindSubmatch(first); len(match) > 1 {
		id := string(match[1])
		for page := 2; page <= 21; page++ {
			body, status, err := apiGet(ctx, &m.Info,
				"https://www.skymem.info/domain/"+id+"?p="+itoa(page), nil, 8<<20)
			if err != nil || status != 200 {
				break
			}
			pages = append(pages, body)
			if !regexp.MustCompile(`/domain/` + regexp.QuoteMeta(id) + `\?p=`).Match(body) {
				break
			}
		}
	}

	seen := make(map[string]struct{})
	var out []*event.Event
	for _, body := range pages {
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
			child.AddTag("skymem")
			out = append(out, child)
		}
	}
	return out, nil
}
