package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"arcticexpress/internal/booking"
	"arcticexpress/internal/config"
	"arcticexpress/internal/domain"
	"arcticexpress/internal/scheduler"
	"arcticexpress/internal/storage"
	"arcticexpress/internal/transport"
)

func main() {
	cfg := config.FromEnv()

	store := storage.New()
	seedVoyages(store)

	service := booking.New(store)
	sched := scheduler.New(service, store, cfg.SchedulerInterval)
	sched.Start()
	defer sched.Stop()

	handler := transport.New(service, store)
	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("arctic-express server listening on :%s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	log.Println("server stopped")
}

func seedVoyages(store *storage.Store) {
	now := time.Now()

	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-001",
		VesselName:    "MV Arctic Pioneer",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortRotterdam,
		DepartureTime: now.Add(7 * 24 * time.Hour),
		ETADays:       18,
		Capacity:      10,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "ARC-002",
		VesselName:    "MV Polar Express",
		Route:         domain.RouteArctic,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortHamburg,
		DepartureTime: now.Add(14 * 24 * time.Hour),
		ETADays:       20,
		Capacity:      8,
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
		Capacity:      20,
		Status:        domain.VoyageScheduled,
	})
	store.SaveVoyage(&domain.Voyage{
		ID:            "SUEZ-002",
		VesselName:    "MV Mediterranean Star",
		Route:         domain.RouteSuez,
		Origin:        domain.PortNingboZhoushan,
		Destination:   domain.PortHamburg,
		DepartureTime: now.Add(12 * 24 * time.Hour),
		ETADays:       38,
		Capacity:      20,
		Status:        domain.VoyageScheduled,
	})
}
