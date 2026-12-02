package systemaudit

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDefaultPolicySelectsLevelsAndOmitsStages(t *testing.T) {
	policy := DefaultPolicy(LevelMetadata)

	requestReceived := &Event{
		Verb:       "get",
		RequestURI: "/api/v1/workloads",
		Stage:      StageRequestReceived,
		User:       UserInfo{Username: "alice"},
	}
	if _, omit := policy.Evaluate(requestReceived); !omit {
		t.Fatalf("expected RequestReceived to be omitted by default policy")
	}

	responseComplete := &Event{
		Verb:       "get",
		RequestURI: "/api/v1/workloads",
		Stage:      StageResponseComplete,
		User:       UserInfo{Username: "alice"},
	}
	level, omit := policy.Evaluate(responseComplete)
	if omit {
		t.Fatalf("expected ResponseComplete not to be omitted")
	}
	if level != LevelMetadata {
		t.Fatalf("expected Metadata level, got %q", level)
	}

	sensitive := &Event{
		Verb:       "post",
		RequestURI: "/auth/login",
		Stage:      StageResponseComplete,
		User:       UserInfo{Username: "alice"},
	}
	level, _ = policy.Evaluate(sensitive)
	if level != LevelRequest {
		t.Fatalf("expected sensitive endpoint to use Request level, got %q", level)
	}
}

func TestLoadPolicyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit-policy.yaml")
	content := `apiVersion: audit.k8s.io/v1
kind: Policy
rules:
  - level: None
    nonResourceURLs:
      - /health*
  - level: Request
    nonResourceURLs:
      - /api/v1/iam/*
    omitStages:
      - RequestReceived
  - level: Metadata
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}

	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}

	health := &Event{RequestURI: "/health", Stage: StageResponseComplete}
	if level, _ := policy.Evaluate(health); level != LevelNone {
		t.Fatalf("expected health to be excluded, got %q", level)
	}

	iam := &Event{RequestURI: "/api/v1/iam/users", Stage: StageResponseComplete, Verb: "get"}
	if level, _ := policy.Evaluate(iam); level != LevelRequest {
		t.Fatalf("expected IAM request level, got %q", level)
	}

	other := &Event{RequestURI: "/api/v1/workloads", Stage: StageResponseComplete, Verb: "get"}
	if level, _ := policy.Evaluate(other); level != LevelMetadata {
		t.Fatalf("expected metadata level, got %q", level)
	}
}

func TestLoggerWritesDateWiseFile(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(Config{
		Enabled:      true,
		Dir:          dir,
		Level:        LevelMetadata,
		MaxAgeDays:   30,
		MaxBackups:   10,
		MaxBodyBytes: 1024,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer logger.Close()

	logger.Record(Event{
		AuditID:    "test-audit-id",
		Stage:      StageResponseComplete,
		RequestURI: "/api/v1/workloads",
		Verb:       "get",
		User:       UserInfo{Username: "alice"},
	})

	today := time.Now().UTC().Format(auditDateLayout)
	path := filepath.Join(dir, "audit-"+today+".log")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected date-wise file %s: %v", path, err)
	}

	events, err := logger.ReadEvents(today, 10)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].AuditID != "test-audit-id" {
		t.Fatalf("unexpected audit ID %q", events[0].AuditID)
	}
}

func TestMiddlewareCapturesRequestAndRedactsSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	logger, err := New(Config{
		Enabled:      true,
		Dir:          dir,
		Level:        LevelRequest,
		MaxAgeDays:   30,
		MaxBackups:   10,
		MaxBodyBytes: 4096,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer logger.Close()

	router := gin.New()
	router.Use(logger.Middleware())
	router.POST("/auth/login", func(c *gin.Context) {
		c.Set("username", "alice")
		c.Set("roles", []string{"admin"})
		c.JSON(http.StatusCreated, gin.H{"status": "ok"})
	})

	body := []byte(`{"username":"alice","password":"hunter2","nested":{"refreshToken":"abc"}}`)
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "203.0.113.10")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("unexpected status %d", rec.Code)
	}

	today := time.Now().UTC().Format(auditDateLayout)
	events, err := logger.ReadEvents(today, 10)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}

	ev := events[0]
	if ev.Verb != "create" {
		t.Fatalf("expected verb create, got %q", ev.Verb)
	}
	if ev.User.Username != "alice" {
		t.Fatalf("expected user alice, got %q", ev.User.Username)
	}
	if ev.ResponseStatus == nil || ev.ResponseStatus.Code != http.StatusCreated {
		t.Fatalf("unexpected response status: %+v", ev.ResponseStatus)
	}
	if len(ev.SourceIPs) == 0 || ev.SourceIPs[0] != "203.0.113.10" {
		t.Fatalf("unexpected source IPs: %v", ev.SourceIPs)
	}

	requestObject, ok := ev.RequestObject.(map[string]interface{})
	if !ok {
		t.Fatalf("expected request body object, got %T", ev.RequestObject)
	}
	if requestObject["password"] != redactedValue {
		t.Fatalf("expected password to be redacted, got %v", requestObject["password"])
	}
	nested, ok := requestObject["nested"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected nested object, got %T", requestObject["nested"])
	}
	if nested["refreshToken"] != redactedValue {
		t.Fatalf("expected refreshToken to be redacted, got %v", nested["refreshToken"])
	}

	// Ensure the audit file is valid JSONL.
	raw, err := os.ReadFile(filepath.Join(dir, "audit-"+today+".log"))
	if err != nil {
		t.Fatalf("read audit file: %v", err)
	}
	var decoded Event
	if err := json.Unmarshal(bytes.TrimSpace(raw), &decoded); err != nil {
		t.Fatalf("audit file is not valid JSON: %v", err)
	}
}
