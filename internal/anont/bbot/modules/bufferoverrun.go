package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// NewBufferOverrun creates the BufferOverrun TLS passive subdomain module.
func NewBufferOverrun() *passiveEnumerator {
	return newPassiveEnumerator("bufferoverrun",
		[]string{"safe", "subdomain-enum", "passive"}, "bufferoverrun", bufferOverrunFetch)
}

type bufferOverrunResponse struct {
	Results []string `json:"Results"`
}

func bufferOverrunFetch(ctx context.Context, m *module.Info, domain string) ([]string, error) {
	key := m.RT.Config().APIKeys["bufferoverrun"]
	if key == "" {
		return nil, nil
	}
	endpoint := "https://tls.bufferover.run/dns?q=." + url.QueryEscape(domain)
	body, status, err := apiGet(ctx, m, endpoint, map[string]string{"x-api-key": key}, 32<<20)
	if err != nil || status != 200 {
		return nil, err
	}
	var parsed bufferOverrunResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	var out []string
	for _, result := range parsed.Results {
		parts := strings.Split(result, ",")
		if len(parts) <= 4 {
			continue
		}
		name := strings.TrimSpace(parts[4])
		if name != "" && strings.HasSuffix(name, "."+domain) {
			out = append(out, name)
		}
	}
	return out, nil
}
