package systemaudit

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Policy is a Kubernetes-style audit policy document.
//
// Example:
//
//	apiVersion: audit.k8s.io/v1
//	kind: Policy
//	rules:
//	  - level: Request
//	    nonResourceURLs:
//	      - /auth/*
//	    omitStages:
//	      - RequestReceived
//	  - level: Metadata
//	    omitStages:
//	      - RequestReceived
type Policy struct {
	APIVersion string       `json:"apiVersion,omitempty" yaml:"apiVersion,omitempty"`
	Kind       string       `json:"kind,omitempty" yaml:"kind,omitempty"`
	Rules      []PolicyRule `json:"rules" yaml:"rules"`
}

// PolicyRule matches requests and selects an audit level.
type PolicyRule struct {
	Level Level `json:"level" yaml:"level"`

	// Users matches usernames. "*" matches all users.
	Users []string `json:"users,omitempty" yaml:"users,omitempty"`
	// UserGroups matches any of the user's groups. "*" matches all groups.
	UserGroups []string `json:"userGroups,omitempty" yaml:"userGroups,omitempty"`
	// Verbs matches Kubernetes-style verbs. "*" matches all verbs.
	Verbs []string `json:"verbs,omitempty" yaml:"verbs,omitempty"`
	// Resources matches resource references.
	Resources []GroupResources `json:"resources,omitempty" yaml:"resources,omitempty"`
	// Namespaces matches the target namespace. "*" matches all namespaces.
	Namespaces []string `json:"namespaces,omitempty" yaml:"namespaces,omitempty"`
	// NonResourceURLs matches request paths. Only a trailing "*" wildcard is
	// supported, matching Kubernetes audit policy semantics.
	NonResourceURLs []string `json:"nonResourceURLs,omitempty" yaml:"nonResourceURLs,omitempty"`
	// OmitStages suppresses events emitted at the listed lifecycle stages.
	OmitStages []Stage `json:"omitStages,omitempty" yaml:"omitStages,omitempty"`
}

// GroupResources restricts a rule to an API group and resource set.
type GroupResources struct {
	Group         string   `json:"group,omitempty" yaml:"group,omitempty"`
	Resources     []string `json:"resources,omitempty" yaml:"resources,omitempty"`
	ResourceNames []string `json:"resourceNames,omitempty" yaml:"resourceNames,omitempty"`
}

// DefaultPolicy returns the built-in policy used when no policy file is
// configured. Sensitive endpoints are logged at Request level (with redacted
// bodies) while everything else uses the configured baseline level.
func DefaultPolicy(baseline Level) *Policy {
	if baseline == LevelNone {
		return &Policy{Rules: []PolicyRule{{Level: LevelNone}}}
	}

	sensitiveLevel := baseline
	if levelRank(sensitiveLevel) < levelRank(LevelRequest) {
		sensitiveLevel = LevelRequest
	}

	return &Policy{
		APIVersion: EventAPIVersion,
		Kind:       "Policy",
		Rules: []PolicyRule{
			{
				Level: sensitiveLevel,
				NonResourceURLs: []string{
					"/auth/*",
					"/api/v1/audit/*",
					"/api/v1/iam/*",
					"/api/v1/encryption/*",
					"/api/v1/gatekeeper/*",
					"/api/v1/mfa/*",
					"/api/v1/secrets/*",
					"/api/v1/system/*",
				},
				OmitStages: []Stage{StageRequestReceived},
			},
			{
				Level:      baseline,
				OmitStages: []Stage{StageRequestReceived},
			},
		},
	}
}

// LoadPolicy reads and validates a YAML or JSON policy file.
func LoadPolicy(path string) (*Policy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read audit policy: %w", err)
	}

	var p Policy
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parse audit policy: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks that every rule has a valid audit level and stage.
func (p *Policy) Validate() error {
	if p == nil {
		return fmt.Errorf("audit policy is nil")
	}
	for i := range p.Rules {
		switch p.Rules[i].Level {
		case LevelNone, LevelMetadata, LevelRequest, LevelRequestResponse:
		default:
			return fmt.Errorf("audit policy rule %d: invalid level %q", i, p.Rules[i].Level)
		}
		for _, st := range p.Rules[i].OmitStages {
			switch st {
			case StageRequestReceived, StageResponseComplete, StagePanic:
			default:
				return fmt.Errorf("audit policy rule %d: invalid omitStage %q", i, st)
			}
		}
	}
	return nil
}

// Evaluate returns the level and whether the event's stage should be omitted
// based on the first matching rule. If no rule matches the event is dropped.
func (p *Policy) Evaluate(ev *Event) (Level, bool) {
	if p == nil || ev == nil {
		return LevelNone, false
	}
	for i := range p.Rules {
		rule := &p.Rules[i]
		if !rule.matches(ev) {
			continue
		}
		for _, omitted := range rule.OmitStages {
			if omitted == ev.Stage {
				return rule.Level, true
			}
		}
		return rule.Level, false
	}
	return LevelNone, false
}

// matches reports whether the rule applies to the event.
func (r *PolicyRule) matches(ev *Event) bool {
	if len(r.Verbs) > 0 && !matchString(r.Verbs, ev.Verb) {
		return false
	}
	if len(r.Users) > 0 && !matchString(r.Users, ev.User.Username) {
		return false
	}
	if len(r.UserGroups) > 0 && !matchAnyString(ev.User.Groups, r.UserGroups) {
		return false
	}

	if len(r.NonResourceURLs) > 0 && !matchNonResourceURL(r.NonResourceURLs, requestPath(ev.RequestURI)) {
		return false
	}

	if len(r.Resources) > 0 {
		if ev.ObjectRef == nil {
			return false
		}
		if !matchResources(r.Resources, ev.ObjectRef) {
			return false
		}
	}

	if len(r.Namespaces) > 0 {
		ns := ""
		if ev.ObjectRef != nil {
			ns = ev.ObjectRef.Namespace
		}
		if !matchString(r.Namespaces, ns) {
			return false
		}
	}

	return true
}

func requestPath(uri string) string {
	if i := strings.IndexByte(uri, '?'); i >= 0 {
		return uri[:i]
	}
	return uri
}

func matchString(patterns []string, value string) bool {
	for _, p := range patterns {
		if p == "*" || p == value {
			return true
		}
	}
	return false
}

func matchAnyString(values, patterns []string) bool {
	for _, v := range values {
		if matchString(patterns, v) {
			return true
		}
	}
	return false
}

func matchNonResourceURL(patterns []string, path string) bool {
	for _, p := range patterns {
		if strings.HasSuffix(p, "*") {
			if strings.HasPrefix(path, strings.TrimSuffix(p, "*")) {
				return true
			}
			continue
		}
		if p == path {
			return true
		}
	}
	return false
}

func matchResources(groups []GroupResources, ref *ObjectReference) bool {
	for _, gr := range groups {
		if gr.Group != "" && gr.Group != "*" && gr.Group != ref.APIGroup {
			continue
		}
		if len(gr.Resources) > 0 && !matchString(gr.Resources, ref.Resource) {
			continue
		}
		if len(gr.ResourceNames) > 0 && !matchString(gr.ResourceNames, ref.Name) {
			continue
		}
		return true
	}
	return false
}
