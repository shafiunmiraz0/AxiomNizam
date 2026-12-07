package modules

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewCensysDNS creates the Censys certificate-search passive subdomain module.
// The configured key must use the "id:secret" form expected by Censys.
func NewCensysDNS() *passiveEnumerator {
	return newPassiveEnumerator("censys_dns",
		[]string{"safe", "subdomain-enum", "passive"}, "censys", censysDNSFetch)
}

type censysSearchResult struct {
	Status string `json:"status"`
	Result struct {
		Hits []struct {
			Names []string `json:"names"`
		} `json:"hits"`
		Links struct {
			Next string `json:"next"`
		} `json:"links"`
	} `json:"result"`
}

func censysDNSFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["censys"]
	if key == "" {
		return nil, nil
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(key))
	endpoint := "https://search.censys.io/api/v2/certificates/search"
	var out []string
	cursor := ""
	for page := 0; page < 5; page++ {
		payload := map[string]any{"q": "names: " + domain, "per_page": 100}
		if cursor != "" {
			payload["cursor"] = cursor
		}
		body, status, _, err := apiRequest(ctx, m, "POST", endpoint,
			map[string]string{"Authorization": auth}, mustJSON(payload), 16<<20)
		if err != nil || status < 200 || status >= 400 {
			break
		}
		var parsed censysSearchResult
		if err := json.Unmarshal(body, &parsed); err != nil {
			break
		}
		if parsed.Status != "ok" || len(parsed.Result.Hits) == 0 {
			break
		}
		for _, hit := range parsed.Result.Hits {
			out = append(out, hit.Names...)
		}
		cursor = parsed.Result.Links.Next
		if cursor == "" {
			break
		}
	}
	return out, nil
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
