package httpapi

import (
	"net/http"

	"github.com/ejina/ess-ops/internal/app"
)

// NewRouter wires REST endpoints to the service. Path patterns use the
// Go 1.22+ ServeMux method+wildcard routing.
func NewRouter(svc *app.Service) http.Handler {
	mux := http.NewServeMux()
	h := &Handler{svc: svc}
	mux.HandleFunc("GET /healthz", h.Health)
	mux.HandleFunc("POST /api/cabins", h.CreateCabin)
	mux.HandleFunc("GET /api/cabins", h.ListCabins)
	mux.HandleFunc("GET /api/cabins/{id}", h.GetCabin)
	mux.HandleFunc("POST /api/converters", h.CreateConverter)
	mux.HandleFunc("GET /api/converters", h.ListConverters)
	mux.HandleFunc("POST /api/parts", h.CreatePart)
	mux.HandleFunc("GET /api/parts", h.ListParts)
	mux.HandleFunc("GET /api/parts/{id}", h.GetPart)
	mux.HandleFunc("POST /api/parts/{id}/replenish", h.Replenish)
	mux.HandleFunc("POST /api/workorders/inspection", h.CreateInspection)
	mux.HandleFunc("POST /api/workorders/alarm", h.RaiseAlarm)
	mux.HandleFunc("GET /api/workorders", h.ListWorkOrders)
	mux.HandleFunc("GET /api/workorders/{id}", h.GetWorkOrder)
	mux.HandleFunc("POST /api/workorders/{id}/start-inspection", h.StartInspection)
	mux.HandleFunc("POST /api/workorders/{id}/complete-inspection", h.CompleteInspection)
	mux.HandleFunc("POST /api/workorders/{id}/dispatch", h.Dispatch)
	mux.HandleFunc("POST /api/workorders/{id}/start-repair", h.StartRepair)
	mux.HandleFunc("POST /api/workorders/{id}/complete-repair", h.CompleteRepair)
	mux.HandleFunc("POST /api/workorders/{id}/accept", h.Accept)
	mux.HandleFunc("POST /api/workorders/{id}/reject", h.Reject)
	mux.HandleFunc("POST /api/workorders/{id}/rollback", h.Rollback)
	mux.HandleFunc("POST /api/workorders/{id}/cancel", h.Cancel)
	return mux
}
