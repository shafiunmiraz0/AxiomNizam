package systemaudit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	auditFilePrefix = "audit-"
	auditFileSuffix = ".log"
	auditDateLayout = "2006-01-02"
)

// FileInfo describes one audit log file on disk.
type FileInfo struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Date      string    `json:"date"`
	SizeBytes int64     `json:"sizeBytes"`
	ModTime   time.Time `json:"modTime"`
}

// FileWriter writes newline-delimited JSON audit events to date-wise files.
//
// Files are named audit-YYYY-MM-DD.log. If a single day's file exceeds the
// configured size limit the writer continues in audit-YYYY-MM-DD.1.log,
// audit-YYYY-MM-DD.2.log, and so on. All files retain the .log extension.
type FileWriter struct {
	dir          string
	maxSizeBytes int64
	maxAgeDays   int
	maxBackups   int

	mu   sync.Mutex
	file *os.File
	day  string
	seq  int
	size int64

	now func() time.Time
}

// NewFileWriter creates (or opens) the audit log directory.
func NewFileWriter(dir string, maxSizeBytes int64, maxAgeDays, maxBackups int) (*FileWriter, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("audit log directory is empty")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create audit log directory %q: %w", dir, err)
	}

	w := &FileWriter{
		dir:          dir,
		maxSizeBytes: maxSizeBytes,
		maxAgeDays:   maxAgeDays,
		maxBackups:   maxBackups,
		now:          time.Now,
	}
	return w, nil
}

// Dir returns the directory where audit files are written.
func (w *FileWriter) Dir() string {
	if w == nil {
		return ""
	}
	return w.dir
}

// Write appends one complete event line to the current audit file.
func (w *FileWriter) Write(line []byte) error {
	if w == nil {
		return nil
	}
	if len(line) == 0 {
		return nil
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now().UTC()
	day := now.Format(auditDateLayout)

	if w.file == nil || w.day != day {
		if err := w.rotateLocked(now, day); err != nil {
			return err
		}
	}

	// Rotate within the same day when the configured size limit is reached.
	if w.maxSizeBytes > 0 && w.size > 0 && w.size+int64(len(line)) > w.maxSizeBytes {
		if err := w.rotateSameDayLocked(now); err != nil {
			return err
		}
	}

	n, err := w.file.Write(line)
	w.size += int64(n)
	if err != nil {
		return fmt.Errorf("write audit file: %w", err)
	}
	return nil
}

// Close closes the active audit file.
func (w *FileWriter) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// CurrentPath returns the path of the file currently being written.
func (w *FileWriter) CurrentPath() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		return w.file.Name()
	}
	return filepath.Join(w.dir, auditFilePrefix+w.now().UTC().Format(auditDateLayout)+auditFileSuffix)
}

// ListFiles returns all audit files, sorted by date and sequence.
func (w *FileWriter) ListFiles() ([]FileInfo, error) {
	if w == nil {
		return nil, nil
	}
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return nil, fmt.Errorf("list audit directory: %w", err)
	}

	files := make([]FileInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		date, ok := parseAuditFileName(name)
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, FileInfo{
			Name:      name,
			Path:      filepath.Join(w.dir, name),
			Date:      date,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC(),
		})
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].Date != files[j].Date {
			return files[i].Date < files[j].Date
		}
		return fileSequence(files[i].Name) < fileSequence(files[j].Name)
	})
	return files, nil
}

// ReadEvents returns up to limit audit events for the given date
// (YYYY-MM-DD). Events are returned in file order (oldest first) and, when a
// limit is supplied, only the most recent limit events are returned.
func (w *FileWriter) ReadEvents(date string, limit int) ([]Event, error) {
	if w == nil {
		return nil, nil
	}
	if _, err := time.Parse(auditDateLayout, date); err != nil {
		return nil, fmt.Errorf("invalid audit date %q: expected YYYY-MM-DD", date)
	}

	files, err := w.ListFiles()
	if err != nil {
		return nil, err
	}

	events := make([]Event, 0)
	for _, fi := range files {
		if fi.Date != date {
			continue
		}
		if err := readEventsFromFile(fi.Path, limit, &events); err != nil {
			return nil, err
		}
	}
	return events, nil
}

func readEventsFromFile(path string, limit int, events *[]Event) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open audit file %q: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			// Audit files are append-only; skip a partial/corrupt line rather
			// than making the whole day unreadable.
			continue
		}
		*events = append(*events, ev)
		if limit > 0 && len(*events) > limit {
			*events = (*events)[len(*events)-limit:]
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read audit file %q: %w", path, err)
	}
	return nil
}

func (w *FileWriter) rotateLocked(now time.Time, day string) error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	w.cleanupLocked(now)

	seq := nextSequence(w.dir, day)
	return w.openLocked(day, seq)
}

func (w *FileWriter) rotateSameDayLocked(now time.Time) error {
	day := w.day
	seq := w.seq + 1
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	w.cleanupLocked(now)
	return w.openLocked(day, seq)
}

func (w *FileWriter) openLocked(day string, seq int) error {
	path := filepath.Join(w.dir, fileNameFor(day, seq))
	// O_RDWR is required so the partial-line repair below can inspect the
	// last byte; O_APPEND keeps every write atomic at the end of the file.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open audit file %q: %w", path, err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat audit file %q: %w", path, err)
	}

	// If a previous process crashed mid-write, terminate the partial line so
	// the next event starts on a clean JSONL boundary.
	if info.Size() > 0 {
		if last, err := readLastByte(f); err == nil && last != '\n' {
			if _, err := f.Write([]byte{'\n'}); err != nil {
				_ = f.Close()
				return fmt.Errorf("repair audit file %q: %w", path, err)
			}
			if updated, statErr := f.Stat(); statErr == nil {
				info = updated
			}
		}
	}

	w.file = f
	w.day = day
	w.seq = seq
	w.size = info.Size()
	return nil
}

func readLastByte(f *os.File) (byte, error) {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return 0, err
	}
	var b [1]byte
	if _, err := f.ReadAt(b[:], info.Size()-1); err != nil {
		return 0, err
	}
	return b[0], nil
}

func (w *FileWriter) cleanupLocked(now time.Time) {
	files, err := w.ListFiles()
	if err != nil || len(files) == 0 {
		return
	}

	current := ""
	if w.file != nil {
		current = w.file.Name()
	}

	kept := make([]FileInfo, 0, len(files))
	for _, fi := range files {
		if w.maxAgeDays > 0 {
			cutoffDay := now.AddDate(0, 0, -w.maxAgeDays).Format(auditDateLayout)
			if fi.Date < cutoffDay && fi.Path != current {
				_ = os.Remove(fi.Path)
				continue
			}
		}
		kept = append(kept, fi)
	}

	if w.maxBackups <= 0 || len(kept) <= w.maxBackups {
		return
	}

	// Keep the newest maxBackups files. Sort descending by date/sequence.
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Date != kept[j].Date {
			return kept[i].Date > kept[j].Date
		}
		return fileSequence(kept[i].Name) > fileSequence(kept[j].Name)
	})
	for _, fi := range kept[w.maxBackups:] {
		if fi.Path == current {
			continue
		}
		_ = os.Remove(fi.Path)
	}
}

func fileNameFor(day string, seq int) string {
	if seq <= 0 {
		return auditFilePrefix + day + auditFileSuffix
	}
	return fmt.Sprintf("%s%s.%d%s", auditFilePrefix, day, seq, auditFileSuffix)
}

func nextSequence(dir, day string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	maxSeq := -1
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if parsed, ok := parseAuditFileName(name); ok && parsed == day {
			if s := fileSequence(name); s > maxSeq {
				maxSeq = s
			}
		}
	}
	return maxSeq + 1
}

func parseAuditFileName(name string) (string, bool) {
	if !strings.HasPrefix(name, auditFilePrefix) || !strings.HasSuffix(name, auditFileSuffix) {
		return "", false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, auditFilePrefix), auditFileSuffix)
	if i := strings.IndexByte(rest, '.'); i >= 0 {
		rest = rest[:i]
	}
	if _, err := time.Parse(auditDateLayout, rest); err != nil {
		return "", false
	}
	return rest, true
}

func fileSequence(name string) int {
	rest := strings.TrimSuffix(strings.TrimPrefix(name, auditFilePrefix), auditFileSuffix)
	i := strings.IndexByte(rest, '.')
	if i < 0 || i+1 >= len(rest) {
		return 0
	}
	seq, err := strconv.Atoi(rest[i+1:])
	if err != nil {
		return 0
	}
	return seq
}
