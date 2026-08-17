package scheduler

import (
	"testing"
	"time"

	"github.com/ejina/ess-ops/internal/app"
	"github.com/ejina/ess-ops/internal/domain"
	"github.com/ejina/ess-ops/internal/store"
)

func newSchedulerService(t *testing.T) (*Scheduler, *app.Service, *store.Store, func() *time.Time) {
	t.Helper()
	t0 := time.Unix(1_700_000_000, 0)
	now := t0
	clock := func() time.Time { return now }
	st, err := store.New("", clock)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	svc := app.New(st, clock)
	sch := New(st, clock, time.Second, time.Second)
	return sch, svc, st, func() *time.Time { return &now }
}

func TestSchedulerSafetyStockReplenish(t *testing.T) {
	sch, svc, st, _ := newSchedulerService(t)
	part, err := svc.CreatePart("test", "", "F", "fuse", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	sch.TickStock(time.Unix(1_700_000_010, 0))
	var got *domain.SparePart
	st.View(func(sn *store.Snapshot) { got = sn.Parts[part.ID] })
	if got.Stock != 6 {
		t.Fatalf("expected stock replenished to 6, got %d", got.Stock)
	}
	if got.LastReplenishedAt == nil {
		t.Fatalf("expected last replenished timestamp set")
	}
}

func TestSchedulerOutageRollback(t *testing.T) {
	sch, svc, st, nowPtr := newSchedulerService(t)
	cab, _ := svc.CreateCabin("test", "", "c1", "s")
	wo, _ := svc.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelMedium, "x", "")
	start := *nowPtr()
	end := start.Add(time.Hour)
	svc.Dispatch("sup", "", wo.ID, "e1", domain.OutageWindow{Start: start, End: end})
	if _, err := svc.StartRepair("eng", "", wo.ID, nil); err != nil {
		t.Fatalf("start repair: %v", err)
	}
	// Advance to within the 15-minute rollback lead time before window end.
	withinLead := end.Add(-10 * time.Minute)
	sch.TickSLA(withinLead)
	var got *domain.WorkOrder
	st.View(func(sn *store.Snapshot) { got = sn.WorkOrders[wo.ID] })
	if got.State != domain.StateAssigned {
		t.Fatalf("expected auto-rollback to assigned, got %s", got.State)
	}
}

func TestSchedulerSLABreach(t *testing.T) {
	sch, svc, st, nowPtr := newSchedulerService(t)
	cab, _ := svc.CreateCabin("test", "", "c1", "s")
	wo, _ := svc.RaiseAlarm("test", "", cab.ID, domain.AlarmLevelHigh, "hot", "")
	if wo.SLADeadline == nil {
		t.Fatalf("high-risk alarm must have an SLA deadline")
	}
	// 21 minutes after creation: beyond the 20-minute arrival SLA.
	sch.TickSLA((*nowPtr()).Add(21 * time.Minute))
	var got *domain.WorkOrder
	st.View(func(sn *store.Snapshot) { got = sn.WorkOrders[wo.ID] })
	if !got.SLABreached {
		t.Fatalf("expected SLA breach flagged")
	}
}
