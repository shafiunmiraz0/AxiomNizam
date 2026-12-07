package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

const graphQLIntrospectionQuery = `query IntrospectionQuery { __schema { queryType { name } mutationType { name } types { name kind description } } }`

// GraphQLIntrospection probes common GraphQL endpoints for an exposed schema.
// Port of bbot/modules/graphql_introspection.py.
type GraphQLIntrospection struct {
	module.Info
	mu   sync.Mutex
	seen map[string]struct{}
}

// NewGraphQLIntrospection creates the graphql_introspection module.
func NewGraphQLIntrospection() *GraphQLIntrospection {
	return &GraphQLIntrospection{
		Info: module.Info{
			Name_:                  "graphql_introspection",
			WatchedEvents:          []event.Type{event.URL},
			ProducedEvents:         []event.Type{event.Finding},
			Flags_:                 []string{"safe", "active", "web"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 1,
			Priority_:              4,
		},
		seen: make(map[string]struct{}),
	}
}

// Handle probes /, /graphql and /v1/graphql once per base URL.
func (m *GraphQLIntrospection) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil
	}
	base := u.Scheme + "://" + u.Host
	m.mu.Lock()
	if _, ok := m.seen[base]; ok {
		m.mu.Unlock()
		return nil, nil
	}
	m.seen[base] = struct{}{}
	m.mu.Unlock()

	payload := mustJSON(map[string]any{"query": graphQLIntrospectionQuery})
	for _, suffix := range []string{"/", "/graphql", "/v1/graphql"} {
		endpoint := strings.TrimSuffix(base, "/") + suffix
		body, status, _, err := apiRequest(ctx, &m.Info, "POST", endpoint,
			map[string]string{"Content-Type": "application/json"}, payload, 8<<20)
		if err != nil || status != 200 {
			continue
		}
		var parsed struct {
			Data struct {
				Schema struct {
					Types []map[string]any `json:"types"`
				} `json:"__schema"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Data.Schema.Types) == 0 {
			continue
		}
		child, err := m.NewJSON(event.Finding, map[string]any{
			"name":        "GraphQL Schema",
			"url":         endpoint,
			"description": "GraphQL introspection is enabled at " + endpoint,
			"severity":    "INFO",
			"confidence":  "CONFIRMED",
		}, ev)
		if err != nil {
			continue
		}
		child.AddTag("graphql")
		return []*event.Event{child}, nil
	}
	return nil, nil
}
