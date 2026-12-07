package modules

import (
	"context"
	"regexp"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

type repositoryPlatform struct {
	name string
	res  []*regexp.Regexp
}

var repositoryPlatforms = []repositoryPlatform{
	{"git", []*regexp.Regexp{
		regexp.MustCompile(`(?i)github\.com/[a-z0-9_-]+/[a-z0-9_-]+`),
		regexp.MustCompile(`(?i)gitlab\.(?:com|org)/[a-z0-9_-]+/[a-z0-9_-]+`),
	}},
	{"docker", []*regexp.Regexp{
		regexp.MustCompile(`(?i)hub\.docker\.com/r/[a-z0-9_-]+/[a-z0-9_-]+`),
	}},
	{"postman", []*regexp.Regexp{
		regexp.MustCompile(`(?i)www\.postman\.com/[a-z0-9_-]+/[a-z0-9_-]+`),
	}},
}

// CodeRepository extracts code-repository links from URLs. Port of
// bbot/modules/code_repository.py.
type CodeRepository struct {
	module.Info
}

// NewCodeRepository creates the code_repository module.
func NewCodeRepository() *CodeRepository {
	return &CodeRepository{Info: module.Info{
		Name_:                  "code_repository",
		WatchedEvents:          []event.Type{event.URLUnverified, event.URL},
		ProducedEvents:         []event.Type{event.CodeRepository},
		Flags_:                 []string{"safe", "passive", "code-enum"},
		InScopeOnly_:           false,
		ScopeDistanceModifier_: 1,
		Priority_:              3,
	}}
}

// Handle extracts repository links from the event URL.
func (m *CodeRepository) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var out []*event.Event
	for _, platform := range repositoryPlatforms {
		for _, re := range platform.res {
			for _, match := range re.FindAllString(raw, -1) {
				url := "https://" + strings.ToLower(strings.TrimSuffix(match, "/"))
				if _, ok := seen[url]; ok {
					continue
				}
				seen[url] = struct{}{}
				child, err := m.NewJSON(event.CodeRepository, map[string]any{"url": url}, ev)
				if err != nil {
					continue
				}
				child.AddTag(platform.name)
				out = append(out, child)
			}
		}
	}
	return out, nil
}
