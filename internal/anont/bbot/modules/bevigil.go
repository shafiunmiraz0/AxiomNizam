package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewBeVigil creates the BeVigil mobile-OSINT passive subdomain module.
func NewBeVigil() *passiveEnumerator {
	return newPassiveEnumerator("bevigil",
		[]string{"safe", "subdomain-enum", "passive"}, "bevigil", beVigilFetch)
}

type beVigilResponse struct {
	Subdomains []string `json:"subdomains"`
}

func beVigilFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["bevigil"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://osint.bevigil.com/api/" + url.PathEscape(domain) + "/subdomains/"
	body, status, err := apiGet(ctx, m, endpoint, map[string]string{"X-Access-Token": key}, 16<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed beVigilResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return parsed.Subdomains, nil
}
