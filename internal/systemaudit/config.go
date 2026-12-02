package systemaudit

import (
	"os"
	"strconv"
	"strings"
)

// Config controls the system audit logger.
type Config struct {
	// Enabled turns request auditing on or off.
	Enabled bool

	// Dir is the directory where date-wise audit-YYYY-MM-DD.log files are
	// written. In containers this should point at a mounted volume.
	Dir string

	// Level is the baseline audit level used by the built-in policy.
	Level Level

	// PolicyFile optionally points at a Kubernetes-style YAML/JSON audit
	// policy. When set it replaces the built-in policy entirely.
	PolicyFile string

	// MaxAgeDays removes files older than this many days. Zero disables
	// age-based cleanup.
	MaxAgeDays int

	// MaxBackups keeps at most this many audit files. Zero keeps all files.
	MaxBackups int

	// MaxSizeMB rotates to a new suffix within the same day once the active
	// file exceeds this size. Zero disables size-based rotation.
	MaxSizeMB int

	// MaxBodyBytes limits captured request/response bodies.
	MaxBodyBytes int64

	// SkipPaths is a list of path prefixes that are not audited (health and
	// metrics probes, for example).
	SkipPaths []string
}

// LoadConfigFromEnv reads SYSTEM_AUDIT_* environment variables. Kubernetes
// style AUDIT_LOG_* aliases are also accepted for the common knobs.
func LoadConfigFromEnv() Config {
	cfg := Config{
		Enabled:      getEnvBool("SYSTEM_AUDIT_ENABLED", true),
		Dir:          getEnvFirst("SYSTEM_AUDIT_LOG_DIR", "AUDIT_LOG_DIR", "./data/audit_logs"),
		Level:        ParseLevel(getEnvFirst("SYSTEM_AUDIT_LEVEL", "AUDIT_LOG_LEVEL", string(LevelMetadata))),
		PolicyFile:   strings.TrimSpace(getEnvFirst("SYSTEM_AUDIT_POLICY_FILE", "AUDIT_POLICY_FILE", "")),
		MaxAgeDays:   getEnvInt("SYSTEM_AUDIT_MAX_AGE_DAYS", "AUDIT_LOG_MAXAGE", 30),
		MaxBackups:   getEnvInt("SYSTEM_AUDIT_MAX_BACKUPS", "AUDIT_LOG_MAXBACKUPS", 10),
		MaxSizeMB:    getEnvInt("SYSTEM_AUDIT_MAX_SIZE_MB", "AUDIT_LOG_MAXSIZE", 100),
		MaxBodyBytes: getEnvInt64("SYSTEM_AUDIT_MAX_BODY_BYTES", "", 64*1024),
		SkipPaths:    splitCSV(getEnvFirst("SYSTEM_AUDIT_SKIP_PATHS", "", "/health,/status,/metrics,/health/reconcilers,/distributed")),
	}

	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 64 * 1024
	}
	if strings.TrimSpace(cfg.Dir) == "" {
		cfg.Dir = "./data/audit_logs"
	}
	return cfg
}

func getEnvFirst(keys ...string) string {
	for _, key := range keys {
		if key == "" {
			continue
		}
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func getEnvBool(key string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on", "enabled":
		return true
	case "0", "false", "no", "off", "disabled":
		return false
	default:
		return def
	}
}

func getEnvInt(primary, alias string, def int) int {
	raw := strings.TrimSpace(getEnvFirst(primary, alias))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func getEnvInt64(primary, alias string, def int64) int64 {
	raw := strings.TrimSpace(getEnvFirst(primary, alias))
	if raw == "" {
		return def
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
