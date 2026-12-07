package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

const githubAPI = "https://api.github.com"

// GitHubOrg enumerates GitHub organizations, their repositories, and members.
// Port of bbot/modules/github_org.py. A token is optional; unauthenticated
// requests are rate-limited but still work.
type GitHubOrg struct{ module.Info }

// NewGitHubOrg creates the github_org module.
func NewGitHubOrg() *GitHubOrg {
	return &GitHubOrg{Info: module.Info{
		Name_:                  "github_org",
		WatchedEvents:          []event.Type{event.OrgStub, event.Social},
		ProducedEvents:         []event.Type{event.CodeRepository, event.Social},
		Flags_:                 []string{"safe", "passive", "subdomain-enum", "code-enum"},
		InScopeOnly_:           false,
		ScopeDistanceModifier_: 2,
		Priority_:              3,
	}}
}

func (m *GitHubOrg) headers() map[string]string {
	h := map[string]string{"Accept": "application/vnd.github+json"}
	if token := m.RT.Config().APIKeys["github"]; token != "" {
		h["Authorization"] = "token " + token
	}
	return h
}

type githubRepo struct {
	HTMLURL string `json:"html_url"`
}

type githubUser struct {
	Login string `json:"login"`
}

// Handle resolves an organization stub or a GitHub profile.
func (m *GitHubOrg) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	switch ev.Type {
	case event.OrgStub:
		return m.handleOrgStub(ctx, ev), nil
	case event.Social:
		if platform, _ := ev.DataJSON["platform"].(string); platform != "github" {
			return nil, nil
		}
		user, _ := ev.DataJSON["profile_name"].(string)
		return m.handleProfile(ctx, ev, user), nil
	}
	return nil, nil
}

func (m *GitHubOrg) handleOrgStub(ctx context.Context, ev *event.Event) []*event.Event {
	user := strings.TrimSpace(ev.Data)
	if user == "" {
		return nil
	}
	body, status, err := apiGet(ctx, &m.Info, githubAPI+"/orgs/"+url.PathEscape(user), m.headers(), 4<<20)
	if err != nil || status != 200 {
		return nil
	}
	_ = body
	child, err := m.NewJSON(event.Social, map[string]any{
		"platform":     "github",
		"profile_name": user,
		"url":          "https://github.com/" + user,
	}, ev)
	if err != nil {
		return nil
	}
	child.AddTag("github-org")
	return []*event.Event{child}
}

func (m *GitHubOrg) handleProfile(ctx context.Context, ev *event.Event, user string) []*event.Event {
	if user == "" {
		return nil
	}
	var out []*event.Event

	for _, repo := range m.list(ctx, githubAPI+"/orgs/"+url.PathEscape(user)+"/repos?per_page=100&page=", 10) {
		child, err := m.NewJSON(event.CodeRepository, map[string]any{"url": repo}, ev)
		if err != nil {
			continue
		}
		child.AddTag("git")
		out = append(out, child)
	}
	if len(out) == 0 {
		for _, repo := range m.list(ctx, githubAPI+"/users/"+url.PathEscape(user)+"/repos?per_page=100&page=", 10) {
			child, err := m.NewJSON(event.CodeRepository, map[string]any{"url": repo}, ev)
			if err != nil {
				continue
			}
			child.AddTag("git")
			out = append(out, child)
		}
	}

	if ev.HasTag("github-org") {
		for _, member := range m.members(ctx, user) {
			child, err := m.NewJSON(event.Social, map[string]any{
				"platform":     "github",
				"profile_name": member,
				"url":          "https://github.com/" + member,
			}, ev)
			if err != nil {
				continue
			}
			child.AddTag("github-org-member")
			out = append(out, child)
		}
	}
	return out
}

func (m *GitHubOrg) list(ctx context.Context, prefix string, maxPages int) []string {
	var out []string
	for page := 1; page <= maxPages; page++ {
		body, status, err := apiGet(ctx, &m.Info, prefix+itoa(page), m.headers(), 8<<20)
		if err != nil || status != 200 {
			break
		}
		var repos []githubRepo
		if err := json.Unmarshal(body, &repos); err != nil || len(repos) == 0 {
			break
		}
		for _, repo := range repos {
			if repo.HTMLURL != "" {
				out = append(out, repo.HTMLURL)
			}
		}
		if len(repos) < 100 {
			break
		}
	}
	return out
}

func (m *GitHubOrg) members(ctx context.Context, org string) []string {
	body, status, err := apiGet(ctx, &m.Info,
		githubAPI+"/orgs/"+url.PathEscape(org)+"/members?per_page=100", m.headers(), 8<<20)
	if err != nil || status != 200 {
		return nil
	}
	var users []githubUser
	if err := json.Unmarshal(body, &users); err != nil {
		return nil
	}
	out := make([]string, 0, len(users))
	for _, user := range users {
		if user.Login != "" {
			out = append(out, user.Login)
		}
	}
	return out
}
