package scheduler

import (
	"context"
	"log"
	"sync"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/storage"
)

// Scheduler runs periodic background tasks: Arctic-to-Suez fallback for
// suspended voyages and overdue-delivery compensation checks.
type Scheduler struct {
	service  *booking.Service
	store    *storage.Store
	interval time.Duration
	stopCh   chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	running  bool
}

// New creates a new Scheduler.
func New(service *booking.Service, store *storage.Store, interval time.Duration) *Scheduler {
	return &Scheduler{
		service:  service,
		store:    store,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
}

// Start launches the background goroutine.
func (sc *Scheduler) Start() {
	sc.mu.Lock()
	if sc.running {
		sc.mu.Unlock()
		return
	}
	sc.running = true
	sc.mu.Unlock()

	sc.wg.Add(1)
	go sc.run()
}

// Stop signals the background goroutine to exit and waits for it.
func (sc *Scheduler) Stop() {
	sc.mu.Lock()
	if !sc.running {
		sc.mu.Unlock()
		return
	}
	sc.running = false
	sc.mu.Unlock()
	close(sc.stopCh)
	sc.wg.Wait()
}

func (sc *Scheduler) run() {
	defer sc.wg.Done()
	ticker := time.NewTicker(sc.interval)
	defer ticker.Stop()

	for {
		select {
		case <-sc.stopCh:
			return
		case <-ticker.C:
			sc.tick(context.Background())
		}
	}
}

// tick performs one cycle of background checks.
func (sc *Scheduler) tick(ctx context.Context) {
	sc.checkSuspendedArcticVoyages(ctx)
	sc.checkOverdueDeliveries()
}

// checkSuspendedArcticVoyages finds suspended Arctic voyages whose fallback
// has not yet been processed and triggers the Suez reassignment.
func (sc *Scheduler) checkSuspendedArcticVoyages(ctx context.Context) {
	for _, v := range sc.store.ListVoyages() {
		if v.Route != domain.RouteArctic {
			continue
		}
		if v.GetStatus() != domain.VoyageSuspended {
			continue
		}
		if v.FallbackDone {
			continue
		}
		if v.SuspendedAt == nil {
			continue
		}

		reassigned, err := sc.service.FallbackToSuez(ctx, v.ID)
		if err != nil {
			log.Printf("scheduler: fallback failed for voyage %s: %v", v.ID, err)
			continue
		}
		log.Printf("scheduler: reassigned %d bookings from suspended Arctic voyage %s to Suez", len(reassigned), v.ID)
	}
}

// checkOverdueDeliveries scans for overdue Arctic deliveries and calculates compensation.
func (sc *Scheduler) checkOverdueDeliveries() {
	overdue := sc.service.CheckOverdueDeliveries()
	if len(overdue) > 0 {
		log.Printf("scheduler: found %d overdue bookings", len(overdue))
	}
}

// RunOnce executes one tick synchronously (for testing).
func (sc *Scheduler) RunOnce(ctx context.Context) {
	sc.tick(ctx)
}
