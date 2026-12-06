package anont_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/scanner"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/storage"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.OutputDir = t.TempDir()
	cfg.Timeout = 10 * time.Second
	cfg.MaxTimeout = time.Minute
	cfg.MaxConcurrent = 2
	cfg.AllowedPresets = []string{"subdomain-enum", "web"}
	cfg.AllowedModules = []string{"http"}
	cfg.AllowedFlags = []string{"safe", "passive"}
	return cfg
}

func TestNormalizeRequestRejectsUnsafeInput(t *testing.T) {
	cfg := testConfig(t)

	cases := []models.ScanRequest{
		{Targets: nil},
		{Targets: []string{"-evil"}},
		{Targets: []string{"example.com; rm -rf /"}},
		{Targets: []string{"example.com"}, Preset: "kitchen-sink"},
		{Targets: []string{"example.com"}, Modules: []string{"portscan"}},
		{Targets: []string{"example.com"}, Flags: []string{"deadly"}},
		{Targets: []string{"example.com"}, Name: "bad name!"},
		{Targets: []string{"example.com"}, Timeout: "10h"},
	}
	for _, req := range cases {
		if _, err := scanner.NormalizeRequest(req, cfg); err == nil {
			t.Fatalf("expected rejection for %+v", req)
		}
	}
}

func TestNormalizeRequestDefaultsAndArgs(t *testing.T) {
	cfg := testConfig(t)
	scan, err := scanner.NormalizeRequest(models.ScanRequest{
		Targets:  []string{"example.com", "example.com", "https://app.example.com"},
		Presets:  []string{"web"},
		Modules:  []string{"http"},
		Flags:    []string{"safe"},
		FastMode: true,
	}, cfg)
	if err != nil {
		t.Fatalf("NormalizeRequest: %v", err)
	}
	if len(scan.Targets) != 2 {
		t.Fatalf("expected deduplicated targets, got %v", scan.Targets)
	}
	if len(scan.Presets) != 1 || scan.Presets[0] != "web" {
		t.Fatalf("unexpected presets: %v", scan.Presets)
	}

	args := strings.Join(scanner.BuildArgs(scan, cfg, "/tmp/out"), " ")
	for _, want := range []string{"-t example.com https://app.example.com", "-p web", "-m http", "-f safe", "--json", "--no-color", "--yes", "--no-deps", "--fast-mode"} {
		if !strings.Contains(args, want) {
			t.Fatalf("args missing %q: %s", want, args)
		}
	}
}

func TestMemoryStoreEventRing(t *testing.T) {
	store := storage.NewMemoryStore(3)
	scan := &models.Scan{ID: "s1", Name: "s1", Status: models.StatusRunning, CreatedAt: time.Now()}
	if err := store.Create(scan); err != nil {
		t.Fatalf("Create: %v", err)
	}
	for _, typ := range []string{"A", "B", "C", "D"} {
		store.AppendEvent("s1", &models.Event{Type: typ})
	}
	events := store.Events("s1", 10, "")
	if len(events) != 3 {
		t.Fatalf("expected ring cap 3, got %d", len(events))
	}
	if events[0].Type != "D" || events[2].Type != "B" {
		t.Fatalf("unexpected ring order: %v", events)
	}
	if got := store.Events("s1", 10, "b"); len(got) != 1 || got[0].Type != "B" {
		t.Fatalf("type filter failed: %v", got)
	}
}

func TestParseEvent(t *testing.T) {
	cases := []struct {
		line string
		typ  string
	}{
		{`{"type":"DNS_NAME","data":"www.example.com","host":"www.example.com","timestamp":1.5}`, "DNS_NAME"},
		{`{"type":"FINDING","data_json":{"severity":"HIGH","name":"x"}}`, "FINDING"},
		{`{"type":"URL","data":"https://example.com/","tags":["in-scope"]}`, "URL"},
	}
	for _, tc := range cases {
		ev, err := models.ParseEvent([]byte(tc.line))
		if err != nil {
			t.Fatalf("ParseEvent(%s): %v", tc.line, err)
		}
		if ev.Type != tc.typ {
			t.Fatalf("type = %q, want %q", ev.Type, tc.typ)
		}
	}
	if _, err := models.ParseEvent([]byte("not json")); err == nil {
		t.Fatal("expected error for non-JSON line")
	}
}

func TestRunnerEndToEndWithFakeBinary(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-anont.sh")
	body := `#!/bin/sh
echo '{"type":"DNS_NAME","data":"www.example.com","host":"www.example.com","timestamp":1.5,"tags":["in-scope"]}'
echo '{"type":"URL","data":"https://www.example.com/","tags":["in-scope"]}'
echo 'this is a log line, not an event'
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	cfg := testConfig(t)
	cfg.Binary = script

	store := storage.NewMemoryStore(100)
	runner := scanner.NewRunner(cfg, store)

	scan, err := scanner.NormalizeRequest(models.ScanRequest{Targets: []string{"example.com"}}, cfg)
	if err != nil {
		t.Fatalf("NormalizeRequest: %v", err)
	}
	if err := store.Create(scan); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !runner.Start(scan) {
		t.Fatal("runner.Start returned false")
	}

	var final *models.Scan
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, ok := store.Get(scan.ID)
		if ok && got.Status.Terminal() {
			final = got
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if final == nil {
		t.Fatal("scan did not finish in time")
	}
	if final.Status != models.StatusCompleted {
		t.Fatalf("status = %s, error = %s", final.Status, final.Error)
	}
	if final.EventCount != 2 {
		t.Fatalf("event count = %d, want 2", final.EventCount)
	}
	if final.EventCounts["DNS_NAME"] != 1 || final.EventCounts["URL"] != 1 {
		t.Fatalf("unexpected counts: %v", final.EventCounts)
	}
	if events := store.Events(scan.ID, 10, ""); len(events) != 2 {
		t.Fatalf("stored events = %d, want 2", len(events))
	}
	if final.EventsFile == "" {
		t.Fatal("events file not recorded")
	}
	raw, err := os.ReadFile(final.EventsFile)
	if err != nil {
		t.Fatalf("read events file: %v", err)
	}
	if lines := strings.Count(string(raw), "\n"); lines != 2 {
		t.Fatalf("events file lines = %d, want 2", lines)
	}
}
