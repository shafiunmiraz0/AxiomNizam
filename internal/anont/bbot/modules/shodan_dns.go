package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewShodanDNS creates the Shodan DNS passive subdomain module.
func NewShodanDNS() *passiveEnumerator {
	return newPassiveEnumerator("shodan_dns",
		[]string{"safe", "subdomain-enum", "passive"}, "shodan", shodanDNSFetch)
}

type shodanDomainResponse struct {
	Subdomains []string `json:"subdomains"`
}

func shodanDNSFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["shodan"]
	if key == "" {
		return nil, nil
	}
	var out []string
	for page := 1; page <= 10; page++ {
		endpoint := "https://api.shodan.io/dns/domain/" + url.PathEscape(domain) +
			"?key=" + url.QueryEscape(key) + "&page=" + itoa(page)
		body, status, err := apiGet(ctx, m, endpoint, nil, 8<<20)
		if err != nil || status != 200 {
			break
		}
		var parsed shodanDomainResponse
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Subdomains) == 0 {
			break
		}
		for _, sub := range parsed.Subdomains {
			if sub != "" {
				out = append(out, sub+"."+domain)
			}
		}
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
