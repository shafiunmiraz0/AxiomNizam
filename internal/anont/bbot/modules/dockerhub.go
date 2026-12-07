package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

const dockerHubSite = "https://hub.docker.com"
const dockerHubAPI = "https://hub.docker.com/v2"

// DockerHub searches Docker Hub for repositories belonging to discovered
// organizations and usernames. Port of bbot/modules/dockerhub.py.
type DockerHub struct{ module.Info }

// NewDockerHub creates the dockerhub module.
func NewDockerHub() *DockerHub {
	return &DockerHub{Info: module.Info{
		Name_:                  "dockerhub",
		WatchedEvents:          []event.Type{event.Social, event.OrgStub},
		ProducedEvents:         []event.Type{event.Social, event.CodeRepository},
		Flags_:                 []string{"safe", "passive", "code-enum"},
		InScopeOnly_:           false,
		ScopeDistanceModifier_: 2,
		Priority_:              3,
	}}
}

type dockerHubRepos struct {
	Results []struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"results"`
}

// Handle resolves a Docker Hub profile or lists its repositories.
func (m *DockerHub) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type == event.Social {
		if platform, _ := ev.DataJSON["platform"].(string); platform != "docker" {
			return nil, nil
		}
		username, _ := ev.DataJSON["profile_name"].(string)
		return m.repositories(ctx, ev, username), nil
	}
	if ev.Type == event.OrgStub {
		name := strings.TrimSpace(ev.Data)
		if name == "" {
			return nil, nil
		}
		var out []*event.Event
		for _, candidate := range []string{name, strings.ToLower(name)} {
			body, status, err := apiGet(ctx, &m.Info, dockerHubAPI+"/users/"+url.PathEscape(candidate), nil, 1<<20)
			if err != nil || status != 200 || len(body) == 0 {
				continue
			}
			child, err := m.NewJSON(event.Social, map[string]any{
				"platform":     "docker",
				"profile_name": candidate,
				"url":          dockerHubSite + "/u/" + candidate,
			}, ev)
			if err != nil {
				continue
			}
			child.AddTag("docker")
			out = append(out, child)
			break
		}
		return out, nil
	}
	return nil, nil
}

func (m *DockerHub) repositories(ctx context.Context, ev *event.Event, username string) []*event.Event {
	if username == "" {
		return nil
	}
	var out []*event.Event
	for page := 1; page <= 20; page++ {
		endpoint := dockerHubAPI + "/repositories/" + url.PathEscape(username) +
			"?page_size=25&page=" + itoa(page)
		body, status, err := apiGet(ctx, &m.Info, endpoint, nil, 8<<20)
		if err != nil || status != 200 {
			break
		}
		var parsed dockerHubRepos
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Results) == 0 {
			break
		}
		for _, item := range parsed.Results {
			if item.Name == "" || item.Namespace == "" {
				continue
			}
			repoURL := dockerHubSite + "/r/" + item.Namespace + "/" + item.Name
			child, err := m.NewJSON(event.CodeRepository, map[string]any{"url": repoURL}, ev)
			if err != nil {
				continue
			}
			child.AddTag("docker")
			out = append(out, child)
		}
		if len(parsed.Results) < 25 {
			break
		}
	}
	return out
}
