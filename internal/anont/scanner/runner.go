package scanner

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/storage"
	"axiomnizam.bitbd.net/axiomnizam/internal/logging"
)

const (
	maxLogTail         = 50
	maxScanLineBytes   = 8 * 1024 * 1024
	maxProbeOutputSize = 4096
)

// ProbeResult describes whether the engine binary can be executed.
type ProbeResult struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Runner executes ANONT scans as child processes.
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

// Probe locates the ANONT engine binary and records its version. The result is cached.
func (r *Runner) Probe(ctx context.Context) ProbeResult {
	r.probeOnce.Do(func() {
		path, err := exec.LookPath(r.cfg.Binary)
		if err != nil {
			r.probe = ProbeResult{
				Available: false,
				Error:     fmt.Sprintf("ANONT engine binary %q not found in PATH: %v", r.cfg.Binary, err),
			}
			return
		}
		result := ProbeResult{Available: true, Path: path}

		probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		out, err := exec.CommandContext(probeCtx, path, "--version").CombinedOutput()
		if len(out) > maxProbeOutputSize {
			out = out[:maxProbeOutputSize]
		}
		if err != nil {
			result.Error = fmt.Sprintf("%s --version failed: %v", r.cfg.Binary, err)
		}
		result.Version = firstLine(string(out))
		r.probe = result
	})
	return r.probe
}

// Available reports whether the binary was found by Probe.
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
		r.finish(scan, models.StatusFailed, fmt.Sprintf("create output dir: %v", err), 0, nil, nil, 0)
		return
	}

	events, err := os.OpenFile(eventsFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		r.finish(scan, models.StatusFailed, fmt.Sprintf("open events file: %v", err), 0, nil, nil, 0)
		return
	}
	defer events.Close()

	args := BuildArgs(scan, r.cfg, baseDir)
	cmd := exec.CommandContext(runCtx, r.cfg.Binary, args...)
	cmd.Dir = baseDir
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if r.cfg.Home != "" {
		cmd.Env = append(cmd.Env, "BBOT_HOME="+r.cfg.Home)
	}
	configureProcess(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		events.Close()
		r.finish(scan, models.StatusFailed, fmt.Sprintf("stdout pipe: %v", err), 0, nil, nil, 0)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		events.Close()
		r.finish(scan, models.StatusFailed, fmt.Sprintf("stderr pipe: %v", err), 0, nil, nil, 0)
		return
	}

	started := time.Now().UTC()
	scan.Status = models.StatusRunning
	scan.StartedAt = &started
	scan.OutputDir = scanDir
	scan.EventsFile = eventsFile
	if err := r.store.Update(scan); err != nil {
		logging.Z().Warn(fmt.Sprintf("anont runner: update running scan=%s err=%v", scan.ID, err))
	}

	if err := cmd.Start(); err != nil {
		events.Close()
		r.finish(scan, models.StatusFailed, fmt.Sprintf("start anont: %v", err), 0, nil, nil, 0)
		return
	}
	scan.PID = cmd.Process.Pid
	_ = r.store.Update(scan)

	var (
		mu     sync.Mutex
		counts = make(map[string]int)
		tail   []string
		total  int
	)

	var readers sync.WaitGroup
	readers.Add(2)

	go func() {
		defer readers.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), maxScanLineBytes)
		for sc.Scan() {
			line := append([]byte(nil), sc.Bytes()...)
			ev, parseErr := models.ParseEvent(line)
			if parseErr != nil || !r.store.AppendEvent(scan.ID, ev) {
				mu.Lock()
				tail = appendTail(tail, strings.TrimSpace(string(line)))
				mu.Unlock()
				continue
			}
			if _, werr := events.Write(append(line, '\n')); werr != nil {
				logging.Z().Warn(fmt.Sprintf("anont runner: write events scan=%s err=%v", scan.ID, werr))
			}
			mu.Lock()
			total++
			counts[ev.Type]++
			mu.Unlock()
		}
	}()

	go func() {
		defer readers.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 16*1024), 256*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			mu.Lock()
			tail = appendTail(tail, line)
			mu.Unlock()
		}
	}()

	readers.Wait()
	waitErr := cmd.Wait()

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
	case runCtx.Err() == context.DeadlineExceeded:
		status = models.StatusFailed
		message = fmt.Sprintf("scan timed out after %s", timeout)
	case waitErr != nil:
		status = models.StatusFailed
		message = fmt.Sprintf("anont exited with error: %v", waitErr)
		if len(finalTail) > 0 {
			message += ": " + finalTail[len(finalTail)-1]
		}
	}
	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		exitCode = exitErr.ExitCode()
	}
	r.finish(scan, status, message, exitCode, finalCounts, finalTail, finalTotal)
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

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}
