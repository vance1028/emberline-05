package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ejina/ess-ops/internal/domain"
)

// Snapshot is the full in-memory state persisted to disk as JSON.
type Snapshot struct {
	Cabins     map[string]*domain.Cabin     `json:"cabins"`
	Converters map[string]*domain.Converter `json:"converters"`
	Parts      map[string]*domain.SparePart `json:"parts"`
	WorkOrders map[string]*domain.WorkOrder `json:"work_orders"`
	Counters   map[string]int               `json:"counters"`
}

func newSnapshot() Snapshot {
	return Snapshot{
		Cabins:     map[string]*domain.Cabin{},
		Converters: map[string]*domain.Converter{},
		Parts:      map[string]*domain.SparePart{},
		WorkOrders: map[string]*domain.WorkOrder{},
		Counters:   map[string]int{},
	}
}

// NextID derives a monotonic, human-readable id for a given entity family.
func (s *Snapshot) NextID(name, prefix string) string {
	s.Counters[name]++
	return fmt.Sprintf("%s-%04d", prefix, s.Counters[name])
}

type idemRecord struct {
	result any
}

// Store is the single source of truth. All mutations go through Apply, which
// serializes access, optionally deduplicates by idempotency key and persists.
type Store struct {
	mu       sync.Mutex
	dataFile string
	now      func() time.Time
	snap     Snapshot
	idem     map[string]idemRecord
}

func New(dataFile string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	s := &Store{
		dataFile: dataFile,
		now:      now,
		snap:     newSnapshot(),
		idem:     map[string]idemRecord{},
	}
	if dataFile != "" {
		if err := s.load(); err != nil {
			return nil, fmt.Errorf("load snapshot: %w", err)
		}
	}
	return s, nil
}

func (s *Store) load() error {
	b, err := os.ReadFile(s.dataFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(b) == 0 {
		return nil
	}
	var snap Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return err
	}
	if snap.Cabins == nil {
		snap.Cabins = map[string]*domain.Cabin{}
	}
	if snap.Converters == nil {
		snap.Converters = map[string]*domain.Converter{}
	}
	if snap.Parts == nil {
		snap.Parts = map[string]*domain.SparePart{}
	}
	if snap.WorkOrders == nil {
		snap.WorkOrders = map[string]*domain.WorkOrder{}
	}
	if snap.Counters == nil {
		snap.Counters = map[string]int{}
	}
	s.snap = snap
	return nil
}

func (s *Store) persist() error {
	if s.dataFile == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.dataFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.dataFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.dataFile)
}

// Apply runs fn under the store lock. When key is non-empty the call is
// idempotent: a repeated key returns the cached result without re-running fn.
// Only successful results are cached so failed requests can be retried.
func (s *Store) Apply(key string, fn func(*Snapshot) (any, error)) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key != "" {
		if rec, ok := s.idem[key]; ok {
			return rec.result, nil
		}
	}
	result, err := fn(&s.snap)
	if err != nil {
		return nil, err
	}
	if key != "" {
		s.idem[key] = idemRecord{result: result}
	}
	if perr := s.persist(); perr != nil {
		return nil, perr
	}
	return result, nil
}

// View runs fn under the store lock for read-only access.
func (s *Store) View(fn func(*Snapshot)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.snap)
}

func (s *Store) Now() time.Time { return s.now() }
