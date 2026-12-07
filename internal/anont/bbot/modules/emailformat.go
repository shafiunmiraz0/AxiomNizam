package modules

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var cfemailRe = regexp.MustCompile(`(?i)data-cfemail="([0-9a-z]+)"`)

// EmailFormat queries email-format.com and decodes Cloudflare-obfuscated
// email addresses. Port of bbot/modules/emailformat.py.
type EmailFormat struct {
	module.Info
	mu      sync.Mutex
	queried map[string]struct{}
}

// NewEmailFormat creates the emailformat module.
func NewEmailFormat() *EmailFormat {
	return &EmailFormat{
		Info: module.Info{
			Name_:                  "emailformat",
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

// Handle fetches the domain's email-format page once.
func (m *EmailFormat) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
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

	endpoint := "https://www.email-format.com/d/" + url.PathEscape(domain) + "/"
	body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var out []*event.Event
	for _, match := range cfemailRe.FindAllStringSubmatch(string(body), -1) {
		email := decodeCFEmail(match[1])
		if email == "" || !strings.HasSuffix(email, domain) {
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
		child.AddTag("emailformat")
		out = append(out, child)
	}
	return out, nil
}

func decodeCFEmail(enc string) string {
	if len(enc) < 2 || len(enc)%2 != 0 {
		return ""
	}
	key, err := strconv.ParseInt(enc[:2], 16, 32)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for i := 2; i < len(enc); i += 2 {
		v, err := strconv.ParseInt(enc[i:i+2], 16, 32)
		if err != nil {
			return ""
		}
		b.WriteByte(byte(v) ^ byte(key))
	}
	return strings.ToLower(b.String())
}
