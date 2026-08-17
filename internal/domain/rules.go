package domain

import (
	"math"
	"time"
)

// ArcticMaxTransitDays is the promised maximum transit time for Arctic routes (Rule 2).
const ArcticMaxTransitDays = 20

// CancellationNoticePeriod is the minimum notice for penalty-free cancellation (Rule 4).
const CancellationNoticePeriod = 72 * time.Hour

// FallbackDeadline is the maximum time to process Arctic-to-Suez fallback.
const FallbackDeadline = 4 * time.Hour

// SlotScore calculates the priority score for slot allocation (Rule 3).
// Higher score means higher priority. Temperature-sensitive cargo gets
// a large bonus to ensure priority locking (Rule 1).
func SlotScore(b *Booking) float64 {
	score := 0.0

	// Temperature-sensitive cargo priority (Rule 1)
	if b.Cargo.IsTemperatureSensitiveCargo() {
		score += 10000
	}

	// Cargo value factor: 1 point per $1000, capped at 100
	valueScore := math.Min(b.Cargo.Value/1000, 100)
	score += valueScore

	// Schedule rigidity factor
	if b.ScheduleRigidity == RigidRigid {
		score += 50
	}

	// Payment progress factor
	switch b.PaymentProgress {
	case PayPaid:
		score += 30
	case PayPartial:
		score += 15
	}

	return score
}

// CanCancelWithoutPenalty checks Rule 4: cancellation must be at least
// 72 hours before departure for a full refund.
func CanCancelWithoutPenalty(departureTime, now time.Time) bool {
	return departureTime.Sub(now) >= CancellationNoticePeriod
}

// CalculateCompensation computes the compensation for overdue Arctic delivery (Rule 2).
// Compensation is 5% of cargo value per overdue day, capped at 50%.
func CalculateCompensation(b *Booking, deliveredAt time.Time) float64 {
	if b.DepartureTime.IsZero() {
		return 0
	}
	transitDuration := deliveredAt.Sub(b.DepartureTime)
	transitDays := transitDuration.Hours() / 24
	if transitDays <= float64(ArcticMaxTransitDays) {
		return 0
	}
	overdueDays := transitDays - float64(ArcticMaxTransitDays)
	comp := b.Cargo.Value * 0.05 * overdueDays
	maxComp := b.Cargo.Value * 0.5
	return math.Min(comp, maxComp)
}

// RequiresDGPreDeclaration checks Rule 5: lithium battery and hazardous
// cargo must complete destination-port DG pre-declaration before loading.
func RequiresDGPreDeclaration(c Cargo) bool {
	return c.RequiresDGPreDeclaration()
}

// ValidateTemperatureSensitiveLoad enforces Rule 1: temperature-sensitive
// cargo must be full-container-load (FCL), not LCL.
func ValidateTemperatureSensitiveLoad(c Cargo) error {
	if c.IsTemperatureSensitiveCargo() && c.LoadType != LoadFCL {
		return ErrTemperatureSensitiveRequiresFCL
	}
	return nil
}

// FallbackWithinDeadline checks whether the fallback was processed within
// the 4-hour deadline after suspension.
func FallbackWithinDeadline(suspendedAt, fallbackCompletedAt time.Time) bool {
	return fallbackCompletedAt.Sub(suspendedAt) <= FallbackDeadline
}
