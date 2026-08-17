package storage

import (
	"sync"
	"time"

	"arcticexpress/internal/domain"
)

// Store provides thread-safe in-memory persistence for bookings and voyages.
// It serves as the persistence layer and supports idempotency, waitlist
// management, and atomic slot operations.
type Store struct {
	mu       sync.RWMutex
	bookings map[string]*domain.Booking
	voyages  map[string]*domain.Voyage
	idemKeys map[string]string
	waitlist []*domain.Booking
}

// New creates a new empty Store.
func New() *Store {
	return &Store{
		bookings: make(map[string]*domain.Booking),
		voyages:  make(map[string]*domain.Voyage),
		idemKeys: make(map[string]string),
	}
}

// SaveBooking persists a booking. If the idempotency key matches an existing
// booking, the existing booking is returned and created is false.
func (s *Store) SaveBooking(b *domain.Booking) (*domain.Booking, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.IdempotencyKey != "" {
		if existingID, ok := s.idemKeys[b.IdempotencyKey]; ok {
			return s.bookings[existingID], false
		}
		s.idemKeys[b.IdempotencyKey] = b.ID
	}
	s.bookings[b.ID] = b
	return b, true
}

// GetBooking retrieves a booking by ID.
func (s *Store) GetBooking(id string) (*domain.Booking, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bookings[id]
	return b, ok
}

// GetBookingByIdempotencyKey retrieves a booking by its idempotency key.
func (s *Store) GetBookingByIdempotencyKey(key string) (*domain.Booking, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idemKeys[key]
	if !ok {
		return nil, false
	}
	return s.bookings[id], true
}

// UpdateBooking replaces the stored booking.
func (s *Store) UpdateBooking(b *domain.Booking) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookings[b.ID] = b
}

// ListBookings returns a snapshot of all bookings.
func (s *Store) ListBookings() []*domain.Booking {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.Booking, 0, len(s.bookings))
	for _, b := range s.bookings {
		result = append(result, b)
	}
	return result
}

// ListBookingsByVoyage returns all bookings assigned to a voyage.
func (s *Store) ListBookingsByVoyage(voyageID string) []*domain.Booking {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []*domain.Booking
	for _, b := range s.bookings {
		if b.VoyageID == voyageID {
			result = append(result, b)
		}
	}
	return result
}

// SaveVoyage persists or replaces a voyage.
func (s *Store) SaveVoyage(v *domain.Voyage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.voyages[v.ID] = v
}

// GetVoyage retrieves a voyage by ID.
func (s *Store) GetVoyage(id string) (*domain.Voyage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.voyages[id]
	return v, ok
}

// ListVoyages returns a snapshot of all voyages.
func (s *Store) ListVoyages() []*domain.Voyage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.Voyage, 0, len(s.voyages))
	for _, v := range s.voyages {
		result = append(result, v)
	}
	return result
}

// ListVoyagesByRoute returns voyages for a given route type.
func (s *Store) ListVoyagesByRoute(route domain.RouteType) []*domain.Voyage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []*domain.Voyage
	for _, v := range s.voyages {
		if v.Route == route {
			result = append(result, v)
		}
	}
	return result
}

// FindAlternativeVoyage finds a Suez route voyage departing after the given
// time that serves the same origin and destination and has available slots.
func (s *Store) FindAlternativeVoyage(originCode, destCode string, after time.Time) (*domain.Voyage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range s.voyages {
		if v.Route == domain.RouteSuez &&
			v.Origin.Code == originCode &&
			v.Destination.Code == destCode &&
			v.GetStatus() == domain.VoyageScheduled &&
			v.DepartureTime.After(after) &&
			v.AvailableSlots() > 0 {
			return v, true
		}
	}
	return nil, false
}

// AddToWaitlist appends a booking to the waitlist.
func (s *Store) AddToWaitlist(b *domain.Booking) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitlist = append(s.waitlist, b)
}

// GetWaitlist returns a snapshot of the waitlist.
func (s *Store) GetWaitlist() []*domain.Booking {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.Booking, len(s.waitlist))
	copy(result, s.waitlist)
	return result
}

// RemoveFromWaitlist removes a booking from the waitlist by ID.
func (s *Store) RemoveFromWaitlist(bookingID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, b := range s.waitlist {
		if b.ID == bookingID {
			s.waitlist = append(s.waitlist[:i], s.waitlist[i+1:]...)
			return
		}
	}
}
