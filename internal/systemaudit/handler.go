package systemaudit

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Handler exposes read-only endpoints for inspecting system audit logs.
type Handler struct {
	logger *Logger
}

// NewHandler creates an audit inspection handler.
func NewHandler(logger *Logger) *Handler {
	return &Handler{logger: logger}
}

// ListFiles handles GET .../system/files.
func (h *Handler) ListFiles(c *gin.Context) {
	if !h.ready(c) {
		return
	}
	files, err := h.logger.ListFiles()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"directory": h.logger.Dir(),
		"count":     len(files),
		"files":     files,
	})
}

// ListEvents handles GET .../system/events?date=YYYY-MM-DD&limit=100.
func (h *Handler) ListEvents(c *gin.Context) {
	if !h.ready(c) {
		return
	}

	date := c.DefaultQuery("date", time.Now().UTC().Format(auditDateLayout))
	if _, err := time.Parse(auditDateLayout, date); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid date: expected YYYY-MM-DD"})
		return
	}

	limit := 100
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}

	events, err := h.logger.ReadEvents(date, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"date":   date,
		"count":  len(events),
		"events": events,
	})
}

// GetStatus handles GET .../system/status.
func (h *Handler) GetStatus(c *gin.Context) {
	if !h.ready(c) {
		return
	}

	cfg := h.logger.Config()
	files, _ := h.logger.ListFiles()
	c.JSON(http.StatusOK, gin.H{
		"enabled":      true,
		"directory":    cfg.Dir,
		"currentFile":  h.logger.CurrentFile(),
		"level":        cfg.Level,
		"policyFile":   cfg.PolicyFile,
		"policyRules":  h.logger.PolicyRuleCount(),
		"maxAgeDays":   cfg.MaxAgeDays,
		"maxBackups":   cfg.MaxBackups,
		"maxSizeMB":    cfg.MaxSizeMB,
		"maxBodyBytes": cfg.MaxBodyBytes,
		"skipPaths":    cfg.SkipPaths,
		"fileCount":    len(files),
	})
}

func (h *Handler) ready(c *gin.Context) bool {
	if h == nil || h.logger == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "system audit logging is disabled"})
		return false
	}
	return true
}
