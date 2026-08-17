package booking

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

func overdueFixture(t *testing.T, value float64, transitDays int) (*Service, *storage.Store, time.Time) {
	t.Helper()
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-OVD",
		VesselName:    "MV Arctic Pioneer",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(-time.Duration(transitDays) * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveBooking(&domain.Booking{
		ID:            "BKG-OVD",
		ShipperID:     "SHP-OVD",
		VoyageID:      "ARC-OVD",
		Status:        domain.StatusDeparted,
		DepartureTime: now.Add(-time.Duration(transitDays) * 24 * time.Hour),
		Cargo: domain.Cargo{
			Type: domain.CargoGeneral, ContainerType: domain.Container40GP,
			LoadType: domain.LoadFCL, Value: value, PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPort:      domain.PortNingboZhoushan,
		DestinationPort: domain.PortRotterdam,
		CreatedAt:       now.Add(-time.Duration(transitDays+5) * 24 * time.Hour),
		UpdatedAt:       now,
	})
	return NewWithClock(store, func() time.Time { return now }), store, now
}

// A booking flagged overdue must still be closable: the deliver call has to
// leave it in the delivered state, not in overdue.
func TestMarkDeliveredAfterOverdueMarksDelivered(t *testing.T) {
	svc, store, _ := overdueFixture(t, 100000, 25)

	overdue := svc.CheckOverdueDeliveries()
	if len(overdue) != 1 {
		t.Fatalf("expected 1 overdue booking, got %d", len(overdue))
	}
	if overdue[0].Status != domain.StatusOverdue {
		t.Fatalf("expected status %s, got %s", domain.StatusOverdue, overdue[0].Status)
	}

	delivered, err := svc.MarkDelivered(context.Background(), "BKG-OVD")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if delivered.DeliveredAt == nil {
		t.Fatal("expected a delivery timestamp")
	}
	if delivered.Status != domain.StatusDelivered {
		t.Fatalf("expected status %s after delivering an overdue booking, got %s",
			domain.StatusDelivered, delivered.Status)
	}

	stored, _ := store.GetBooking("BKG-OVD")
	if stored.Status != domain.StatusDelivered {
		t.Fatalf("stored booking: expected status %s, got %s", domain.StatusDelivered, stored.Status)
	}
}

// Rule 2 compensation must stay within the 50% cap on the service path too.
func TestCheckOverdueDeliveriesCapsCompensation(t *testing.T) {
	svc, _, _ := overdueFixture(t, 100000, 45)

	overdue := svc.CheckOverdueDeliveries()
	if len(overdue) != 1 {
		t.Fatalf("expected 1 overdue booking, got %d", len(overdue))
	}
	capAmount := 100000 * 0.5
	if overdue[0].Compensation > capAmount {
		t.Fatalf("45-day Arctic transit: compensation %.2f exceeds the 50%% cap %.2f",
			overdue[0].Compensation, capAmount)
	}
	if overdue[0].Compensation != capAmount {
		t.Fatalf("45-day Arctic transit: expected compensation %.2f, got %.2f", capAmount, overdue[0].Compensation)
	}
}

func allocationCandidates(now time.Time, voyageID string) []*domain.Booking {
	depTime := now.Add(7 * 24 * time.Hour)
	mk := func(id string, value float64, rigidity domain.ScheduleRigidity, pay domain.PaymentProgress) *domain.Booking {
		return &domain.Booking{
			ID: id,
			Cargo: domain.Cargo{
				Type: domain.CargoGeneral, ContainerType: domain.Container40GP,
				LoadType: domain.LoadFCL, Value: value, PickupWarehouse: "WH-Ningbo-01",
			},
			VoyageID: voyageID, Status: domain.StatusVerified,
			ScheduleRigidity: rigidity, PaymentProgress: pay,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam,
			DepartureTime: depTime, CreatedAt: now, UpdatedAt: now,
		}
	}
	return []*domain.Booking{
		mk("B-Q1", 10000, domain.RigidFlexible, domain.PayUnpaid),
		mk("B-Q2", 300000, domain.RigidRigid, domain.PayPaid),
		mk("B-Q3", 50000, domain.RigidRigid, domain.PayPartial),
	}
}

func allocationFixture(t *testing.T, capacity int) (*Service, *storage.Store, time.Time) {
	t.Helper()
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-QUEUE",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      capacity,
		Status:        domain.VoyageScheduled,
	})
	return NewWithClock(store, func() time.Time { return now }), store, now
}

// Batch allocation must not reorder the caller's own candidate list: callers
// keep that list in submission order for downstream notifications.
func TestAllocateSlotsKeepsCallerOrderIntact(t *testing.T) {
	svc, store, now := allocationFixture(t, 2)

	candidates := allocationCandidates(now, "ARC-QUEUE")
	for _, b := range candidates {
		store.SaveBooking(b)
	}
	want := []string{"B-Q1", "B-Q2", "B-Q3"}

	allocated, waitlisted := svc.AllocateSlots(context.Background(), candidates)
	if len(allocated) != 2 || len(waitlisted) != 1 {
		t.Fatalf("expected 2 allocated / 1 waitlisted, got %d / %d", len(allocated), len(waitlisted))
	}

	got := make([]string, 0, len(candidates))
	for _, b := range candidates {
		got = append(got, b.ID)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("caller candidate list was reordered: want %v, got %v", want, got)
		}
	}
}

// The caller list must keep every element exactly once and in place, whatever
// the winning order returned by the allocator is.
func TestAllocateSlotsDoesNotMutateCallerSlice(t *testing.T) {
	svc, store, now := allocationFixture(t, 1)

	candidates := allocationCandidates(now, "ARC-QUEUE")
	for _, b := range candidates {
		store.SaveBooking(b)
	}
	snapshot := make([]*domain.Booking, len(candidates))
	copy(snapshot, candidates)

	allocated, _ := svc.AllocateSlots(context.Background(), candidates)
	if len(allocated) != 1 {
		t.Fatalf("expected 1 allocated, got %d", len(allocated))
	}
	if allocated[0].ID != "B-Q2" {
		t.Fatalf("expected the highest-scoring candidate B-Q2 to win, got %s", allocated[0].ID)
	}

	for i := range snapshot {
		if candidates[i] != snapshot[i] {
			t.Fatalf("caller slice element %d changed: want %s, got %s", i, snapshot[i].ID, candidates[i].ID)
		}
	}
}

func fallbackFixture(t *testing.T) (*Service, *storage.Store, time.Time) {
	t.Helper()
	now := time.Now()
	store := storage.New()
	// Arctic sailing to Hamburg, and a Suez sailing that only serves Rotterdam:
	// there is no Suez alternative for a Hamburg booking.
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-HAM",
		VesselName:    "MV Polar Express",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortHamburg,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-RTM",
		VesselName:    "MV Suez Transit",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(10 * 24 * time.Hour),
		ETADays:       35,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})
	return NewWithClock(store, func() time.Time { return now }), store, now
}

func submitHamburg(t *testing.T, svc *Service, key string) *domain.Booking {
	t.Helper()
	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: key,
		ShipperID:      "SHP-HAM",
		ShipperName:    "Hamburg Shipper",
		Cargo: domain.Cargo{
			Type: domain.CargoGeneral, ContainerType: domain.Container40GP,
			LoadType: domain.LoadFCL, Value: 60000, PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "DEHAM",
		VoyageID:            "ARC-HAM",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected submit error: %v", err)
	}
	return b
}

// Suspending an Arctic sailing for which no Suez alternative exists must be
// reported back to the shipper instead of taking the process down.
func TestFallbackWithoutSuezAlternativeKeepsBookingOnWaitlist(t *testing.T) {
	svc, store, now := fallbackFixture(t)
	b := submitHamburg(t, svc, "fallback-no-alt-1")

	voyage, _ := store.GetVoyage("ARC-HAM")
	voyage.Suspend(now)
	store.SaveVoyage(voyage)

	reassigned, err := svc.FallbackToSuez(context.Background(), "ARC-HAM")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(reassigned) != 0 {
		t.Fatalf("expected 0 reassigned bookings, got %d", len(reassigned))
	}

	updated, ok := store.GetBooking(b.ID)
	if !ok {
		t.Fatal("booking disappeared")
	}
	if updated.VoyageID != "ARC-HAM" {
		t.Fatalf("expected the booking to stay on ARC-HAM, got %s", updated.VoyageID)
	}

	waitlist := store.GetWaitlist()
	found := false
	for _, w := range waitlist {
		if w.ID == b.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected booking %s on the waitlist, waitlist size %d", b.ID, len(waitlist))
	}
}

// The shipper has to be told that the fallback could not be completed, and the
// Arctic slot has to be released.
func TestFallbackWithoutSuezAlternativeNotifiesShipper(t *testing.T) {
	svc, store, now := fallbackFixture(t)
	b := submitHamburg(t, svc, "fallback-no-alt-2")

	voyage, _ := store.GetVoyage("ARC-HAM")
	if voyage.AvailableSlots() != 4 {
		t.Fatalf("expected 4 available slots after one booking, got %d", voyage.AvailableSlots())
	}
	voyage.Suspend(now)
	store.SaveVoyage(voyage)

	if _, err := svc.FallbackToSuez(context.Background(), "ARC-HAM"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	updated, _ := store.GetBooking(b.ID)
	foundNotice := false
	for _, n := range updated.Notifications {
		if n.Type == "fallback_failed" {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Fatalf("expected a fallback_failed notification, got %+v", updated.Notifications)
	}

	if voyage.AvailableSlots() != 5 {
		t.Fatalf("expected the Arctic slot to be released (5 available), got %d", voyage.AvailableSlots())
	}
}

func fullVoyageFixture(t *testing.T) *Service {
	t.Helper()
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-FULL",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      1,
		Status:        domain.VoyageScheduled,
	})
	return NewWithClock(store, func() time.Time { return now })
}

func submitRotterdam(svc *Service, key string) (*domain.Booking, error) {
	return svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: key,
		ShipperID:      "SHP-" + key,
		Cargo: domain.Cargo{
			Type: domain.CargoGeneral, ContainerType: domain.Container40GP,
			LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-FULL",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
}

// Callers classify the "no slot left" outcome with the exported sentinel so
// they can trigger the Suez re-routing instead of surfacing a generic failure.
func TestSubmitBookingSlotExhaustedWrapsSentinel(t *testing.T) {
	svc := fullVoyageFixture(t)

	if _, err := submitRotterdam(svc, "sentinel-first"); err != nil {
		t.Fatalf("unexpected error on the first booking: %v", err)
	}

	b, err := submitRotterdam(svc, "sentinel-second")
	if err == nil {
		t.Fatal("expected an error once the voyage is full")
	}
	if b == nil || b.Status != domain.StatusWaitlisted {
		t.Fatalf("expected a waitlisted booking, got %+v", b)
	}
	if !errors.Is(err, domain.ErrSlotNotAvailable) {
		t.Fatalf("errors.Is(err, domain.ErrSlotNotAvailable) must be true, got err=%v", err)
	}
}

// Every waitlisted submission must be classifiable, not only the first one.
func TestEveryWaitlistedSubmitReportsSlotNotAvailable(t *testing.T) {
	svc := fullVoyageFixture(t)

	if _, err := submitRotterdam(svc, "sentinel-batch-0"); err != nil {
		t.Fatalf("unexpected error on the first booking: %v", err)
	}
	for i := 1; i <= 3; i++ {
		_, err := submitRotterdam(svc, fmt.Sprintf("sentinel-batch-%d", i))
		if err == nil {
			t.Fatalf("submission %d: expected an error once the voyage is full", i)
		}
		if !errors.Is(err, domain.ErrSlotNotAvailable) {
			t.Fatalf("submission %d: errors.Is(err, domain.ErrSlotNotAvailable) must be true, got err=%v", i, err)
		}
	}
}
