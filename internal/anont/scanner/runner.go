package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/storage"
	"axiomnizam.bitbd.net/axiomnizam/internal/logging"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/engine"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
)

const (
	maxLogTail       = 50
	maxScanLineBytes = 8 * 1024 * 1024
)

// ProbeResult describes the embedded recon engine's availability. The
// native Go engine is always available; Path/Version are kept so the HTTP
// status schema stays stable for existing API clients.
type ProbeResult struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Runner executes ANONT scans with the embedded native Go recon engine.
type Runner struct {
	cfg   config.Config
	store storage.Store

	sem     chan struct{}
	wg      sync.WaitGroup
	mu      sync.Mutex
	cancels map[string]context.CancelFunc

	probeOnce sync.Once
	probe     ProbeResult
}

// NewRunner creates a Runner. The semaphore enforces MaxConcurrent.
func NewRunner(cfg config.Config, store storage.Store) *Runner {
	concurrency := cfg.MaxConcurrent
	if concurrency < 1 {
		concurrency = 1
	}
	return &Runner{
		cfg:     cfg,
		store:   store,
		sem:     make(chan struct{}, concurrency),
		cancels: make(map[string]context.CancelFunc),
	}
}

// Config returns the runner configuration.
func (r *Runner) Config() config.Config { return r.cfg }

// Probe reports the embedded engine. It never fails; it exists for API
// compatibility with the previous child-process implementation.
func (r *Runner) Probe(ctx context.Context) ProbeResult {
	r.probeOnce.Do(func() {
		r.probe = ProbeResult{
			Available: true,
			Path:      "native",
			Version:   "embedded-go-engine",
		}
	})
	return r.probe
}

// Available reports whether the engine can run scans.
func (r *Runner) Available(ctx context.Context) bool {
	return r.Probe(ctx).Available
}

// Start launches a scan asynchronously. It returns false when the
// concurrency limit has been reached.
func (r *Runner) Start(scan *models.Scan) bool {
	select {
	case r.sem <- struct{}{}:
	default:
		return false
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.cancels[scan.ID] = cancel
	r.mu.Unlock()

	r.wg.Add(1)
	go r.run(ctx, scan.Clone())
	return true
}

// Cancel requests cancellation of a running scan.
func (r *Runner) Cancel(scanID string) bool {
	r.mu.Lock()
	cancel, ok := r.cancels[scanID]
	r.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// Shutdown cancels every running scan and waits for the workers to exit.
func (r *Runner) Shutdown() {
	r.mu.Lock()
	for _, cancel := range r.cancels {
		cancel()
	}
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *Runner) run(ctx context.Context, scan *models.Scan) {
	defer r.wg.Done()
	defer func() {
		r.mu.Lock()
		delete(r.cancels, scan.ID)
		r.mu.Unlock()
		<-r.sem
	}()

	timeout := scan.Timeout
	if timeout <= 0 {
		timeout = r.cfg.Timeout
	}
	if timeout <= 0 {
		timeout = config.DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	baseDir := filepath.Join(r.cfg.AbsOutputDir(), scan.ID)
	eventsFile := filepath.Join(baseDir, "events.ndjson")
	scanDir := filepath.Join(baseDir, scan.Name)
	if err := os.MkdirAll(baseDir, 0o750); err != nil {
		r.finish(scan, models.StatusFailed, fmt.Sprintf("create output dir: %v", err), 1, nil, nil, 0)
		return
	}

	events, err := os.OpenFile(eventsFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		r.finish(scan, models.StatusFailed, fmt.Sprintf("open events file: %v", err), 1, nil, nil, 0)
		return
	}
	defer events.Close()

	started := time.Now().UTC()
	scan.Status = models.StatusRunning
	scan.StartedAt = &started
	scan.OutputDir = scanDir
	scan.EventsFile = eventsFile
	if err := r.store.Update(scan); err != nil {
		logging.Z().Warn(fmt.Sprintf("anont runner: update running scan=%s err=%v", scan.ID, err))
	}

	var (
		mu     sync.Mutex
		counts = make(map[string]int)
		tail   []string
		total  int
	)

	sink := func(ev *event.Event) error {
		model := toModelEvent(ev)
		if !r.store.AppendEvent(scan.ID, model) {
			return nil
		}
		line, err := json.Marshal(model)
		if err != nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if len(line) > maxScanLineBytes {
			return nil
		}
		if _, werr := events.Write(append(line, '\n')); werr != nil {
			return fmt.Errorf("write events file: %w", werr)
		}
		total++
		counts[model.Type]++
		return nil
	}

	logger := func(line string) {
		mu.Lock()
		tail = appendTail(tail, line)
		mu.Unlock()
	}

	spec := engine.Spec{
		Targets:  scan.Targets,
		Presets:  scan.Presets,
		Modules:  scan.Modules,
		Flags:    scan.Flags,
		FastMode: scan.FastMode,
		Logger:   logger,
	}
	_, runErr := engine.Run(runCtx, r.engineConfig(scan), spec, sink)

	mu.Lock()
	finalCounts := make(map[string]int, len(counts))
	for k, v := range counts {
		finalCounts[k] = v
	}
	finalTail := append([]string(nil), tail...)
	finalTotal := total
	mu.Unlock()

	if finalTotal == 0 {
		finalCounts = nil
	}

	status := models.StatusCompleted
	message := ""
	exitCode := 0
	switch {
	case ctx.Err() == context.Canceled:
		status = models.StatusCancelled
		message = "scan cancelled"
		exitCode = 130
	case runCtx.Err() == context.DeadlineExceeded:
		status = models.StatusFailed
		message = fmt.Sprintf("scan timed out after %s", timeout)
		exitCode = 1
	case runErr != nil:
		status = models.StatusFailed
		message = runErr.Error()
		exitCode = 1
	}
	r.finish(scan, status, message, exitCode, finalCounts, finalTail, finalTotal)
}

func (r *Runner) engineConfig(scan *models.Scan) bbotconfig.Config {
	cfg := bbotconfig.Default()
	cfg.ScanID = scan.ID
	cfg.Targets = append([]string(nil), scan.Targets...)
	if r.cfg.EngineWorkers > 0 {
		cfg.MaxWorkers = r.cfg.EngineWorkers
	}
	if r.cfg.WordlistPath != "" {
		cfg.WordlistPath = r.cfg.WordlistPath
	}
	if len(r.cfg.PortscanPorts) > 0 {
		cfg.PortscanPorts = append([]int(nil), r.cfg.PortscanPorts...)
	}
	if r.cfg.HTTPTimeout > 0 {
		cfg.HTTPTimeout = r.cfg.HTTPTimeout
	}
	if r.cfg.DNSTimeout > 0 {
		cfg.DNSTimeout = r.cfg.DNSTimeout
	}
	if len(r.cfg.DNSNameservers) > 0 {
		cfg.DNSNameservers = append([]string(nil), r.cfg.DNSNameservers...)
	}
	if r.cfg.CertSpotterAPIKey != "" {
		cfg.APIKeys["certspotter"] = r.cfg.CertSpotterAPIKey
	}
	if r.cfg.OTXAPIKey != "" {
		cfg.APIKeys["otx"] = r.cfg.OTXAPIKey
	}
	for module, key := range r.cfg.ModuleAPIKeys {
		if key != "" {
			cfg.APIKeys[module] = key
		}
	}
	cfg.URLScanURLs = r.cfg.URLScanURLs
	cfg.EmitRawDNSRecords = r.cfg.EmitRawDNSRecords
	return cfg
}

func toModelEvent(ev *event.Event) *models.Event {
	if ev == nil {
		return nil
	}
	return &models.Event{
		Type:          string(ev.Type),
		UUID:          ev.UUID,
		Data:          ev.Data,
		DataJSON:      ev.DataJSON,
		Host:          ev.Host,
		Port:          ev.Port,
		ScopeDistance: ev.ScopeDistance,
		Timestamp:     ev.Timestamp,
		Tags:          ev.TagList(),
		Module:        ev.Module,
		Parent:        ev.ParentID,
	}
}

// finish writes the terminal state.
func (r *Runner) finish(scan *models.Scan, status models.ScanStatus, message string, exitCode int, counts map[string]int, tail []string, total int) {
	finished := time.Now().UTC()
	scan.Status = status
	scan.FinishedAt = &finished
	scan.ExitCode = exitCode
	scan.Error = message
	if counts != nil {
		scan.EventCounts = counts
	}
	if tail != nil {
		scan.LogTail = tail
	}
	scan.EventCount = total
	if err := r.store.Update(scan); err != nil {
		logging.Z().Warn(fmt.Sprintf("anont runner: update finished scan=%s err=%v", scan.ID, err))
	}
	if status == models.StatusFailed {
		logging.Z().Warn(fmt.Sprintf("anont scan %s failed: %s", scan.ID, message))
	} else {
		logging.Z().Info(fmt.Sprintf("anont scan %s %s (events=%d)", scan.ID, status, scan.EventCount))
	}
}

func appendTail(tail []string, line string) []string {
	if line == "" {
		return tail
	}
	tail = append(tail, line)
	if len(tail) > maxLogTail {
		tail = tail[len(tail)-maxLogTail:]
	}
	return tail
}
