package domain

import (
	"sync"
	"time"
)

// RouteType identifies the shipping route.
type RouteType string

const (
	RouteArctic RouteType = "arctic"
	RouteSuez   RouteType = "suez"
)

// VoyageStatus represents the operational state of a voyage.
type VoyageStatus string

const (
	VoyageScheduled VoyageStatus = "scheduled"
	VoyageDeparted  VoyageStatus = "departed"
	VoyageSuspended VoyageStatus = "suspended"
	VoyageArrived   VoyageStatus = "arrived"
	VoyageCancelled VoyageStatus = "cancelled"
)

// Voyage represents a single sailing of a vessel on a route.
type Voyage struct {
	ID            string       `json:"id"`
	VesselName    string       `json:"vessel_name"`
	Route         RouteType    `json:"route"`
	Origin        Port         `json:"origin"`
	Destination   Port         `json:"destination"`
	DepartureTime time.Time    `json:"departure_time"`
	ETADays       int          `json:"eta_days"`
	Capacity      int          `json:"capacity"`
	BookedSlots   int          `json:"booked_slots"`
	Status        VoyageStatus `json:"status"`
	SuspendedAt   *time.Time   `json:"suspended_at,omitempty"`
	FallbackDone  bool         `json:"fallback_done"`
	mu            sync.Mutex
}

// GetStatus returns the voyage status under lock.
func (v *Voyage) GetStatus() VoyageStatus {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.Status
}

// SetStatus updates the voyage status under lock.
func (v *Voyage) SetStatus(status VoyageStatus) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.Status = status
}

// AvailableSlots returns the number of unreserved container slots.
func (v *Voyage) AvailableSlots() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.Capacity - v.BookedSlots
}

// TryReserveSlot atomically reserves one slot if the voyage is scheduled
// and capacity remains. Returns true on success.
func (v *Voyage) TryReserveSlot() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.BookedSlots >= v.Capacity {
		return false
	}
	if v.Status != VoyageScheduled {
		return false
	}
	v.BookedSlots++
	return true
}

// ReleaseSlot atomically releases one previously reserved slot.
func (v *Voyage) ReleaseSlot() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.BookedSlots > 0 {
		v.BookedSlots--
	}
}

// Suspend marks the voyage as suspended and records the time.
func (v *Voyage) Suspend(now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.Status = VoyageSuspended
	v.SuspendedAt = &now
}

// IsArctic returns true if the voyage uses the Arctic route.
func (v *Voyage) IsArctic() bool {
	return v.Route == RouteArctic
}

// PromisedTransitDuration returns the promised maximum transit duration.
func (v *Voyage) PromisedTransitDuration() time.Duration {
	return time.Duration(v.ETADays) * 24 * time.Hour
}
