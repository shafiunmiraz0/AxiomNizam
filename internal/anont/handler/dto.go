package handler

import (
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/scanner"
)

// ErrorResponse is returned for all 4xx/5xx responses.
type ErrorResponse struct {
	Error string `json:"error"`
}

// StatusResponse describes module availability and limits.
type StatusResponse struct {
	Status         string              `json:"status"`
	Enabled        bool                `json:"enabled"`
	Available      bool                `json:"available"`
	Binary         string              `json:"binary"`
	Probe          scanner.ProbeResult `json:"probe"`
	OutputDir      string              `json:"output_dir"`
	DefaultPreset  string              `json:"default_preset"`
	Timeout        string              `json:"timeout"`
	MaxTimeout     string              `json:"max_timeout"`
	MaxConcurrent  int                 `json:"max_concurrent"`
	MaxTargets     int                 `json:"max_targets"`
	Running        int                 `json:"running"`
	RetainedEvents int                 `json:"max_events_per_scan"`
	AllowedPresets []string            `json:"allowed_presets"`
	AllowedModules []string            `json:"allowed_modules"`
	AllowedFlags   []string            `json:"allowed_flags"`
}

// PresetInfo describes one allowlisted preset.
type PresetInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// PresetsResponse lists allowlisted presets.
type PresetsResponse struct {
	Status  string       `json:"status"`
	Presets []PresetInfo `json:"presets"`
	Total   int          `json:"total"`
}

// ModulesResponse lists allowlisted modules and flags.
type ModulesResponse struct {
	Status  string   `json:"status"`
	Modules []string `json:"modules"`
	Flags   []string `json:"flags"`
	Note    string   `json:"note,omitempty"`
}

// ScanResponse wraps a single scan.
type ScanResponse struct {
	Status string       `json:"status"`
	Scan   *models.Scan `json:"scan,omitempty"`
}

// ScanListResponse wraps a list of scans.
type ScanListResponse struct {
	Status string         `json:"status"`
	Scans  []*models.Scan `json:"scans"`
	Total  int            `json:"total"`
}

// EventListResponse wraps retained events for a scan.
type EventListResponse struct {
	Status     string          `json:"status"`
	ScanID     string          `json:"scan_id"`
	Events     []*models.Event `json:"events"`
	Total      int             `json:"total"`
	EventCount int             `json:"event_count"`
}

// StatsResponse aggregates module-wide counters.
type StatsResponse struct {
	Status       string         `json:"status"`
	TotalScans   int            `json:"total_scans"`
	Running      int            `json:"running"`
	Completed    int            `json:"completed"`
	Failed       int            `json:"failed"`
	Cancelled    int            `json:"cancelled"`
	TotalEvents  int            `json:"total_events"`
	EventsByType map[string]int `json:"events_by_type"`
}

// MessageResponse is a generic acknowledgement.
type MessageResponse struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}
