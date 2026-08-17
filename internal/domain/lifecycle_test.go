package domain

import (
	"testing"
	"time"
)

// An overdue Arctic booking still has to be closable as delivered once the
// container actually arrives (state flow: departed -> overdue -> delivered).
func TestOverdueBookingCanTransitionToDelivered(t *testing.T) {
	now := time.Now()
	b := &Booking{ID: "BKG-OVD-1", Status: StatusOverdue, CreatedAt: now, UpdatedAt: now}

	if !b.CanTransitionTo(StatusDelivered) {
		t.Fatal("expected an overdue booking to allow the delivered transition")
	}
	if err := b.Transition(StatusDelivered, now); err != nil {
		t.Fatalf("unexpected transition error: %v", err)
	}
	if b.Status != StatusDelivered {
		t.Fatalf("expected status %s, got %s", StatusDelivered, b.Status)
	}
}

// The departed booking may go either to delivered or to overdue, and from
// overdue the only remaining outcome is delivered.
func TestDepartedAndOverdueReachDelivered(t *testing.T) {
	now := time.Now()

	direct := &Booking{ID: "BKG-OVD-2", Status: StatusDeparted, CreatedAt: now, UpdatedAt: now}
	if err := direct.Transition(StatusDelivered, now); err != nil {
		t.Fatalf("departed -> delivered must be allowed: %v", err)
	}

	late := &Booking{ID: "BKG-OVD-3", Status: StatusDeparted, CreatedAt: now, UpdatedAt: now}
	if err := late.Transition(StatusOverdue, now); err != nil {
		t.Fatalf("departed -> overdue must be allowed: %v", err)
	}
	if err := late.Transition(StatusDelivered, now); err != nil {
		t.Fatalf("overdue -> delivered must be allowed: %v", err)
	}
	if late.Status != StatusDelivered {
		t.Fatalf("expected status %s, got %s", StatusDelivered, late.Status)
	}
}

// Rule 2: 5% of cargo value per overdue day, capped at 50% of cargo value.
func TestCalculateCompensationCappedAtHalfCargoValue(t *testing.T) {
	now := time.Now()
	b := &Booking{
		ID:            "BKG-CAP-1",
		DepartureTime: now.Add(-40 * 24 * time.Hour),
		Cargo:         Cargo{Type: CargoGeneral, ContainerType: Container40GP, LoadType: LoadFCL, Value: 100000},
	}

	got := CalculateCompensation(b, now)
	want := 50000.0
	if got != want {
		t.Fatalf("40-day Arctic transit on a $100000 cargo: expected compensation %.2f, got %.2f", want, got)
	}
}

// The cap must hold for every delay beyond the point where 5% per day would
// exceed half of the cargo value, and must never exceed the cargo value.
func TestCalculateCompensationNeverExceedsCap(t *testing.T) {
	now := time.Now()
	for _, transitDays := range []int{30, 35, 45, 60, 120} {
		b := &Booking{
			ID:            "BKG-CAP-2",
			DepartureTime: now.Add(-time.Duration(transitDays) * 24 * time.Hour),
			Cargo:         Cargo{Type: CargoGeneral, ContainerType: Container40GP, LoadType: LoadFCL, Value: 200000},
		}
		got := CalculateCompensation(b, now)
		if got > b.Cargo.Value*0.5 {
			t.Fatalf("transit %d days: compensation %.2f exceeds the 50%% cap %.2f", transitDays, got, b.Cargo.Value*0.5)
		}
	}
}

// Below the cap the compensation stays strictly proportional to the delay.
func TestCalculateCompensationProportionalBelowCap(t *testing.T) {
	now := time.Now()
	b := &Booking{
		ID:            "BKG-CAP-3",
		DepartureTime: now.Add(-25 * 24 * time.Hour),
		Cargo:         Cargo{Type: CargoGeneral, ContainerType: Container40GP, LoadType: LoadFCL, Value: 100000},
	}
	got := CalculateCompensation(b, now)
	want := 100000 * 0.05 * 5
	if got != want {
		t.Fatalf("25-day Arctic transit: expected compensation %.2f, got %.2f", want, got)
	}
}
