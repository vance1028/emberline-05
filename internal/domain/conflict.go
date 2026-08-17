package domain

import "time"

const (
	HighRiskArrivalSLA = 20 * time.Minute
	AssignmentSLA      = 10 * time.Minute
	OutageRollbackLead = 15 * time.Minute
)

// ResolveConflict reports whether a should win a contested resource over b.
// Higher alarm level wins; on a tie the earlier creation time wins; on a full
// tie the lower id wins so the result is deterministic.
func ResolveConflict(a, b *WorkOrder) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	pa, pb := a.AlarmLevel.Priority(), b.AlarmLevel.Priority()
	if pa != pb {
		return pa > pb
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// ArrivalDeadline returns the on-site deadline for a high-risk repair.
func (w *WorkOrder) ArrivalDeadline() time.Time {
	if w.AlarmLevel != AlarmLevelHigh {
		return time.Time{}
	}
	return w.CreatedAt.Add(HighRiskArrivalSLA)
}

// AssignmentDeadline returns the supervisor dispatch deadline.
func (w *WorkOrder) AssignmentDeadline() time.Time {
	return w.CreatedAt.Add(AssignmentSLA)
}

// ShouldRollbackOutage reports whether an in-progress repair must roll back
// because its outage window expires within the rollback lead time.
func (w *WorkOrder) ShouldRollbackOutage(now time.Time) bool {
	if w.State != StateRepairing || w.Outage == nil {
		return false
	}
	return !now.Before(w.Outage.End.Add(-OutageRollbackLead))
}

func (w *WorkOrder) Clone() *WorkOrder {
	if w == nil {
		return nil
	}
	c := *w
	if w.Outage != nil {
		o := *w.Outage
		c.Outage = &o
	}
	if w.Review != nil {
		r := *w.Review
		c.Review = &r
	}
	if len(w.Parts) > 0 {
		c.Parts = append([]PartReservation(nil), w.Parts...)
	}
	if len(w.History) > 0 {
		c.History = append([]WorkOrderEvent(nil), w.History...)
	}
	if w.AssignedAt != nil {
		t := *w.AssignedAt
		c.AssignedAt = &t
	}
	if w.StartedAt != nil {
		t := *w.StartedAt
		c.StartedAt = &t
	}
	if w.CompletedAt != nil {
		t := *w.CompletedAt
		c.CompletedAt = &t
	}
	if w.SLADeadline != nil {
		t := *w.SLADeadline
		c.SLADeadline = &t
	}
	return &c
}

func (c *Cabin) Clone() *Cabin {
	if c == nil {
		return nil
	}
	v := *c
	return &v
}

func (p *SparePart) Clone() *SparePart {
	if p == nil {
		return nil
	}
	v := *p
	if p.LastReplenishedAt != nil {
		t := *p.LastReplenishedAt
		v.LastReplenishedAt = &t
	}
	return &v
}

func (c *Converter) Clone() *Converter {
	if c == nil {
		return nil
	}
	v := *c
	return &v
}
