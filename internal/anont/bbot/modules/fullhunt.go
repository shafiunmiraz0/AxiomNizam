package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewFullHunt creates the fullhunt.io passive subdomain module.
func NewFullHunt() *passiveEnumerator {
	return newPassiveEnumerator("fullhunt",
		[]string{"safe", "subdomain-enum", "passive"}, "fullhunt", fullHuntFetch)
}

type fullHuntResponse struct {
	Hosts []string `json:"hosts"`
}

func fullHuntFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["fullhunt"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://fullhunt.io/api/v1/domain/" + url.PathEscape(domain) + "/subdomains"
	body, status, err := apiGet(ctx, m, endpoint, map[string]string{"x-api-key": key}, 16<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed fullHuntResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	return parsed.Hosts, nil
}
