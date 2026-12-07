package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewMySSL creates the free myssl.com passive subdomain module.
func NewMySSL() *passiveEnumerator {
	return newPassiveEnumerator("myssl",
		[]string{"safe", "subdomain-enum", "passive"}, "myssl", mySSLFetch)
}

type mySSLResponse struct {
	Data []struct {
		Domain string `json:"domain"`
	} `json:"data"`
}

func mySSLFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	endpoint := "https://myssl.com/api/v1/discover_sub_domain?domain=" + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, m, endpoint, nil, 16<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed mySSLResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		name := strings.ToLower(strings.TrimSpace(item.Domain))
		if name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}
