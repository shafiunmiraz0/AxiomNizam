// Package storage provides scan and event persistence for the ANONT module.
//
// Scans are kept in memory and optionally mirrored to the platform KV store
// (etcd or embedded Raft) when SetKVStore is wired by the host application.
// Events are kept in a bounded per-scan ring and are also written to
// events.ndjson on disk by the scanner.
package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	platformstore "axiomnizam.bitbd.net/axiomnizam/internal/platform/store"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/models"
	"axiomnizam.bitbd.net/axiomnizam/internal/logging"
)

// Store is the persistence contract used by the runner and HTTP handler.
type Store interface {
	Create(scan *models.Scan) error
	Get(id string) (*models.Scan, bool)
	List() []*models.Scan
	Update(scan *models.Scan) error
	Delete(id string) error
	AppendEvent(scanID string, event *models.Event) bool
	Events(scanID string, limit int, eventType string) []*models.Event
	EventStats(scanID string) map[string]int
	ConfigureKV(kv platformstore.KVStore, prefix string)
}

// MemoryStore implements Store.
type MemoryStore struct {
	mu        sync.RWMutex
	scans     map[string]*models.Scan
	events    map[string][]*models.Event
	order     []string
	maxEvents int

	kv     platformstore.KVStore
	prefix string
}

// NewMemoryStore creates a store that retains at most maxEvents events per scan.
func NewMemoryStore(maxEvents int) *MemoryStore {
	if maxEvents < 1 {
		maxEvents = 1000
	}
	return &MemoryStore{
		scans:     make(map[string]*models.Scan),
		events:    make(map[string][]*models.Event),
		maxEvents: maxEvents,
	}
}

// Create inserts a scan. It fails if the ID already exists.
func (s *MemoryStore) Create(scan *models.Scan) error {
	if scan == nil || strings.TrimSpace(scan.ID) == "" {
		return fmt.Errorf("storage: scan id is required")
	}
	s.mu.Lock()
	if _, ok := s.scans[scan.ID]; ok {
		s.mu.Unlock()
		return fmt.Errorf("storage: scan %s already exists", scan.ID)
	}
	s.scans[scan.ID] = scan.Clone()
	s.order = append(s.order, scan.ID)
	s.mu.Unlock()

	s.persist(scan)
	return nil
}

// Get returns a deep copy of a scan.
func (s *MemoryStore) Get(id string) (*models.Scan, bool) {
	s.mu.RLock()
	scan, ok := s.scans[id]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return scan.Clone(), true
}

// List returns every scan, newest first.
func (s *MemoryStore) List() []*models.Scan {
	s.mu.RLock()
	out := make([]*models.Scan, 0, len(s.order))
	for _, id := range s.order {
		if scan, ok := s.scans[id]; ok {
			out = append(out, scan.Clone())
		}
	}
	s.mu.RUnlock()

	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Update replaces a scan record.
func (s *MemoryStore) Update(scan *models.Scan) error {
	if scan == nil || strings.TrimSpace(scan.ID) == "" {
		return fmt.Errorf("storage: scan id is required")
	}
	s.mu.Lock()
	if _, ok := s.scans[scan.ID]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("storage: scan %s not found", scan.ID)
	}
	s.scans[scan.ID] = scan.Clone()
	s.mu.Unlock()

	s.persist(scan)
	return nil
}

// Delete removes a scan and its retained events.
func (s *MemoryStore) Delete(id string) error {
	s.mu.Lock()
	if _, ok := s.scans[id]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("storage: scan %s not found", id)
	}
	delete(s.scans, id)
	delete(s.events, id)
	for i, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.mu.Unlock()

	if s.kv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.kv.Delete(ctx, s.prefix+id); err != nil {
			logging.Z().Warn(fmt.Sprintf("anont storage: kv delete scan=%s err=%v", id, err))
		}
	}
	return nil
}

// AppendEvent stores an event for a scan. It returns false when the scan is
// unknown or the event is invalid.
func (s *MemoryStore) AppendEvent(scanID string, event *models.Event) bool {
	if event == nil || event.Type == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.scans[scanID]; !ok {
		return false
	}
	events := append(s.events[scanID], event)
	if len(events) > s.maxEvents {
		events = events[len(events)-s.maxEvents:]
	}
	s.events[scanID] = events
	return true
}

// Events returns up to limit events, optionally filtered by type.
func (s *MemoryStore) Events(scanID string, limit int, eventType string) []*models.Event {
	if limit < 1 {
		limit = 200
	}
	eventType = strings.ToUpper(strings.TrimSpace(eventType))

	s.mu.RLock()
	stored := s.events[scanID]
	out := make([]*models.Event, 0, limit)
	for i := len(stored) - 1; i >= 0 && len(out) < limit; i-- {
		if eventType != "" && stored[i].Type != eventType {
			continue
		}
		out = append(out, cloneEvent(stored[i]))
	}
	s.mu.RUnlock()
	return out
}

// EventStats returns retained event counts grouped by type.
func (s *MemoryStore) EventStats(scanID string) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := make(map[string]int, 16)
	for _, ev := range s.events[scanID] {
		counts[ev.Type]++
	}
	return counts
}

// ConfigureKV mirrors future scan changes to the platform KV store and loads
// any scans persisted by a previous process.
func (s *MemoryStore) ConfigureKV(kv platformstore.KVStore, prefix string) {
	if kv == nil {
		return
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "anont/scans/"
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	s.mu.Lock()
	s.kv = kv
	s.prefix = prefix
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	items, err := kv.List(ctx, prefix)
	if err != nil {
		logging.Z().Warn(fmt.Sprintf("anont storage: kv list err=%v", err))
		return
	}
	loaded := 0
	for _, raw := range items {
		var scan models.Scan
		if err := json.Unmarshal([]byte(raw), &scan); err != nil || scan.ID == "" {
			continue
		}
		s.mu.Lock()
		if _, exists := s.scans[scan.ID]; !exists {
			s.scans[scan.ID] = scan.Clone()
			s.order = append(s.order, scan.ID)
			loaded++
		}
		s.mu.Unlock()
	}
	logging.Z().Info(fmt.Sprintf("anont storage: KV persistence configured (prefix=%s loaded=%d)", prefix, loaded))
}

func (s *MemoryStore) persist(scan *models.Scan) {
	s.mu.RLock()
	kv, prefix := s.kv, s.prefix
	s.mu.RUnlock()
	if kv == nil || prefix == "" {
		return
	}
	payload, err := json.Marshal(scan)
	if err != nil {
		logging.Z().Warn(fmt.Sprintf("anont storage: marshal scan=%s err=%v", scan.ID, err))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := kv.Put(ctx, prefix+scan.ID, string(payload)); err != nil {
		logging.Z().Warn(fmt.Sprintf("anont storage: kv put scan=%s err=%v", scan.ID, err))
	}
}

func cloneEvent(ev *models.Event) *models.Event {
	if ev == nil {
		return nil
	}
	cp := *ev
	cp.Tags = append([]string(nil), ev.Tags...)
	if ev.DataJSON != nil {
		cp.DataJSON = make(map[string]any, len(ev.DataJSON))
		for k, v := range ev.DataJSON {
			cp.DataJSON[k] = v
		}
	}
	return &cp
}

var _ Store = (*MemoryStore)(nil)
