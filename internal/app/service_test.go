package app

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ejina/ess-ops/internal/domain"
	"github.com/ejina/ess-ops/internal/store"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time          { return f.t }
func (f *fakeClock) advance(d time.Duration) { f.t = f.t.Add(d) }

func newTestService(t *testing.T) (*Service, *fakeClock, *store.Store) {
	t.Helper()
	fc := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	st, err := store.New("", fc.now)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return New(st, fc.now), fc, st
}

func mustCabin(t *testing.T, s *Service, name string) *domain.Cabin {
	t.Helper()
	c, err := s.CreateCabin("test", "", name, "site")
	if err != nil {
		t.Fatalf("create cabin: %v", err)
	}
	return c
}

func mustPart(t *testing.T, s *Service, sku string, stock, safety int) *domain.SparePart {
	t.Helper()
	p, err := s.CreatePart("test", "", sku, "part", stock, safety)
	if err != nil {
		t.Fatalf("create part: %v", err)
	}
	return p
}

func TestInspectionLifecycleReleasesCabin(t *testing.T) {
	s, _, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	wo, err := s.CreateInspectionOrder("test", "", cab.ID, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartInspection("insp", "", wo.ID, "inspector-1"); err != nil {
		t.Fatalf("start inspection: %v", err)
	}
	if got, _ := s.GetCabin(cab.ID); got.OccupiedBy != wo.ID {
		t.Fatalf("cabin must be occupied by inspection, got %s", got.OccupiedBy)
	}
	if _, err := s.CompleteInspection("insp", "", wo.ID, "ok"); err != nil {
		t.Fatalf("complete inspection: %v", err)
	}
	if got, _ := s.GetCabin(cab.ID); got.OccupiedBy != "" {
		t.Fatalf("cabin must be released after inspection, got %s", got.OccupiedBy)
	}
}

func TestRepairFullFlowConsumesParts(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	part := mustPart(t, s, "FUSE-1", 3, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	wo, err := s.RaiseAlarm("insp", "", cab.ID, domain.AlarmLevelMedium, "insulation low", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch("sup", "", wo.ID, "eng-1", domain.OutageWindow{Start: start, End: end}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if _, err := s.StartRepair("eng", "", wo.ID, []string{part.ID}); err != nil {
		t.Fatalf("start repair: %v", err)
	}
	if _, err := s.CompleteRepair("eng", "", wo.ID, domain.ReviewRecord{Reviewer1: "a", Reviewer2: "b", Summary: "fixed"}); err != nil {
		t.Fatalf("complete repair: %v", err)
	}
	if _, err := s.Accept("sup", "", wo.ID); err != nil {
		t.Fatalf("accept: %v", err)
	}
	got, _ := s.GetPart(part.ID)
	if got.Stock != 2 {
		t.Fatalf("stock must be consumed to 2, got %d", got.Stock)
	}
	if got.ReservedBy != "" {
		t.Fatalf("part must be unreserved after accept, got %s", got.ReservedBy)
	}
	c, _ := s.GetCabin(cab.ID)
	if c.OccupiedBy != "" {
		t.Fatalf("cabin must be released after accept, got %s", c.OccupiedBy)
	}
}

func TestCabinExclusiveBetweenInspectionAndRepair(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	insp, _ := s.CreateInspectionOrder("test", "", cab.ID, "daily")
	if _, err := s.StartInspection("insp", "", insp.ID, "i1"); err != nil {
		t.Fatal(err)
	}
	rep, err := s.RaiseAlarm("insp", "", cab.ID, domain.AlarmLevelHigh, "hot", "")
	if err != nil {
		t.Fatal(err)
	}
	start := fc.now()
	if _, err := s.Dispatch("sup", "", rep.ID, "eng-1", domain.OutageWindow{Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, err = s.StartRepair("eng", "", rep.ID, nil)
	if !errors.Is(err, domain.ErrCabinBusy) {
		t.Fatalf("repair must be blocked while inspection occupies cabin, got %v", err)
	}
	if _, err := s.CompleteInspection("insp", "", insp.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRepair("eng", "", rep.ID, nil); err != nil {
		t.Fatalf("repair must start after inspection releases cabin: %v", err)
	}
}

func TestPartExclusiveReservation(t *testing.T) {
	s, fc, _ := newTestService(t)
	ca := mustCabin(t, s, "ca")
	cb := mustCabin(t, s, "cb")
	part := mustPart(t, s, "RELAY-1", 5, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	rep1, _ := s.RaiseAlarm("test", "", ca.ID, domain.AlarmLevelMedium, "x", "")
	rep2, _ := s.RaiseAlarm("test", "", cb.ID, domain.AlarmLevelMedium, "y", "")
	s.Dispatch("sup", "", rep1.ID, "e1", domain.OutageWindow{Start: start, End: end})
	fc.advance(time.Second)
	s.Dispatch("sup", "", rep2.ID, "e2", domain.OutageWindow{Start: fc.now(), End: fc.now().Add(time.Hour)})
	if _, err := s.StartRepair("eng", "", rep1.ID, []string{part.ID}); err != nil {
		t.Fatalf("rep1 reserve: %v", err)
	}
	_, err := s.StartRepair("eng", "", rep2.ID, []string{part.ID})
	if !errors.Is(err, domain.ErrPartBusy) {
		t.Fatalf("rep2 must be rejected (same part, equal priority, later), got %v", err)
	}
}

func TestPriorityPreemption(t *testing.T) {
	s, fc, _ := newTestService(t)
	ca := mustCabin(t, s, "ca")
	cb := mustCabin(t, s, "cb")
	part := mustPart(t, s, "CAP-1", 4, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	// low-alarm repair created later reserves the part first
	low, _ := s.RaiseAlarm("test", "", ca.ID, domain.AlarmLevelLow, "low", "")
	s.Dispatch("sup", "", low.ID, "e-low", domain.OutageWindow{Start: start, End: end})
	if _, err := s.StartRepair("eng", "", low.ID, []string{part.ID}); err != nil {
		t.Fatalf("low reserve: %v", err)
	}
	fc.advance(time.Minute)
	// high-alarm repair created earlier requests the same part: must preempt low
	high, _ := s.RaiseAlarm("test", "", cb.ID, domain.AlarmLevelHigh, "high", "")
	s.Dispatch("sup", "", high.ID, "e-high", domain.OutageWindow{Start: fc.now(), End: fc.now().Add(time.Hour)})
	if _, err := s.StartRepair("eng", "", high.ID, []string{part.ID}); err != nil {
		t.Fatalf("high preempt reserve: %v", err)
	}
	p, _ := s.GetPart(part.ID)
	if p.ReservedBy != high.ID {
		t.Fatalf("part must be reserved by high after preemption, got %s", p.ReservedBy)
	}
	lowState, _ := s.GetWorkOrder(low.ID)
	if lowState.State != domain.StateAlarmed {
		t.Fatalf("preempted low must be reset to alarmed, got %s", lowState.State)
	}
}

func TestRollbackKeepsResourcesAndReassign(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	part := mustPart(t, s, "FUSE-1", 5, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	wo, _ := s.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelMedium, "x", "")
	s.Dispatch("sup", "", wo.ID, "e1", domain.OutageWindow{Start: start, End: end})
	if _, err := s.StartRepair("eng", "", wo.ID, []string{part.ID}); err != nil {
		t.Fatalf("start repair: %v", err)
	}
	if _, err := s.Rollback("sup", "", wo.ID, "personnel change"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, _ := s.GetWorkOrder(wo.ID)
	if got.State != domain.StateAssigned {
		t.Fatalf("expected assigned after rollback, got %s", got.State)
	}
	if len(got.Parts) != 1 || got.Parts[0].PartID != part.ID {
		t.Fatalf("parts must be preserved across rollback, got %+v", got.Parts)
	}
	p, _ := s.GetPart(part.ID)
	if p.ReservedBy != wo.ID {
		t.Fatalf("part reservation must survive rollback, got %s", p.ReservedBy)
	}
	c, _ := s.GetCabin(cab.ID)
	if c.OccupiedBy != wo.ID {
		t.Fatalf("cabin must survive rollback, got %s", c.OccupiedBy)
	}
	// Supervisor re-dispatches a new engineer and resumes the same work order.
	if _, err := s.Dispatch("sup", "", wo.ID, "e2", domain.OutageWindow{Start: fc.now(), End: fc.now().Add(time.Hour)}); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if _, err := s.StartRepair("eng", "", wo.ID, []string{part.ID}); err != nil {
		t.Fatalf("resume repair must be idempotent on already-reserved part: %v", err)
	}
}

func TestIdempotentStartRepair(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	part := mustPart(t, s, "FUSE-1", 5, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	wo, _ := s.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelMedium, "x", "")
	s.Dispatch("sup", "", wo.ID, "e1", domain.OutageWindow{Start: start, End: end})
	r1, err := s.StartRepair("eng", "idem-key", wo.ID, []string{part.ID})
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	r2, err := s.StartRepair("eng", "idem-key", wo.ID, []string{part.ID})
	if err != nil {
		t.Fatalf("replay start: %v", err)
	}
	if r1.ID != r2.ID || r2.Version != r1.Version {
		t.Fatalf("idempotent replay must return same result")
	}
	p, _ := s.GetPart(part.ID)
	if p.ReservedBy != wo.ID {
		t.Fatalf("part must remain reserved by wo, got %s", p.ReservedBy)
	}
}

func TestConcurrentStartRepairSamePart(t *testing.T) {
	s, fc, st := newTestService(t)
	part := mustPart(t, s, "RELAY-1", 50, 2)
	const n = 5
	orders := make([]string, n)
	for i := 0; i < n; i++ {
		cab := mustCabin(t, s, "c")
		wo, _ := s.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelMedium, "x", "")
		start := fc.now()
		s.Dispatch("sup", "", wo.ID, "e", domain.OutageWindow{Start: start, End: start.Add(time.Hour)})
		orders[i] = wo.ID
		fc.advance(time.Second)
	}
	var wg sync.WaitGroup
	for _, id := range orders {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, _ = s.StartRepair("eng", "", id, []string{part.ID})
		}(id)
	}
	wg.Wait()
	// Invariant: a spare part is held by at most one work order at a time.
	var repairing []string
	st.View(func(sn *store.Snapshot) {
		for _, wo := range sn.WorkOrders {
			if wo.State == domain.StateRepairing {
				repairing = append(repairing, wo.ID)
			}
		}
	})
	if len(repairing) != 1 {
		t.Fatalf("expected exactly one repairing order after contention, got %d: %v", len(repairing), repairing)
	}
	p, _ := s.GetPart(part.ID)
	if p.ReservedBy != repairing[0] {
		t.Fatalf("part must be reserved by the repairing order %s, got %s", repairing[0], p.ReservedBy)
	}
}

func TestRejectKeepsResourcesForRework(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab := mustCabin(t, s, "c1")
	part := mustPart(t, s, "FUSE-1", 5, 2)
	start := fc.now()
	end := start.Add(time.Hour)
	wo, _ := s.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelMedium, "x", "")
	s.Dispatch("sup", "", wo.ID, "e1", domain.OutageWindow{Start: start, End: end})
	s.StartRepair("eng", "", wo.ID, []string{part.ID})
	s.CompleteRepair("eng", "", wo.ID, domain.ReviewRecord{Reviewer1: "a", Reviewer2: "b"})
	if _, err := s.Reject("sup", "", wo.ID, "not fixed"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	got, _ := s.GetWorkOrder(wo.ID)
	if got.State != domain.StateRepairing {
		t.Fatalf("expected repairing after reject, got %s", got.State)
	}
	p, _ := s.GetPart(part.ID)
	if p.ReservedBy != wo.ID {
		t.Fatalf("part must stay reserved after reject, got %s", p.ReservedBy)
	}
}

func TestListWorkOrdersReturnsChronologicalOrder(t *testing.T) {
	s, fc, _ := newTestService(t)
	cab1 := mustCabin(t, s, "c1")
	first, err := s.CreateInspectionOrder("test", "", cab1.ID, "first")
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	fc.advance(time.Minute)
	cab2 := mustCabin(t, s, "c2")
	second, err := s.CreateInspectionOrder("test", "", cab2.ID, "second")
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	orders := s.ListWorkOrders("")
	if len(orders) < 2 || orders[0].ID != first.ID || orders[1].ID != second.ID {
		t.Fatalf("order = %v, want %s before %s", orders, first.ID, second.ID)
	}
}
