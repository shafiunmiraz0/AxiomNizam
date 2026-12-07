package modules

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// apiRequest performs one HTTP request against a passive data source using the
// scan's shared client, user agent, and timeout. maxBytes caps the response
// body; a non-positive value falls back to 8 MiB.
func apiRequest(ctx context.Context, m *module.Info, method, endpoint string, headers map[string]string, body []byte, maxBytes int64) ([]byte, int, http.Header, error) {
	cfg := m.RT.Config()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("User-Agent", userAgent(cfg))
	req.Header.Set("Accept", "application/json, */*")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	resp, err := buildScanClient(cfg).Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, resp.StatusCode, resp.Header, err
	}
	return data, resp.StatusCode, resp.Header, nil
}

// passiveFetcher returns raw subdomain names for a registrable domain. The
// shared passiveEnumerator handles deduplication, scope checks, filtering, and
// event creation so each source only has to implement its API call.
type passiveFetcher func(ctx context.Context, m *module.Info, domain string) ([]string, error)

// passiveEnumerator is the Go equivalent of bbot's subdomain_enum template.
type passiveEnumerator struct {
	module.Info
	helper subdomainEnumHelper
	tag    string
	fetch  passiveFetcher
}

func newPassiveEnumerator(name string, flags []string, tag string, fetch passiveFetcher) *passiveEnumerator {
	return &passiveEnumerator{
		Info: module.Info{
			Name_:                  name,
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 flags,
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		helper: newSubdomainEnumHelper(),
		tag:    tag,
		fetch:  fetch,
	}
}

func (m *passiveEnumerator) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.DNSName {
		return nil, nil
	}
	domain, ok := m.helper.query(ev)
	if !ok {
		return nil, nil
	}
	names, err := m.fetch(ctx, &m.Info, domain)
	if err != nil {
		return nil, nil
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, m.tag), nil
}

// hostnamesFromBody extracts hostnames from a free-form API response. Several
// passive sources embed the result hostnames inside a JSON envelope whose
// shape is not worth modeling exactly.
func hostnamesFromBody(body []byte) []string {
	return util.ExtractHostnames(string(body))
}
