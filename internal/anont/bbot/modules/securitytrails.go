package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewSecurityTrails creates the SecurityTrails passive subdomain module.
func NewSecurityTrails() *passiveEnumerator {
	return newPassiveEnumerator("securitytrails",
		[]string{"safe", "subdomain-enum", "passive"}, "securitytrails", securityTrailsFetch)
}

type securityTrailsResponse struct {
	Subdomains []string `json:"subdomains"`
}

func securityTrailsFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["securitytrails"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://api.securitytrails.com/v1/domain/" + url.PathEscape(domain) +
		"/subdomains?apikey=" + url.QueryEscape(key)
	body, status, err := apiGet(ctx, m, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed securityTrailsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parsed.Subdomains))
	for _, sub := range parsed.Subdomains {
		if sub != "" {
			out = append(out, sub+"."+domain)
		}
	}
	return out, nil
}
