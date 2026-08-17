package booking

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

// Service orchestrates the booking lifecycle: parallel verification of
// pickup warehouse, schedule, destination port and container type, followed
// by the sequential slot-matching, DG-declaration, customs and delivery
// workflows. It also handles concurrent slot contention, cancellation,
// and Arctic-to-Suez fallback.
type Service struct {
	store     *storage.Store
	idCounter int64
	idMu      sync.Mutex
	now       func() time.Time
}

// New creates a booking Service using the system clock.
func New(store *storage.Store) *Service {
	return &Service{store: store, now: time.Now}
}

// NewWithClock creates a Service with a custom clock for testing.
func NewWithClock(store *storage.Store, clock func() time.Time) *Service {
	return &Service{store: store, now: clock}
}

// nextID generates a unique booking ID.
func (s *Service) nextID() string {
	s.idMu.Lock()
	defer s.idMu.Unlock()
	s.idCounter++
	return fmt.Sprintf("BKG-%06d", s.idCounter)
}

// SubmitRequest contains the data needed to submit a booking.
type SubmitRequest struct {
	IdempotencyKey      string
	ShipperID           string
	ShipperName         string
	Cargo               domain.Cargo
	OriginPortCode      string
	DestinationPortCode string
	VoyageID            string
	ScheduleRigidity    domain.ScheduleRigidity
	PaymentProgress     domain.PaymentProgress
}

// SubmitBooking creates a booking, runs parallel verification, and initiates
// the sequential workflow (slot matching, DG declaration, customs, loading).
// Returns the booking (which may be waitlisted on slot exhaustion) and any
// error that prevented full processing.
func (s *Service) SubmitBooking(ctx context.Context, req SubmitRequest) (*domain.Booking, error) {
	// Idempotency: return existing booking if the key was seen before.
	if existing, ok := s.store.GetBookingByIdempotencyKey(req.IdempotencyKey); ok {
		return existing, nil
	}

	// Validate ports.
	originPort, ok := domain.GetPort(req.OriginPortCode)
	if !ok {
		return nil, domain.ErrInvalidPort
	}
	destPort, ok := domain.GetPort(req.DestinationPortCode)
	if !ok {
		return nil, domain.ErrInvalidPort
	}

	// Rule 1: temperature-sensitive cargo must be FCL.
	if err := domain.ValidateTemperatureSensitiveLoad(req.Cargo); err != nil {
		return nil, err
	}

	// Look up the requested voyage.
	voyage, ok := s.store.GetVoyage(req.VoyageID)
	if !ok {
		return nil, domain.ErrVoyageNotFound
	}

	now := s.now()
	booking := &domain.Booking{
		ID:               s.nextID(),
		IdempotencyKey:   req.IdempotencyKey,
		ShipperID:        req.ShipperID,
		ShipperName:      req.ShipperName,
		Cargo:            req.Cargo,
		OriginPort:       originPort,
		DestinationPort:  destPort,
		VoyageID:         req.VoyageID,
		Status:           domain.StatusSubmitted,
		ScheduleRigidity: req.ScheduleRigidity,
		PaymentProgress:  req.PaymentProgress,
		CreatedAt:        now,
		UpdatedAt:        now,
		DepartureTime:    voyage.DepartureTime,
	}

	// Persist (idempotent).
	saved, created := s.store.SaveBooking(booking)
	if !created {
		return saved, nil
	}

	// Parallel verification of the four dimensions.
	if err := s.verify(ctx, saved, voyage); err != nil {
		saved.Transition(domain.StatusCancelled, s.now())
		s.store.UpdateBooking(saved)
		return saved, err
	}

	saved.Transition(domain.StatusVerified, s.now())
	s.store.UpdateBooking(saved)

	// Sequential workflow.
	if err := s.processWorkflow(ctx, saved, voyage); err != nil {
		return saved, err
	}

	return saved, nil
}

// verify runs the four verification checks in parallel and returns the first
// error encountered (if any).
func (s *Service) verify(ctx context.Context, b *domain.Booking, voyage *domain.Voyage) error {
	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	wg.Add(4)
	go func() {
		defer wg.Done()
		errCh <- s.verifyPickupWarehouse(ctx, b)
	}()
	go func() {
		defer wg.Done()
		errCh <- s.verifySchedule(ctx, b, voyage)
	}()
	go func() {
		defer wg.Done()
		errCh <- s.verifyDestinationPort(ctx, b, voyage)
	}()
	go func() {
		defer wg.Done()
		errCh <- s.verifyContainerType(ctx, b)
	}()

	wg.Wait()
	close(errCh)

	var firstErr error
	for err := range errCh {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Service) verifyPickupWarehouse(ctx context.Context, b *domain.Booking) error {
	if b.Cargo.PickupWarehouse == "" {
		return fmt.Errorf("pickup warehouse is required")
	}
	if b.OriginPort.Code != domain.PortNingboZhoushan.Code {
		return fmt.Errorf("pickup warehouse must serve origin port %s", b.OriginPort.Code)
	}
	return nil
}

func (s *Service) verifySchedule(ctx context.Context, b *domain.Booking, voyage *domain.Voyage) error {
	if voyage.GetStatus() != domain.VoyageScheduled {
		return fmt.Errorf("voyage %s is not scheduled (status: %s)", voyage.ID, voyage.GetStatus())
	}
	if voyage.DepartureTime.Before(s.now()) {
		return fmt.Errorf("voyage %s has already departed", voyage.ID)
	}
	return nil
}

func (s *Service) verifyDestinationPort(ctx context.Context, b *domain.Booking, voyage *domain.Voyage) error {
	if b.DestinationPort.Code != voyage.Destination.Code {
		return fmt.Errorf("destination port %s not served by voyage (serves %s)", b.DestinationPort.Code, voyage.Destination.Code)
	}
	return nil
}

func (s *Service) verifyContainerType(ctx context.Context, b *domain.Booking) error {
	switch b.Cargo.ContainerType {
	case domain.Container20GP, domain.Container40GP, domain.Container40HQ:
		return nil
	default:
		return fmt.Errorf("invalid container type: %s", b.Cargo.ContainerType)
	}
}

// processWorkflow executes the four sequential workflows:
// slot matching -> DG declaration -> customs -> loading.
func (s *Service) processWorkflow(ctx context.Context, b *domain.Booking, voyage *domain.Voyage) error {
	if err := s.matchSlot(ctx, b, voyage); err != nil {
		return err
	}
	if err := s.declareDangerousGoods(ctx, b); err != nil {
		return err
	}
	if err := s.clearCustoms(ctx, b); err != nil {
		return err
	}
	if err := s.loadCargo(ctx, b); err != nil {
		return err
	}
	return nil
}

// matchSlot attempts to reserve a container slot on the voyage.
// If no slot is available, the booking enters the waitlist.
func (s *Service) matchSlot(ctx context.Context, b *domain.Booking, voyage *domain.Voyage) error {
	now := s.now()

	if !voyage.TryReserveSlot() {
		b.Transition(domain.StatusWaitlisted, now)
		s.store.AddToWaitlist(b)
		b.AddNotification("waitlist", "No slots available, added to waitlist. Suez reassignment available.", now)
		s.store.UpdateBooking(b)
		return fmt.Errorf("no slots available, booking waitlisted: %w", domain.ErrSlotNotAvailable)
	}

	b.LockSlot(now)
	b.Transition(domain.StatusSlotMatched, now)
	s.store.UpdateBooking(b)
	return nil
}

// declareDangerousGoods handles DG pre-declaration (Rule 5).
// Non-hazardous cargo skips this step.
func (s *Service) declareDangerousGoods(ctx context.Context, b *domain.Booking) error {
	now := s.now()
	if !domain.RequiresDGPreDeclaration(b.Cargo) {
		return nil
	}
	b.DGPreDeclared = true
	b.Transition(domain.StatusDGDeclared, now)
	b.AddNotification("dg_declared", "Dangerous goods pre-declaration completed at destination port.", now)
	s.store.UpdateBooking(b)
	return nil
}

// clearCustoms handles port consolidation and customs clearance.
func (s *Service) clearCustoms(ctx context.Context, b *domain.Booking) error {
	now := s.now()
	b.Transition(domain.StatusCustomsCleared, now)
	b.AddNotification("customs", "Port consolidation and customs clearance completed.", now)
	s.store.UpdateBooking(b)
	return nil
}

// loadCargo handles vessel loading. Enforces Rule 5: lithium battery and
// hazardous cargo must have DG pre-declaration before loading.
func (s *Service) loadCargo(ctx context.Context, b *domain.Booking) error {
	now := s.now()
	if domain.RequiresDGPreDeclaration(b.Cargo) && !b.DGPreDeclared {
		return domain.ErrDGPreDeclarationRequired
	}
	b.Transition(domain.StatusLoaded, now)
	b.AddNotification("loaded", "Cargo loaded onto vessel.", now)
	s.store.UpdateBooking(b)
	return nil
}

// CancelBooking processes a cancellation request (Rule 4).
// If cancellation is within 72 hours of departure, a penalty is applied.
// Released slots are offered to waitlisted bookings.
func (s *Service) CancelBooking(ctx context.Context, bookingID string) (*domain.Booking, error) {
	b, ok := s.store.GetBooking(bookingID)
	if !ok {
		return nil, domain.ErrBookingNotFound
	}

	now := s.now()

	if !domain.CanCancelWithoutPenalty(b.DepartureTime, now) {
		b.CancelPenalty = true
		b.AddNotification("cancel_penalty", "Cancellation within 72 hours of departure. Slot fee non-refundable.", now)
	}

	// Release the slot if one was held.
	switch b.Status {
	case domain.StatusSlotMatched, domain.StatusDGDeclared,
		domain.StatusCustomsCleared, domain.StatusLoaded:
		if voyage, ok := s.store.GetVoyage(b.VoyageID); ok {
			voyage.ReleaseSlot()
		}
	}

	b.Transition(domain.StatusCancelled, now)
	s.store.UpdateBooking(b)

	s.processWaitlist()
	return b, nil
}

// ChangePort processes a destination port change (Rule 4).
// If the change is within 72 hours of departure, a penalty is applied.
func (s *Service) ChangePort(ctx context.Context, bookingID string, newPortCode string) (*domain.Booking, error) {
	b, ok := s.store.GetBooking(bookingID)
	if !ok {
		return nil, domain.ErrBookingNotFound
	}
	newPort, ok := domain.GetPort(newPortCode)
	if !ok {
		return nil, domain.ErrInvalidPort
	}

	now := s.now()
	if !domain.CanCancelWithoutPenalty(b.DepartureTime, now) {
		b.CancelPenalty = true
		b.AddNotification("change_port_penalty", "Port change within 72 hours of departure. Slot fee non-refundable.", now)
	}

	b.SetDestinationPort(newPort, now)
	b.AddNotification("change_port", fmt.Sprintf("Destination port changed to %s.", newPort.Name), now)
	s.store.UpdateBooking(b)
	return b, nil
}

// AllocateSlots batch-allocates slots for multiple competing bookings using
// weighted scoring (Rule 3). Temperature-sensitive cargo gets priority
// (Rule 1). Slot lock timestamp serves as tiebreaker for equal scores.
// Losers enter the waitlist and can be reassigned to the Suez route.
func (s *Service) AllocateSlots(ctx context.Context, bookings []*domain.Booking) (allocated, waitlisted []*domain.Booking) {
	now := s.now()

	sorted := make([]*domain.Booking, len(bookings))
	copy(sorted, bookings)
	sort.SliceStable(sorted, func(i, j int) bool {
		si := domain.SlotScore(sorted[i])
		sj := domain.SlotScore(sorted[j])
		if si != sj {
			return si > sj
		}
		// Timestamp tiebreaker: earlier lock wins.
		if sorted[i].SlotLockedAt != nil && sorted[j].SlotLockedAt != nil {
			return sorted[i].SlotLockedAt.Before(*sorted[j].SlotLockedAt)
		}
		return false
	})

	for _, b := range sorted {
		voyage, ok := s.store.GetVoyage(b.VoyageID)
		if !ok {
			b.Transition(domain.StatusWaitlisted, now)
			s.store.AddToWaitlist(b)
			b.AddNotification("waitlist", "Voyage not found, added to waitlist.", now)
			s.store.UpdateBooking(b)
			waitlisted = append(waitlisted, b)
			continue
		}
		if voyage.TryReserveSlot() {
			b.LockSlot(now)
			b.Transition(domain.StatusSlotMatched, now)
			s.store.UpdateBooking(b)
			allocated = append(allocated, b)
		} else {
			b.Transition(domain.StatusWaitlisted, now)
			s.store.AddToWaitlist(b)
			b.AddNotification("waitlist", "No slots available, added to waitlist. Suez reassignment available.", now)
			s.store.UpdateBooking(b)
			waitlisted = append(waitlisted, b)
		}
	}
	return allocated, waitlisted
}

// FallbackToSuez reassigns bookings from a suspended Arctic voyage to a
// Suez route voyage, recalculates delivery times, and notifies shippers.
// This must complete within 4 hours of suspension (Rule: fallback deadline).
func (s *Service) FallbackToSuez(ctx context.Context, arcticVoyageID string) ([]*domain.Booking, error) {
	voyage, ok := s.store.GetVoyage(arcticVoyageID)
	if !ok {
		return nil, domain.ErrVoyageNotFound
	}

	now := s.now()
	bookings := s.store.ListBookingsByVoyage(arcticVoyageID)
	var reassigned []*domain.Booking

	for _, b := range bookings {
		if b.Status == domain.StatusCancelled || b.Status == domain.StatusDelivered {
			continue
		}

		// Remove from waitlist if present.
		if b.Status == domain.StatusWaitlisted {
			s.store.RemoveFromWaitlist(b.ID)
		}

		// Release slot on the Arctic voyage if one was held.
		switch b.Status {
		case domain.StatusSlotMatched, domain.StatusDGDeclared,
			domain.StatusCustomsCleared, domain.StatusLoaded:
			voyage.ReleaseSlot()
		}

		// Find an alternative Suez voyage.
		altVoyage, found := s.store.FindAlternativeVoyage(
			b.OriginPort.Code,
			b.DestinationPort.Code,
			now,
		)
		if !found {
			b.Transition(domain.StatusWaitlisted, now)
			s.store.AddToWaitlist(b)
			b.AddNotification("fallback_failed", "No Suez alternative voyage available. Booking retained on waitlist.", now)
			s.store.UpdateBooking(b)
			continue
		}

		if !altVoyage.TryReserveSlot() {
			b.Transition(domain.StatusWaitlisted, now)
			s.store.AddToWaitlist(b)
			b.AddNotification("fallback_waitlist", "Suez voyage full, added to waitlist.", now)
			s.store.UpdateBooking(b)
			continue
		}

		b.Transition(domain.StatusFallback, now)
		b.SetVoyage(altVoyage.ID, altVoyage.DepartureTime, now)
		b.LockSlot(now)
		b.Transition(domain.StatusSlotMatched, now)

		newETA := altVoyage.DepartureTime.Add(altVoyage.PromisedTransitDuration())
		msg := fmt.Sprintf("Reassigned to Suez voyage %s. New ETA: %s.", altVoyage.ID, newETA.Format("2006-01-02"))
		b.AddNotification("fallback", msg, now)
		s.store.UpdateBooking(b)
		reassigned = append(reassigned, b)
	}

	voyage.FallbackDone = true
	s.store.SaveVoyage(voyage)
	return reassigned, nil
}

// processWaitlist attempts to assign waitlisted bookings to available slots
// on their original voyage.
func (s *Service) processWaitlist() {
	for _, b := range s.store.GetWaitlist() {
		voyage, ok := s.store.GetVoyage(b.VoyageID)
		if !ok {
			continue
		}
		if voyage.TryReserveSlot() {
			now := s.now()
			b.LockSlot(now)
			b.Transition(domain.StatusSlotMatched, now)
			b.AddNotification("waitlist_filled", "Slot assigned from waitlist.", now)
			s.store.UpdateBooking(b)
			s.store.RemoveFromWaitlist(b.ID)
		}
	}
}

// CheckOverdueDeliveries scans for departed Arctic bookings that have
// exceeded the 20-day transit promise and calculates compensation (Rule 2).
func (s *Service) CheckOverdueDeliveries() []*domain.Booking {
	now := s.now()
	var overdue []*domain.Booking

	for _, b := range s.store.ListBookings() {
		if b.Status != domain.StatusDeparted {
			continue
		}
		voyage, ok := s.store.GetVoyage(b.VoyageID)
		if !ok || !voyage.IsArctic() {
			continue
		}
		transitDays := now.Sub(b.DepartureTime).Hours() / 24
		if transitDays > float64(domain.ArcticMaxTransitDays) {
			comp := domain.CalculateCompensation(b, now)
			b.SetCompensation(comp)
			b.Transition(domain.StatusOverdue, now)
			b.AddNotification("overdue", fmt.Sprintf("Arctic transit exceeded %d days. Compensation: $%.2f", domain.ArcticMaxTransitDays, comp), now)
			s.store.UpdateBooking(b)
			overdue = append(overdue, b)
		}
	}
	return overdue
}

// MarkDelivered marks a booking as delivered and checks for overdue compensation.
func (s *Service) MarkDelivered(ctx context.Context, bookingID string) (*domain.Booking, error) {
	b, ok := s.store.GetBooking(bookingID)
	if !ok {
		return nil, domain.ErrBookingNotFound
	}
	now := s.now()
	b.MarkDelivered(now)

	voyage, ok := s.store.GetVoyage(b.VoyageID)
	if ok && voyage.IsArctic() {
		comp := domain.CalculateCompensation(b, now)
		if comp > 0 {
			b.SetCompensation(comp)
			b.AddNotification("overdue", fmt.Sprintf("Delivery exceeded %d-day promise. Compensation: $%.2f", domain.ArcticMaxTransitDays, comp), now)
		}
	}

	b.Transition(domain.StatusDelivered, now)
	s.store.UpdateBooking(b)
	return b, nil
}

// DepartVoyage marks all loaded bookings on a voyage as departed.
func (s *Service) DepartVoyage(ctx context.Context, voyageID string) error {
	voyage, ok := s.store.GetVoyage(voyageID)
	if !ok {
		return domain.ErrVoyageNotFound
	}
	now := s.now()
	voyage.SetStatus(domain.VoyageDeparted)
	s.store.SaveVoyage(voyage)

	for _, b := range s.store.ListBookingsByVoyage(voyageID) {
		if b.Status == domain.StatusLoaded {
			b.Transition(domain.StatusDeparted, now)
			s.store.UpdateBooking(b)
		}
	}
	return nil
}
