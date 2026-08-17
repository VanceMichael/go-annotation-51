package booking

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

func newTestService(t *testing.T) (*Service, *storage.Store, *time.Time) {
	t.Helper()
	now := time.Now()
	clock := &now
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

	svc := NewWithClock(store, func() time.Time { return *clock })
	return svc, store, clock
}

func TestSubmitBooking_NormalPath(t *testing.T) {
	svc, store, _ := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: "idem-001",
		ShipperID:      "SHP-001",
		ShipperName:    "Test Shipper",
		Cargo: domain.Cargo{
			Type:            domain.CargoGeneral,
			ContainerType:   domain.Container40GP,
			LoadType:        domain.LoadFCL,
			Value:           50000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if b.Status != domain.StatusLoaded {
		t.Fatalf("expected status loaded, got %s", b.Status)
	}
	if b.SlotLockedAt == nil {
		t.Fatal("expected slot lock timestamp")
	}

	voyage, _ := store.GetVoyage("ARC-001")
	if voyage.BookedSlots != 1 {
		t.Fatalf("expected 1 booked slot, got %d", voyage.BookedSlots)
	}
}

func TestSubmitBooking_Idempotency(t *testing.T) {
	svc, _, _ := newTestService(t)

	req := SubmitRequest{
		IdempotencyKey: "idem-002",
		ShipperID:      "SHP-002",
		Cargo: domain.Cargo{
			Type:            domain.CargoGeneral,
			ContainerType:   domain.Container40GP,
			LoadType:        domain.LoadFCL,
			Value:           50000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	}

	b1, err := svc.SubmitBooking(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	b2, err := svc.SubmitBooking(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error on duplicate: %v", err)
	}

	if b1.ID != b2.ID {
		t.Fatalf("idempotency violated: %s != %s", b1.ID, b2.ID)
	}
}

func TestSubmitBooking_TemperatureSensitiveRejectLCL(t *testing.T) {
	svc, _, _ := newTestService(t)

	_, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: "idem-003",
		Cargo: domain.Cargo{
			Type:            domain.CargoEnergyStorage,
			ContainerType:   domain.Container40HQ,
			LoadType:        domain.LoadLCL,
			Value:           100000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
	})
	if err == nil {
		t.Fatal("expected error for LCL temperature-sensitive cargo")
	}
}

func TestSubmitBooking_VerificationFailure_InvalidPort(t *testing.T) {
	svc, _, _ := newTestService(t)

	_, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: "idem-004",
		Cargo: domain.Cargo{
			Type:            domain.CargoGeneral,
			ContainerType:   domain.Container40GP,
			LoadType:        domain.LoadFCL,
			Value:           50000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "INVALID",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
	})
	if err == nil {
		t.Fatal("expected error for invalid port")
	}
}

func TestSubmitBooking_VerificationFailure_DestPortMismatch(t *testing.T) {
	svc, _, _ := newTestService(t)

	_, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: "idem-005",
		Cargo: domain.Cargo{
			Type:            domain.CargoGeneral,
			ContainerType:   domain.Container40GP,
			LoadType:        domain.LoadFCL,
			Value:           50000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "DEHAM",
		VoyageID:            "ARC-001",
	})
	if err == nil {
		t.Fatal("expected error for destination port mismatch")
	}
}

func TestSlotMatching_ConcurrentContention(t *testing.T) {
	store := storage.New()
	now := time.Now()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-TEST",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      1,
		Status:        domain.VoyageScheduled,
	})

	svc := NewWithClock(store, func() time.Time { return now })

	var wg sync.WaitGroup
	var success, fail int
	var mu sync.Mutex

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
				IdempotencyKey: fmt.Sprintf("idem-cont-%d", idx),
				ShipperID:      fmt.Sprintf("SHP-%d", idx),
				Cargo: domain.Cargo{
					Type:            domain.CargoGeneral,
					ContainerType:   domain.Container40GP,
					LoadType:        domain.LoadFCL,
					Value:           float64(50000 + idx*10000),
					PickupWarehouse: "WH-Ningbo-01",
				},
				OriginPortCode:      "CNNBO",
				DestinationPortCode: "NLRTM",
				VoyageID:            "ARC-TEST",
				ScheduleRigidity:    domain.RigidRigid,
				PaymentProgress:     domain.PayPaid,
			})
			mu.Lock()
			if err == nil && b.Status == domain.StatusLoaded {
				success++
			} else {
				fail++
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if success != 1 {
		t.Fatalf("expected exactly 1 successful booking, got %d", success)
	}
	if fail != 4 {
		t.Fatalf("expected 4 failures (waitlisted), got %d", fail)
	}

	wl := store.GetWaitlist()
	if len(wl) != 4 {
		t.Fatalf("expected 4 waitlisted bookings, got %d", len(wl))
	}
}

func TestAllocateSlots_WeightedPriority(t *testing.T) {
	store := storage.New()
	now := time.Now()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-W",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      2,
		Status:        domain.VoyageScheduled,
	})
	svc := NewWithClock(store, func() time.Time { return now })

	depTime := now.Add(7 * 24 * time.Hour)
	bookings := []*domain.Booking{
		{
			ID: "B-LOW", Cargo: domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 10000, PickupWarehouse: "WH"},
			VoyageID: "ARC-W", Status: domain.StatusVerified, ScheduleRigidity: domain.RigidFlexible, PaymentProgress: domain.PayUnpaid,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam, DepartureTime: depTime,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "B-HIGH", Cargo: domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 100000, PickupWarehouse: "WH"},
			VoyageID: "ARC-W", Status: domain.StatusVerified, ScheduleRigidity: domain.RigidRigid, PaymentProgress: domain.PayPaid,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam, DepartureTime: depTime,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "B-MID", Cargo: domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH"},
			VoyageID: "ARC-W", Status: domain.StatusVerified, ScheduleRigidity: domain.RigidRigid, PaymentProgress: domain.PayPartial,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam, DepartureTime: depTime,
			CreatedAt: now, UpdatedAt: now,
		},
	}

	for _, b := range bookings {
		store.SaveBooking(b)
	}

	allocated, waitlisted := svc.AllocateSlots(context.Background(), bookings)
	if len(allocated) != 2 {
		t.Fatalf("expected 2 allocated, got %d", len(allocated))
	}
	if len(waitlisted) != 1 {
		t.Fatalf("expected 1 waitlisted, got %d", len(waitlisted))
	}
	if allocated[0].ID != "B-HIGH" {
		t.Fatalf("expected B-HIGH first, got %s", allocated[0].ID)
	}
	if waitlisted[0].ID != "B-LOW" {
		t.Fatalf("expected B-LOW waitlisted, got %s", waitlisted[0].ID)
	}
}

func TestAllocateSlots_TemperatureSensitivePriority(t *testing.T) {
	store := storage.New()
	now := time.Now()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-TS",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      1,
		Status:        domain.VoyageScheduled,
	})
	svc := NewWithClock(store, func() time.Time { return now })

	depTime := now.Add(7 * 24 * time.Hour)
	bookings := []*domain.Booking{
		{
			ID: "B-GEN", Cargo: domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 200000, PickupWarehouse: "WH"},
			VoyageID: "ARC-TS", Status: domain.StatusVerified, ScheduleRigidity: domain.RigidRigid, PaymentProgress: domain.PayPaid,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam, DepartureTime: depTime,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "B-BAT", Cargo: domain.Cargo{Type: domain.CargoPowerBattery, ContainerType: domain.Container40HQ, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH"},
			VoyageID: "ARC-TS", Status: domain.StatusVerified, ScheduleRigidity: domain.RigidFlexible, PaymentProgress: domain.PayUnpaid,
			OriginPort: domain.PortNingboZhoushan, DestinationPort: domain.PortRotterdam, DepartureTime: depTime,
			CreatedAt: now, UpdatedAt: now,
		},
	}

	for _, b := range bookings {
		store.SaveBooking(b)
	}

	allocated, waitlisted := svc.AllocateSlots(context.Background(), bookings)
	if len(allocated) != 1 {
		t.Fatalf("expected 1 allocated, got %d", len(allocated))
	}
	if allocated[0].ID != "B-BAT" {
		t.Fatalf("expected B-BAT (temperature-sensitive) to get priority, got %s", allocated[0].ID)
	}
	if waitlisted[0].ID != "B-GEN" {
		t.Fatalf("expected B-GEN to be waitlisted, got %s", waitlisted[0].ID)
	}
}

func TestCancelBooking_Within72h_NoRefund(t *testing.T) {
	svc, store, clock := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey:      "idem-cancel1",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	departure := b.DepartureTime
	*clock = departure.Add(-24 * time.Hour)

	cancelled, err := svc.CancelBooking(context.Background(), b.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cancelled.CancelPenalty {
		t.Fatal("expected cancel penalty for cancellation within 72 hours")
	}
	if cancelled.Status != domain.StatusCancelled {
		t.Fatalf("expected status cancelled, got %s", cancelled.Status)
	}

	voyage, _ := store.GetVoyage("ARC-001")
	if voyage.BookedSlots != 0 {
		t.Fatalf("expected 0 booked slots after cancellation, got %d", voyage.BookedSlots)
	}
}

func TestCancelBooking_Before72h_Refund(t *testing.T) {
	svc, store, _ := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey:      "idem-cancel2",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cancelled, err := svc.CancelBooking(context.Background(), b.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cancelled.CancelPenalty {
		t.Fatal("expected no cancel penalty for cancellation before 72 hours")
	}

	voyage, _ := store.GetVoyage("ARC-001")
	if voyage.BookedSlots != 0 {
		t.Fatalf("expected 0 booked slots after cancellation, got %d", voyage.BookedSlots)
	}
}

func TestDGDeclaration_LithiumBatteryRequired(t *testing.T) {
	svc, _, _ := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey: "idem-dg",
		Cargo: domain.Cargo{
			Type:            domain.CargoLithiumBattery,
			ContainerType:   domain.Container40GP,
			LoadType:        domain.LoadFCL,
			Value:           80000,
			PickupWarehouse: "WH-Ningbo-01",
		},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !b.DGPreDeclared {
		t.Fatal("expected DG pre-declaration for lithium battery cargo")
	}
	if b.Status != domain.StatusLoaded {
		t.Fatalf("expected status loaded, got %s", b.Status)
	}

	foundDG := false
	for _, n := range b.Notifications {
		if n.Type == "dg_declared" {
			foundDG = true
		}
	}
	if !foundDG {
		t.Fatal("expected DG declared notification")
	}
}

func TestArcticFallback_ToSuez(t *testing.T) {
	svc, store, _ := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey:      "idem-fallback",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	originalVoyage := b.VoyageID

	reassigned, err := svc.FallbackToSuez(context.Background(), "ARC-001")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(reassigned) != 1 {
		t.Fatalf("expected 1 reassigned booking, got %d", len(reassigned))
	}

	updated, _ := store.GetBooking(b.ID)
	if updated.VoyageID == originalVoyage {
		t.Fatal("expected voyage to be changed from Arctic to Suez")
	}
	if updated.VoyageID != "SUEZ-001" {
		t.Fatalf("expected SUEZ-001, got %s", updated.VoyageID)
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
}

func TestCheckOverdueDeliveries_Compensation(t *testing.T) {
	store := storage.New()
	now := time.Now()
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-LATE",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      5,
		Status:        domain.VoyageScheduled,
	})

	b := &domain.Booking{
		ID:            "BKG-LATE",
		VoyageID:      "ARC-LATE",
		Status:        domain.StatusDeparted,
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		Cargo:         domain.Cargo{Value: 100000, Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, PickupWarehouse: "WH"},
		CreatedAt:     now.Add(-30 * 24 * time.Hour),
		UpdatedAt:     now,
	}
	store.SaveBooking(b)

	svc := NewWithClock(store, func() time.Time { return now })
	overdue := svc.CheckOverdueDeliveries()
	if len(overdue) != 1 {
		t.Fatalf("expected 1 overdue booking, got %d", len(overdue))
	}
	if overdue[0].Compensation <= 0 {
		t.Fatal("expected positive compensation")
	}
	if overdue[0].Status != domain.StatusOverdue {
		t.Fatalf("expected status overdue, got %s", overdue[0].Status)
	}

	expected := 100000 * 0.05 * 5
	if overdue[0].Compensation != expected {
		t.Fatalf("expected compensation %.2f, got %.2f", expected, overdue[0].Compensation)
	}
}

func TestChangePort_Before72h(t *testing.T) {
	svc, _, _ := newTestService(t)

	b, err := svc.SubmitBooking(context.Background(), SubmitRequest{
		IdempotencyKey:      "idem-chport",
		Cargo:               domain.Cargo{Type: domain.CargoGeneral, ContainerType: domain.Container40GP, LoadType: domain.LoadFCL, Value: 50000, PickupWarehouse: "WH-Ningbo-01"},
		OriginPortCode:      "CNNBO",
		DestinationPortCode: "NLRTM",
		VoyageID:            "ARC-001",
		ScheduleRigidity:    domain.RigidRigid,
		PaymentProgress:     domain.PayPaid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	changed, err := svc.ChangePort(context.Background(), b.ID, "DEHAM")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if changed.DestinationPort.Code != "DEHAM" {
		t.Fatalf("expected destination DEHAM, got %s", changed.DestinationPort.Code)
	}
	if changed.CancelPenalty {
		t.Fatal("expected no penalty for port change before 72 hours")
	}
}
