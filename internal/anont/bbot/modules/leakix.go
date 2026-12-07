package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewLeakIX creates the leakix.net passive subdomain module.
func NewLeakIX() *passiveEnumerator {
	return newPassiveEnumerator("leakix",
		[]string{"safe", "subdomain-enum", "passive"}, "leakix", leakIXFetch)
}

type leakIXEntry struct {
	Subdomain string `json:"subdomain"`
}

func leakIXFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["leakix"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://leakix.net/api/subdomains/" + url.PathEscape(domain)
	headers := map[string]string{"api-key": key, "Accept": "application/json"}
	body, status, err := apiGet(ctx, m, endpoint, headers, 16<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed []leakIXEntry
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parsed))
	for _, entry := range parsed {
		if entry.Subdomain != "" {
			out = append(out, entry.Subdomain)
		}
	}
	return out, nil
}
