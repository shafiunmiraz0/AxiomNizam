package systemaudit

import (
	"encoding/json"
	"strings"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/logging"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// Logger evaluates the audit policy and writes Kubernetes-style events to
// date-wise JSONL files.
type Logger struct {
	cfg    Config
	policy *Policy
	writer *FileWriter
}

// LoadFromEnv builds a Logger from SYSTEM_AUDIT_* environment variables.
// It returns (nil, nil) when auditing is disabled.
func LoadFromEnv() (*Logger, error) {
	return New(LoadConfigFromEnv())
}

// New creates a system audit logger. It returns (nil, nil) when disabled.
func New(cfg Config) (*Logger, error) {
	if !cfg.Enabled {
		return nil, nil
	}

	var (
		policy *Policy
		err    error
	)
	if strings.TrimSpace(cfg.PolicyFile) != "" {
		policy, err = LoadPolicy(cfg.PolicyFile)
		if err != nil {
			return nil, err
		}
	} else {
		policy = DefaultPolicy(cfg.Level)
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}

	var maxSizeBytes int64
	if cfg.MaxSizeMB > 0 {
		maxSizeBytes = int64(cfg.MaxSizeMB) * 1024 * 1024
	}

	writer, err := NewFileWriter(cfg.Dir, maxSizeBytes, cfg.MaxAgeDays, cfg.MaxBackups)
	if err != nil {
		return nil, err
	}

	return &Logger{
		cfg:    cfg,
		policy: policy,
		writer: writer,
	}, nil
}

// Config returns a copy of the logger configuration.
func (l *Logger) Config() Config {
	if l == nil {
		return Config{}
	}
	cfg := l.cfg
	cfg.SkipPaths = append([]string(nil), cfg.SkipPaths...)
	return cfg
}

// Dir returns the audit log directory.
func (l *Logger) Dir() string {
	if l == nil {
		return ""
	}
	return l.writer.Dir()
}

// CurrentFile returns the path of the file currently being written.
func (l *Logger) CurrentFile() string {
	if l == nil {
		return ""
	}
	return l.writer.CurrentPath()
}

// PolicyRuleCount returns the number of rules in the active policy.
func (l *Logger) PolicyRuleCount() int {
	if l == nil || l.policy == nil {
		return 0
	}
	return len(l.policy.Rules)
}

// Record evaluates the policy and writes the event if it is not omitted.
func (l *Logger) Record(ev Event) {
	if l == nil || l.writer == nil {
		return
	}

	if ev.Kind == "" {
		ev.Kind = EventKind
	}
	if ev.APIVersion == "" {
		ev.APIVersion = EventAPIVersion
	}
	if ev.AuditID == "" {
		ev.AuditID = uuid.NewString()
	}
	now := time.Now().UTC()
	if ev.RequestReceivedTimestamp.IsZero() {
		ev.RequestReceivedTimestamp = now
	}
	if ev.StageTimestamp.IsZero() {
		ev.StageTimestamp = now
	}

	level, omit := l.policy.Evaluate(&ev)
	if omit || level == LevelNone {
		return
	}
	ev.Level = level

	data, err := json.Marshal(&ev)
	if err != nil {
		logging.Z().Error("system audit: failed to marshal event", zap.Error(err))
		return
	}
	data = append(data, '\n')
	if err := l.writer.Write(data); err != nil {
		logging.Z().Error("system audit: failed to write event", zap.Error(err))
	}
}

// LevelFor returns the level the policy selects for the event and whether the
// event's current stage is omitted.
func (l *Logger) LevelFor(ev *Event) (Level, bool) {
	if l == nil || l.policy == nil || ev == nil {
		return LevelNone, false
	}
	return l.policy.Evaluate(ev)
}

// wantsBody reports whether any rule matching the event requires at least the
// supplied level. It is used before the handler runs to decide whether request
// or response bodies need to be captured.
func (l *Logger) wantsBody(ev *Event, atLeast Level) bool {
	if l == nil || l.policy == nil || ev == nil {
		return false
	}
	for i := range l.policy.Rules {
		rule := l.policy.Rules[i]
		// The authenticated user is not known when the request arrives, so
		// ignore user-based constraints when deciding whether to capture a
		// body. Being conservative here can only capture an unused buffer; it
		// cannot write an event the policy would otherwise drop.
		rule.Users = nil
		rule.UserGroups = nil
		if !rule.matches(ev) {
			continue
		}
		if levelRank(rule.Level) >= levelRank(atLeast) {
			return true
		}
	}
	return false
}

// SkipPath reports whether the path is configured to be ignored.
func (l *Logger) SkipPath(path string) bool {
	if l == nil {
		return true
	}
	for _, prefix := range l.cfg.SkipPaths {
		if prefix != "" && strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// ListFiles returns all date-wise audit files.
func (l *Logger) ListFiles() ([]FileInfo, error) {
	if l == nil {
		return nil, nil
	}
	return l.writer.ListFiles()
}

// ReadEvents returns events for a YYYY-MM-DD date, most recent limit items.
func (l *Logger) ReadEvents(date string, limit int) ([]Event, error) {
	if l == nil {
		return nil, nil
	}
	return l.writer.ReadEvents(date, limit)
}

// Close flushes and closes the active audit file.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	return l.writer.Close()
}
