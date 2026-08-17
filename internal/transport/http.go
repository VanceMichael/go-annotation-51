package transport

import (
	"encoding/json"
	"net/http"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

// Handler provides HTTP endpoints for the Arctic Express booking system.
type Handler struct {
	service *booking.Service
	store   *storage.Store
	mux     *http.ServeMux
}

// New creates a new HTTP Handler and registers all routes.
func New(service *booking.Service, store *storage.Store) *Handler {
	h := &Handler{
		service: service,
		store:   store,
		mux:     http.NewServeMux(),
	}
	h.registerRoutes()
	return h
}

func (h *Handler) registerRoutes() {
	h.mux.HandleFunc("GET /api/health", h.health)
	h.mux.HandleFunc("POST /api/bookings", h.submitBooking)
	h.mux.HandleFunc("GET /api/bookings/{id}", h.getBooking)
	h.mux.HandleFunc("POST /api/bookings/{id}/cancel", h.cancelBooking)
	h.mux.HandleFunc("POST /api/bookings/{id}/change-port", h.changePort)
	h.mux.HandleFunc("POST /api/bookings/{id}/deliver", h.deliverBooking)
	h.mux.HandleFunc("GET /api/voyages", h.listVoyages)
	h.mux.HandleFunc("POST /api/voyages", h.createVoyage)
	h.mux.HandleFunc("POST /api/voyages/{id}/suspend", h.suspendVoyage)
	h.mux.HandleFunc("POST /api/voyages/{id}/depart", h.departVoyage)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type submitBookingRequest struct {
	IdempotencyKey      string  `json:"idempotency_key"`
	ShipperID           string  `json:"shipper_id"`
	ShipperName         string  `json:"shipper_name"`
	CargoType           string  `json:"cargo_type"`
	ContainerType       string  `json:"container_type"`
	LoadType            string  `json:"load_type"`
	CargoValue          float64 `json:"cargo_value"`
	WeightKg            float64 `json:"weight_kg"`
	PickupWarehouse     string  `json:"pickup_warehouse"`
	OriginPortCode      string  `json:"origin_port_code"`
	DestinationPortCode string  `json:"destination_port_code"`
	VoyageID            string  `json:"voyage_id"`
	ScheduleRigidity    string  `json:"schedule_rigidity"`
	PaymentProgress     string  `json:"payment_progress"`
}

func (h *Handler) submitBooking(w http.ResponseWriter, r *http.Request) {
	var req submitBookingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	cargoType := domain.CargoType(req.CargoType)
	cargo := domain.Cargo{
		Type:            cargoType,
		ContainerType:   domain.ContainerType(req.ContainerType),
		LoadType:        domain.LoadType(req.LoadType),
		Value:           req.CargoValue,
		WeightKg:        req.WeightKg,
		PickupWarehouse: req.PickupWarehouse,
		IsHazardous:     cargoType == domain.CargoLithiumBattery || cargoType == domain.CargoPowerBattery,
	}

	submitReq := booking.SubmitRequest{
		IdempotencyKey:      req.IdempotencyKey,
		ShipperID:           req.ShipperID,
		ShipperName:         req.ShipperName,
		Cargo:               cargo,
		OriginPortCode:      req.OriginPortCode,
		DestinationPortCode: req.DestinationPortCode,
		VoyageID:            req.VoyageID,
		ScheduleRigidity:    domain.ScheduleRigidity(req.ScheduleRigidity),
		PaymentProgress:     domain.PaymentProgress(req.PaymentProgress),
	}

	b, err := h.service.SubmitBooking(r.Context(), submitReq)
	if b == nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch b.Status {
	case domain.StatusWaitlisted:
		writeJSON(w, http.StatusAccepted, b)
	case domain.StatusCancelled:
		writeJSON(w, http.StatusUnprocessableEntity, b)
	default:
		writeJSON(w, http.StatusCreated, b)
	}
}

func (h *Handler) getBooking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, ok := h.store.GetBooking(id)
	if !ok {
		writeError(w, http.StatusNotFound, "booking not found")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (h *Handler) cancelBooking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := h.service.CancelBooking(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

type changePortRequest struct {
	DestinationPortCode string `json:"destination_port_code"`
}

func (h *Handler) changePort(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req changePortRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	b, err := h.service.ChangePort(r.Context(), id, req.DestinationPortCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (h *Handler) deliverBooking(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := h.service.MarkDelivered(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (h *Handler) listVoyages(w http.ResponseWriter, r *http.Request) {
	voyages := h.store.ListVoyages()
	writeJSON(w, http.StatusOK, voyages)
}

type createVoyageRequest struct {
	ID            string `json:"id"`
	VesselName    string `json:"vessel_name"`
	Route         string `json:"route"`
	OriginCode    string `json:"origin_code"`
	DestCode      string `json:"destination_code"`
	DepartureTime string `json:"departure_time"`
	ETADays       int    `json:"eta_days"`
	Capacity      int    `json:"capacity"`
}

func (h *Handler) createVoyage(w http.ResponseWriter, r *http.Request) {
	var req createVoyageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	origin, ok := domain.GetPort(req.OriginCode)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid origin port")
		return
	}
	dest, ok := domain.GetPort(req.DestCode)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid destination port")
		return
	}

	depTime, err := time.Parse(time.RFC3339, req.DepartureTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid departure_time format, use RFC3339")
		return
	}

	v := &domain.Voyage{
		ID:            req.ID,
		VesselName:    req.VesselName,
		Route:         domain.RouteType(req.Route),
		Origin:        origin,
		Destination:   dest,
		DepartureTime: depTime,
		ETADays:       req.ETADays,
		Capacity:      req.Capacity,
		Status:        domain.VoyageScheduled,
	}
	h.store.SaveVoyage(v)
	writeJSON(w, http.StatusCreated, v)
}

func (h *Handler) suspendVoyage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	v, ok := h.store.GetVoyage(id)
	if !ok {
		writeError(w, http.StatusNotFound, "voyage not found")
		return
	}
	v.Suspend(time.Now())
	h.store.SaveVoyage(v)

	reassigned, err := h.service.FallbackToSuez(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"voyage_id":           id,
		"status":              "suspended",
		"reassigned_count":    len(reassigned),
		"reassigned_bookings": reassigned,
	})
}

func (h *Handler) departVoyage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DepartVoyage(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "departed"})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
