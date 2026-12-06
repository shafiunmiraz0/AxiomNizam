// Package scanner validates scan requests and executes the BBOT engine as a child
// process, streaming JSONL events back into the module store.
package scanner

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"

	"github.com/google/uuid"
)

var (
	// targetPattern covers every target form documented by BBOT: domains,
	// IPs/CIDRs, URLs, host:port, emails, and TYPE:value selectors.
	targetPattern = regexp.MustCompile(`^[A-Za-z0-9._:/@%+\[\]-]+$`)
	namePattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// NormalizeRequest validates a request against the module config and returns
// a queued scan ready to be stored and executed.
func NormalizeRequest(req models.ScanRequest, cfg config.Config) (*models.Scan, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("anont module is disabled")
	}

	targets, err := normalizeTargets(req.Targets, cfg.MaxTargets)
	if err != nil {
		return nil, err
	}

	presets, err := normalizePresets(req, cfg)
	if err != nil {
		return nil, err
	}

	modules, err := normalizeAllowlisted(req.Modules, cfg.IsModuleAllowed, "module")
	if err != nil {
		return nil, err
	}

	flags, err := normalizeAllowlisted(req.Flags, cfg.IsFlagAllowed, "flag")
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	if name != "" && !namePattern.MatchString(name) {
		return nil, fmt.Errorf("name must match %s", namePattern.String())
	}

	if _, err := ResolveTimeout(req.Timeout, cfg); err != nil {
		return nil, err
	}
	timeout, _ := ResolveTimeout(req.Timeout, cfg)

	id := uuid.NewString()
	if name == "" {
		name = "scan-" + id[:8]
	}

	return &models.Scan{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Targets:     targets,
		Presets:     presets,
		Modules:     modules,
		Flags:       flags,
		FastMode:    req.FastMode,
		Timeout:     timeout,
		Status:      models.StatusQueued,
		CreatedAt:   time.Now().UTC(),
		EventCounts: map[string]int{},
	}, nil
}

// ResolveTimeout returns the effective timeout for a scan. An empty value
// uses the configured default; explicit values are capped by MaxTimeout.
func ResolveTimeout(raw string, cfg config.Config) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cfg.Timeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("timeout must be positive")
	}
	if cfg.MaxTimeout > 0 && d > cfg.MaxTimeout {
		return 0, fmt.Errorf("timeout %s exceeds maximum %s", d, cfg.MaxTimeout)
	}
	return d, nil
}

// BuildArgs constructs the anont CLI argument vector. The request is already
// validated and normalized, so no request-controlled flag can appear here.
func BuildArgs(scan *models.Scan, cfg config.Config, outputDir string) []string {
	args := make([]string, 0, 24)
	args = append(args, "-t")
	args = append(args, scan.Targets...)

	if len(scan.Presets) > 0 {
		args = append(args, "-p")
		args = append(args, scan.Presets...)
	}
	if len(scan.Modules) > 0 {
		args = append(args, "-m")
		args = append(args, scan.Modules...)
	}
	if len(scan.Flags) > 0 {
		args = append(args, "-f")
		args = append(args, scan.Flags...)
	}

	args = append(args,
		"-n", scan.Name,
		"-o", outputDir,
		"-om", "json",
		"--json",
		"--no-color",
		"--yes",
	)
	if cfg.NoDeps {
		args = append(args, "--no-deps")
	}
	if scan.FastMode {
		args = append(args, "--fast-mode")
	}
	return args
}

func normalizeTargets(raw []string, max int) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("at least one target is required")
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, target := range raw {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		if len(target) > 512 {
			return nil, fmt.Errorf("target exceeds 512 characters")
		}
		if strings.HasPrefix(target, "-") {
			return nil, fmt.Errorf("target %q must not start with '-'", target)
		}
		if !targetPattern.MatchString(target) {
			return nil, fmt.Errorf("target %q contains unsupported characters", target)
		}
		for _, r := range target {
			if unicode.IsControl(r) {
				return nil, fmt.Errorf("target %q contains control characters", target)
			}
		}
		key := strings.ToLower(target)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, target)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one target is required")
	}
	if len(out) > max {
		return nil, fmt.Errorf("too many targets: %d (max %d)", len(out), max)
	}
	return out, nil
}

func normalizePresets(req models.ScanRequest, cfg config.Config) ([]string, error) {
	raw := make([]string, 0, len(req.Presets)+1)
	if strings.TrimSpace(req.Preset) != "" {
		raw = append(raw, req.Preset)
	}
	raw = append(raw, req.Presets...)

	if len(raw) == 0 {
		if cfg.DefaultPreset != "" {
			raw = append(raw, cfg.DefaultPreset)
		} else {
			return nil, fmt.Errorf("a preset is required")
		}
	}

	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, preset := range raw {
		preset = strings.ToLower(strings.TrimSpace(preset))
		if preset == "" {
			continue
		}
		if !cfg.IsPresetAllowed(preset) {
			return nil, fmt.Errorf("preset %q is not allowed", preset)
		}
		if _, ok := seen[preset]; ok {
			continue
		}
		seen[preset] = struct{}{}
		out = append(out, preset)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("a preset is required")
	}
	return out, nil
}

func normalizeAllowlisted(raw []string, allowed func(string) bool, kind string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if !allowed(item) {
			return nil, fmt.Errorf("%s %q is not allowed", kind, item)
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out, nil
}
