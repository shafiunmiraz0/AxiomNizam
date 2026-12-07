package modules

import (
	"context"
	"regexp"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

type socialPlatform struct {
	name string
	re   *regexp.Regexp
}

var socialPlatforms = []socialPlatform{
	{"linkedin", regexp.MustCompile(`(?i)linkedin\.com/(?:in|company)/([a-z0-9-]+)`)},
	{"facebook", regexp.MustCompile(`(?i)facebook\.com/([a-z0-9.]+)`)},
	{"twitter", regexp.MustCompile(`(?i)twitter\.com/([a-z0-9_]{1,15})`)},
	{"github", regexp.MustCompile(`(?i)github\.com/([a-z0-9_-]+)`)},
	{"instagram", regexp.MustCompile(`(?i)instagram\.com/([a-z0-9_.]+)`)},
	{"youtube", regexp.MustCompile(`(?i)youtube\.com/@([a-z0-9_]+)`)},
	{"bitbucket", regexp.MustCompile(`(?i)bitbucket\.org/([a-z0-9_-]+)`)},
	{"gitlab", regexp.MustCompile(`(?i)gitlab\.(?:com|org)/([a-z0-9_-]+)`)},
	{"docker", regexp.MustCompile(`(?i)hub\.docker\.com/[ru]/([a-z0-9_-]+)`)},
	{"huggingface", regexp.MustCompile(`(?i)huggingface\.co/([a-z0-9_-]+)`)},
	{"postman", regexp.MustCompile(`(?i)www\.postman\.com/([a-z0-9_-]+)`)},
	{"linktree", regexp.MustCompile(`(?i)linktr\.ee/([a-z0-9._]{3,30})`)},
}

// Social extracts social-media profile links from URLs. Port of
// bbot/modules/social.py.
type Social struct {
	module.Info
}

// NewSocial creates the social module.
func NewSocial() *Social {
	return &Social{Info: module.Info{
		Name_:                  "social",
		WatchedEvents:          []event.Type{event.URLUnverified, event.URL},
		ProducedEvents:         []event.Type{event.Social},
		Flags_:                 []string{"safe", "passive", "social-enum"},
		InScopeOnly_:           false,
		ScopeDistanceModifier_: 1,
		Priority_:              3,
	}}
}

// Handle scans the event URL for known social platforms.
func (m *Social) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var out []*event.Event
	for _, platform := range socialPlatforms {
		for _, match := range platform.re.FindAllStringSubmatch(raw, -1) {
			profile := strings.ToLower(match[1])
			url := "https://" + strings.ToLower(strings.TrimSuffix(match[0], "/"))
			key := platform.name + "|" + url
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			child, err := m.NewJSON(event.Social, map[string]any{
				"platform":     platform.name,
				"url":          url,
				"profile_name": profile,
			}, ev)
			if err != nil {
				continue
			}
			child.AddTag(platform.name)
			out = append(out, child)
		}
	}
	return out, nil
}
