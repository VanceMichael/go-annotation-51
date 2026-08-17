# Arctic Express Booking System

A production-grade Go backend that implements a cross-port collaborative
Arctic Express booking fulfillment mechanism for Yangtze River Delta new-energy
export enterprises shipping to European hub ports (Rotterdam, Hamburg) during
peak season.

The system coordinates four parties: the Arctic Express route, Ningbo-Zhoushan
Chuanshan port area, European hub ports, and carrier vessel owners. It
orchestrates booking verification, slot matching, dangerous-goods declaration,
customs clearance, and delivery while enforcing five business rules and
supporting Arctic-to-Suez fallback.

## Business Rules

1. **Temperature-sensitive FCL priority** — Energy storage cabinets and power
   batteries must be full-container-load (FCL) and receive priority slot
   locking; LCL is rejected.
2. **20-day Arctic transit promise** — Single-trip Arctic transit exceeding 20
   days triggers automatic compensation calculation (5% of cargo value per
   overdue day, capped at 50%).
3. **Weighted slot allocation** — Concurrent slot contention is resolved by a
   three-factor weighted score: cargo value, schedule rigidity, payment
   progress. Higher value and rigid delivery win.
4. **72-hour cancellation/change notice** — Port changes or cancellations must
   be reported at least 72 hours before departure; otherwise the slot fee is
   non-refundable.
5. **Lithium battery DG pre-declaration** — Lithium battery and hazardous cargo
   must complete destination-port dangerous-goods pre-declaration before
   loading.

## Architecture

```
cmd/server/          Application entry point, voyage seeding, HTTP server
internal/domain/     Domain model: Cargo, Port, Voyage, Booking aggregate,
                     state machine, business rules, domain errors
internal/storage/    Thread-safe in-memory persistence with idempotency,
                     waitlist, and alternative-voyage lookup
internal/booking/    Application orchestration: parallel verification,
                     sequential workflows, slot allocation, fallback,
                     cancellation, overdue compensation
internal/transport/  HTTP handlers with JSON API
internal/scheduler/  Background tasks: Arctic fallback, overdue checks
internal/config/     Environment-based configuration
```

### State Flow

```
submitted → verified → slot_matched → dg_declared → customs_cleared
         → loaded → departed → delivered
                                    ↘ overdue → delivered
slot_matched → waitlisted → slot_matched (via waitlist fill)
any active → fallback → slot_matched (reassigned to Suez)
any active → cancelled
```

### Concurrency & Failure Recovery

- Slot reservation is atomic via per-voyage mutex (`TryReserveSlot`).
- Concurrent last-container contention: first successful atomic reservation
  wins; losers enter the waitlist and can be reassigned to the Suez route.
- Batch allocation (`AllocateSlots`) sorts candidates by weighted score with
  timestamp tiebreaker.
- Booking submission is idempotent via client-supplied idempotency keys.
- Arctic voyage suspension triggers automatic fallback to Suez within a
  4-hour deadline, with per-shipper notifications.
- Scheduler periodically checks for suspended voyages and overdue deliveries.

## Getting Started

### Prerequisites

- Go 1.26

### Build & Run Locally

```bash
go build ./...
go run ./cmd/server
```

The server listens on port `52296`.

### Run Tests

```bash
go test -timeout=120s -count=1 ./...
```

### Docker

```bash
docker build -t arcticexpress .
docker run -p 52296:52296 arcticexpress
```

For multi-architecture builds (amd64 + arm64):

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t arcticexpress .
```

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| GET  | `/api/health` | Health check |
| POST | `/api/bookings` | Submit a booking |
| GET  | `/api/bookings/{id}` | Retrieve booking details |
| POST | `/api/bookings/{id}/cancel` | Cancel a booking |
| POST | `/api/bookings/{id}/change-port` | Change destination port |
| POST | `/api/bookings/{id}/deliver` | Mark booking delivered |
| GET  | `/api/voyages` | List all voyages |
| POST | `/api/voyages` | Create a voyage |
| POST | `/api/voyages/{id}/suspend` | Suspend a voyage (triggers Suez fallback) |
| POST | `/api/voyages/{id}/depart` | Depart a voyage |

### Submit Booking Example

```bash
curl -X POST http://localhost:52296/api/bookings \
  -H "Content-Type: application/json" \
  -d '{
    "idempotency_key": "order-001",
    "shipper_id": "SHP-001",
    "shipper_name": "GreenTech Exports",
    "cargo_type": "lithium_battery",
    "container_type": "40GP",
    "load_type": "FCL",
    "cargo_value": 120000,
    "weight_kg": 18000,
    "pickup_warehouse": "WH-Ningbo-01",
    "origin_port_code": "CNNBO",
    "destination_port_code": "NLRTM",
    "voyage_id": "ARC-001",
    "schedule_rigidity": "rigid",
    "payment_progress": "paid"
  }'
```

### Suspend Voyage Example

```bash
curl -X POST http://localhost:52296/api/voyages/ARC-001/suspend
```

## Configuration

| Env Var | Default | Description |
|---------|---------|-------------|
| `PORT` | `52296` | HTTP listen port |
| `SCHEDULER_INTERVAL` | `30` | Background scheduler interval in seconds |
