package modules

import (
	"context"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

var aspnetTestDLLs = []string{
	"Telerik.Web.UI.dll",
	"Newtonsoft.Json.dll",
	"System.Net.Http.dll",
	"EntityFramework.dll",
	"AjaxControlToolkit.dll",
}

var aspnetTechniques = []string{
	"b/(S(X))in/###DLL###/(S(X))/",
	"(S(X))/b/(S(X))in/###DLL###",
}

// ASPNetBinExposure checks for CVE-2023-36899 / CVE-2023-36560 IIS bin
// directory DLL exposure. Port of bbot/modules/aspnet_bin_exposure.py.
type ASPNETBinExposure struct {
	module.Info
	mu   sync.Mutex
	seen map[string]struct{}
}

// NewASPNETBinExposure creates the aspnet_bin_exposure module.
func NewASPNETBinExposure() *ASPNETBinExposure {
	return &ASPNETBinExposure{
		Info: module.Info{
			Name_:                  "aspnet_bin_exposure",
			WatchedEvents:          []event.Type{event.URL},
			ProducedEvents:         []event.Type{event.Finding},
			Flags_:                 []string{"safe", "active", "web-heavy"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              4,
		},
		seen: make(map[string]struct{}),
	}
}

// Handle probes each technique once per normalized URL.
func (m *ASPNETBinExposure) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if !ev.HasTag("dir") {
		return nil, nil
	}
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	normalized := strings.ToLower(strings.TrimSuffix(raw, "/") + "/")
	m.mu.Lock()
	if _, ok := m.seen[normalized]; ok {
		m.mu.Unlock()
		return nil, nil
	}
	m.seen[normalized] = struct{}{}
	m.mu.Unlock()

	for _, technique := range aspnetTechniques {
		for _, dll := range aspnetTestDLLs {
			testURL := normalized + strings.ReplaceAll(technique, "###DLL###", dll)
			if m.isDLL(ctx, testURL) {
				confirmURL := normalized + strings.ReplaceAll(technique, "###DLL###", "oopsnotarealdll.dll")
				if m.isDLL(ctx, confirmURL) {
					continue
				}
				child, err := m.NewJSON(event.Finding, map[string]any{
					"name":        "IIS Bin Directory DLL Exposure",
					"severity":    "HIGH",
					"confidence":  "HIGH",
					"host":        ev.Host,
					"url":         normalized,
					"description": "IIS Bin Directory DLL Exposure. Detection Url: [" + testURL + "]",
				}, ev)
				if err != nil {
					continue
				}
				child.AddTag("aspnet")
				return []*event.Event{child}, nil
			}
		}
	}
	return nil, nil
}

func (m *ASPNETBinExposure) isDLL(ctx context.Context, raw string) bool {
	_, status, headers, err := apiRequest(ctx, &m.Info, "GET", raw, nil, nil, 1<<20)
	if err != nil || status != 200 || headers == nil {
		return false
	}
	return strings.Contains(strings.ToLower(headers.Get("Content-Type")), "application/x-msdownload")
}
