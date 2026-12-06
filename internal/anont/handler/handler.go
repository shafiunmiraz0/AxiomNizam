// Package handler exposes the ANONT module over HTTP.
package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/scanner"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/storage"

	"github.com/gin-gonic/gin"
)

const maxEventListLimit = 2000

var presetDescriptions = map[string]string{
	"subdomain-enum": "Passive APIs plus recursive DNS brute-force",
	"web":            "Quick, non-intrusive web scan",
	"spider":         "Recursive web spider / crawler",
	"email-enum":     "Enumerate email addresses from APIs and scraping",
	"cloud-enum":     "Enumerate cloud storage buckets",
	"code-enum":      "Enumerate code repositories and secrets",
	"tech-detect":    "Fingerprint web technologies",
	"fast":           "Minimal, fast preset",
	"wayback":        "Historical URLs from the Wayback Machine",
	"baddns":         "DNS-based vulnerability checks",
}

// Handler implements the ANONT REST API.
type Handler struct {
	cfg    config.Config
	store  storage.Store
	runner *scanner.Runner
}

// New creates a handler.
func New(cfg config.Config, store storage.Store, runner *scanner.Runner) *Handler {
	return &Handler{cfg: cfg, store: store, runner: runner}
}

// RegisterRoutes wires all routes onto an authenticated router group.
func (h *Handler) RegisterRoutes(group *gin.RouterGroup) {
	group.GET("/status", h.Status)
	group.GET("/health", h.Status)
	group.GET("/presets", h.ListPresets)
	group.GET("/modules", h.ListModules)
	group.GET("/stats", h.Stats)

	group.GET("/scans", h.ListScans)
	group.POST("/scans", h.CreateScan)
	group.GET("/scans/:id", h.GetScan)
	group.POST("/scans/:id/cancel", h.CancelScan)
	group.DELETE("/scans/:id", h.DeleteScan)
	group.GET("/scans/:id/events", h.ListEvents)
}

// Status GET /api/v1/anont/status
func (h *Handler) Status(c *gin.Context) {
	ctx, cancel := contextWithTimeout(c, 20*time.Second)
	defer cancel()

	probe := h.runner.Probe(ctx)
	running := h.countRunning()
	c.JSON(http.StatusOK, StatusResponse{
		Status:         "success",
		Enabled:        h.cfg.Enabled,
		Available:      probe.Available,
		Binary:         h.cfg.Binary,
		Probe:          probe,
		OutputDir:      h.cfg.AbsOutputDir(),
		DefaultPreset:  h.cfg.DefaultPreset,
		Timeout:        h.cfg.Timeout.String(),
		MaxTimeout:     h.cfg.MaxTimeout.String(),
		MaxConcurrent:  h.cfg.MaxConcurrent,
		MaxTargets:     h.cfg.MaxTargets,
		Running:        running,
		RetainedEvents: h.cfg.MaxEventsPerScan,
		AllowedPresets: h.cfg.AllowedPresets,
		AllowedModules: h.cfg.AllowedModules,
		AllowedFlags:   h.cfg.AllowedFlags,
	})
}

// ListPresets GET /api/v1/anont/presets
func (h *Handler) ListPresets(c *gin.Context) {
	presets := make([]PresetInfo, 0, len(h.cfg.AllowedPresets))
	for _, name := range h.cfg.AllowedPresets {
		presets = append(presets, PresetInfo{Name: name, Description: presetDescriptions[name]})
	}
	c.JSON(http.StatusOK, PresetsResponse{Status: "success", Presets: presets, Total: len(presets)})
}

// ListModules GET /api/v1/anont/modules
func (h *Handler) ListModules(c *gin.Context) {
	note := ""
	if len(h.cfg.AllowedModules) == 0 {
		note = "no individual modules are allowlisted; use presets or set ANONT_ALLOWED_MODULES"
	}
	c.JSON(http.StatusOK, ModulesResponse{
		Status:  "success",
		Modules: h.cfg.AllowedModules,
		Flags:   h.cfg.AllowedFlags,
		Note:    note,
	})
}

// ListScans GET /api/v1/anont/scans
func (h *Handler) ListScans(c *gin.Context) {
	statusFilter := models.ScanStatus(strings.ToLower(strings.TrimSpace(c.Query("status"))))
	limit := parseLimit(c.Query("limit"), 100, 1000)

	all := h.store.List()
	out := make([]*models.Scan, 0, len(all))
	for _, scan := range all {
		if statusFilter != "" && scan.Status != statusFilter {
			continue
		}
		out = append(out, scan)
		if len(out) >= limit {
			break
		}
	}
	c.JSON(http.StatusOK, ScanListResponse{Status: "success", Scans: out, Total: len(out)})
}

// CreateScan POST /api/v1/anont/scans
func (h *Handler) CreateScan(c *gin.Context) {
	if !h.cfg.Enabled {
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "anont module is disabled"})
		return
	}

	ctx, cancel := contextWithTimeout(c, 20*time.Second)
	probe := h.runner.Probe(ctx)
	cancel()
	if !probe.Available {
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: probe.Error})
		return
	}

	var req models.ScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "invalid request body: " + err.Error()})
		return
	}

	scan, err := scanner.NormalizeRequest(req, h.cfg)
	if err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	if err := h.store.Create(scan); err != nil {
		c.JSON(http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		return
	}

	if !h.runner.Start(scan) {
		scan.Status = models.StatusFailed
		scan.Error = "maximum concurrent scans reached"
		now := time.Now().UTC()
		scan.FinishedAt = &now
		_ = h.store.Update(scan)
		c.JSON(http.StatusTooManyRequests, ErrorResponse{Error: scan.Error})
		return
	}

	// The runner may already have marked the scan running.
	if current, ok := h.store.Get(scan.ID); ok {
		scan = current
	}
	c.JSON(http.StatusAccepted, ScanResponse{Status: "accepted", Scan: scan})
}

// GetScan GET /api/v1/anont/scans/:id
func (h *Handler) GetScan(c *gin.Context) {
	scan, ok := h.store.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, ErrorResponse{Error: "scan not found"})
		return
	}
	c.JSON(http.StatusOK, ScanResponse{Status: "success", Scan: scan})
}

// CancelScan POST /api/v1/anont/scans/:id/cancel
func (h *Handler) CancelScan(c *gin.Context) {
	scan, ok := h.store.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, ErrorResponse{Error: "scan not found"})
		return
	}
	if scan.Status.Terminal() {
		c.JSON(http.StatusConflict, ErrorResponse{Error: "scan is already " + string(scan.Status)})
		return
	}
	if !h.runner.Cancel(scan.ID) {
		c.JSON(http.StatusConflict, ErrorResponse{Error: "scan is not running"})
		return
	}
	c.JSON(http.StatusAccepted, MessageResponse{Status: "cancelling", Message: "cancellation requested"})
}

// DeleteScan DELETE /api/v1/anont/scans/:id
func (h *Handler) DeleteScan(c *gin.Context) {
	scan, ok := h.store.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, ErrorResponse{Error: "scan not found"})
		return
	}
	if !scan.Status.Terminal() {
		c.JSON(http.StatusConflict, ErrorResponse{Error: "cancel the scan before deleting it"})
		return
	}
	if err := h.store.Delete(scan.ID); err != nil {
		c.JSON(http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, MessageResponse{Status: "deleted", Message: "scan deleted"})
}

// ListEvents GET /api/v1/anont/scans/:id/events?limit=200&type=DNS_NAME
func (h *Handler) ListEvents(c *gin.Context) {
	scan, ok := h.store.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, ErrorResponse{Error: "scan not found"})
		return
	}
	limit := parseLimit(c.Query("limit"), 200, maxEventListLimit)
	events := h.store.Events(scan.ID, limit, c.Query("type"))
	c.JSON(http.StatusOK, EventListResponse{
		Status:     "success",
		ScanID:     scan.ID,
		Events:     events,
		Total:      len(events),
		EventCount: scan.EventCount,
	})
}

// Stats GET /api/v1/anont/stats
func (h *Handler) Stats(c *gin.Context) {
	scans := h.store.List()
	resp := StatsResponse{Status: "success", EventsByType: map[string]int{}}
	for _, scan := range scans {
		resp.TotalScans++
		switch scan.Status {
		case models.StatusRunning:
			resp.Running++
		case models.StatusCompleted:
			resp.Completed++
		case models.StatusFailed:
			resp.Failed++
		case models.StatusCancelled:
			resp.Cancelled++
		}
		resp.TotalEvents += scan.EventCount
		for eventType, count := range h.store.EventStats(scan.ID) {
			resp.EventsByType[eventType] += count
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) countRunning() int {
	running := 0
	for _, scan := range h.store.List() {
		if scan.Status == models.StatusRunning || scan.Status == models.StatusQueued {
			running++
		}
	}
	return running
}

func parseLimit(raw string, fallback, max int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	if v > max {
		return max
	}
	return v
}

func contextWithTimeout(c *gin.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), d)
}
