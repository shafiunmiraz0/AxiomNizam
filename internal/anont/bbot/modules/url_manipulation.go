package modules

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var urlManipulationExtensions = []string{
	".css", ".js", ".xls", ".png", ".jpg", ".swf", ".xml", ".pdf", ".gif",
}

// URLManipulation probes extension-based routing quirks. It is a simplified
// port of bbot/modules/url_manipulation.py: it compares the baseline response
// against responses to URLs with extra extension-valued query parameters.
type URLManipulation struct{ module.Info }

// NewURLManipulation creates the url_manipulation module.
func NewURLManipulation() *URLManipulation {
	return &URLManipulation{Info: module.Info{
		Name_:                  "url_manipulation",
		WatchedEvents:          []event.Type{event.URL},
		ProducedEvents:         []event.Type{event.Finding},
		Flags_:                 []string{"active", "loud", "web-heavy"},
		InScopeOnly_:           true,
		ScopeDistanceModifier_: 1,
		Priority_:              5,
	}}
}

// Handle compares the baseline URL body against extension-manipulated URLs.
func (m *URLManipulation) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	if !ev.HasTag("status-200") && !ev.HasTag("status-301") && !ev.HasTag("status-302") {
		return nil, nil
	}
	baseline, baseStatus, _, err := apiRequest(ctx, &m.Info, "GET", raw, nil, nil, 4<<20)
	if err != nil || baseStatus < 200 || baseStatus >= 400 {
		return nil, nil
	}
	rand := util.RandomString(8)
	baseBody := string(baseline)
	for _, ext := range urlManipulationExtensions {
		probeURL := raw
		sep := "?"
		if strings.Contains(probeURL, "?") {
			sep = "&"
		}
		probeURL += sep + url.QueryEscape(rand) + "=" + url.QueryEscape(ext)
		body, status, _, err := apiRequest(ctx, &m.Info, "GET", probeURL, nil, nil, 4<<20)
		if err != nil || status < 200 || status >= 300 {
			continue
		}
		text := string(body)
		if strings.Contains(text, rand) {
			continue
		}
		if len(text) == len(baseBody) && text == baseBody {
			continue
		}
		description := fmt.Sprintf("URL Manipulation: [body] Sig: [Modified URL: %s]", probeURL)
		child, err := m.NewJSON(event.Finding, map[string]any{
			"description": description,
			"host":        ev.Host,
			"url":         raw,
			"name":        "URL Manipulation",
			"severity":    "INFO",
			"confidence":  "LOW",
		}, ev)
		if err != nil {
			continue
		}
		child.AddTag("url-manipulation")
		return []*event.Event{child}, nil
	}
	return nil, nil
}
