package transport

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

func setupHandler(t *testing.T) (*Handler, *storage.Store) {
	t.Helper()
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-001",
		VesselName:    "MV Arctic Pioneer",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-001",
		VesselName:    "MV Suez Transit",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(10 * 24 * time.Hour),
		ETADays:       35,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})
	svc := booking.New(store)
	h := New(svc, store)
	return h, store
}

func TestHTTP_HealthCheck(t *testing.T) {
	h, _ := setupHandler(t)
	req := httptest.NewRequest("GET", "/api/health", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp map[string]string
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if resp["status"] != "ok" {
		t.Fatalf("expected status ok, got %s", resp["status"])
	}
}

func TestHTTP_SubmitAndRetrieveBooking(t *testing.T) {
	h, _ := setupHandler(t)

	body := map[string]any{
		"idempotency_key":       "http-001",
		"shipper_id":            "SHP-001",
		"shipper_name":          "Test Shipper",
		"cargo_type":            "general",
		"container_type":        "40GP",
		"load_type":             "FCL",
		"cargo_value":           50000,
		"weight_kg":             15000,
		"pickup_warehouse":      "WH-Ningbo-01",
		"origin_port_code":      "CNNBO",
		"destination_port_code": "NLRTM",
		"voyage_id":             "ARC-001",
		"schedule_rigidity":     "rigid",
		"payment_progress":      "paid",
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/api/bookings", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var bk domain.Booking
	_ = json.NewDecoder(w.Body).Decode(&bk)
	if bk.ID == "" {
		t.Fatal("expected non-empty booking ID")
	}
	if bk.Status != domain.StatusLoaded {
		t.Fatalf("expected status loaded, got %s", bk.Status)
	}

	req2 := httptest.NewRequest("GET", "/api/bookings/"+bk.ID, nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w2.Code)
	}
	var retrieved domain.Booking
	_ = json.NewDecoder(w2.Body).Decode(&retrieved)
	if retrieved.ID != bk.ID {
		t.Fatal("retrieved booking ID mismatch")
	}
}

func TestHTTP_SuspendVoyageTriggersFallback(t *testing.T) {
	h, _ := setupHandler(t)

	body := map[string]any{
		"idempotency_key":       "http-suspend",
		"shipper_id":            "SHP-002",
		"cargo_type":            "general",
		"container_type":        "40GP",
		"load_type":             "FCL",
		"cargo_value":           50000,
		"pickup_warehouse":      "WH-Ningbo-01",
		"origin_port_code":      "CNNBO",
		"destination_port_code": "NLRTM",
		"voyage_id":             "ARC-001",
		"schedule_rigidity":     "rigid",
		"payment_progress":      "paid",
	}
	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/bookings", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var bk domain.Booking
	_ = json.NewDecoder(w.Body).Decode(&bk)

	req2 := httptest.NewRequest("POST", "/api/voyages/ARC-001/suspend", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w2.Code, w2.Body.String())
	}

	var resp map[string]any
	_ = json.NewDecoder(w2.Body).Decode(&resp)
	if resp["status"] != "suspended" {
		t.Fatalf("expected status suspended, got %v", resp["status"])
	}

	req3 := httptest.NewRequest("GET", "/api/bookings/"+bk.ID, nil)
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)

	var updated domain.Booking
	_ = json.NewDecoder(w3.Body).Decode(&updated)
	if updated.VoyageID != "SUEZ-001" {
		t.Fatalf("expected voyage SUEZ-001, got %s", updated.VoyageID)
	}
}

func TestHTTP_CancelBooking(t *testing.T) {
	h, _ := setupHandler(t)

	body := map[string]any{
		"idempotency_key":       "http-cancel",
		"shipper_id":            "SHP-003",
		"cargo_type":            "general",
		"container_type":        "40GP",
		"load_type":             "FCL",
		"cargo_value":           50000,
		"pickup_warehouse":      "WH-Ningbo-01",
		"origin_port_code":      "CNNBO",
		"destination_port_code": "NLRTM",
		"voyage_id":             "ARC-001",
		"schedule_rigidity":     "rigid",
		"payment_progress":      "paid",
	}
	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/bookings", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var bk domain.Booking
	_ = json.NewDecoder(w.Body).Decode(&bk)

	req2 := httptest.NewRequest("POST", "/api/bookings/"+bk.ID+"/cancel", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w2.Code)
	}
	var cancelled domain.Booking
	_ = json.NewDecoder(w2.Body).Decode(&cancelled)
	if cancelled.Status != domain.StatusCancelled {
		t.Fatalf("expected status cancelled, got %s", cancelled.Status)
	}
}
