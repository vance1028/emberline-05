package domain

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidTransition = errors.New("invalid state transition")
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrConflict          = errors.New("resource conflict")
	ErrCabinBusy         = errors.New("cabin is busy")
	ErrPartBusy          = errors.New("part is busy")
	ErrNotFound          = errors.New("not found")
	ErrAlreadyTerminal   = errors.New("work order already in terminal state")
	ErrPrecondition      = errors.New("precondition failed")
)

var allowedTransitions = map[WorkOrderState][]WorkOrderState{
	StateCreated:           {StateInspecting, StateCancelled},
	StateInspecting:        {StateCompleted, StateCancelled},
	StateAlarmed:           {StateAssigned, StateCancelled},
	StateAssigned:          {StateRepairing, StateAlarmed, StateCancelled},
	StateRepairing:         {StateAcceptancePending, StateAssigned, StateAlarmed, StateCancelled},
	StateAcceptancePending: {StateAccepted, StateRepairing, StateCancelled},
	StateAccepted:          {},
	StateCompleted:         {},
	StateCancelled:         {},
}

func (w *WorkOrder) canMoveTo(target WorkOrderState) bool {
	for _, s := range allowedTransitions[w.State] {
		if s == target {
			return true
		}
	}
	return false
}

// Move transitions the work order to target, bumping version and recording history.
func (w *WorkOrder) Move(now time.Time, action string, target WorkOrderState, actor, detail string) error {
	if !w.canMoveTo(target) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, w.State, target)
	}
	from := w.State
	w.State = target
	w.Version++
	w.History = append(w.History, WorkOrderEvent{At: now, Action: action, From: from, To: target, Actor: actor, Detail: detail})
	return nil
}

func (w *WorkOrder) StartInspection(now time.Time, inspectorID string) error {
	if w.Type != WorkOrderInspection {
		return fmt.Errorf("%w: not an inspection order", ErrInvalidArgument)
	}
	if inspectorID == "" {
		return fmt.Errorf("%w: inspector required", ErrInvalidArgument)
	}
	if err := w.Move(now, "start_inspection", StateInspecting, inspectorID, ""); err != nil {
		return err
	}
	w.InspectorID = inspectorID
	return nil
}

func (w *WorkOrder) CompleteInspection(now time.Time, findings string) error {
	if w.Type != WorkOrderInspection {
		return fmt.Errorf("%w: not an inspection order", ErrInvalidArgument)
	}
	if err := w.Move(now, "complete_inspection", StateCompleted, w.InspectorID, findings); err != nil {
		return err
	}
	w.Findings = findings
	w.CompletedAt = ptr(now)
	return nil
}

func (w *WorkOrder) Dispatch(now time.Time, engineerID string, window OutageWindow) error {
	if w.Type != WorkOrderRepair {
		return fmt.Errorf("%w: not a repair order", ErrInvalidArgument)
	}
	if engineerID == "" {
		return fmt.Errorf("%w: engineer required", ErrInvalidArgument)
	}
	if !window.Valid() {
		return fmt.Errorf("%w: invalid outage window", ErrInvalidArgument)
	}
	if err := w.Move(now, "dispatch", StateAssigned, "supervisor", engineerID); err != nil {
		return err
	}
	w.EngineerID = engineerID
	w.Outage = &window
	w.AssignedAt = ptr(now)
	return nil
}

// Reassign lets a supervisor change engineer/window on an already-assigned
// repair (used after a rollback) without creating a new work order.
func (w *WorkOrder) Reassign(now time.Time, engineerID string, window OutageWindow) error {
	if w.State != StateAssigned {
		return fmt.Errorf("%w: reassign only from assigned", ErrInvalidTransition)
	}
	if engineerID == "" {
		return fmt.Errorf("%w: engineer required", ErrInvalidArgument)
	}
	if !window.Valid() {
		return fmt.Errorf("%w: invalid outage window", ErrInvalidArgument)
	}
	w.EngineerID = engineerID
	w.Outage = &window
	w.AssignedAt = ptr(now)
	w.Version++
	w.History = append(w.History, WorkOrderEvent{At: now, Action: "reassign", From: StateAssigned, To: StateAssigned, Actor: "supervisor", Detail: engineerID})
	return nil
}

func (w *WorkOrder) BeginRepair(now time.Time) error {
	if w.Type != WorkOrderRepair {
		return fmt.Errorf("%w: not a repair order", ErrInvalidArgument)
	}
	if err := w.Move(now, "start_repair", StateRepairing, w.EngineerID, ""); err != nil {
		return err
	}
	w.StartedAt = ptr(now)
	return nil
}

func (w *WorkOrder) CompleteRepair(now time.Time, review ReviewRecord) error {
	if w.Type != WorkOrderRepair {
		return fmt.Errorf("%w: not a repair order", ErrInvalidArgument)
	}
	if review.Reviewer1 == "" || review.Reviewer2 == "" {
		return fmt.Errorf("%w: dual-person review required", ErrInvalidArgument)
	}
	if review.Reviewer1 == review.Reviewer2 {
		return fmt.Errorf("%w: reviewers must differ", ErrInvalidArgument)
	}
	review.UploadedAt = now
	if err := w.Move(now, "complete_repair", StateAcceptancePending, w.EngineerID, review.Summary); err != nil {
		return err
	}
	w.Review = &review
	return nil
}

func (w *WorkOrder) Accept(now time.Time, actor string) error {
	if err := w.Move(now, "accept", StateAccepted, actor, ""); err != nil {
		return err
	}
	w.CompletedAt = ptr(now)
	return nil
}

// Reject returns an acceptance-pending repair to repairing, keeping all
// reserved resources so the original work order continues.
func (w *WorkOrder) Reject(now time.Time, reason string) error {
	if err := w.Move(now, "reject", StateRepairing, "acceptor", reason); err != nil {
		return err
	}
	w.Review = nil
	return nil
}

// RollbackOutage rolls an in-progress repair back to Assigned, keeping reserved
// parts and cabin occupation so the original work order continues without
// duplicate dispatch or duplicate parts outflow.
func (w *WorkOrder) RollbackOutage(now time.Time, actor, reason string) error {
	if w.Type != WorkOrderRepair {
		return fmt.Errorf("%w: not a repair order", ErrInvalidArgument)
	}
	if err := w.Move(now, "rollback_outage", StateAssigned, actor, reason); err != nil {
		return err
	}
	w.EngineerID = ""
	w.Review = nil
	w.StartedAt = nil
	return nil
}

// Preempt resets a repair order to Alarmed, releasing all held resources.
func (w *WorkOrder) Preempt(now time.Time, reason string) error {
	if w.Type != WorkOrderRepair {
		return fmt.Errorf("%w: not a repair order", ErrInvalidArgument)
	}
	if err := w.Move(now, "preempt", StateAlarmed, "system", reason); err != nil {
		return err
	}
	w.EngineerID = ""
	w.Outage = nil
	w.Review = nil
	w.Parts = nil
	w.StartedAt = nil
	w.AssignedAt = nil
	return nil
}

func (w *WorkOrder) Cancel(now time.Time, actor string) error {
	return w.Move(now, "cancel", StateCancelled, actor, "")
}

func ptr[T any](v T) *T { return &v }
