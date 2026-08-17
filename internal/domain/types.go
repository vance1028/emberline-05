package domain

import "time"

// AlarmLevel rates the severity of a battery-cabin abnormality.
type AlarmLevel string

const (
	AlarmLevelNone   AlarmLevel = ""
	AlarmLevelLow    AlarmLevel = "low"
	AlarmLevelMedium AlarmLevel = "medium"
	AlarmLevelHigh   AlarmLevel = "high"
)

func (l AlarmLevel) Valid() bool {
	switch l {
	case AlarmLevelNone, AlarmLevelLow, AlarmLevelMedium, AlarmLevelHigh:
		return true
	}
	return false
}

// Priority ranks alarm levels for resource contention; higher wins.
func (l AlarmLevel) Priority() int {
	switch l {
	case AlarmLevelHigh:
		return 3
	case AlarmLevelMedium:
		return 2
	case AlarmLevelLow:
		return 1
	default:
		return 0
	}
}

type WorkOrderType string

const (
	WorkOrderInspection WorkOrderType = "inspection"
	WorkOrderRepair     WorkOrderType = "repair"
)

type WorkOrderState string

const (
	StateCreated           WorkOrderState = "created"
	StateInspecting        WorkOrderState = "inspecting"
	StateAlarmed           WorkOrderState = "alarmed"
	StateAssigned          WorkOrderState = "assigned"
	StateRepairing         WorkOrderState = "repairing"
	StateAcceptancePending WorkOrderState = "acceptance_pending"
	StateAccepted          WorkOrderState = "accepted"
	StateCompleted         WorkOrderState = "completed"
	StateCancelled         WorkOrderState = "cancelled"
)

func (s WorkOrderState) Terminal() bool {
	switch s {
	case StateAccepted, StateCompleted, StateCancelled:
		return true
	}
	return false
}

type OutageWindow struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (o OutageWindow) Valid() bool {
	return !o.Start.IsZero() && !o.End.IsZero() && o.End.After(o.Start)
}

type PartReservation struct {
	PartID     string    `json:"part_id"`
	Quantity   int       `json:"quantity"`
	ReservedAt time.Time `json:"reserved_at"`
}

type ReviewRecord struct {
	Reviewer1  string    `json:"reviewer1"`
	Reviewer2  string    `json:"reviewer2"`
	Summary    string    `json:"summary"`
	UploadedAt time.Time `json:"uploaded_at"`
}

type WorkOrderEvent struct {
	At     time.Time      `json:"at"`
	Action string         `json:"action"`
	From   WorkOrderState `json:"from"`
	To     WorkOrderState `json:"to"`
	Actor  string         `json:"actor"`
	Detail string         `json:"detail,omitempty"`
}

// WorkOrder is the core aggregate for inspection and repair work.
type WorkOrder struct {
	ID          string            `json:"id"`
	Type        WorkOrderType     `json:"type"`
	Title       string            `json:"title"`
	CabinID     string            `json:"cabin_id"`
	ConverterID string            `json:"converter_id,omitempty"`
	AlarmLevel  AlarmLevel        `json:"alarm_level"`
	State       WorkOrderState    `json:"state"`
	InspectorID string            `json:"inspector_id,omitempty"`
	EngineerID  string            `json:"engineer_id,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	AssignedAt  *time.Time        `json:"assigned_at,omitempty"`
	StartedAt   *time.Time        `json:"started_at,omitempty"`
	CompletedAt *time.Time        `json:"completed_at,omitempty"`
	SLADeadline *time.Time        `json:"sla_deadline,omitempty"`
	Outage      *OutageWindow     `json:"outage,omitempty"`
	Parts       []PartReservation `json:"parts,omitempty"`
	Review      *ReviewRecord     `json:"review,omitempty"`
	Findings    string            `json:"findings,omitempty"`
	History     []WorkOrderEvent  `json:"history,omitempty"`
	Version     int               `json:"version"`
	SLABreached bool              `json:"sla_reached,omitempty"`
}

type Cabin struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Site        string        `json:"site"`
	OccupiedBy  string        `json:"occupied_by,omitempty"`
	OccupiedAs  WorkOrderType `json:"occupied_as,omitempty"`
	Temperature float64       `json:"temperature"`
	Insulation  float64       `json:"insulation_mohm"`
	Resistance  float64       `json:"resistance_mohm"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

type Converter struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Model      string  `json:"model"`
	RatedPower float64 `json:"rated_power_kva"`
	Status     string  `json:"status"`
}

type SparePart struct {
	ID                string     `json:"id"`
	SKU               string     `json:"sku"`
	Name              string     `json:"name"`
	Stock             int        `json:"stock"`
	SafetyStock       int        `json:"safety_stock"`
	ReservedBy        string     `json:"reserved_by,omitempty"`
	LastReplenishedAt *time.Time `json:"last_replenished_at,omitempty"`
	UpdatedAt         time.Time  `json:"updated_at"`
}
