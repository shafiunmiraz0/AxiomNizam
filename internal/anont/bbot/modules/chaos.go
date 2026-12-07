package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// chaosPerParentCap mirrors bbot's chaos module: when a single immediate parent
// has more than this many children, emit the parent instead of the flood.
const chaosPerParentCap = 300

var (
	chaosDottedPTR = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}(\.|$)`)
	chaosDashPTR   = regexp.MustCompile(`^\d{1,3}(-\d{1,3}){3}(\.|$|-)`)
)

// NewChaos creates the ProjectDiscovery Chaos passive subdomain module.
func NewChaos() *passiveEnumerator {
	return newPassiveEnumerator("chaos",
		[]string{"safe", "subdomain-enum", "passive"}, "chaos", chaosFetch)
}

type chaosResponse struct {
	Domain     string   `json:"domain"`
	Subdomains []string `json:"subdomains"`
}

func chaosFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["chaos"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://dns.projectdiscovery.io/dns/" + url.PathEscape(domain) + "/subdomains"
	body, status, err := apiGet(ctx, m, endpoint, map[string]string{"Authorization": key}, 16<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed chaosResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	root := parsed.Domain
	if root == "" {
		root = domain
	}
	prefixes := make([]string, 0, len(parsed.Subdomains))
	for _, raw := range parsed.Subdomains {
		s := strings.ToLower(strings.Trim(strings.TrimSpace(raw), ".*"))
		if s == "" || chaosDottedPTR.MatchString(s) || chaosDashPTR.MatchString(s) {
			continue
		}
		prefixes = append(prefixes, s)
	}
	children := make(map[string]map[string]struct{})
	var out []string
	for _, prefix := range prefixes {
		full := prefix + "." + root
		if !strings.HasSuffix(full, "."+domain) {
			continue
		}
		_, parent, ok := strings.Cut(full, ".")
		if !ok {
			out = append(out, full)
			continue
		}
		if children[parent] == nil {
			children[parent] = make(map[string]struct{})
		}
		children[parent][full] = struct{}{}
	}
	for parent, kids := range children {
		if len(kids) > chaosPerParentCap && parent != domain {
			out = append(out, parent)
			continue
		}
		for name := range kids {
			out = append(out, name)
		}
	}
	return out, nil
}
