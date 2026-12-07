package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewOTILabs creates the OTI Labs RapidAPI passive subdomain module.
func NewOTILabs() *passiveEnumerator {
	return newPassiveEnumerator("otilabs",
		[]string{"safe", "subdomain-enum", "passive"}, "otilabs", otiLabsFetch)
}

type otiLabsResponse struct {
	Subdomains []string `json:"subdomains"`
}

func otiLabsFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["otilabs"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://domain-intelligence-api.p.rapidapi.com/domain/" +
		url.PathEscape(domain) + "/subdomains?wait=1"
	headers := map[string]string{
		"x-rapidapi-host": "domain-intelligence-api.p.rapidapi.com",
		"x-rapidapi-key":  key,
	}
	body, status, err := apiGet(ctx, m, endpoint, headers, 32<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed otiLabsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parsed.Subdomains))
	for _, host := range parsed.Subdomains {
		host = strings.TrimSpace(host)
		if host != "" && strings.HasSuffix(host, "."+domain) {
			out = append(out, host)
		}
	}
	return out, nil
}
