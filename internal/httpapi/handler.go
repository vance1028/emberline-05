package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/ejina/ess-ops/internal/app"
	"github.com/ejina/ess-ops/internal/domain"
)

type Handler struct {
	svc *app.Service
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrCabinBusy), errors.Is(err, domain.ErrPartBusy), errors.Is(err, domain.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrPrecondition):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrInvalidArgument):
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("%w: %v", domain.ErrInvalidArgument, err)
	}
	return nil
}

func idemKey(r *http.Request) string {
	return r.Header.Get("Idempotency-Key")
}

func pathID(r *http.Request) string {
	return r.PathValue("id")
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) CreateCabin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Site string `json:"site"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	cab, err := h.svc.CreateCabin("api", idemKey(r), req.Name, req.Site)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, cab)
}

func (h *Handler) ListCabins(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListCabins())
}

func (h *Handler) GetCabin(w http.ResponseWriter, r *http.Request) {
	cab, err := h.svc.GetCabin(pathID(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cab)
}

func (h *Handler) CreateConverter(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string  `json:"name"`
		Model      string  `json:"model"`
		RatedPower float64 `json:"rated_power_kva"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	c, err := h.svc.CreateConverter("api", idemKey(r), req.Name, req.Model, req.RatedPower)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handler) ListConverters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListConverters())
}

func (h *Handler) CreatePart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SKU         string `json:"sku"`
		Name        string `json:"name"`
		Stock       int    `json:"stock"`
		SafetyStock int    `json:"safety_stock"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p, err := h.svc.CreatePart("api", idemKey(r), req.SKU, req.Name, req.Stock, req.SafetyStock)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handler) ListParts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListParts())
}

func (h *Handler) GetPart(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.GetPart(pathID(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) Replenish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Quantity int `json:"quantity"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p, err := h.svc.Replenish("api", idemKey(r), pathID(r), req.Quantity)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) CreateInspection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CabinID string `json:"cabin_id"`
		Title   string `json:"title"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.CreateInspectionOrder("api", idemKey(r), req.CabinID, req.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, wo)
}

func (h *Handler) RaiseAlarm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CabinID     string `json:"cabin_id"`
		Level       string `json:"level"`
		Findings    string `json:"findings"`
		ConverterID string `json:"converter_id"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.RaiseAlarm("api", idemKey(r), req.CabinID, domain.AlarmLevel(req.Level), req.Findings, req.ConverterID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, wo)
}

func (h *Handler) ListWorkOrders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListWorkOrders(r.URL.Query().Get("type")))
}

func (h *Handler) GetWorkOrder(w http.ResponseWriter, r *http.Request) {
	wo, err := h.svc.GetWorkOrder(pathID(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) StartInspection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		InspectorID string `json:"inspector_id"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.StartInspection("api", idemKey(r), pathID(r), req.InspectorID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) CompleteInspection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Findings string `json:"findings"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.CompleteInspection("api", idemKey(r), pathID(r), req.Findings)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) Dispatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EngineerID  string    `json:"engineer_id"`
		OutageStart time.Time `json:"outage_start"`
		OutageEnd   time.Time `json:"outage_end"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	window := domain.OutageWindow{Start: req.OutageStart, End: req.OutageEnd}
	wo, err := h.svc.Dispatch("api", idemKey(r), pathID(r), req.EngineerID, window)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) StartRepair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PartIDs []string `json:"part_ids"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.StartRepair("api", idemKey(r), pathID(r), req.PartIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) CompleteRepair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reviewer1 string `json:"reviewer1"`
		Reviewer2 string `json:"reviewer2"`
		Summary   string `json:"summary"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	review := domain.ReviewRecord{Reviewer1: req.Reviewer1, Reviewer2: req.Reviewer2, Summary: req.Summary}
	wo, err := h.svc.CompleteRepair("api", idemKey(r), pathID(r), review)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) Accept(w http.ResponseWriter, r *http.Request) {
	wo, err := h.svc.Accept("api", idemKey(r), pathID(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) Reject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.Reject("api", idemKey(r), pathID(r), req.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	wo, err := h.svc.Rollback("api", idemKey(r), pathID(r), req.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}

func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	wo, err := h.svc.Cancel("api", idemKey(r), pathID(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wo)
}
