package app

import (
	"fmt"
	"sort"
	"time"

	"github.com/ejina/ess-ops/internal/domain"
	"github.com/ejina/ess-ops/internal/store"
)

// Service orchestrates use cases and enforces the concurrency boundaries,
// priority-based conflict resolution, idempotency and failure recovery.
type Service struct {
	store *store.Store
	now   func() time.Time
}

func New(st *store.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, now: now}
}

func notFound(id string) error {
	return fmt.Errorf("%w: %s", domain.ErrNotFound, id)
}

// ---- ledger writes ----

func (s *Service) CreateCabin(actor, key, name, site string) (*domain.Cabin, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: name required", domain.ErrInvalidArgument)
	}
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		cab := &domain.Cabin{ID: sn.NextID("cabin", "CAB"), Name: name, Site: site, UpdatedAt: now}
		sn.Cabins[cab.ID] = cab
		return cab.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.Cabin), nil
}

func (s *Service) CreateConverter(actor, key, name, model string, power float64) (*domain.Converter, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: name required", domain.ErrInvalidArgument)
	}
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		c := &domain.Converter{ID: sn.NextID("converter", "CNV"), Name: name, Model: model, RatedPower: power, Status: "online"}
		sn.Converters[c.ID] = c
		return c.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.Converter), nil
}

func (s *Service) CreatePart(actor, key, sku, name string, stock, safety int) (*domain.SparePart, error) {
	if sku == "" || name == "" {
		return nil, fmt.Errorf("%w: sku and name required", domain.ErrInvalidArgument)
	}
	if stock < 0 || safety < 0 {
		return nil, fmt.Errorf("%w: stock must be non-negative", domain.ErrInvalidArgument)
	}
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		p := &domain.SparePart{ID: sn.NextID("part", "PRT"), SKU: sku, Name: name, Stock: stock, SafetyStock: safety, UpdatedAt: now}
		sn.Parts[p.ID] = p
		return p.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.SparePart), nil
}

func (s *Service) Replenish(actor, key, partID string, qty int) (*domain.SparePart, error) {
	if qty <= 0 {
		return nil, fmt.Errorf("%w: quantity must be positive", domain.ErrInvalidArgument)
	}
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		p := sn.Parts[partID]
		if p == nil {
			return nil, notFound(partID)
		}
		p.Stock += qty
		t := now
		p.LastReplenishedAt = &t
		p.UpdatedAt = now
		return p.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.SparePart), nil
}

// ---- inspection flow ----

func (s *Service) CreateInspectionOrder(actor, key, cabinID, title string) (*domain.WorkOrder, error) {
	if cabinID == "" {
		return nil, fmt.Errorf("%w: cabin required", domain.ErrInvalidArgument)
	}
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		if _, ok := sn.Cabins[cabinID]; !ok {
			return nil, notFound(cabinID)
		}
		wo := &domain.WorkOrder{
			ID:        sn.NextID("inspection", "WO-INSP"),
			Type:      domain.WorkOrderInspection,
			Title:     title,
			CabinID:   cabinID,
			State:     domain.StateCreated,
			CreatedAt: now,
		}
		sn.WorkOrders[wo.ID] = wo
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) StartInspection(actor, key, orderID, inspectorID string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if wo.State != domain.StateCreated {
			return nil, fmt.Errorf("%w: inspection already started (state=%s)", domain.ErrPrecondition, wo.State)
		}
		if err := acquireCabin(sn, wo, now); err != nil {
			return nil, err
		}
		if err := wo.StartInspection(now, inspectorID); err != nil {
			releaseCabin(sn, wo, now)
			return nil, err
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) CompleteInspection(actor, key, orderID, findings string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.CompleteInspection(now, findings); err != nil {
			return nil, err
		}
		releaseCabin(sn, wo, now)
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

// ---- alarm / repair flow ----

func (s *Service) RaiseAlarm(actor, key, cabinID string, level domain.AlarmLevel, findings, converterID string) (*domain.WorkOrder, error) {
	if !level.Valid() || level == domain.AlarmLevelNone {
		return nil, fmt.Errorf("%w: alarm level required", domain.ErrInvalidArgument)
	}
	if cabinID == "" {
		return nil, fmt.Errorf("%w: cabin required", domain.ErrInvalidArgument)
	}
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		if _, ok := sn.Cabins[cabinID]; !ok {
			return nil, notFound(cabinID)
		}
		wo := &domain.WorkOrder{
			ID:          sn.NextID("repair", "WO-REP"),
			Type:        domain.WorkOrderRepair,
			Title:       "告警工单:" + string(level),
			CabinID:     cabinID,
			ConverterID: converterID,
			AlarmLevel:  level,
			State:       domain.StateAlarmed,
			CreatedAt:   now,
			Findings:    findings,
		}
		if level == domain.AlarmLevelHigh {
			dl := wo.ArrivalDeadline()
			wo.SLADeadline = &dl
		}
		sn.WorkOrders[wo.ID] = wo
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) Dispatch(actor, key, orderID, engineerID string, window domain.OutageWindow) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		switch wo.State {
		case domain.StateAlarmed:
			if err := wo.Dispatch(now, engineerID, window); err != nil {
				return nil, err
			}
		case domain.StateAssigned:
			if err := wo.Reassign(now, engineerID, window); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: dispatch only from alarmed/assigned (state=%s)", domain.ErrPrecondition, wo.State)
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) StartRepair(actor, key, orderID string, partIDs []string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if wo.State != domain.StateAssigned {
			return nil, fmt.Errorf("%w: repair must be assigned before starting (state=%s)", domain.ErrPrecondition, wo.State)
		}
		seen := map[string]bool{}
		unique := make([]string, 0, len(partIDs))
		for _, pid := range partIDs {
			if pid == "" || seen[pid] {
				continue
			}
			seen[pid] = true
			unique = append(unique, pid)
		}
		if err := acquireCabin(sn, wo, now); err != nil {
			return nil, err
		}
		wo.Parts = nil
		for _, pid := range unique {
			pr, rerr := reservePart(sn, wo, pid, now)
			if rerr != nil {
				releaseCabin(sn, wo, now)
				releaseParts(sn, wo, now)
				return nil, rerr
			}
			wo.Parts = append(wo.Parts, pr)
		}
		if err := wo.BeginRepair(now); err != nil {
			releaseCabin(sn, wo, now)
			releaseParts(sn, wo, now)
			return nil, err
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) CompleteRepair(actor, key, orderID string, review domain.ReviewRecord) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.CompleteRepair(now, review); err != nil {
			return nil, err
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) Accept(actor, key, orderID string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.Accept(now, actor); err != nil {
			return nil, err
		}
		for _, pr := range wo.Parts {
			if p := sn.Parts[pr.PartID]; p != nil {
				p.Stock -= pr.Quantity
				if p.Stock < 0 {
					p.Stock = 0
				}
				if p.ReservedBy == wo.ID {
					p.ReservedBy = ""
				}
				p.UpdatedAt = now
			}
		}
		wo.Parts = nil
		releaseCabin(sn, wo, now)
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) Reject(actor, key, orderID, reason string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.Reject(now, reason); err != nil {
			return nil, err
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

// Rollback is the failure-recovery path for mid-repair power outage or
// personnel change: the work order rolls back to Assigned, keeping its cabin
// and reserved parts, and the supervisor re-dispatches via Dispatch.
func (s *Service) Rollback(actor, key, orderID, reason string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.RollbackOutage(now, actor, reason); err != nil {
			return nil, err
		}
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

func (s *Service) Cancel(actor, key, orderID string) (*domain.WorkOrder, error) {
	now := s.now()
	res, err := s.store.Apply(key, func(sn *store.Snapshot) (any, error) {
		wo := sn.WorkOrders[orderID]
		if wo == nil {
			return nil, notFound(orderID)
		}
		if err := wo.Cancel(now, actor); err != nil {
			return nil, err
		}
		releaseParts(sn, wo, now)
		releaseCabin(sn, wo, now)
		return wo.Clone(), nil
	})
	if err != nil {
		return nil, err
	}
	return res.(*domain.WorkOrder), nil
}

// ---- reads ----

func (s *Service) GetWorkOrder(orderID string) (*domain.WorkOrder, error) {
	var out *domain.WorkOrder
	s.store.View(func(sn *store.Snapshot) {
		if wo := sn.WorkOrders[orderID]; wo != nil {
			out = wo.Clone()
		}
	})
	if out == nil {
		return nil, notFound(orderID)
	}
	return out, nil
}

func (s *Service) ListWorkOrders(filterType string) []*domain.WorkOrder {
	var out []*domain.WorkOrder
	s.store.View(func(sn *store.Snapshot) {
		for _, wo := range sn.WorkOrders {
			if filterType != "" && string(wo.Type) != filterType {
				continue
			}
			out = append(out, wo.Clone())
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (s *Service) ListCabins() []*domain.Cabin {
	var out []*domain.Cabin
	s.store.View(func(sn *store.Snapshot) {
		for _, c := range sn.Cabins {
			out = append(out, c.Clone())
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) GetCabin(id string) (*domain.Cabin, error) {
	var out *domain.Cabin
	s.store.View(func(sn *store.Snapshot) {
		if c := sn.Cabins[id]; c != nil {
			out = c.Clone()
		}
	})
	if out == nil {
		return nil, notFound(id)
	}
	return out, nil
}

func (s *Service) ListParts() []*domain.SparePart {
	var out []*domain.SparePart
	s.store.View(func(sn *store.Snapshot) {
		for _, p := range sn.Parts {
			out = append(out, p.Clone())
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) GetPart(id string) (*domain.SparePart, error) {
	var out *domain.SparePart
	s.store.View(func(sn *store.Snapshot) {
		if p := sn.Parts[id]; p != nil {
			out = p.Clone()
		}
	})
	if out == nil {
		return nil, notFound(id)
	}
	return out, nil
}

func (s *Service) ListConverters() []*domain.Converter {
	var out []*domain.Converter
	s.store.View(func(sn *store.Snapshot) {
		for _, c := range sn.Converters {
			out = append(out, c.Clone())
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ---- resource locking helpers ----

// acquireCabin locks a cabin for the work order. Inspection never preempts and
// never shares. A repair may preempt a lower-priority repair holder, but never
// an inspection, matching "同一电池舱不得同时被巡检与维修占用".
func acquireCabin(sn *store.Snapshot, wo *domain.WorkOrder, now time.Time) error {
	cab := sn.Cabins[wo.CabinID]
	if cab == nil {
		return notFound(wo.CabinID)
	}
	if cab.OccupiedBy == wo.ID {
		return nil
	}
	if cab.OccupiedBy == "" {
		cab.OccupiedBy = wo.ID
		cab.OccupiedAs = wo.Type
		cab.UpdatedAt = now
		return nil
	}
	holder := sn.WorkOrders[cab.OccupiedBy]
	if wo.Type == domain.WorkOrderInspection {
		return fmt.Errorf("%w: cabin %s held by %s", domain.ErrCabinBusy, cab.ID, cab.OccupiedBy)
	}
	if holder == nil || holder.Type == domain.WorkOrderInspection {
		return fmt.Errorf("%w: cabin %s held by inspection %s", domain.ErrCabinBusy, cab.ID, cab.OccupiedBy)
	}
	if domain.ResolveConflict(wo, holder) {
		preemptHolder(sn, holder, now)
		cab.OccupiedBy = wo.ID
		cab.OccupiedAs = wo.Type
		cab.UpdatedAt = now
		return nil
	}
	return fmt.Errorf("%w: cabin %s held by higher-priority %s", domain.ErrCabinBusy, cab.ID, cab.OccupiedBy)
}

// reservePart exclusively reserves a spare part for the work order. A higher
// priority requester may preempt a lower-priority holder.
func reservePart(sn *store.Snapshot, wo *domain.WorkOrder, partID string, now time.Time) (domain.PartReservation, error) {
	p := sn.Parts[partID]
	if p == nil {
		return domain.PartReservation{}, notFound(partID)
	}
	none := domain.PartReservation{PartID: partID, Quantity: 1, ReservedAt: now}
	if p.ReservedBy == wo.ID {
		return none, nil
	}
	if p.ReservedBy == "" {
		p.ReservedBy = wo.ID
		p.UpdatedAt = now
		return none, nil
	}
	holder := sn.WorkOrders[p.ReservedBy]
	if holder == nil {
		p.ReservedBy = wo.ID
		p.UpdatedAt = now
		return none, nil
	}
	if domain.ResolveConflict(wo, holder) {
		preemptHolder(sn, holder, now)
		p.ReservedBy = wo.ID
		p.UpdatedAt = now
		return none, nil
	}
	return domain.PartReservation{}, fmt.Errorf("%w: part %s held by %s", domain.ErrPartBusy, partID, p.ReservedBy)
}

func preemptHolder(sn *store.Snapshot, holder *domain.WorkOrder, now time.Time) {
	if cab := sn.Cabins[holder.CabinID]; cab != nil && cab.OccupiedBy == holder.ID {
		cab.OccupiedBy = ""
		cab.OccupiedAs = ""
		cab.UpdatedAt = now
	}
	for _, pr := range holder.Parts {
		if p := sn.Parts[pr.PartID]; p != nil && p.ReservedBy == holder.ID {
			p.ReservedBy = ""
			p.UpdatedAt = now
		}
	}
	_ = holder.Preempt(now, "preempted by higher-priority work order")
}

func releaseCabin(sn *store.Snapshot, wo *domain.WorkOrder, now time.Time) {
	if cab := sn.Cabins[wo.CabinID]; cab != nil && cab.OccupiedBy == wo.ID {
		cab.OccupiedBy = ""
		cab.OccupiedAs = ""
		cab.UpdatedAt = now
	}
}

func releaseParts(sn *store.Snapshot, wo *domain.WorkOrder, now time.Time) {
	for _, pr := range wo.Parts {
		if p := sn.Parts[pr.PartID]; p != nil && p.ReservedBy == wo.ID {
			p.ReservedBy = ""
			p.UpdatedAt = now
		}
	}
	wo.Parts = nil
}
