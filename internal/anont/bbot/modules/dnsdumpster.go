package modules

import (
	"context"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewDNSDumpster creates the DNSDumpster passive subdomain module.
func NewDNSDumpster() *passiveEnumerator {
	return newPassiveEnumerator("dnsdumpster",
		[]string{"safe", "subdomain-enum", "passive"}, "dnsdumpster", dnsDumpsterFetch)
}

func dnsDumpsterFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["dnsdumpster"]
	if key == "" {
		return nil, nil
	}
	headers := map[string]string{"X-API-Key": key}
	var out []string
	for page := 1; page <= 10; page++ {
		endpoint := "https://api.dnsdumpster.com/domain/" + url.PathEscape(domain)
		if page > 1 {
			endpoint += "?page=" + itoa(page)
		}
		body, status, err := apiGet(ctx, m, endpoint, headers, 16<<20)
		if err != nil || status != 200 {
			break
		}
		out = append(out, hostnamesFromBody(body)...)
		if len(body) == 0 {
			break
		}
	}
	return out, nil
}
