package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewVirusTotal creates the VirusTotal passive subdomain module.
func NewVirusTotal() *passiveEnumerator {
	return newPassiveEnumerator("virustotal",
		[]string{"safe", "subdomain-enum", "passive"}, "virustotal", virusTotalFetch)
}

type virusTotalPage struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
	Links struct {
		Next string `json:"next"`
	} `json:"links"`
}

func virusTotalFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["virustotal"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://www.virustotal.com/api/v3/domains/" + url.PathEscape(domain) + "/subdomains?limit=40"
	headers := map[string]string{"x-apikey": key}
	var out []string
	for page := 0; page < 10 && endpoint != ""; page++ {
		body, status, err := apiGet(ctx, m, endpoint, headers, 8<<20)
		if err != nil || status != 200 {
			break
		}
		var parsed virusTotalPage
		if err := json.Unmarshal(body, &parsed); err != nil {
			break
		}
		for _, item := range parsed.Data {
			if name := strings.TrimSpace(item.ID); name != "" {
				out = append(out, name)
			}
		}
		next := strings.TrimSpace(parsed.Links.Next)
		if next == "" || next == endpoint {
			break
		}
		endpoint = next
	}
	return out, nil
}
