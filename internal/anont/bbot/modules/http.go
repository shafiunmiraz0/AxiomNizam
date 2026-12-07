package modules

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// HTTP probes URLs and open ports, emitting URL and HTTP_RESPONSE events.
type HTTP struct {
	module.Info
	mu          sync.Mutex
	client      *http.Client
	seen        map[string]bool
	urlsPerHost map[string]int
}

// NewHTTP creates the HTTP module.
func NewHTTP() *HTTP {
	return &HTTP{
		Info: module.Info{
			Name_:                  "http",
			WatchedEvents:          []event.Type{event.OpenTCPPort, event.URL, event.URLUnverified},
			ProducedEvents:         []event.Type{event.URL, event.HTTPResponse},
			Flags_:                 []string{"active", "safe", "web", "social-enum", "subdomain-enum", "cloud-enum"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 2,
			Priority_:              2,
		},
		seen:        make(map[string]bool),
		urlsPerHost: make(map[string]int),
	}
}

// Handle probes one event.
func (m *HTTP) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	if ev.HasTag("wildcard") || ev.HasTag("unresolved") || ev.HasTag("spider-max") {
		return nil, nil
	}
	if ev.SpiderDistance > cfg.SpiderDistance && ev.HasTag("spider-danger") {
		return nil, nil
	}

	candidates := m.candidates(ev)
	if len(candidates) == 0 {
		return nil, nil
	}
	client := m.httpClient(cfg)

	var out []*event.Event
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return out, nil
		}
		if !m.markSeen(candidate) {
			continue
		}
		if !m.underHostLimit(candidate, cfg.SpiderMaxURLsPerHost) {
			continue
		}

		reqCtx, cancel := context.WithTimeout(ctx, cfg.HTTPTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, candidate, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", userAgent(cfg))
		req.Header.Set("Accept", "*/*")
		for k, v := range cfg.HTTPHeaders {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, cfg.HTTPMaxBody))
		_ = resp.Body.Close()
		cancel()

		finalURL := candidate
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		title := extractTitle(string(body))
		location := resp.Header.Get("Location")
		status := resp.StatusCode

		urlEvent, err := m.New(finalURL, event.URL, ev)
		if err != nil {
			continue
		}
		urlEvent.AddTag(fmt.Sprintf("status-%d", status))
		urlEvent.HTTPStatus = status
		urlEvent.HTTPTitle = title
		urlEvent.RedirectLocation = location
		if title != "" {
			urlEvent.DataJSON["http_title"] = title
		}
		if location != "" {
			urlEvent.DataJSON["redirect_location"] = location
		}
		out = append(out, urlEvent)

		data := map[string]any{
			"url":            finalURL,
			"host":           urlEvent.Host,
			"status_code":    status,
			"header":         map[string][]string(resp.Header),
			"body":           string(body),
			"content_length": len(body),
			"content_type":   resp.Header.Get("Content-Type"),
			"title":          title,
			"method":         http.MethodGet,
		}
		if location != "" {
			data["location"] = location
			data["redirect_location"] = location
		}
		cert := certInfo(resp)
		if cert != nil {
			data["cert_info"] = cert
		}
		responseEvent, err := m.NewJSON(event.HTTPResponse, data, urlEvent)
		if err == nil {
			responseEvent.Headers = resp.Header
			responseEvent.Body = string(body)
			responseEvent.CertInfo = cert
			responseEvent.HTTPStatus = status
			responseEvent.HTTPTitle = title
			responseEvent.RedirectLocation = location
			responseEvent.AddTags(urlEvent.TagList()...)
			out = append(out, responseEvent)
		}

		// Redirects are followed by the next scan stage (excavate), but emit
		// the target now so it isn't lost when the body is empty.
		if status >= 300 && status < 400 && location != "" {
			if redirect, err := util.NormalizeURL(resolveURL(finalURL, location)); err == nil {
				if child, err := m.New(redirect.String(), event.URLUnverified, ev); err == nil {
					child.AddTag("redirect")
					child.SpiderDistance = ev.SpiderDistance
					out = append(out, child)
				}
			}
		}

		// A successful plain-HTTP response makes the HTTPS probe redundant.
		if ev.Type == event.OpenTCPPort && strings.HasPrefix(candidate, "http://") && status >= 200 && status < 300 {
			break
		}
	}
	return out, nil
}

func (m *HTTP) candidates(ev *event.Event) []string {
	switch ev.Type {
	case event.OpenTCPPort:
		if ev.Host == "" || ev.Port <= 0 {
			return nil
		}
		netloc := util.MakeNetloc(ev.Host, ev.Port)
		switch ev.Port {
		case 443:
			return []string{"https://" + netloc + "/"}
		case 80:
			return []string{"http://" + netloc + "/"}
		default:
			return []string{"http://" + netloc + "/", "https://" + netloc + "/"}
		}
	case event.URL, event.URLUnverified:
		raw := ev.URL()
		if raw == "" {
			return nil
		}
		u, err := util.NormalizeURL(raw)
		if err != nil {
			return nil
		}
		return []string{u.String()}
	}
	return nil
}

func (m *HTTP) httpClient(cfg bbotconfig.Config) *http.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil {
		m.client = buildScanClient(cfg)
	}
	return m.client
}

func (m *HTTP) markSeen(raw string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[raw] {
		return false
	}
	m.seen[raw] = true
	return true
}

func (m *HTTP) underHostLimit(raw string, max int) bool {
	if max <= 0 {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	host := u.Hostname()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.urlsPerHost[host] >= max {
		return false
	}
	m.urlsPerHost[host]++
	return true
}

func userAgent(cfg bbotconfig.Config) string {
	ua := strings.TrimSpace(cfg.HTTPUserAgent)
	if ua == "" {
		ua = "Mozilla/5.0 (compatible; AxiomNizam-ANONT)"
	}
	return ua
}

func extractTitle(body string) string {
	match := titleRe.FindStringSubmatch(body)
	if len(match) < 2 {
		return ""
	}
	title := strings.Join(strings.Fields(match[1]), " ")
	if len(title) > 200 {
		title = title[:200]
	}
	return title
}

func resolveURL(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func certInfo(resp *http.Response) *event.CertInfo {
	if resp == nil || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return nil
	}
	cert := resp.TLS.PeerCertificates[0]
	info := &event.CertInfo{
		CommonName:   cert.Subject.CommonName,
		SANs:         append([]string(nil), cert.DNSNames...),
		Emails:       append([]string(nil), cert.EmailAddresses...),
		Issuer:       cert.Issuer.CommonName,
		NotAfter:     cert.NotAfter.UTC().Format(time.RFC3339),
		SerialNumber: cert.SerialNumber.String(),
	}
	return info
}
