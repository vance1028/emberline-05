package domain

import (
	"errors"
	"testing"
	"time"
)

func newInspection() *WorkOrder {
	return &WorkOrder{ID: "WO-INSP-0001", Type: WorkOrderInspection, CabinID: "CAB-1", State: StateCreated, CreatedAt: time.Unix(1000, 0)}
}

func newRepair(level AlarmLevel, id string, created time.Time) *WorkOrder {
	return &WorkOrder{ID: id, Type: WorkOrderRepair, CabinID: "CAB-1", AlarmLevel: level, State: StateAlarmed, CreatedAt: created}
}

func TestInspectionStateTransitions(t *testing.T) {
	wo := newInspection()
	now := time.Unix(2000, 0)
	if err := wo.StartInspection(now, "insp-1"); err != nil {
		t.Fatalf("start inspection: %v", err)
	}
	if wo.State != StateInspecting || wo.InspectorID != "insp-1" {
		t.Fatalf("got state=%s inspector=%s", wo.State, wo.InspectorID)
	}
	if err := wo.CompleteInspection(now, "temperature 58C"); err != nil {
		t.Fatalf("complete inspection: %v", err)
	}
	if wo.State != StateCompleted || wo.Findings != "temperature 58C" {
		t.Fatalf("got state=%s findings=%s", wo.State, wo.Findings)
	}
	if err := wo.StartInspection(now, "insp-2"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition from terminal, got %v", err)
	}
}

func TestRepairStateTransitions(t *testing.T) {
	wo := newRepair(AlarmLevelMedium, "WO-REP-1", time.Unix(1000, 0))
	now := time.Unix(2000, 0)
	window := OutageWindow{Start: now, End: now.Add(time.Hour)}
	if err := wo.Dispatch(now, "eng-1", window); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if wo.State != StateAssigned || wo.EngineerID != "eng-1" || wo.Outage == nil {
		t.Fatalf("dispatch not applied: %+v", wo)
	}
	if err := wo.BeginRepair(now); err != nil {
		t.Fatalf("begin repair: %v", err)
	}
	if wo.State != StateRepairing {
		t.Fatalf("expected repairing, got %s", wo.State)
	}
	review := ReviewRecord{Reviewer1: "a", Reviewer2: "b", Summary: "fixed"}
	if err := wo.CompleteRepair(now, review); err != nil {
		t.Fatalf("complete repair: %v", err)
	}
	if wo.State != StateAcceptancePending || wo.Review == nil {
		t.Fatalf("expected acceptance pending with review, got %s", wo.State)
	}
	if err := wo.Accept(now, "sup-1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if wo.State != StateAccepted {
		t.Fatalf("expected accepted, got %s", wo.State)
	}
}

func TestRejectReturnsToRepairing(t *testing.T) {
	wo := newRepair(AlarmLevelMedium, "WO-REP-2", time.Unix(1000, 0))
	now := time.Unix(2000, 0)
	wo.Dispatch(now, "eng-1", OutageWindow{Start: now, End: now.Add(time.Hour)})
	wo.BeginRepair(now)
	wo.CompleteRepair(now, ReviewRecord{Reviewer1: "a", Reviewer2: "b"})
	if err := wo.Reject(now, "still hot"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if wo.State != StateRepairing {
		t.Fatalf("expected repairing after reject, got %s", wo.State)
	}
	if wo.Review != nil {
		t.Fatalf("review must be cleared on reject")
	}
}

func TestRollbackOutageKeepsResources(t *testing.T) {
	wo := newRepair(AlarmLevelMedium, "WO-REP-3", time.Unix(1000, 0))
	now := time.Unix(2000, 0)
	wo.Dispatch(now, "eng-1", OutageWindow{Start: now, End: now.Add(time.Hour)})
	wo.Parts = []PartReservation{{PartID: "PRT-1", Quantity: 1}}
	wo.BeginRepair(now)
	if err := wo.RollbackOutage(now, "supervisor", "personnel change"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if wo.State != StateAssigned {
		t.Fatalf("expected assigned, got %s", wo.State)
	}
	if wo.EngineerID != "" {
		t.Fatalf("engineer must be cleared on rollback")
	}
	if len(wo.Parts) != 1 || wo.Parts[0].PartID != "PRT-1" {
		t.Fatalf("reserved parts must be preserved on rollback, got %+v", wo.Parts)
	}
}

func TestCompleteRepairRequiresDualDistinctReview(t *testing.T) {
	wo := newRepair(AlarmLevelMedium, "WO-REP-4", time.Unix(1000, 0))
	now := time.Unix(2000, 0)
	wo.Dispatch(now, "eng-1", OutageWindow{Start: now, End: now.Add(time.Hour)})
	wo.BeginRepair(now)
	if err := wo.CompleteRepair(now, ReviewRecord{Reviewer1: "a"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected missing reviewer error, got %v", err)
	}
	if err := wo.CompleteRepair(now, ReviewRecord{Reviewer1: "a", Reviewer2: "a"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected same-reviewer error, got %v", err)
	}
}

func TestResolveConflictPriority(t *testing.T) {
	t0 := time.Unix(1000, 0)
	t1 := time.Unix(2000, 0)
	highLate := newRepair(AlarmLevelHigh, "H-late", t1)
	medEarly := newRepair(AlarmLevelMedium, "M-early", t0)
	if !ResolveConflict(highLate, medEarly) {
		t.Fatalf("higher alarm level must win regardless of creation time")
	}
	medEarly2 := newRepair(AlarmLevelMedium, "M2", t1)
	if !ResolveConflict(medEarly, medEarly2) {
		t.Fatalf("earlier creation time must win on alarm-level tie")
	}
	if ResolveConflict(medEarly2, medEarly) {
		t.Fatalf("later creation must lose on tie")
	}
}

func TestShouldRollbackOutage(t *testing.T) {
	wo := newRepair(AlarmLevelMedium, "WO-REP-5", time.Unix(1000, 0))
	end := time.Unix(2000, 0)
	wo.State = StateRepairing
	wo.Outage = &OutageWindow{Start: end.Add(-time.Hour), End: end}
	if !wo.ShouldRollbackOutage(end.Add(-10 * time.Minute)) {
		t.Fatalf("should rollback within 15min lead window")
	}
	if wo.ShouldRollbackOutage(end.Add(-20 * time.Minute)) {
		t.Fatalf("should not rollback outside lead window")
	}
	wo.Outage = nil
	if wo.ShouldRollbackOutage(end) {
		t.Fatalf("should not rollback without outage window")
	}
}
