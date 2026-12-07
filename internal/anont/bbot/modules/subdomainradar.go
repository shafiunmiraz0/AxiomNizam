package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// SubdomainRadar queries SubDomainRadar.io's asynchronous enumeration API.
// Port of bbot/modules/subdomainradar.py.
type SubdomainRadar struct {
	module.Info
	mu          sync.Mutex
	queried     map[string]struct{}
	enumerators []string
	loaded      bool
}

// NewSubdomainRadar creates the subdomainradar module.
func NewSubdomainRadar() *SubdomainRadar {
	return &SubdomainRadar{
		Info: module.Info{
			Name_:                  "subdomainradar",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"safe", "subdomain-enum", "passive"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		queried: make(map[string]struct{}),
	}
}

const (
	subdomainRadarBaseURL  = "https://api.subdomainradar.io"
	subdomainRadarGroup    = "fast"
	subdomainRadarTimeout  = 120 * time.Second
	subdomainRadarPollWait = 3 * time.Second
)

type subdomainRadarGroups []struct {
	Name        string `json:"name"`
	Enumerators []struct {
		DisplayName string `json:"display_name"`
	} `json:"enumerators"`
}

type subdomainRadarTask struct {
	Status     string `json:"status"`
	Subdomains []struct {
		Subdomain string `json:"subdomain"`
	} `json:"subdomains"`
}

// Handle starts one enumeration task and polls it to completion.
func (m *SubdomainRadar) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	key := m.RT.Config().APIKeys["subdomainradar"]
	if key == "" {
		return nil, nil
	}
	if ev.Type != event.DNSName {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || util.IsIP(host) {
		return nil, nil
	}
	domain := util.ParentDomain(host)
	m.mu.Lock()
	if _, ok := m.queried[domain]; ok {
		m.mu.Unlock()
		return nil, nil
	}
	m.queried[domain] = struct{}{}
	m.mu.Unlock()

	headers := map[string]string{"Authorization": "Bearer " + key}
	enumerators, ok := m.loadEnumerators(ctx, headers)
	if !ok || len(enumerators) == 0 {
		return nil, nil
	}
	payload, _ := json.Marshal(map[string]any{"domains": []string{domain}, "enumerators": enumerators})
	body, status, _, err := apiRequest(ctx, &m.Info, "POST", subdomainRadarBaseURL+"/enumerate",
		headers, payload, 4<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	var started struct {
		Tasks map[string]string `json:"tasks"`
	}
	if err := json.Unmarshal(body, &started); err != nil {
		return nil, nil
	}
	taskID := started.Tasks[domain]
	if taskID == "" {
		return nil, nil
	}

	deadline := time.Now().Add(subdomainRadarTimeout)
	var names []string
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(subdomainRadarPollWait):
		}
		body, status, _, err := apiRequest(ctx, &m.Info, "GET",
			subdomainRadarBaseURL+"/tasks/"+url.PathEscape(taskID), headers, nil, 16<<20)
		if err != nil || status != 200 {
			continue
		}
		var task subdomainRadarTask
		if err := json.Unmarshal(body, &task); err != nil {
			continue
		}
		if strings.EqualFold(task.Status, "completed") {
			for _, item := range task.Subdomains {
				if item.Subdomain != "" {
					names = append(names, item.Subdomain)
				}
			}
			break
		}
	}
	names = filterEnumNames(names, domain, 0, 5000)
	return subdomainEvents(&m.Info, ev, domain, names, "subdomainradar"), nil
}

func (m *SubdomainRadar) loadEnumerators(ctx context.Context, headers map[string]string) ([]string, bool) {
	m.mu.Lock()
	if m.loaded {
		out := append([]string(nil), m.enumerators...)
		m.mu.Unlock()
		return out, true
	}
	m.mu.Unlock()

	body, status, _, err := apiRequest(ctx, &m.Info, "GET",
		subdomainRadarBaseURL+"/enumerators/groups", headers, nil, 4<<20)
	if err != nil || status != 200 {
		return nil, false
	}
	var groups subdomainRadarGroups
	if err := json.Unmarshal(body, &groups); err != nil {
		return nil, false
	}
	var enumerators []string
	for _, group := range groups {
		if strings.ToLower(strings.TrimSpace(group.Name)) != subdomainRadarGroup {
			continue
		}
		for _, enum := range group.Enumerators {
			if enum.DisplayName != "" {
				enumerators = append(enumerators, enum.DisplayName)
			}
		}
	}
	if len(enumerators) == 0 {
		return nil, false
	}
	m.mu.Lock()
	m.enumerators = enumerators
	m.loaded = true
	m.mu.Unlock()
	return enumerators, true
}
