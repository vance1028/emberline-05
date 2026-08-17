package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ejina/ess-ops/internal/domain"
)

func TestStorePersistAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ess-ops.json")
	clock := func() time.Time { return time.Unix(5000, 0) }
	st, err := New(path, clock)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	_, err = st.Apply("k1", func(sn *Snapshot) (any, error) {
		cab := &domain.Cabin{ID: "CAB-1", Name: "c1", UpdatedAt: clock()}
		sn.Cabins["CAB-1"] = cab
		return cab.Clone(), nil
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	// Reload from disk into a fresh store.
	st2, err := New(path, clock)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	var got *domain.Cabin
	st2.View(func(sn *Snapshot) { got = sn.Cabins["CAB-1"] })
	if got == nil || got.Name != "c1" {
		t.Fatalf("expected persisted cabin, got %+v", got)
	}
}

func TestStoreIdempotencyCachesSuccess(t *testing.T) {
	st, _ := New("", time.Now)
	var runs int
	res1, err := st.Apply("idem-1", func(sn *Snapshot) (any, error) {
		runs++
		id := sn.NextID("cabin", "CAB")
		return id, nil
	})
	if err != nil {
		t.Fatalf("apply1: %v", err)
	}
	res2, err := st.Apply("idem-1", func(sn *Snapshot) (any, error) {
		runs++
		return "should-not-run", nil
	})
	if err != nil {
		t.Fatalf("apply2: %v", err)
	}
	if runs != 1 {
		t.Fatalf("fn must run once, ran %d times", runs)
	}
	if res1 != res2 {
		t.Fatalf("idempotent replay must return cached result")
	}
	var counter int
	st.View(func(sn *Snapshot) { counter = sn.Counters["cabin"] })
	if counter != 1 {
		t.Fatalf("counter must advance once, got %d", counter)
	}
}

func TestStoreApplyIsMutuallyExclusive(t *testing.T) {
	st, _ := New("", time.Now)
	const n = 50
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			_, _ = st.Apply("", func(sn *Snapshot) (any, error) {
				sn.Counters["race"]++
				return nil, nil
			})
		}()
	}
	wg.Wait()
	var counter int
	st.View(func(sn *Snapshot) { counter = sn.Counters["race"] })
	if counter != n {
		t.Fatalf("expected %d under lock, got %d", n, counter)
	}
}
