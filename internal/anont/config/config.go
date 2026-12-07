// Package config holds configuration for the ANONT recon module.
//
// Scans run entirely in-process through the embedded native Go engine, so no
// external scanner binary is required.
//
// Environment variables (all optional):
//
//	ANONT_ENABLED              enable the module (default true)
//	ANONT_OUTPUT_DIR           root directory for scan artifacts (default "./data/anont_scans")
//	ANONT_TIMEOUT              default per-scan timeout (default 30m)
//	ANONT_MAX_TIMEOUT          hard cap for request-supplied timeouts (default 2h)
//	ANONT_MAX_CONCURRENT       max simultaneously running scans (default 2)
//	ANONT_MAX_TARGETS          max targets per scan (default 100)
//	ANONT_MAX_EVENTS_PER_SCAN  retained events per scan in memory (default 5000)
//	ANONT_ALLOWED_PRESETS      comma-separated preset allowlist
//	ANONT_ALLOWED_MODULES      comma-separated module allowlist (empty = none)
//	ANONT_ALLOWED_FLAGS        comma-separated flag allowlist
//	ANONT_DEFAULT_PRESET       preset used when the request omits one (default "subdomain-enum")
//	ANONT_WORKERS              concurrent engine workers (default 8)
//	ANONT_WORDLIST             filesystem path or URL for the subdomain wordlist
//	ANONT_HTTP_TIMEOUT         per-request HTTP timeout (default 10s)
//	ANONT_DNS_TIMEOUT          per-lookup DNS timeout (default 5s)
//	ANONT_DNS_NAMESERVERS      comma-separated DNS resolvers (default system)
//	ANONT_PORTSCAN_PORTS       comma-separated TCP ports for the portscan module
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultOutputDir        = "./data/anont_scans"
	DefaultTimeout          = 30 * time.Minute
	DefaultMaxTimeout       = 2 * time.Hour
	DefaultMaxConcurrent    = 2
	DefaultMaxTargets       = 100
	DefaultMaxEventsPerScan = 5000
	DefaultPreset           = "subdomain-enum"
	DefaultEngineWorkers    = 8
	DefaultHTTPTimeout      = 10 * time.Second
	DefaultDNSTimeout       = 5 * time.Second

	// DefaultAllowedPresets is a conservative subset of the presets shipped
	// with the native engine. Operators can widen it with ANONT_ALLOWED_PRESETS.
	DefaultAllowedPresets = "subdomain-enum,web,spider,email-enum,cloud-enum,code-enum,tech-detect,fast,wayback,baddns"

	// DefaultAllowedFlags keeps scans non-destructive. The "deadly" and
	// "aggressive" style flags are deliberately excluded.
	DefaultAllowedFlags = "safe,passive,subdomain-enum,web,email-enum,cloud-enum,code-enum,spider,tech-detect,wayback,baddns"
)

// Config controls how ANONT scans are validated and executed.
type Config struct {
	Enabled          bool
	OutputDir        string
	Timeout          time.Duration
	MaxTimeout       time.Duration
	MaxConcurrent    int
	MaxTargets       int
	MaxEventsPerScan int
	AllowedPresets   []string
	AllowedModules   []string
	AllowedFlags     []string
	DefaultPreset    string

	// Native engine tuning.
	EngineWorkers  int
	WordlistPath   string
	HTTPTimeout    time.Duration
	DNSTimeout     time.Duration
	DNSNameservers []string
	PortscanPorts  []int

	// Optional passive-source API credentials.
	CertSpotterAPIKey string
	OTXAPIKey         string
	URLScanURLs       bool
	EmitRawDNSRecords bool

	// Additional passive-source API credentials, indexed by bbot module name.
	ModuleAPIKeys map[string]string
}

// DefaultConfig returns the built-in defaults.
func DefaultConfig() Config {
	return Config{
		Enabled:          true,
		OutputDir:        DefaultOutputDir,
		Timeout:          DefaultTimeout,
		MaxTimeout:       DefaultMaxTimeout,
		MaxConcurrent:    DefaultMaxConcurrent,
		MaxTargets:       DefaultMaxTargets,
		MaxEventsPerScan: DefaultMaxEventsPerScan,
		AllowedPresets:   splitCSV(DefaultAllowedPresets),
		AllowedModules:   nil,
		AllowedFlags:     splitCSV(DefaultAllowedFlags),
		DefaultPreset:    DefaultPreset,
		EngineWorkers:    DefaultEngineWorkers,
		HTTPTimeout:      DefaultHTTPTimeout,
		DNSTimeout:       DefaultDNSTimeout,
		ModuleAPIKeys:    map[string]string{},
	}
}

// LoadFromEnv builds a Config from defaults plus environment overrides.
func LoadFromEnv() Config {
	cfg := DefaultConfig()

	cfg.Enabled = envBool("ANONT_ENABLED", cfg.Enabled)
	cfg.OutputDir = envString("ANONT_OUTPUT_DIR", cfg.OutputDir)
	cfg.Timeout = envDuration("ANONT_TIMEOUT", cfg.Timeout)
	cfg.MaxTimeout = envDuration("ANONT_MAX_TIMEOUT", cfg.MaxTimeout)
	cfg.MaxConcurrent = envInt("ANONT_MAX_CONCURRENT", cfg.MaxConcurrent)
	cfg.MaxTargets = envInt("ANONT_MAX_TARGETS", cfg.MaxTargets)
	cfg.MaxEventsPerScan = envInt("ANONT_MAX_EVENTS_PER_SCAN", cfg.MaxEventsPerScan)
	cfg.DefaultPreset = strings.ToLower(envString("ANONT_DEFAULT_PRESET", cfg.DefaultPreset))
	cfg.EngineWorkers = envInt("ANONT_WORKERS", cfg.EngineWorkers)
	cfg.WordlistPath = envString("ANONT_WORDLIST", cfg.WordlistPath)
	cfg.HTTPTimeout = envDuration("ANONT_HTTP_TIMEOUT", cfg.HTTPTimeout)
	cfg.DNSTimeout = envDuration("ANONT_DNS_TIMEOUT", cfg.DNSTimeout)
	cfg.CertSpotterAPIKey = envString("ANONT_CERTSPOTTER_API_KEY", cfg.CertSpotterAPIKey)
	cfg.OTXAPIKey = envString("ANONT_OTX_API_KEY", cfg.OTXAPIKey)
	cfg.URLScanURLs = envBool("ANONT_URLSCAN_URLS", cfg.URLScanURLs)
	cfg.EmitRawDNSRecords = envBool("ANONT_EMIT_RAW_DNS", cfg.EmitRawDNSRecords)

	for module, envKey := range map[string]string{
		"chaos":          "ANONT_CHAOS_API_KEY",
		"securitytrails": "ANONT_SECURITYTRAILS_API_KEY",
		"virustotal":     "ANONT_VIRUSTOTAL_API_KEY",
		"fullhunt":       "ANONT_FULLHUNT_API_KEY",
		"c99":            "ANONT_C99_API_KEY",
		"leakix":         "ANONT_LEAKIX_API_KEY",
		"bufferoverrun":  "ANONT_BUFFEROVERRUN_API_KEY",
		"censys":         "ANONT_CENSYS_API_KEY",
		"shodan":         "ANONT_SHODAN_API_KEY",
		"otilabs":        "ANONT_OTILABS_API_KEY",
		"dnsdumpster":    "ANONT_DNSDUMPSTER_API_KEY",
		"trickest":       "ANONT_TRICKEST_API_KEY",
		"bevigil":        "ANONT_BEVIGIL_API_KEY",
		"subdomainradar": "ANONT_SUBDOMAINRADAR_API_KEY",
		"github":         "ANONT_GITHUB_API_KEY",
	} {
		if key := envString(envKey, ""); key != "" {
			cfg.ModuleAPIKeys[module] = key
		}
	}

	if raw := strings.TrimSpace(os.Getenv("ANONT_ALLOWED_PRESETS")); raw != "" {
		cfg.AllowedPresets = splitCSV(raw)
	}
	if raw := strings.TrimSpace(os.Getenv("ANONT_ALLOWED_MODULES")); raw != "" {
		cfg.AllowedModules = splitCSV(raw)
	}
	if raw := strings.TrimSpace(os.Getenv("ANONT_ALLOWED_FLAGS")); raw != "" {
		cfg.AllowedFlags = splitCSV(raw)
	}
	if raw := strings.TrimSpace(os.Getenv("ANONT_DNS_NAMESERVERS")); raw != "" {
		cfg.DNSNameservers = splitCSV(raw)
	}
	if raw := strings.TrimSpace(os.Getenv("ANONT_PORTSCAN_PORTS")); raw != "" {
		cfg.PortscanPorts = parsePorts(raw)
	}

	cfg.normalize()
	return cfg
}

// Validate checks invariants and returns a descriptive error.
func (c Config) Validate() error {
	if strings.TrimSpace(c.OutputDir) == "" {
		return fmt.Errorf("anont: output directory must not be empty")
	}
	if c.MaxConcurrent < 1 {
		return fmt.Errorf("anont: max concurrent scans must be >= 1")
	}
	if c.MaxTargets < 1 {
		return fmt.Errorf("anont: max targets must be >= 1")
	}
	if c.MaxEventsPerScan < 1 {
		return fmt.Errorf("anont: max events per scan must be >= 1")
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("anont: timeout must be positive")
	}
	if c.MaxTimeout > 0 && c.Timeout > c.MaxTimeout {
		return fmt.Errorf("anont: timeout %s exceeds max timeout %s", c.Timeout, c.MaxTimeout)
	}
	if len(c.AllowedPresets) == 0 {
		return fmt.Errorf("anont: at least one preset must be allowlisted")
	}
	if c.DefaultPreset != "" && !contains(c.AllowedPresets, c.DefaultPreset) {
		return fmt.Errorf("anont: default preset %q is not in the allowlist", c.DefaultPreset)
	}
	return nil
}

// AbsOutputDir returns the scan artifact root as an absolute path.
func (c Config) AbsOutputDir() string {
	abs, err := filepath.Abs(c.OutputDir)
	if err != nil {
		return c.OutputDir
	}
	return abs
}

// IsPresetAllowed reports whether name is in the preset allowlist.
func (c Config) IsPresetAllowed(name string) bool {
	return contains(c.AllowedPresets, strings.ToLower(strings.TrimSpace(name)))
}

// IsModuleAllowed reports whether name is in the module allowlist.
func (c Config) IsModuleAllowed(name string) bool {
	return contains(c.AllowedModules, strings.ToLower(strings.TrimSpace(name)))
}

// IsFlagAllowed reports whether name is in the flag allowlist.
func (c Config) IsFlagAllowed(name string) bool {
	return contains(c.AllowedFlags, strings.ToLower(strings.TrimSpace(name)))
}

func (c *Config) normalize() {
	c.OutputDir = strings.TrimSpace(c.OutputDir)
	c.WordlistPath = strings.TrimSpace(c.WordlistPath)
	c.DefaultPreset = strings.ToLower(strings.TrimSpace(c.DefaultPreset))
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	if c.MaxTimeout <= 0 || c.MaxTimeout < c.Timeout {
		c.MaxTimeout = c.Timeout
	}
	if c.EngineWorkers <= 0 {
		c.EngineWorkers = DefaultEngineWorkers
	}
	if c.HTTPTimeout <= 0 {
		c.HTTPTimeout = DefaultHTTPTimeout
	}
	if c.DNSTimeout <= 0 {
		c.DNSTimeout = DefaultDNSTimeout
	}
	c.AllowedPresets = normalizeList(c.AllowedPresets)
	c.AllowedModules = normalizeList(c.AllowedModules)
	c.AllowedFlags = normalizeList(c.AllowedFlags)
	c.DNSNameservers = normalizeList(c.DNSNameservers)

	ports := make([]int, 0, len(c.PortscanPorts))
	seen := make(map[int]struct{}, len(c.PortscanPorts))
	for _, port := range c.PortscanPorts {
		if port < 1 || port > 65535 {
			continue
		}
		if _, ok := seen[port]; ok {
			continue
		}
		seen[port] = struct{}{}
		ports = append(ports, port)
	}
	c.PortscanPorts = ports
}

func normalizeList(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func parsePorts(raw string) []int {
	parts := strings.Split(raw, ",")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		port, err := strconv.Atoi(part)
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		out = append(out, port)
	}
	return out
}

func splitCSV(raw string) []string {
	return normalizeList(strings.Split(raw, ","))
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}
