// Package anont integrates the ANONT OSINT/recon scanner into AxiomNizam.
//
// It follows the module conventions used by internal/iam and
// internal/netintel: environment-driven config, a System bootstrap type,
// RegisterRoutes/Start/Stop lifecycle methods, and SetKVStore for persistence.
package anont

import (
	"context"
	"fmt"
	"os"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/handler"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/scanner"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/storage"
	"axiomnizam.bitbd.net/axiomnizam/internal/logging"
	platformstore "axiomnizam.bitbd.net/axiomnizam/internal/platform/store"

	"github.com/gin-gonic/gin"
)

const kvPrefix = "anont/scans/"

// System is the ANONT module bootstrap.
type System struct {
	cfg     config.Config
	store   *storage.MemoryStore
	runner  *scanner.Runner
	handler *handler.Handler
}

// NewSystem creates the module with configuration loaded from the environment.
func NewSystem() *System {
	return NewSystemWithConfig(config.LoadFromEnv())
}

// NewSystemWithConfig creates the module with an explicit configuration.
func NewSystemWithConfig(cfg config.Config) *System {
	store := storage.NewMemoryStore(cfg.MaxEventsPerScan)
	runner := scanner.NewRunner(cfg, store)
	return &System{
		cfg:     cfg,
		store:   store,
		runner:  runner,
		handler: handler.New(cfg, store, runner),
	}
}

// Name returns the module identifier.
func (s *System) Name() string { return "anont" }

// Start validates configuration, creates the artifact directory, and probes
// for the engine binary.
func (s *System) Start(ctx context.Context) error {
	if err := s.cfg.Validate(); err != nil {
		return err
	}
	if !s.cfg.Enabled {
		logging.Z().Info("anont: module disabled (ANONT_ENABLED=false)")
		return nil
	}
	if err := os.MkdirAll(s.cfg.AbsOutputDir(), 0o750); err != nil {
		return fmt.Errorf("anont: create output dir: %w", err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	probe := s.runner.Probe(probeCtx)
	if !probe.Available {
		logging.Z().Warn(fmt.Sprintf("anont: module enabled but %s", probe.Error))
		return nil
	}
	version := probe.Version
	if version == "" {
		version = "unknown version"
	}
	logging.Z().Info(fmt.Sprintf("anont: module started (binary=%s version=%s output=%s max_concurrent=%d)",
		probe.Path, version, s.cfg.AbsOutputDir(), s.cfg.MaxConcurrent))
	return nil
}

// Stop cancels running scans and waits for their workers to exit.
func (s *System) Stop() error {
	s.runner.Shutdown()
	logging.Z().Info("anont: module stopped")
	return nil
}

// SetKVStore wires the platform KV store so scan metadata survives restarts.
func (s *System) SetKVStore(kv platformstore.KVStore) {
	s.store.ConfigureKV(kv, kvPrefix)
}

// RegisterRoutes registers the module's HTTP routes on an authenticated group.
func (s *System) RegisterRoutes(group *gin.RouterGroup) {
	s.handler.RegisterRoutes(group)
}

// Handler returns the HTTP handler.
func (s *System) Handler() *handler.Handler { return s.handler }

// Config returns the effective module configuration.
func (s *System) Config() config.Config { return s.cfg }
