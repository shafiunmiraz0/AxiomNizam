package modules

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var (
	fullURLRe   = regexp.MustCompile(`(?i)https?://[^\s"'<>()\[\]{}|\\^` + "`" + `]+`)
	emailRe     = regexp.MustCompile(`(?i)[a-z0-9._%+\-']+@[a-z0-9.\-]+\.[a-z]{2,63}`)
	attrURLRe   = regexp.MustCompile(`(?i)(?:href|src|action)\s*=\s*["']([^"'#]+)["']`)
	loginUserRe = regexp.MustCompile(`(?i)<input[^>]+name=["']?(user|login|email)`)
	loginPassRe = regexp.MustCompile(`(?i)<input[^>]+(?:type=["']?password|name=["']?passw)`)
)

// Excavate extracts URLs, hostnames, and emails from response bodies, headers,
// and other text-bearing events. It is the Go port of
// bbot/modules/internal/excavate.py (regex rules only; YARA is out of scope).
type Excavate struct {
	module.Info
}

// NewExcavate creates the extraction module.
func NewExcavate() *Excavate {
	return &Excavate{Info: module.Info{
		Name_:                  "excavate",
		WatchedEvents:          []event.Type{event.HTTPResponse, event.RawText},
		ProducedEvents:         []event.Type{event.URLUnverified, event.DNSName, event.EmailAddress, event.Finding},
		Flags_:                 []string{"safe", "passive"},
		ScopeDistanceModifier_: 1,
		Priority_:              5,
	}}
}

// Handle extracts children from text.
func (m *Excavate) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	var text, baseURL string
	switch ev.Type {
	case event.HTTPResponse:
		baseURL = ev.URL()
		text = ev.Body
		if text == "" {
			if body, ok := ev.DataJSON["body"].(string); ok {
				text = body
			}
		}
		contentType := ""
		if ct, ok := ev.DataJSON["content_type"].(string); ok {
			contentType = strings.ToLower(ct)
		}
		if strings.Contains(contentType, "application/pdf") {
			return nil, nil
		}
		if len(ev.Headers) > 0 {
			var b strings.Builder
			for k, values := range ev.Headers {
				for _, v := range values {
					b.WriteString(k)
					b.WriteString(": ")
					b.WriteString(v)
					b.WriteString("\n")
				}
			}
			text += "\n" + b.String()
		}
	case event.RawText:
		text = ev.Data
	default:
		return nil, nil
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	if len(text) > 2*1024*1024 {
		text = text[:2*1024*1024]
	}

	var out []*event.Event
	emit := func(data string, typ event.Type, tags ...string) {
		child, err := m.New(data, typ, ev)
		if err != nil {
			return
		}
		child.AddTags(tags...)
		out = append(out, child)
	}

	// Login page and directory listing heuristics.
	lower := strings.ToLower(text)
	if loginUserRe.MatchString(lower) && loginPassRe.MatchString(lower) {
		ev.AddTag("login-page")
	}
	if strings.Contains(lower, "<title>index of /") || strings.Contains(lower, "directory listing for") || strings.Contains(lower, "[to parent directory]") {
		finding, err := m.NewJSON(event.Finding, map[string]any{
			"name":        "Directory Listing",
			"description": "Directory listing exposed at " + baseURL,
			"severity":    "INFO",
			"confidence":  "CONFIRMED",
			"host":        ev.Host,
			"url":         baseURL,
		}, ev)
		if err == nil {
			out = append(out, finding)
		}
	}

	seenURL := make(map[string]bool)
	seenHost := make(map[string]bool)
	seenEmail := make(map[string]bool)
	linkLimit := cfg.SpiderLinksPerPage
	if linkLimit < 1 {
		linkLimit = 25
	}
	links := 0

	addURL := func(raw string, spider bool) {
		raw = strings.TrimRight(raw, ".,;:!?)]}\"'")
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		normalized, err := util.NormalizeURL(raw)
		if err != nil {
			return
		}
		canonical := normalized.String()
		if seenURL[canonical] || util.IsBlacklistedExtension(canonical) {
			return
		}
		if util.IsSpecialExtension(canonical) {
			return
		}
		if links >= linkLimit {
			return
		}
		links++
		seenURL[canonical] = true
		tags := []string{}
		if spider {
			tags = append(tags, "spider-danger")
		}
		child, err := m.New(canonical, event.URLUnverified, ev)
		if err != nil {
			return
		}
		child.AddTags(tags...)
		if spider {
			child.SpiderDistance = ev.SpiderDistance + 1
			if cfg.SpiderDistance == 0 || child.SpiderDistance > cfg.SpiderDistance {
				child.AddTag("spider-max")
			}
		}
		out = append(out, child)
	}

	// Full URLs.
	for _, raw := range fullURLRe.FindAllString(text, -1) {
		addURL(raw, true)
	}

	// Relative links from HTML attributes.
	if baseURL != "" {
		base, err := url.Parse(baseURL)
		if err == nil {
			for _, match := range attrURLRe.FindAllStringSubmatch(text, -1) {
				if len(match) < 2 {
					continue
				}
				ref := strings.TrimSpace(match[1])
				if ref == "" || strings.HasPrefix(ref, "#") {
					continue
				}
				lowerRef := strings.ToLower(ref)
				if strings.HasPrefix(lowerRef, "javascript:") || strings.HasPrefix(lowerRef, "mailto:") ||
					strings.HasPrefix(lowerRef, "tel:") || strings.HasPrefix(lowerRef, "data:") ||
					strings.HasPrefix(lowerRef, "about:") {
					continue
				}
				resolved, err := base.Parse(ref)
				if err != nil || resolved.Host == "" {
					continue
				}
				addURL(resolved.String(), true)
			}
		}
	}

	// Emails.
	for _, raw := range emailRe.FindAllString(text, -1) {
		email := strings.ToLower(strings.TrimRight(raw, ".,;:"))
		if seenEmail[email] || !util.IsEmail(email) {
			continue
		}
		seenEmail[email] = true
		emit(email, event.EmailAddress, "excavate")
	}

	// Hostnames. Only keep names that fall inside the scan scope; this is the
	// equivalent of BBOT's dns_yara_rules.
	for _, host := range util.ExtractHostnames(text) {
		if seenHost[host] {
			continue
		}
		seenHost[host] = true
		if host == ev.Host || !m.RT.InScope(host) {
			continue
		}
		emit(host, event.DNSName, "excavate")
	}

	return out, nil
}
