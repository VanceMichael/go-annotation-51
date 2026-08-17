package scheduler

import (
	"context"
	"testing"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

func TestScheduler_ArcticFallbackNotification(t *testing.T) {
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-SCHED",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-SCHED",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(10 * 24 * time.Hour),
		ETADays:       35,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})

	clock := now
	svc := booking.NewWithClock(store, func() time.Time { return clock })

	b, err := svc.SubmitBooking(context.Background(), booking.SubmitRequest{
		IdempotencyKey:      "sched-001",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-SCHED",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	voyage, _ := store.GetVoyage("ARC-SCHED")
	voyage.Suspend(clock)
	store.SaveVoyage(voyage)

	sched := New(svc, store, 1*time.Second)
	sched.RunOnce(context.Background())

	updated, _ := store.GetBooking(b.ID)
	if updated.VoyageID != "SUEZ-SCHED" {
		t.Fatalf("expected SUEZ-SCHED, got %s", updated.VoyageID)
	}

	foundFallback := false
	for _, n := range updated.Notifications {
		if n.Type == "fallback" {
			foundFallback = true
		}
	}
	if !foundFallback {
		t.Fatal("expected fallback notification")
	}

	v, _ := store.GetVoyage("ARC-SCHED")
	if !v.FallbackDone {
		t.Fatal("expected fallback to be marked done")
	}
}

func TestScheduler_OverdueCompensation(t *testing.T) {
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-LATE-S",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})

	b := &domain.Booking{
		ID:            "BKG-LATE-S",
		VoyageID:      "ARC-LATE-S",
		Status:        domain.StatusDeparted,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		Cargo:         domain.Cargo{Value: 100000, Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, PickupWarehouse: "WH"},
		CreatedAt:     now.Add(-30 * 24 * time.Hour),
		UpdatedAt:     now,
	}
	store.SaveBooking(b)

	svc := booking.NewWithClock(store, func() time.Time { return now })
	sched := New(svc, store, 1*time.Second)
	sched.RunOnce(context.Background())

	updated, _ := store.GetBooking("BKG-LATE-S")
	if updated.Status != domain.StatusOverdue {
		t.Fatalf("expected status overdue, got %s", updated.Status)
	}
	if updated.Compensation <= 0 {
		t.Fatal("expected positive compensation")
	}
}

func TestScheduler_FallbackWithin4Hours(t *testing.T) {
	now := time.Now()
	store := storage.New()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-4H",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-4H",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(10 * 24 * time.Hour),
		ETADays:       35,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})

	clock := now
	svc := booking.NewWithClock(store, func() time.Time { return clock })

	b, err := svc.SubmitBooking(context.Background(), booking.SubmitRequest{
		IdempotencyKey:      "sched-4h",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-4H",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	suspendTime := clock
	voyage, _ := store.GetVoyage("ARC-4H")
	voyage.Suspend(suspendTime)
	store.SaveVoyage(voyage)

	clock = suspendTime.Add(3 * time.Hour)

	sched := New(svc, store, 1*time.Second)
	sched.RunOnce(context.Background())

	updated, _ := store.GetBooking(b.ID)
	if updated.VoyageID != "SUEZ-4H" {
		t.Fatalf("expected SUEZ-4H, got %s", updated.VoyageID)
	}

	v, _ := store.GetVoyage("ARC-4H")
	if v.SuspendedAt == nil {
		t.Fatal("expected suspended at to be set")
	}
	if !domain.FallbackWithinDeadline(*v.SuspendedAt, clock) {
		t.Fatal("expected fallback to be within 4-hour deadline")
	}
}
