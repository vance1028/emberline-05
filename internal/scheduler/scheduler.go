package scheduler

import (
	"context"
	"time"

	"github.com/ejina/ess-ops/internal/domain"
	"github.com/ejina/ess-ops/internal/store"
)

// Scheduler runs background tasks: high-risk SLA escalation, outage-window
// auto-rollback and safety-stock replenishment.
type Scheduler struct {
	store         *store.Store
	now           func() time.Time
	slaInterval   time.Duration
	stockInterval time.Duration
}

func New(st *store.Store, now func() time.Time, slaInterval, stockInterval time.Duration) *Scheduler {
	if now == nil {
		now = time.Now
	}
	if slaInterval <= 0 {
		slaInterval = 5 * time.Second
	}
	if stockInterval <= 0 {
		stockInterval = 10 * time.Second
	}
	return &Scheduler{store: st, now: now, slaInterval: slaInterval, stockInterval: stockInterval}
}

func (s *Scheduler) Run(ctx context.Context) {
	tSLA := time.NewTicker(s.slaInterval)
	tStock := time.NewTicker(s.stockInterval)
	defer tSLA.Stop()
	defer tStock.Stop()
	s.Tick(s.now())
	for {
		select {
		case <-ctx.Done():
			return
		case <-tSLA.C:
			s.TickSLA(s.now())
		case <-tStock.C:
			s.TickStock(s.now())
		}
	}
}

// Tick runs both background passes once; used by tests and at startup.
func (s *Scheduler) Tick(now time.Time) {
	s.TickSLA(now)
	s.TickStock(now)
}

// TickSLA marks breached high-risk arrival SLAs and auto-rolls-back repairs
// whose outage window expires within the rollback lead time.
func (s *Scheduler) TickSLA(now time.Time) {
	_, _ = s.store.Apply("", func(sn *store.Snapshot) (any, error) {
		for _, wo := range sn.WorkOrders {
			if wo.Type != domain.WorkOrderRepair || wo.State.Terminal() {
				continue
			}
			if wo.AlarmLevel == domain.AlarmLevelHigh && !wo.SLABreached {
				if dl := wo.ArrivalDeadline(); !dl.IsZero() && now.After(dl) {
					wo.SLABreached = true
					wo.Version++
					wo.History = append(wo.History, domain.WorkOrderEvent{
						At: now, Action: "sla_breach", From: wo.State, To: wo.State,
						Actor: "scheduler", Detail: "high-risk arrival SLA exceeded",
					})
				}
			}
			if wo.ShouldRollbackOutage(now) {
				_ = wo.RollbackOutage(now, "scheduler", "outage window expiring within rollback lead")
			}
		}
		return nil, nil
	})
}

// TickStock replenishes any part whose stock dropped below its safety stock.
func (s *Scheduler) TickStock(now time.Time) {
	_, _ = s.store.Apply("", func(sn *store.Snapshot) (any, error) {
		for _, p := range sn.Parts {
			if p.SafetyStock > 0 && p.Stock < p.SafetyStock {
				p.Stock += p.SafetyStock
				t := now
				p.LastReplenishedAt = &t
				p.UpdatedAt = now
			}
		}
		return nil, nil
	})
}
