package storage

import (
	"sync"
	"testing"
	"time"

	"arcticexpress/internal/domain"
)

func TestStore_SaveAndGetBooking(t *testing.T) {
	s := New()
	now := time.Now()
	b := &domain.Booking{
		ID:        "BKG-001",
		Cargo:     domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL},
		Status:    domain.StatusSubmitted,
		CreatedAt: now,
	}
	saved, created := s.SaveBooking(b)
	if !created {
		t.Fatal("expected booking to be created")
	}
	if saved.ID != "BKG-001" {
		t.Fatalf("expected ID BKG-001, got %s", saved.ID)
	}

	got, ok := s.GetBooking("BKG-001")
	if !ok {
		t.Fatal("booking not found")
	}
	if got.ID != "BKG-001" {
		t.Fatalf("expected ID BKG-001, got %s", got.ID)
	}
}

func TestStore_IdempotencyKey(t *testing.T) {
	s := New()
	now := time.Now()
	b1 := &domain.Booking{
		ID:             "BKG-001",
		IdempotencyKey: "idem-123",
		Status:         domain.StatusSubmitted,
		CreatedAt:      now,
	}
	s.SaveBooking(b1)

	b2 := &domain.Booking{
		ID:             "BKG-002",
		IdempotencyKey: "idem-123",
		Status:         domain.StatusSubmitted,
		CreatedAt:      now,
	}
	saved, created := s.SaveBooking(b2)
	if created {
		t.Fatal("expected duplicate idempotency key to return existing booking")
	}
	if saved.ID != "BKG-001" {
		t.Fatalf("expected existing booking BKG-001, got %s", saved.ID)
	}
}

func TestStore_ConcurrentSlotReservation(t *testing.T) {
	s := New()
	v := &domain.Voyage{
		ID:       "V-001",
		Capacity: 1,
		Status:   domain.VoyageScheduled,
	}
	s.SaveVoyage(v)

	var success, fail int
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok := v.TryReserveSlot()
			mu.Lock()
			if ok {
				success++
			} else {
				fail++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if success != 1 {
		t.Fatalf("expected exactly 1 successful reservation, got %d", success)
	}
	if fail != 9 {
		t.Fatalf("expected 9 failures, got %d", fail)
	}
}

func TestStore_WaitlistOperations(t *testing.T) {
	s := New()
	b1 := &domain.Booking{ID: "BKG-001", Status: domain.StatusWaitlisted}
	b2 := &domain.Booking{ID: "BKG-002", Status: domain.StatusWaitlisted}

	s.AddToWaitlist(b1)
	s.AddToWaitlist(b2)

	list := s.GetWaitlist()
	if len(list) != 2 {
		t.Fatalf("expected 2 waitlisted, got %d", len(list))
	}

	s.RemoveFromWaitlist("BKG-001")
	list = s.GetWaitlist()
	if len(list) != 1 {
		t.Fatalf("expected 1 waitlisted after removal, got %d", len(list))
	}
	if list[0].ID != "BKG-002" {
		t.Fatalf("expected BKG-002 to remain, got %s", list[0].ID)
	}
}

func TestStore_FindAlternativeVoyage(t *testing.T) {
	s := New()
	now := time.Now()

	s.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-001",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(5 * 24 * time.Hour),
		ETADays:       35,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})

	alt, ok := s.FindAlternativeVoyage(domain.PortNingboZhoushan.Code, domain.PortRotterdam.Code, now)
	if !ok {
		t.Fatal("expected to find alternative Suez voyage")
	}
	if alt.ID != "SUEZ-001" {
		t.Fatalf("expected SUEZ-001, got %s", alt.ID)
	}

	_, ok = s.FindAlternativeVoyage(domain.PortNingboZhoushan.Code, domain.PortHamburg.Code, now)
	if ok {
		t.Fatal("expected no alternative voyage for Hamburg")
	}
}
