# Real-Time Dynamic Pricing Engine for E-Commerce

Event-driven dynamic pricing platform with Go, Kafka, Redis, Oracle, a C++ gRPC inference sidecar, and a Next.js dashboard.  
The system consumes product interaction events, computes demand-weighted prices in near real time, stores live state in Redis, persists history in Oracle, and streams updates to the UI over WebSockets.

## Demo

### 1. Dashboard Overview (Live Prices)
![Dashboard overview](demo-images/01-dashboard-basic.png)

### 2. Operator Key + Price History
![Dashboard with admin key and history](demo-images/02-dashboard-with-admin-history.png)

### 3. Override Applied
![Dashboard with override applied](demo-images/03-dashboard-override-applied.png)

### 4. Override Removed
![Dashboard with override removed](demo-images/04-dashboard-override-removed.png)

## Core Documents

- [SETUP.md](SETUP.md): detailed setup, run order, and troubleshooting guide for local development.
- [PRD.md](PRD.md): product requirements, scope, and target end-state for the project.

## What Is Implemented

- Local Dockerized infra: Kafka, Zookeeper, Redis, Oracle 23c
- Go services:
  - `event-producer` (simulated events)
  - `pricing-engine` (consume, compute, persist, publish)
  - `api-server` (REST + WebSocket stream + override/history APIs)
- C++ service:
  - `cpp-inference` (gRPC prediction sidecar): serves a LightGBM model trained on 20.6M real e-commerce events, exported to ONNX and run with ONNX Runtime. It picks the revenue-maximizing price within guardrails. It falls back to a formula scorer if no model is loaded.
- ML training pipeline (`ml/`): Dockerized Python (pandas, LightGBM, onnxmltools). See [ml/README.md](ml/README.md).
- Next.js frontend dashboard:
  - Live price updates via WebSocket (`/ws/prices`)
  - Manual price override set/remove
  - Product history chart
- Static API-key auth for sensitive routes (`override` and `history`)
- Container images for every service and Kubernetes manifests (`deploy/k8s/`), verified on Docker Desktop Kubernetes

## Architecture

1. `event-producer` publishes events to Kafka topic `product-events`.
2. `pricing-engine` consumes events and:
   - updates demand in Redis
   - resolves new price through inference mode:
     - `disabled`: Go formula only
     - `shadow`: Go formula + C++ comparison logging
     - `active`: C++ model prediction used (failure policy: `hold_last`, `formula_fallback`, `skip`)
   - writes latest price in Redis
   - inserts Oracle `price_history`
   - publishes `price-updates` event
3. `api-server`:
   - serves `GET /price/{productID}`
   - serves protected override/history APIs
   - consumes `price-updates` and broadcasts WebSocket events on `/ws/prices`
4. Frontend subscribes to WebSocket updates and refreshes only changed products/history.

## Why C++ Here

- The pricing path is latency-sensitive and model-serving oriented.
- The C++ sidecar loads the ONNX model once and scores 46 candidate prices per event in a single ONNX Runtime batch. One pricing decision takes about 41 µs at p50 and 53 µs at p99 (isolated benchmark). Under a 20K-event burst it takes 57 µs at p50 and 75 µs at p99.
- Go remains the orchestration layer (Kafka/Redis/Oracle/API), while C++ focuses on prediction execution.

## Dynamic Price Calculation

The pricing engine updates demand and computes price per consumed event:

- Demand weights:
  - `view = 1`
  - `cart = 3`
  - `purchase = 5`
- Formula:

```text
new_price = event_price + sqrt(current_demand) * 5
```

Where:

- `current_demand` is the weighted demand after applying the incoming event.
- `event_price` comes from the incoming event payload.
- In the current demo producer, `event_price` is a stable catalog base price per product (`PA` to `PJ`), so dynamic movement is driven mainly by demand growth.
- This formula is used in `disabled` mode, and as the `formula_fallback` failure policy.

With `INFERENCE_MODE=active`, the C++ sidecar instead returns:

```text
price = argmax over r in [0.85, 1.30] (step 0.01) of  base_price * r * P(purchase | r, demand, event_type, hour)
```

`P(purchase)` comes from the LightGBM model trained in `ml/`. Price can only lower it and demand can only raise it (monotone constraints). See [ml/README.md](ml/README.md) for data, metrics and the known limitation: discounts in the training data are confounded with promotions.

## Measured Performance

These numbers are from a MacBook (Apple Silicon) with everything in local Docker, measured 2026-12-12. To reproduce them, see "Load testing" in SETUP.md.

| Test | Result |
|---|---|
| Event throughput, C++ ONNX model in the loop (`active` mode) | 20,000-event burst drained at **~690 events/s** (≈60M/day capacity), 0 fallbacks, 20,029 model decisions |
| C++ pricing decision (46 candidates, one ONNX batch) | p50 41 µs, p99 53 µs isolated; p50 57 µs, p99 75 µs during the burst |
| API, 1,000 simulated users at 1 req/s each, 30 s | 30,000 requests, 0 errors, p50 2.9 ms, **p95 49 ms**, p99 203 ms |
| API, 1,000 users nonstop (stress) | ~4,400 req/s, 0 errors, p50 158 ms, p95 675 ms |

On **local Kubernetes** (Docker Desktop, 2 API pods, 2 C++ pods), see [deploy/k8s/README.md](deploy/k8s/README.md):

| Test | Result |
|---|---|
| 20,000-event burst, C++ model in the loop | ~1,050 events/s; C++ calls round-robined 10,031 / 10,032 across pods |
| API, 1,000 simulated users at 1 req/s | 0 errors, p50 2.7 ms, p95 50 ms, **p99 133 ms** |
| API, 1,000 users nonstop | **21,700 req/s**, 0 errors, p95 139 ms |

## Repository Layout

```text
backend/
  cmd/
    event-producer/
    pricing-engine/
    api-server/
  internal/
    config/
    db/
    inference/
deploy/k8s/      (Kubernetes manifests, kustomize)
cpp-inference/
  model/        (trained ONNX model + metadata + parity vectors)
ml/             (training pipeline, Dockerized)
proto/
frontend/
oracle-db-scripts/
tools/
docker-compose.yml
```

## Prerequisites

- Go 1.24+
- Node.js 20+ and npm
- Docker Desktop
- Oracle Instant Client (for `godror` on macOS)
- C++ toolchain only if building the sidecar outside Docker (CMake, protobuf, gRPC C++, ONNX Runtime). The Docker build needs none of these on the host.

## Quick Start

1. Copy environment template:

```bash
cp .env.example .env
```

2. Start infrastructure:

```bash
docker compose up -d
```

3. Create Kafka topics:

```bash
go run ./tools/create_topics.go
```

4. Start backend services (separate terminals):

```bash
go run ./backend/cmd/pricing-engine
go run ./backend/cmd/api-server
go run ./backend/cmd/event-producer
```

Optional (for inference sidecar in `shadow`/`active` mode): run the C++ service with the trained model.

```bash
docker compose --profile inference up -d --build cpp-inference
```

5. Start frontend:

```bash
cd frontend
npm install
npm run dev
```

Open `http://localhost:3000`.

Detailed setup and troubleshooting are in [SETUP.md](SETUP.md).

## Environment Variables

### Backend (`.env` at repo root)

| Variable | Default | Notes |
|---|---|---|
| `KAFKA_BROKERS` | `localhost:9092` | Comma-separated brokers |
| `REDIS_ADDR` | `localhost:6379` | Redis host:port |
| `PRODUCT_EVENTS_TOPIC` | `product-events` | Input topic |
| `PRICE_UPDATES_TOPIC` | `price-updates` | Output/fanout topic |
| `API_PORT` | `8080` | API server port |
| `ADMIN_API_KEY` | none | Required for API startup |
| `API_KEY_HEADER` | `X-API-Key` | Header checked on protected routes |
| `ORACLE_DSN` | `pricing/pricingpass@localhost:1521/FREEPDB1` | Oracle DSN |
| `ORACLE_LIB_DIR` | empty | Optional Oracle Instant Client path |
| `ORACLE_TIMEZONE` | `UTC` | Recommended to avoid timezone warnings |
| `INFERENCE_MODE` | `disabled` | `disabled`, `shadow`, or `active` |
| `INFERENCE_GRPC_ADDR` | `localhost:50051` | C++ gRPC endpoint |
| `INFERENCE_TIMEOUT_MS` | `20` | Per-request inference timeout |
| `INFERENCE_FAILURE_POLICY` | `hold_last` | `hold_last`, `formula_fallback`, `skip` (active mode) |
| `INFERENCE_FEATURE_SCHEMA_VERSION` | `v1` | Feature schema marker sent to inference service |

### Frontend (`frontend/.env.local`)

| Variable | Default | Notes |
|---|---|---|
| `BACKEND_BASE_URL` | `http://localhost:8080` | Next.js proxy target |
| `BACKEND_API_KEY_HEADER` | `X-API-Key` | Must match backend header |
| `NEXT_PUBLIC_PRICE_WS_URL` | `ws://localhost:8080/ws/prices` | Browser WS endpoint |

Use [frontend/.env.example](frontend/.env.example) as template.

## API Summary

### Public

- `GET /price/{productID}`
- `GET /ws/prices` (WebSocket)

### Protected (requires API key header)

- `POST /override`
- `DELETE /override/{productID}`
- `GET /history/{productID}?limit=N`

### Price Response

```json
{
  "product_id": "PA",
  "price": 149.99,
  "demand": 12,
  "price_source": "dynamic"
}
```

### WebSocket Event (`/ws/prices`)

```json
{
  "type": "price_update",
  "product_id": "PA",
  "new_price": 151.34,
  "timestamp": 1773713139
}
```

## Testing

From repo root:

```bash
go test ./...
```

Frontend checks:

```bash
cd frontend
npm run lint
npm run build
```

Optional WebSocket integration smoke test (services must already be running):

```bash
ADMIN_API_KEY=local-admin-key go test -tags=integration ./backend/integration -run TestWebSocketPriceUpdateSmoke -count=1
```

## Known Limitations

- Static admin API key (no user/role model yet)
- Local/demo-oriented deployment only (no Kubernetes/Terraform in current implementation)
- WebSocket fanout is currently single-instance local MVP behavior
- Event producer is synthetic and uses static demo catalog products (`PA` to `PJ`)
- C++ inference currently uses mock parity formula (real ONNX model not integrated yet)

## Roadmap (Next Phases)

- Phase 7: testability + packaging (expanded tests, Dockerfiles, CI pipeline)
- Phase 8: infra track (Kubernetes + Terraform baseline)
