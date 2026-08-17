package transport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

// POST /api/bookings/{id}/deliver on an overdue booking must report the
// booking as delivered.
func TestHTTP_DeliverOverdueBooking(t *testing.T) {
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-OVD-HTTP",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveBooking(&domain.Booking{
		ID:            "BKG-OVD-HTTP",
		ShipperID:     "SHP-OVD",
		VoyageID:      "ARC-OVD-HTTP",
		Status:        domain.StatusOverdue,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		Cargo: domain.Cargo{
			Type: domain.CargoGeneral, ContainerType: domain.Container40GP,
			LoadType: domain.LoadFCL, Value: 100000, PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPort:      domain.PortNingboZhoushan,
		DestinationPort: domain.PortRotterdam,
		CreatedAt:       now.Add(-30 * 24 * time.Hour),
		UpdatedAt:       now,
	})

	h := New(booking.NewWithClock(store, func() time.Time { return now }), store)

	req := httptest.NewRequest("POST", "/api/bookings/BKG-OVD-HTTP/deliver", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var delivered domain.Booking
	if err := json.NewDecoder(w.Body).Decode(&delivered); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if delivered.DeliveredAt == nil {
		t.Fatal("expected delivered_at in the response")
	}
	if delivered.Status != domain.StatusDelivered {
		t.Fatalf("expected status %s, got %s", domain.StatusDelivered, delivered.Status)
	}
}

// POST /api/voyages/{id}/suspend must answer even when no Suez sailing can
// take over the bookings of the suspended Arctic sailing.
func TestHTTP_SuspendVoyageWithoutSuezAlternative(t *testing.T) {
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-HAM-HTTP",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortHamburg,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-RTM-HTTP",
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

	body := `{"idempotency_key":"http-no-alt","shipper_id":"SHP-HAM","cargo_type":"general",` +
		`"container_type":"40GP","load_type":"FCL","cargo_value":60000,` +
		`"pickup_warehouse":"WH-Ningbo-01","origin_port_code":"CNNBO",` +
		`"destination_port_code":"DEHAM","voyage_id":"ARC-HAM-HTTP",` +
		`"schedule_rigidity":"rigid","payment_progress":"paid"}`
	req := httptest.NewRequest("POST", "/api/bookings", stringReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit: expected 201, got %d: %s", w.Code, w.Body.String())
	}

	req2 := httptest.NewRequest("POST", "/api/voyages/ARC-HAM-HTTP/suspend", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("suspend: expected 200, got %d: %s", w2.Code, w2.Body.String())
	}
	var resp map[string]any
	if err := json.NewDecoder(w2.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "suspended" {
		t.Fatalf("expected status suspended, got %v", resp["status"])
	}
	count, ok := resp["reassigned_count"].(float64)
	if !ok || count != 0 {
		t.Fatalf("expected reassigned_count 0, got %v", resp["reassigned_count"])
	}
}

func stringReader(s string) *strings.Reader {
	return strings.NewReader(s)
}
