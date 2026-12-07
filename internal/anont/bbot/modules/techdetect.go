package modules

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var (
	wpGeneratorRe     = regexp.MustCompile(`(?i)<meta[^>]+name=["']generator["'][^>]+content=["']WordPress\s*([0-9.]+)?`)
	drupalGeneratorRe = regexp.MustCompile(`(?i)<meta[^>]+name=["']Generator["'][^>]+content=["']Drupal\s*([0-9.]+)?`)
)

// TechDetect fingerprints web technologies from HTTP responses. It is the
// native replacement for BBOT's fingerprintx/builtwith style modules.
type TechDetect struct {
	module.Info
	mu   sync.Mutex
	seen map[string]bool
}

// NewTechDetect creates the technology fingerprinting module.
func NewTechDetect() *TechDetect {
	return &TechDetect{
		Info: module.Info{
			Name_:                  "techdetect",
			WatchedEvents:          []event.Type{event.HTTPResponse},
			ProducedEvents:         []event.Type{event.Technology},
			Flags_:                 []string{"safe", "tech-detect", "web"},
			ScopeDistanceModifier_: 1,
			Priority_:              5,
		},
		seen: make(map[string]bool),
	}
}

// Handle fingerprints one response.
func (m *TechDetect) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.HTTPResponse {
		return nil, nil
	}
	url := ev.URL()
	header := ev.Headers
	body := ev.Body
	if body == "" && ev.DataJSON != nil {
		if s, ok := ev.DataJSON["body"].(string); ok {
			body = s
		}
	}
	if len(header) == 0 && ev.DataJSON != nil {
		if h, ok := ev.DataJSON["header"].(map[string][]string); ok {
			header = h
		}
	}
	lowerBody := strings.ToLower(body)
	if len(lowerBody) > 2<<20 {
		lowerBody = lowerBody[:2<<20]
	}

	type finding struct {
		name       string
		version    string
		categories []string
	}
	var found []finding
	add := func(name, version string, categories ...string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		found = append(found, finding{name: name, version: version, categories: categories})
	}

	get := func(key string) string {
		for k, values := range header {
			if strings.EqualFold(k, key) && len(values) > 0 {
				return strings.Join(values, ", ")
			}
		}
		return ""
	}

	if server := get("Server"); server != "" {
		name, version := splitProduct(server)
		switch {
		case strings.Contains(strings.ToLower(name), "nginx"):
			add("nginx", version, "web-server")
		case strings.Contains(strings.ToLower(name), "apache"):
			add("Apache", version, "web-server")
		case strings.Contains(strings.ToLower(name), "microsoft-iis"):
			add("IIS", version, "web-server")
		case strings.Contains(strings.ToLower(name), "litespeed"):
			add("LiteSpeed", version, "web-server")
		case strings.Contains(strings.ToLower(server), "cloudflare"):
			add("Cloudflare", "", "cdn")
		case strings.Contains(strings.ToLower(name), "openresty"):
			add("OpenResty", version, "web-server")
		case strings.Contains(strings.ToLower(name), "gunicorn"):
			add("Gunicorn", version, "web-server")
		case strings.Contains(strings.ToLower(name), "caddy"):
			add("Caddy", version, "web-server")
		default:
			add(name, version, "web-server")
		}
	}
	if powered := get("X-Powered-By"); powered != "" {
		name, version := splitProduct(powered)
		switch strings.ToLower(name) {
		case "php":
			add("PHP", version, "programming-language")
		case "asp.net":
			add("ASP.NET", version, "web-framework")
		case "express":
			add("Express", version, "web-framework")
		case "next.js":
			add("Next.js", version, "web-framework")
		default:
			add(name, version, "web-framework")
		}
	}
	if via := strings.ToLower(get("Via")); strings.Contains(via, "cloudfront") {
		add("Amazon CloudFront", "", "cdn")
	}
	if strings.Contains(strings.ToLower(get("X-Cache")), "cloudfront") {
		add("Amazon CloudFront", "", "cdn")
	}
	if get("CF-Ray") != "" {
		add("Cloudflare", "", "cdn")
	}
	if version := get("X-AspNet-Version"); version != "" {
		add("ASP.NET", version, "web-framework")
	}

	for _, cookie := range strings.Split(get("Set-Cookie"), ",") {
		lower := strings.ToLower(cookie)
		switch {
		case strings.Contains(lower, "phpsessid"):
			add("PHP", "", "programming-language")
		case strings.Contains(lower, "jsessionid"):
			add("Java", "", "programming-language")
		case strings.Contains(lower, "asp.net_sessionid"):
			add("ASP.NET", "", "web-framework")
		case strings.Contains(lower, "laravel_session"):
			add("Laravel", "", "web-framework")
		case strings.Contains(lower, "csrftoken"):
			add("Django", "", "web-framework")
		case strings.Contains(lower, "wordpress_"):
			add("WordPress", "", "cms")
		}
	}

	if m := wpGeneratorRe.FindStringSubmatch(body); len(m) > 0 {
		version := ""
		if len(m) > 1 {
			version = m[1]
		}
		add("WordPress", version, "cms")
	} else if strings.Contains(lowerBody, "wp-content/") || strings.Contains(lowerBody, "wp-includes/") {
		add("WordPress", "", "cms")
	}
	if m := drupalGeneratorRe.FindStringSubmatch(body); len(m) > 0 {
		version := ""
		if len(m) > 1 {
			version = m[1]
		}
		add("Drupal", version, "cms")
	} else if strings.Contains(lowerBody, "/sites/default/files/") || strings.Contains(lowerBody, "drupal.settings") {
		add("Drupal", "", "cms")
	}
	if strings.Contains(lowerBody, "/media/system/js/") || strings.Contains(lowerBody, "com_content") {
		add("Joomla", "", "cms")
	}
	if strings.Contains(lowerBody, "__next_data__") {
		add("Next.js", "", "web-framework")
	}
	if strings.Contains(lowerBody, "__nuxt__") || strings.Contains(lowerBody, "id=\"__nuxt\"") {
		add("Nuxt.js", "", "web-framework")
	}
	if strings.Contains(lowerBody, "ng-version=") || strings.Contains(lowerBody, "ng-app=") {
		add("Angular", "", "web-framework")
	}
	if strings.Contains(lowerBody, "data-reactroot") || strings.Contains(lowerBody, "react-dom") {
		add("React", "", "web-framework")
	}
	if strings.Contains(lowerBody, "jquery") && strings.Contains(lowerBody, ".js") {
		add("jQuery", "", "javascript-library")
	}
	if strings.Contains(lowerBody, "bootstrap.min.css") || strings.Contains(lowerBody, "bootstrap.css") {
		add("Bootstrap", "", "ui-framework")
	}
	if strings.Contains(lowerBody, "/cdn.shopify.com/") || strings.Contains(lowerBody, "shopify.theme") {
		add("Shopify", "", "ecommerce")
	}
	if strings.Contains(lowerBody, "magento") && (strings.Contains(lowerBody, "/static/") || strings.Contains(lowerBody, "/skin/")) {
		add("Magento", "", "ecommerce")
	}
	if strings.Contains(lowerBody, "cdn.jsdelivr.net") {
		add("jsDelivr", "", "cdn")
	}
	if strings.Contains(lowerBody, "googletagmanager.com") || strings.Contains(lowerBody, "gtag(") {
		add("Google Tag Manager", "", "analytics")
	}
	if strings.Contains(lowerBody, "google-analytics.com/analytics.js") || strings.Contains(lowerBody, "gtag/js?id=ua-") {
		add("Google Analytics", "", "analytics")
	}
	if strings.Contains(lowerBody, "connect.facebook.net") || strings.Contains(lowerBody, "fbq(") {
		add("Facebook Pixel", "", "analytics")
	}
	if strings.Contains(lowerBody, "hubspot") {
		add("HubSpot", "", "marketing")
	}
	if favicon := get("X-Generator"); favicon != "" {
		name, version := splitProduct(favicon)
		add(name, version, "generator")
	}

	var out []*event.Event
	for _, f := range found {
		key := util.MakeNetloc(ev.Host, ev.Port) + "|" + strings.ToLower(f.name)
		m.mu.Lock()
		if m.seen[key] {
			m.mu.Unlock()
			continue
		}
		m.seen[key] = true
		m.mu.Unlock()

		data := map[string]any{
			"technology": f.name,
			"host":       ev.Host,
			"url":        url,
			"categories": f.categories,
		}
		if f.version != "" {
			data["version"] = f.version
		}
		child, err := m.NewJSON(event.Technology, data, ev)
		if err != nil {
			continue
		}
		child.AddTag("tech-" + strings.ToLower(strings.ReplaceAll(f.name, " ", "-")))
		out = append(out, child)
	}
	return out, nil
}

func splitProduct(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, '/'); idx > 0 {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(strings.SplitN(raw[idx+1:], " ", 2)[0])
	}
	return raw, ""
}
