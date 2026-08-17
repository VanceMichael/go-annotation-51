package domain

import (
	"fmt"
	"sync"
	"time"
)

// BookingStatus represents the lifecycle state of a booking.
type BookingStatus string

const (
	StatusSubmitted      BookingStatus = "submitted"
	StatusVerified       BookingStatus = "verified"
	StatusSlotMatched    BookingStatus = "slot_matched"
	StatusDGDeclared     BookingStatus = "dg_declared"
	StatusCustomsCleared BookingStatus = "customs_cleared"
	StatusLoaded         BookingStatus = "loaded"
	StatusDeparted       BookingStatus = "departed"
	StatusDelivered      BookingStatus = "delivered"
	StatusCancelled      BookingStatus = "cancelled"
	StatusWaitlisted     BookingStatus = "waitlisted"
	StatusFallback       BookingStatus = "fallback"
	StatusOverdue        BookingStatus = "overdue"
)

// ScheduleRigidity indicates how strict the delivery deadline is.
type ScheduleRigidity string

const (
	RigidRigid    ScheduleRigidity = "rigid"
	RigidFlexible ScheduleRigidity = "flexible"
)

// PaymentProgress indicates the payment status of the booking.
type PaymentProgress string

const (
	PayPaid    PaymentProgress = "paid"
	PayPartial PaymentProgress = "partial"
	PayUnpaid  PaymentProgress = "unpaid"
)

// Notification records a message sent to the shipper.
type Notification struct {
	Type      string    `json:"type"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// Booking is the central aggregate for a shipping booking.
type Booking struct {
	ID               string           `json:"id"`
	IdempotencyKey   string           `json:"idempotency_key"`
	ShipperID        string           `json:"shipper_id"`
	ShipperName      string           `json:"shipper_name"`
	Cargo            Cargo            `json:"cargo"`
	OriginPort       Port             `json:"origin_port"`
	DestinationPort  Port             `json:"destination_port"`
	VoyageID         string           `json:"voyage_id"`
	Status           BookingStatus    `json:"status"`
	ScheduleRigidity ScheduleRigidity `json:"schedule_rigidity"`
	PaymentProgress  PaymentProgress  `json:"payment_progress"`
	SlotLockedAt     *time.Time       `json:"slot_locked_at,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
	DepartureTime    time.Time        `json:"departure_time"`
	DeliveredAt      *time.Time       `json:"delivered_at,omitempty"`
	DGPreDeclared    bool             `json:"dg_pre_declared"`
	Compensation     float64          `json:"compensation"`
	CancelPenalty    bool             `json:"cancel_penalty"`
	Notifications    []Notification   `json:"notifications"`
	mu               sync.Mutex
}

// validTransitions defines allowed state transitions for the booking lifecycle.
var validTransitions = map[BookingStatus][]BookingStatus{
	StatusSubmitted:      {StatusVerified, StatusFallback, StatusCancelled},
	StatusVerified:       {StatusSlotMatched, StatusWaitlisted, StatusFallback, StatusCancelled},
	StatusSlotMatched:    {StatusDGDeclared, StatusCustomsCleared, StatusFallback, StatusCancelled},
	StatusDGDeclared:     {StatusCustomsCleared, StatusFallback, StatusCancelled},
	StatusCustomsCleared: {StatusLoaded, StatusFallback, StatusCancelled},
	StatusLoaded:         {StatusDeparted, StatusFallback, StatusCancelled},
	StatusDeparted:       {StatusDelivered, StatusOverdue},
	StatusOverdue:        {StatusDelivered},
	StatusWaitlisted:     {StatusSlotMatched, StatusFallback, StatusCancelled},
	StatusFallback:       {StatusSlotMatched, StatusCancelled},
}

// CanTransitionTo checks whether a state transition is allowed.
func (b *Booking) CanTransitionTo(target BookingStatus) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	allowed, ok := validTransitions[b.Status]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == target {
			return true
		}
	}
	return false
}

// Transition moves the booking to a new state if valid.
func (b *Booking) Transition(target BookingStatus, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	allowed, ok := validTransitions[b.Status]
	if !ok {
		return fmt.Errorf("no transitions defined from status %s", b.Status)
	}
	for _, s := range allowed {
		if s == target {
			b.Status = target
			b.UpdatedAt = now
			return nil
		}
	}
	return fmt.Errorf("invalid transition from %s to %s", b.Status, target)
}

// LockSlot records the slot lock timestamp.
func (b *Booking) LockSlot(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.SlotLockedAt = &now
	b.UpdatedAt = now
}

// AddNotification appends a notification to the booking.
func (b *Booking) AddNotification(nType, message string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Notifications = append(b.Notifications, Notification{
		Type:      nType,
		Message:   message,
		Timestamp: now,
	})
	b.UpdatedAt = now
}

// MarkDelivered records the delivery timestamp.
func (b *Booking) MarkDelivered(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delivered := now
	b.DeliveredAt = &delivered
	b.UpdatedAt = now
}

// SetCompensation sets the compensation amount.
func (b *Booking) SetCompensation(amount float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Compensation = amount
}

// SetVoyage updates the assigned voyage and departure time.
func (b *Booking) SetVoyage(voyageID string, departure time.Time, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.VoyageID = voyageID
	b.DepartureTime = departure
	b.UpdatedAt = now
}

// SetDestinationPort updates the destination port.
func (b *Booking) SetDestinationPort(p Port, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.DestinationPort = p
	b.UpdatedAt = now
}
