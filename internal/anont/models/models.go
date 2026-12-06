// Package models contains the ANONT module's domain types. The event schema
// mirrors the JSON emitted by BBOT engine's stdout output module (bbot --json).
package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ScanStatus is the lifecycle state of a scan.
type ScanStatus string

const (
	StatusQueued    ScanStatus = "queued"
	StatusRunning   ScanStatus = "running"
	StatusCompleted ScanStatus = "completed"
	StatusFailed    ScanStatus = "failed"
	StatusCancelled ScanStatus = "cancelled"
)

// Terminal reports whether the status is final.
func (s ScanStatus) Terminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusCancelled:
		return true
	default:
		return false
	}
}

// Scan is a single ANONT scan tracked by the module.
type Scan struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Targets     []string       `json:"targets"`
	Presets     []string       `json:"presets"`
	Modules     []string       `json:"modules,omitempty"`
	Flags       []string       `json:"flags,omitempty"`
	FastMode    bool           `json:"fast_mode"`
	Timeout     time.Duration  `json:"timeout"`
	Status      ScanStatus     `json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
	ExitCode    int            `json:"exit_code"`
	Error       string         `json:"error,omitempty"`
	PID         int            `json:"pid,omitempty"`
	OutputDir   string         `json:"output_dir"`
	EventsFile  string         `json:"events_file,omitempty"`
	EventCount  int            `json:"event_count"`
	EventCounts map[string]int `json:"event_counts,omitempty"`
	LogTail     []string       `json:"log_tail,omitempty"`
}

// Clone returns a deep copy so callers cannot mutate the stored scan.
func (s *Scan) Clone() *Scan {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Targets = append([]string(nil), s.Targets...)
	cp.Presets = append([]string(nil), s.Presets...)
	cp.Modules = append([]string(nil), s.Modules...)
	cp.Flags = append([]string(nil), s.Flags...)
	cp.LogTail = append([]string(nil), s.LogTail...)
	if s.EventCounts != nil {
		cp.EventCounts = make(map[string]int, len(s.EventCounts))
		for k, v := range s.EventCounts {
			cp.EventCounts[k] = v
		}
	}
	if s.StartedAt != nil {
		t := *s.StartedAt
		cp.StartedAt = &t
	}
	if s.FinishedAt != nil {
		t := *s.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}

// ScanRequest is the HTTP payload accepted by POST /api/v1/anont/scans.
type ScanRequest struct {
	Targets     []string `json:"targets"`
	Preset      string   `json:"preset"`
	Presets     []string `json:"presets"`
	Modules     []string `json:"modules"`
	Flags       []string `json:"flags"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	FastMode    bool     `json:"fast_mode"`
	Timeout     string   `json:"timeout"`
}

// Event is one BBOT event. The engine emits string data under "data" and object
// data under "data_json".
type Event struct {
	Type             string         `json:"type"`
	ID               string         `json:"id,omitempty"`
	UUID             string         `json:"uuid,omitempty"`
	ScopeDescription string         `json:"scope_description,omitempty"`
	Data             string         `json:"data,omitempty"`
	DataJSON         map[string]any `json:"data_json,omitempty"`
	Host             string         `json:"host,omitempty"`
	Port             int            `json:"port,omitempty"`
	ScopeDistance    int            `json:"scope_distance,omitempty"`
	Timestamp        float64        `json:"timestamp,omitempty"`
	Tags             []string       `json:"tags,omitempty"`
	Module           string         `json:"module,omitempty"`
	ModuleSequence   string         `json:"module_sequence,omitempty"`
	Parent           string         `json:"parent,omitempty"`
}

// UnmarshalJSON tolerates both "data" shapes (string and object) emitted by
// different BBOT versions and output modules.
func (e *Event) UnmarshalJSON(b []byte) error {
	type alias Event
	var aux struct {
		alias
		Data     json.RawMessage `json:"data"`
		DataJSON json.RawMessage `json:"data_json"`
	}
	aux.alias = alias(*e)
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*e = Event(aux.alias)

	if len(aux.Data) > 0 {
		switch aux.Data[0] {
		case '"':
			var s string
			if err := json.Unmarshal(aux.Data, &s); err == nil {
				e.Data = s
			} else {
				e.Data = string(aux.Data)
			}
		case '{', '[':
			var v any
			if err := json.Unmarshal(aux.Data, &v); err == nil {
				e.DataJSON = map[string]any{"value": v}
			}
		default:
			e.Data = string(aux.Data)
		}
	}
	if len(aux.DataJSON) > 0 {
		var m map[string]any
		if err := json.Unmarshal(aux.DataJSON, &m); err == nil {
			e.DataJSON = m
		}
	}
	e.Type = strings.ToUpper(strings.TrimSpace(e.Type))
	return nil
}

// ParseEvent parses a single JSONL line from BBOT stdout.
func ParseEvent(line []byte) (*Event, error) {
	line = []byte(strings.TrimSpace(string(line)))
	if len(line) == 0 || line[0] != '{' {
		return nil, fmt.Errorf("not a json object")
	}
	var ev Event
	if err := json.Unmarshal(line, &ev); err != nil {
		return nil, err
	}
	if ev.Type == "" {
		return nil, fmt.Errorf("event has no type")
	}
	return &ev, nil
}
