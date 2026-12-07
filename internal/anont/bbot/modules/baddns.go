package modules

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// takeoverFingerprints maps a response fingerprint to the service it belongs
// to. These are the signatures BBOT's baddns module checks for with its
// bundled signature database; the native port keeps the highest-signal ones.
var takeoverFingerprints = []struct {
	Service     string
	Fingerprint string
	Severity    string
}{
	{"Amazon S3", "NoSuchBucket", "HIGH"},
	{"Amazon S3", "The specified bucket does not exist", "HIGH"},
	{"GitHub Pages", "There isn't a GitHub Pages site here", "HIGH"},
	{"Heroku", "No such app", "HIGH"},
	{"Shopify", "Sorry, this shop is currently unavailable", "MEDIUM"},
	{"Tumblr", "Whatever you were looking for doesn't currently exist at this address", "MEDIUM"},
	{"Unbounce", "The requested URL was not found on this server", "LOW"},
	{"Surge.sh", "project not found", "HIGH"},
	{"Bitbucket", "Repository not found", "MEDIUM"},
	{"Fastly", "Fastly error: unknown domain", "MEDIUM"},
	{"Pantheon", "The gods are wise, but do not know of the site which you seek", "MEDIUM"},
	{"WordPress", "Do you want to register", "LOW"},
}

// takeoverCNAMEs are CNAME targets that belong to services with a history of
// subdomain takeover when the target is no longer claimed.
var takeoverCNAMEs = []string{
	"amazonaws.com", "cloudfront.net", "github.io", "herokuapp.com",
	"azurewebsites.net", "cloudapp.azure.com", "trafficmanager.net",
	"fastly.net", "bitbucket.io", "netlify.app", "vercel.app",
	"surge.sh", "pantheonsite.io", "readthedocs.io", "ghost.io",
	"myshopify.com", "wpengine.com", "zendesk.com", "statuspage.io",
}

// BadDNS detects subdomain takeover candidates through dangling CNAMEs and
// service error fingerprints.
type BadDNS struct {
	module.Info
	mu      sync.Mutex
	checked map[string]bool
}

// NewBadDNS creates the takeover detection module.
func NewBadDNS() *BadDNS {
	return &BadDNS{
		Info: module.Info{
			Name_:                  "baddns",
			WatchedEvents:          []event.Type{event.DNSName, event.DNSNameUnresolved},
			ProducedEvents:         []event.Type{event.Finding},
			Flags_:                 []string{"safe", "active", "web", "baddns", "cloud-enum", "subdomain-hijack"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              4,
		},
		checked: make(map[string]bool),
	}
}

// Handle checks one host for takeover indicators.
func (m *BadDNS) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || util.IsIP(host) {
		return nil, nil
	}
	m.mu.Lock()
	if m.checked[host] {
		m.mu.Unlock()
		return nil, nil
	}
	m.checked[host] = true
	m.mu.Unlock()

	var out []*event.Event
	emit := func(name, description, severity, confidence string, extra map[string]any) {
		data := map[string]any{
			"name":        name,
			"description": description,
			"severity":    severity,
			"confidence":  confidence,
			"host":        host,
			"url":         "https://" + host + "/",
		}
		for k, v := range extra {
			data[k] = v
		}
		finding, err := m.NewJSON(event.Finding, data, ev)
		if err != nil {
			return
		}
		finding.AddTag("baddns")
		out = append(out, finding)
	}

	resolver := net.DefaultResolver
	lookupCtx, cancel := context.WithTimeout(ctx, cfg.DNSTimeout)
	cname, err := resolver.LookupCNAME(lookupCtx, host)
	cancel()
	cname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cname)), ".")
	if err == nil && cname != "" && cname != host {
		for _, suffix := range takeoverCNAMEs {
			if !strings.HasSuffix(cname, suffix) {
				continue
			}
			probeCtx, probeCancel := context.WithTimeout(ctx, cfg.DNSTimeout)
			ips, lookupErr := resolver.LookupHost(probeCtx, cname)
			probeCancel()
			dangling := lookupErr != nil || len(ips) == 0
			severity := "MEDIUM"
			confidence := "POTENTIAL"
			if dangling {
				severity = "HIGH"
				confidence = "CONFIRMED"
			}
			emit("Dangling CNAME", "CNAME points to unclaimed "+suffix+" target ("+cname+")",
				severity, confidence, map[string]any{"cname": cname, "service": suffix})
			break
		}
	}

	// Service error fingerprinting is only meaningful for hosts that answer
	// HTTP; skip hosts that are unresolved or do not reply.
	if ev.Type == event.DNSName && !ev.HasTag("unresolved") {
		client := buildScanClient(cfg)
		for _, scheme := range []string{"https", "http"} {
			target := scheme + "://" + host + "/"
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			if reqErr != nil {
				continue
			}
			req.Header.Set("User-Agent", userAgent(cfg))
			resp, reqErr := client.Do(req)
			if reqErr != nil {
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
			_ = resp.Body.Close()
			text := string(body)
			matched := false
			for _, fp := range takeoverFingerprints {
				if strings.Contains(text, fp.Fingerprint) {
					emit("Subdomain Takeover", "Response matches the "+fp.Service+" takeover fingerprint",
						fp.Severity, "CONFIRMED", map[string]any{
							"service":     fp.Service,
							"fingerprint": fp.Fingerprint,
							"status_code": resp.StatusCode,
						})
					matched = true
					break
				}
			}
			if matched || resp.StatusCode < 400 {
				break
			}
		}
	}

	return out, nil
}
