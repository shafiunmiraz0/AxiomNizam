package modules

import (
	"context"
	"encoding/json"
	"net/url"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewTrickest creates the Trickest passive subdomain module.
func NewTrickest() *passiveEnumerator {
	return newPassiveEnumerator("trickest",
		[]string{"safe", "affiliates", "subdomain-enum", "passive"}, "trickest", trickestFetch)
}

const (
	trickestBaseURL   = "https://api.trickest.io/solutions/v1/public/solution/a7cba1f1-df07-4a5c-876a-953f178996be"
	trickestDatasetID = "a0a49ca9-03bb-45e0-aa9a-ad59082ebdfc"
)

type trickestResponse struct {
	Results []struct {
		Hostname string `json:"hostname"`
	} `json:"results"`
}

func trickestFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["trickest"]
	if key == "" {
		return nil, nil
	}
	headers := map[string]string{"Authorization": "Token " + key}
	var out []string
	for offset := 0; offset < 1000; offset += 50 {
		endpoint := trickestBaseURL + "/view?q=hostname%20~%20%22." + url.QueryEscape(domain) + "%22" +
			"&dataset_id=" + trickestDatasetID +
			"&limit=50&offset=" + itoa(offset) + "&select=hostname&orderby=hostname"
		body, status, err := apiGet(ctx, m, endpoint, headers, 16<<20)
		if err != nil || status != 200 {
			break
		}
		var parsed trickestResponse
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Results) == 0 {
			break
		}
		for _, item := range parsed.Results {
			if item.Hostname != "" {
				out = append(out, item.Hostname)
			}
		}
		if len(parsed.Results) < 50 {
			break
		}
	}
	return out, nil
}
