package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/client"
	"axiomnizam.bitbd.net/axiomnizam/internal/output"

	"github.com/spf13/cobra"
)

// ── Command definitions ──────────────────────────────────────────────

const anontAPIPrefix = "/api/v1/anont"

var anontCmd = &cobra.Command{
	Use:   "anont",
	Short: "Run ANONT recon / OSINT scans",
	Long: `Manage ANONT (Axiom Nizam OSINT) attack-surface discovery scans through the AxiomNizam API.

The server shells out to the BBOT engine using a strict allowlist of presets,
modules, and flags. Scan artifacts (events.ndjson + engine output) are written
under ANONT_OUTPUT_DIR on the server.

Examples:
  axiomnizamctl anont status
  axiomnizamctl anont scan example.com --preset subdomain-enum --wait
  axiomnizamctl anont scans --status running
  axiomnizamctl anont events <scan-id> --type DNS_NAME`,
}

var anontStatusCmd = &cobra.Command{
	Use:     "status",
	Aliases: []string{"health"},
	Short:   "Show module status, limits, and binary availability",
	RunE: func(cmd *cobra.Command, args []string) error {
		return anontGetAndPrint("/status")
	},
}

var anontPresetsCmd = &cobra.Command{
	Use:   "presets",
	Short: "List allowlisted ANONT presets",
	RunE: func(cmd *cobra.Command, args []string) error {
		return anontGetAndPrint("/presets")
	},
}

var anontModulesCmd = &cobra.Command{
	Use:   "modules",
	Short: "List allowlisted modules and flags",
	RunE: func(cmd *cobra.Command, args []string) error {
		return anontGetAndPrint("/modules")
	},
}

var anontStatsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Show module-wide scan and event counters",
	RunE: func(cmd *cobra.Command, args []string) error {
		return anontGetAndPrint("/stats")
	},
}

var (
	anontListStatus string
	anontListLimit  int
)

var anontScansCmd = &cobra.Command{
	Use:     "scans",
	Aliases: []string{"list", "ls"},
	Short:   "List scans",
	RunE: func(cmd *cobra.Command, args []string) error {
		path := fmt.Sprintf("/scans?limit=%d", anontListLimit)
		if strings.TrimSpace(anontListStatus) != "" {
			path += "&status=" + strings.ToLower(strings.TrimSpace(anontListStatus))
		}

		var list anontScanList
		if err := anontRequest("GET", path, nil, &list); err != nil {
			return err
		}
		return printANONTScans(list.Scans)
	},
}

var (
	anontCreateTargets     []string
	anontCreatePreset      string
	anontCreatePresets     []string
	anontCreateModules     []string
	anontCreateFlags       []string
	anontCreateName        string
	anontCreateDescription string
	anontCreateTimeout     string
	anontCreateFastMode    bool
	anontCreateWait        bool
	anontCreateInterval    time.Duration
)

var anontScanCmd = &cobra.Command{
	Use:     "scan [targets...]",
	Aliases: []string{"create", "run"},
	Short:   "Start a new recon scan",
	Long: `Start a ANONT scan.

Targets may be passed as arguments and/or with --target. Supported forms
include domains, IPs/CIDRs, URLs, host:port, emails, and TYPE:value selectors.
Only allowlisted presets, modules, and flags are accepted by the server.

Examples:
  axiomnizamctl anont scan example.com
  axiomnizamctl anont scan example.com api.example.com -p subdomain-enum --wait
  axiomnizamctl anont scan --target 10.0.0.0/24 --preset web --fast-mode`,
	RunE: func(cmd *cobra.Command, args []string) error {
		targets := uniqueStrings(append(append([]string{}, args...), anontCreateTargets...))
		if len(targets) == 0 {
			return NewCommandError(ErrInvalidInput, "At least one target is required", "Pass targets as arguments or with --target")
		}

		payload := map[string]interface{}{
			"targets":   targets,
			"fast_mode": anontCreateFastMode,
		}
		if strings.TrimSpace(anontCreateName) != "" {
			payload["name"] = strings.TrimSpace(anontCreateName)
		}
		if strings.TrimSpace(anontCreateDescription) != "" {
			payload["description"] = strings.TrimSpace(anontCreateDescription)
		}
		if strings.TrimSpace(anontCreateTimeout) != "" {
			payload["timeout"] = strings.TrimSpace(anontCreateTimeout)
		}
		if preset := strings.ToLower(strings.TrimSpace(anontCreatePreset)); preset != "" {
			payload["preset"] = preset
		}
		if presets := uniqueStrings(splitANONTList(anontCreatePresets)); len(presets) > 0 {
			payload["presets"] = presets
		}
		if modules := uniqueStrings(splitANONTList(anontCreateModules)); len(modules) > 0 {
			payload["modules"] = modules
		}
		if flags := uniqueStrings(splitANONTList(anontCreateFlags)); len(flags) > 0 {
			payload["flags"] = flags
		}

		var resp anontScanResponse
		if err := anontRequest("POST", "/scans", payload, &resp); err != nil {
			return err
		}
		if resp.Scan == nil {
			return NewCommandError(ErrServerError, "Server did not return a scan")
		}

		printSuccessMessage(
			fmt.Sprintf("Scan accepted: %s (%s)", resp.Scan.Name, resp.Scan.ID),
			fmt.Sprintf("status=%s targets=%d preset=%s", resp.Scan.Status, len(resp.Scan.Targets), strings.Join(resp.Scan.Presets, ",")),
		)

		if anontCreateWait {
			return anontWatchScan(cmd.Context(), resp.Scan.ID, anontCreateInterval)
		}
		return printANONTScan(*resp.Scan)
	},
}

var (
	anontEventsLimit int
	anontEventsType  string
)

var anontEventsCmd = &cobra.Command{
	Use:   "events SCAN_ID",
	Short: "List retained events for a scan",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := fmt.Sprintf("/scans/%s/events?limit=%d", args[0], anontEventsLimit)
		if strings.TrimSpace(anontEventsType) != "" {
			path += "&type=" + strings.ToUpper(strings.TrimSpace(anontEventsType))
		}
		var resp anontEventList
		if err := anontRequest("GET", path, nil, &resp); err != nil {
			return err
		}
		return printANONTEvents(resp.Events, resp.EventCount)
	},
}

var anontGetCmd = &cobra.Command{
	Use:   "get SCAN_ID",
	Short: "Get scan details",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var resp anontScanResponse
		if err := anontRequest("GET", "/scans/"+args[0], nil, &resp); err != nil {
			return err
		}
		if resp.Scan == nil {
			return NewCommandError(ErrNotFound, "Scan not found")
		}
		return printANONTScan(*resp.Scan)
	},
}

var (
	anontCancelYes bool
	anontDeleteYes bool
	anontWatchEach time.Duration
)

var anontCancelCmd = &cobra.Command{
	Use:   "cancel SCAN_ID",
	Short: "Cancel a running or queued scan",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !anontCancelYes && !confirmAction("Cancel scan "+args[0]+"?") {
			printWarningMessage("Cancellation aborted")
			return nil
		}
		var resp map[string]interface{}
		if err := anontRequest("POST", "/scans/"+args[0]+"/cancel", nil, &resp); err != nil {
			return err
		}
		printSuccessMessage("Cancellation requested for scan " + args[0])
		return nil
	},
}

var anontDeleteCmd = &cobra.Command{
	Use:   "delete SCAN_ID",
	Short: "Delete a terminal scan",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !anontDeleteYes && !confirmAction("Delete scan "+args[0]+"? This cannot be undone.") {
			printWarningMessage("Deletion aborted")
			return nil
		}
		var resp map[string]interface{}
		if err := anontRequest("DELETE", "/scans/"+args[0], nil, &resp); err != nil {
			return err
		}
		printSuccessMessage("Scan " + args[0] + " deleted")
		return nil
	},
}

var anontWatchCmd = &cobra.Command{
	Use:   "watch SCAN_ID",
	Short: "Poll a scan until it reaches a terminal state",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return anontWatchScan(cmd.Context(), args[0], anontWatchEach)
	},
}

// ── API helpers ──────────────────────────────────────────────────────

type anontScan struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Targets     []string       `json:"targets"`
	Presets     []string       `json:"presets"`
	Modules     []string       `json:"modules,omitempty"`
	Flags       []string       `json:"flags,omitempty"`
	FastMode    bool           `json:"fast_mode"`
	Timeout     int64          `json:"timeout"`
	Status      string         `json:"status"`
	CreatedAt   string         `json:"created_at"`
	StartedAt   string         `json:"started_at,omitempty"`
	FinishedAt  string         `json:"finished_at,omitempty"`
	ExitCode    int            `json:"exit_code"`
	Error       string         `json:"error,omitempty"`
	PID         int            `json:"pid,omitempty"`
	OutputDir   string         `json:"output_dir,omitempty"`
	EventsFile  string         `json:"events_file,omitempty"`
	EventCount  int            `json:"event_count"`
	EventCounts map[string]int `json:"event_counts,omitempty"`
	LogTail     []string       `json:"log_tail,omitempty"`
}

type anontScanResponse struct {
	Status string     `json:"status"`
	Scan   *anontScan `json:"scan"`
}

type anontScanList struct {
	Status string      `json:"status"`
	Scans  []anontScan `json:"scans"`
	Total  int         `json:"total"`
}

type anontEvent struct {
	Type          string                 `json:"type"`
	Data          string                 `json:"data,omitempty"`
	DataJSON      map[string]interface{} `json:"data_json,omitempty"`
	Host          string                 `json:"host,omitempty"`
	Port          int                    `json:"port,omitempty"`
	ScopeDistance int                    `json:"scope_distance,omitempty"`
	Module        string                 `json:"module,omitempty"`
	Parent        string                 `json:"parent,omitempty"`
	Timestamp     float64                `json:"timestamp,omitempty"`
}

type anontEventList struct {
	Status     string       `json:"status"`
	ScanID     string       `json:"scan_id"`
	Events     []anontEvent `json:"events"`
	Total      int          `json:"total"`
	EventCount int          `json:"event_count"`
}

func anontRequest(method, path string, body interface{}, out interface{}) error {
	if err := validateServerConnection(); err != nil {
		return err
	}

	fullPath := anontAPIPrefix + path
	var (
		resp *client.Response
		err  error
	)
	switch strings.ToUpper(method) {
	case "GET":
		resp, err = apiClient.GetSimple(fullPath)
	case "POST":
		resp, err = apiClient.PostSimple(fullPath, body)
	case "DELETE":
		resp, err = apiClient.DeleteSimple(fullPath)
	default:
		return NewCommandError(ErrInvalidInput, "Unsupported HTTP method "+method)
	}
	if err != nil {
		return NewCommandError(ErrNetwork, "Request failed", err.Error())
	}

	if resp.StatusCode >= 400 {
		detail := strings.TrimSpace(string(resp.Body))
		if detail == "" {
			detail = resp.Status
		}
		return NewCommandError(ErrServerError, fmt.Sprintf("ANONT request failed (%d)", resp.StatusCode), detail)
	}

	if out != nil {
		if err := resp.JSON(out); err != nil {
			return NewCommandError(ErrServerError, "Failed to decode response", err.Error())
		}
	}
	return nil
}

func anontGetAndPrint(path string) error {
	if err := validateServerConnection(); err != nil {
		return err
	}
	resp, err := apiClient.GetSimple(anontAPIPrefix + path)
	if err != nil {
		return NewCommandError(ErrNetwork, "Request failed", err.Error())
	}
	if resp.StatusCode >= 400 {
		return NewCommandError(ErrServerError, fmt.Sprintf("ANONT request failed (%d)", resp.StatusCode), strings.TrimSpace(string(resp.Body)))
	}
	return printPrettyJSON(decodeResponseJSON(resp))
}

// ── Output helpers ───────────────────────────────────────────────────

func printANONTScans(scans []anontScan) error {
	format := strings.ToLower(strings.TrimSpace(outputFormat))
	if format == string(output.FormatJSON) || format == string(output.FormatYAML) {
		return output.NewFormatter(format, os.Stdout).Print(scans)
	}

	if len(scans) == 0 {
		printInfoMessage("No scans found")
		return nil
	}

	headers := []string{"ID", "NAME", "STATUS", "TARGETS", "PRESETS", "EVENTS", "DURATION", "CREATED"}
	rows := make([][]string, 0, len(scans))
	for _, scan := range scans {
		rows = append(rows, []string{
			shortANONTID(scan.ID),
			scan.Name,
			scan.Status,
			joinOrDash(scan.Targets),
			joinOrDash(scan.Presets),
			fmt.Sprintf("%d", scan.EventCount),
			formatANONTScanDuration(scan),
			formatANONTTime(scan.CreatedAt),
		})
	}
	printTable(headers, rows)
	return nil
}

func printANONTScan(scan anontScan) error {
	format := strings.ToLower(strings.TrimSpace(outputFormat))
	if format == string(output.FormatJSON) || format == string(output.FormatYAML) {
		return output.NewFormatter(format, os.Stdout).Print(scan)
	}

	fmt.Printf("\n🔎 Scan: %s\n", scan.Name)
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("ID:          %s\n", scan.ID)
	fmt.Printf("Status:      %s\n", scan.Status)
	fmt.Printf("Targets:     %s\n", joinOrDash(scan.Targets))
	fmt.Printf("Presets:     %s\n", joinOrDash(scan.Presets))
	if len(scan.Modules) > 0 {
		fmt.Printf("Modules:     %s\n", strings.Join(scan.Modules, ", "))
	}
	if len(scan.Flags) > 0 {
		fmt.Printf("Flags:       %s\n", strings.Join(scan.Flags, ", "))
	}
	fmt.Printf("Fast mode:   %t\n", scan.FastMode)
	fmt.Printf("Timeout:     %s\n", formatANONTDurationNS(scan.Timeout))
	fmt.Printf("Events:      %d\n", scan.EventCount)
	fmt.Printf("Created:     %s\n", formatANONTTime(scan.CreatedAt))
	fmt.Printf("Started:     %s\n", formatANONTTime(scan.StartedAt))
	fmt.Printf("Finished:    %s\n", formatANONTTime(scan.FinishedAt))
	fmt.Printf("Duration:    %s\n", formatANONTScanDuration(scan))
	fmt.Printf("Exit code:   %d\n", scan.ExitCode)
	if scan.PID > 0 {
		fmt.Printf("PID:         %d\n", scan.PID)
	}
	if scan.OutputDir != "" {
		fmt.Printf("Output dir:  %s\n", scan.OutputDir)
	}
	if scan.EventsFile != "" {
		fmt.Printf("Events file: %s\n", scan.EventsFile)
	}
	if scan.Error != "" {
		fmt.Printf("Error:       %s\n", scan.Error)
	}
	if len(scan.EventCounts) > 0 {
		fmt.Println("\nEvents by type:")
		rows := make([][]string, 0, len(scan.EventCounts))
		for eventType, count := range scan.EventCounts {
			rows = append(rows, []string{eventType, fmt.Sprintf("%d", count)})
		}
		printTable([]string{"TYPE", "COUNT"}, rows)
	}
	if len(scan.LogTail) > 0 {
		fmt.Println("\nLog tail:")
		for _, line := range scan.LogTail {
			fmt.Println("  " + line)
		}
	}
	fmt.Println()
	return nil
}

func printANONTEvents(events []anontEvent, total int) error {
	format := strings.ToLower(strings.TrimSpace(outputFormat))
	if format == string(output.FormatJSON) || format == string(output.FormatYAML) {
		return output.NewFormatter(format, os.Stdout).Print(events)
	}

	if len(events) == 0 {
		printInfoMessage("No events retained for this scan")
		return nil
	}

	headers := []string{"TYPE", "DATA", "HOST", "PORT", "MODULE", "SCOPE"}
	rows := make([][]string, 0, len(events))
	for _, event := range events {
		data := event.Data
		if data == "" && event.DataJSON != nil {
			data = fmt.Sprintf("%v", event.DataJSON)
		}
		port := ""
		if event.Port > 0 {
			port = fmt.Sprintf("%d", event.Port)
		}
		rows = append(rows, []string{
			event.Type,
			truncateString(data, 90),
			event.Host,
			port,
			event.Module,
			fmt.Sprintf("%d", event.ScopeDistance),
		})
	}
	printTable(headers, rows)
	fmt.Printf("\nShowing %d of %d retained events\n", len(events), total)
	return nil
}

func anontWatchScan(ctx context.Context, id string, interval time.Duration) error {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	printInfoMessage("Watching scan " + id + " (Ctrl+C to stop)")

	lastStatus := ""
	lastEvents := -1
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}

		var resp anontScanResponse
		if err := anontRequest("GET", "/scans/"+id, nil, &resp); err != nil {
			return err
		}
		if resp.Scan == nil {
			return NewCommandError(ErrNotFound, "Scan not found")
		}
		scan := *resp.Scan
		if scan.Status != lastStatus || scan.EventCount != lastEvents {
			fmt.Printf("  %-10s events=%-6d duration=%s\n", scan.Status, scan.EventCount, formatANONTScanDuration(scan))
			lastStatus = scan.Status
			lastEvents = scan.EventCount
		}
		if anontTerminal(scan.Status) {
			return printANONTScan(scan)
		}
	}
}

// ── Small utilities ──────────────────────────────────────────────────

func anontTerminal(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "failed", "cancelled":
		return true
	default:
		return false
	}
}

func splitANONTList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}

func shortANONTID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "—"
	}
	return strings.Join(values, ",")
}

func formatANONTTime(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "—"
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func formatANONTDurationNS(ns int64) string {
	if ns <= 0 {
		return "—"
	}
	return formatANONTSeconds(int64(time.Duration(ns) / time.Second))
}

func formatANONTScanDuration(scan anontScan) string {
	if strings.TrimSpace(scan.StartedAt) == "" {
		return "—"
	}
	start, err := time.Parse(time.RFC3339Nano, scan.StartedAt)
	if err != nil {
		return "—"
	}
	end := time.Now()
	if strings.TrimSpace(scan.FinishedAt) != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, scan.FinishedAt); err == nil {
			end = parsed
		}
	}
	return formatANONTSeconds(int64(end.Sub(start) / time.Second))
}

func formatANONTSeconds(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	remainder := seconds % 60
	if minutes < 60 {
		return fmt.Sprintf("%dm %ds", minutes, remainder)
	}
	hours := minutes / 60
	return fmt.Sprintf("%dh %dm", hours, minutes%60)
}

func truncateString(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "…"
}

// ── Registration ─────────────────────────────────────────────────────

func init() {
	anontScansCmd.Flags().StringVar(&anontListStatus, "status", "", "Filter by status: queued|running|completed|failed|cancelled")
	anontScansCmd.Flags().IntVar(&anontListLimit, "limit", 100, "Maximum number of scans to return")

	anontScanCmd.Flags().StringArrayVar(&anontCreateTargets, "target", nil, "Target to scan (repeatable, comma-separated)")
	anontScanCmd.Flags().StringVarP(&anontCreatePreset, "preset", "p", "", "Primary ANONT preset (server default if omitted)")
	anontScanCmd.Flags().StringArrayVar(&anontCreatePresets, "presets", nil, "Additional presets (repeatable, comma-separated)")
	anontScanCmd.Flags().StringArrayVar(&anontCreateModules, "module", nil, "Allowlisted modules (repeatable, comma-separated)")
	anontScanCmd.Flags().StringArrayVar(&anontCreateFlags, "flag", nil, "Allowlisted flags (repeatable, comma-separated)")
	anontScanCmd.Flags().StringVar(&anontCreateName, "name", "", "Scan name (letters, digits, '-' and '_', max 64)")
	anontScanCmd.Flags().StringVar(&anontCreateDescription, "description", "", "Optional scan description")
	anontScanCmd.Flags().StringVar(&anontCreateTimeout, "timeout", "", "Scan timeout (e.g. 30m); capped by the server")
	anontScanCmd.Flags().BoolVar(&anontCreateFastMode, "fast-mode", false, "Enable ANONT fast mode")
	anontScanCmd.Flags().BoolVar(&anontCreateWait, "wait", false, "Wait for the scan to finish and print the result")
	anontScanCmd.Flags().DurationVar(&anontCreateInterval, "interval", 2*time.Second, "Poll interval when using --wait")

	anontEventsCmd.Flags().IntVar(&anontEventsLimit, "limit", 200, "Maximum number of events to return")
	anontEventsCmd.Flags().StringVar(&anontEventsType, "type", "", "Filter by ANONT event type (e.g. DNS_NAME)")

	anontCancelCmd.Flags().BoolVarP(&anontCancelYes, "yes", "y", false, "Skip confirmation prompt")
	anontDeleteCmd.Flags().BoolVarP(&anontDeleteYes, "yes", "y", false, "Skip confirmation prompt")
	anontWatchCmd.Flags().DurationVar(&anontWatchEach, "interval", 2*time.Second, "Poll interval")

	anontCmd.AddCommand(
		anontStatusCmd,
		anontPresetsCmd,
		anontModulesCmd,
		anontStatsCmd,
		anontScansCmd,
		anontScanCmd,
		anontGetCmd,
		anontEventsCmd,
		anontCancelCmd,
		anontDeleteCmd,
		anontWatchCmd,
	)
	RootCmd.AddCommand(anontCmd)
}
