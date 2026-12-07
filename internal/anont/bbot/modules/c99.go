package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewC99 creates the c99.nl passive subdomain module.
func NewC99() *passiveEnumerator {
	return newPassiveEnumerator("c99",
		[]string{"safe", "subdomain-enum", "passive"}, "c99", c99Fetch)
}

type c99Response struct {
	Subdomains []struct {
		Subdomain string `json:"subdomain"`
	} `json:"subdomains"`
}

func c99Fetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["c99"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://api.c99.nl/subdomainfinder?key=" + url.QueryEscape(key) +
		"&domain=" + url.QueryEscape(domain) + "&json"
	body, status, err := apiGet(ctx, m, endpoint, nil, 8<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed c99Response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parsed.Subdomains))
	for _, item := range parsed.Subdomains {
		if item.Subdomain != "" {
			out = append(out, item.Subdomain)
		}
	}
	return out, nil
}
