# BrokerCore 🧾⚡

[![CI](https://github.com/ABHIJEET-MUNESHWAR/BrokerCore/actions/workflows/ci.yml/badge.svg)](https://github.com/ABHIJEET-MUNESHWAR/BrokerCore/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev/)
[![Go Report Card](https://goreportcard.com/badge/github.com/ABHIJEET-MUNESHWAR/BrokerCore)](https://goreportcard.com/report/github.com/ABHIJEET-MUNESHWAR/BrokerCore)
[![Coverage](https://img.shields.io/badge/coverage-72.1%25-brightgreen)](#-test-results)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![Stars](https://img.shields.io/github/stars/ABHIJEET-MUNESHWAR/BrokerCore?style=social)
![Issues](https://img.shields.io/github/issues/ABHIJEET-MUNESHWAR/BrokerCore)
![Last Commit](https://img.shields.io/github/last-commit/ABHIJEET-MUNESHWAR/BrokerCore)

> A production-grade **brokerage order-lifecycle service** in Go — the intake,
> pre-trade risk, venue routing, fills, and settlement hand-off that sit behind a
> broker-dealer's trading API. Exposed over **gRPC and REST**, event-driven,
> resilient, and fully observable.

BrokerCore models the order lifecycle a self-clearing broker runs on:
`PENDING → ACCEPTED → ROUTED → PARTIALLY_FILLED → FILLED → SETTLED`
(plus `REJECTED` / `CANCELLED`), with idempotent placement, a pluggable pre-trade
risk pipeline, a circuit-broken execution-venue adapter, and a generative-AI
advisor that explains rejections to operators.

---

## 📑 Table of Contents

- [Why gRPC + REST (not GraphQL)](#-why-grpc--rest-not-graphql)
- [Architecture](#-architecture)
  - [Component responsibilities](#component-responsibilities)
- [Order Lifecycle](#-order-lifecycle-state-machine)
- [Place-Order Flow](#-place-order-flow)
- [Design Patterns & Principles](#-design-patterns--principles)
- [Project Structure](#-project-structure)
- [Getting Started](#-getting-started)
- [API](#-api)
- [Configuration](#-configuration)
- [Resilience](#-resilience)
- [Observability](#-observability)
- [Database: Partitioning & Sharding](#-database-partitioning--sharding)
- [Test Results](#-test-results)
- [Benchmarks & Complexity](#-benchmarks--complexity)
- [Self-Evaluation](#-self-evaluation)
- [License](#-license)

---

## 🧭 Why gRPC + REST (not GraphQL)

The workspace guideline prefers GraphQL for client-server apps with >5 endpoints.
BrokerCore **deliberately** uses gRPC (primary) + a REST facade instead, because
it targets the Alpaca brokerage stack, whose services are **gRPC microservices
with REST/gRPC APIs**. gRPC gives strongly-typed, low-latency service-to-service
contracts (the `.proto` is the single source of truth); the REST/JSON facade
serves external and browser clients over the same application core. The core is
transport-agnostic, so a GraphQL adapter could be added without touching domain
logic.

## 🏛 Architecture

Hexagonal (ports & adapters). The domain and application layers never import a
transport or storage framework; all I/O is an adapter behind an interface.

```mermaid
flowchart TB
    subgraph Clients
        GC[gRPC clients<br/>internal services]
        RC[REST/JSON clients<br/>web / partners]
    end

    subgraph Inbound["Inbound Adapters"]
        GRPC[gRPC Server<br/>grpcapi]
        REST[REST Facade<br/>+ rate limiter]
    end

    subgraph Core["Application Core (framework-free)"]
        APP[OrderService<br/>use cases]
        DOM[Domain Aggregate<br/>Order + state machine + Money]
    end

    subgraph Ports
        P1[[OrderRepository]]
        P2[[ExecutionVenue]]
        P3[[RiskEngine]]
        P4[[EventPublisher]]
        P5[[AIAdvisor]]
    end

    subgraph Outbound["Outbound Adapters"]
        STORE[Sharded Store<br/>+ Postgres schema]
        VENUE[Execution Venue<br/>+ circuit breaker/retry]
        RISK[Risk Rule Pipeline]
        BUS[Event Bus<br/>Kafka-ready]
        AI[GenAI Advisor]
    end

    subgraph Platform["Cross-cutting"]
        OBS[Prometheus + OTel + slog]
        RES[Resilience primitives]
    end

    GC --> GRPC --> APP
    RC --> REST --> APP
    APP --> DOM
    APP --> P1 --> STORE
    APP --> P2 --> VENUE
    APP --> P3 --> RISK
    APP --> P4 --> BUS
    APP --> P5 --> AI
    APP -.instrument.-> OBS
    VENUE -.guarded by.-> RES
    BUS --> DOWN[ClearLedger / RegGate<br/>downstream services]
```

### Component responsibilities

| Component | Package | Responsibility |
|---|---|---|
| **Domain aggregate** | `internal/domain` | The `Order` state machine, `Money` (overflow-safe integer arithmetic), invariants, and domain events. Pure, no I/O. |
| **OrderService** | `internal/app` | Orchestrates the lifecycle: idempotency, persist, risk, route (behind resilience), apply fills, publish events. Depends only on ports. |
| **Ports** | `internal/ports` | Interfaces: `OrderRepository`, `ExecutionVenue`, `RiskEngine`, `EventPublisher`, `AIAdvisor`, `Clock`, `IDGenerator`. |
| **gRPC server** | `internal/adapters/grpcapi` | Maps the generated `.proto` contract to app commands; maps domain errors → gRPC status codes. |
| **REST facade** | `internal/adapters/restapi` | JSON edge over the same core, with token-bucket rate limiting and panic recovery. |
| **Sharded store** | `internal/adapters/store` | Concurrent, hash-sharded in-memory `OrderRepository` with a global idempotency index and optimistic concurrency; mirrors the partitioned Postgres schema. |
| **Execution venue** | `internal/adapters/venue` | Simulated broker-dealer/exchange adapter (fills, partials, rejects, transient errors) to drive the lifecycle end-to-end. |
| **Risk engine** | `internal/adapters/risk` | Strategy + Chain-of-Responsibility pipeline of pre-trade rules (quantity, notional, restricted symbols). |
| **Event bus** | `internal/adapters/events` | In-process fan-out `EventPublisher` standing in for Kafka/NATS; feeds downstream ClearLedger/RegGate. |
| **AI advisor** | `internal/adapters/ai` | Generative-AI port + deterministic mock that explains rejections and recommends actions. |
| **Resilience** | `internal/platform/resilience` | Reusable, generic retry (backoff+jitter) and 3-state circuit breaker. |
| **Observability** | `internal/platform/observability` | Prometheus metrics, OpenTelemetry tracing, structured `slog` logging. |

## 🔄 Order Lifecycle (state machine)

```mermaid
stateDiagram-v2
    [*] --> PENDING
    PENDING --> ACCEPTED: pass intake
    PENDING --> REJECTED: invalid
    ACCEPTED --> ROUTED: sent to venue
    ACCEPTED --> REJECTED: risk veto
    ACCEPTED --> CANCELLED
    ROUTED --> PARTIALLY_FILLED: partial fill
    ROUTED --> FILLED: full fill
    ROUTED --> REJECTED: venue reject
    ROUTED --> CANCELLED
    PARTIALLY_FILLED --> PARTIALLY_FILLED: more fills
    PARTIALLY_FILLED --> FILLED
    PARTIALLY_FILLED --> CANCELLED
    FILLED --> SETTLED: clearing hand-off
    REJECTED --> [*]
    CANCELLED --> [*]
    SETTLED --> [*]
```

The transition table lives in `internal/domain/order.go` as data, so every edge
is exhaustively unit-tested and illegal transitions return `ErrInvalidTransition`.

## 📈 Place-Order Flow

```mermaid
sequenceDiagram
    participant C as Client
    participant A as OrderService
    participant R as Repository
    participant K as RiskEngine
    participant V as Venue (CB+retry)
    participant B as EventBus
    participant AI as AIAdvisor

    C->>A: PlaceOrder(cmd)
    A->>R: FindByClientID (idempotency)
    alt duplicate
        R-->>A: existing order
        A-->>C: replay (idempotent)
    else new
        A->>A: NewOrder (validate)
        A->>R: Save (PENDING)
        A->>K: Evaluate (pre-trade risk)
        alt vetoed
            A->>R: Reject
            A->>AI: ExplainRejection
            A->>B: publish order.rejected
            A-->>C: REJECTED + AI insight
        else approved
            A->>R: Accept
            A->>B: publish order.accepted
            A->>V: Route (timeout+retry+breaker)
            V-->>A: ExecutionReport(fills)
            A->>R: Route + ApplyFill(s)
            A->>B: publish routed / filled
            A-->>C: FILLED / PARTIALLY_FILLED
        end
    end
```

## 🧩 Design Patterns & Principles

- **SOLID** — SRP (one adapter per concern), OCP (add a risk rule without editing
  the engine), LSP (all adapters honour their port), ISP (small focused ports),
  DIP (core depends on interfaces, wired in the composition root).
- **Creational** — Builder-style functional options (`venue.WithSeed(...)`),
  Factory (`NewOrder`, `NewMetrics`), Singleton-ish composition root.
- **Structural** — Adapter (gRPC/REST/venue), Facade (REST over the core),
  Decorator (resilience + middleware wrapping calls).
- **Behavioral** — State (order lifecycle), Strategy + Chain-of-Responsibility
  (risk rules), Observer (event bus), Template Method (mutate-then-persist).
- **Microservice patterns** — Event-Driven integration, Transactional Outbox
  (Postgres schema), CQRS-friendly read model, idempotent consumer.
- **Type-safety** — newtypes (`OrderID`, `Money`, `CurrencyCode`), exhaustive
  enums, generics (`resilience.Do[T]`, `resilience.Execute[T]`), compile-time
  port assertions (`var _ ports.X = (*Adapter)(nil)`).

## 📂 Project Structure

```
BrokerCore/
├── cmd/server/            # Composition root (wires adapters, serves gRPC+REST+metrics)
├── proto/broker/v1/       # gRPC contract (source of truth)
├── gen/broker/v1/         # Generated protobuf/gRPC code
├── internal/
│   ├── domain/            # Aggregate, state machine, Money, events (pure)
│   ├── ports/             # Interfaces (hexagonal ports)
│   ├── app/               # OrderService use cases
│   ├── adapters/          # grpcapi, restapi, store, venue, risk, events, ai, sys
│   └── platform/          # config, resilience, observability
├── migrations/            # Partitioned/sharded Postgres schema + outbox
├── monitoring/            # Prometheus, Alertmanager, Grafana, OTel collector
├── postman/               # Importable API collection
├── Dockerfile             # Multi-stage, distroless, nonroot
├── docker-compose.yml     # Service + full observability stack
└── .github/workflows/     # CI: fmt, vet, lint, race tests, coverage, docker
```

## 🚀 Getting Started

### Prerequisites
- Go 1.26+
- (optional) `protoc` + `protoc-gen-go` / `protoc-gen-go-grpc` to regenerate stubs
- (optional) Docker + Docker Compose for the observability stack

### Run locally
```bash
make run          # or: go run ./cmd/server
```
The service starts gRPC on `:9090`, REST on `:8080`, metrics on `:9091`.

### Run the full stack (service + Prometheus + Grafana + Alertmanager + OTel)
```bash
docker compose up --build
# Grafana:      http://localhost:3000  (anonymous, dashboard: "BrokerCore Overview")
# Prometheus:   http://localhost:9095
# Alertmanager: http://localhost:9093
```

### Try it (REST)
```bash
curl -sX POST localhost:8080/v1/orders -H 'content-type: application/json' -d '{
  "account_id":"acct-1","symbol":"AAPL","side":"BUY",
  "type":"MARKET","time_in_force":"DAY","quantity":100
}' | jq
```

## 🔌 API

| RPC / Route | gRPC | REST |
|---|---|---|
| Place order | `OrderService.PlaceOrder` | `POST /v1/orders` |
| Get order | `OrderService.GetOrder` | `GET /v1/orders/{id}` |
| Cancel order | `OrderService.CancelOrder` | `POST /v1/orders/{id}/cancel` |
| Settle order | `OrderService.SettleOrder` | `POST /v1/orders/{id}/settle` |
| List account orders | `OrderService.ListOrders` | `GET /v1/accounts/{account}/orders` |
| Health / Readiness | — | `GET /healthz`, `GET /readyz` |

Import [`postman/BrokerCore.postman_collection.json`](postman/BrokerCore.postman_collection.json)
into Postman to exercise the REST surface.

## ⚙️ Configuration

All via environment variables (twelve-factor). Key ones:

| Var | Default | Meaning |
|---|---|---|
| `GRPC_ADDR` / `HTTP_ADDR` / `METRICS_ADDR` | `:9090` / `:8080` / `:9091` | Listen addresses |
| `REQUEST_TIMEOUT` / `VENUE_TIMEOUT` | `5s` / `2s` | Timeouts |
| `RATE_PER_SECOND` / `RATE_BURST` | `500` / `100` | REST rate limiter |
| `OTLP_ENDPOINT` | `""` | OTLP/HTTP collector (empty disables export) |
| `AI_ENABLED` | `true` | Enable the generative-AI advisor |
| `LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |

## 🛡 Resilience

Every outbound venue call is wrapped with:
- **Timeout** — per-call `context` deadline (`VENUE_TIMEOUT`).
- **Retry** — bounded exponential backoff with full jitter; `Permanent` errors
  stop immediately.
- **Circuit breaker** — 3-state (closed → open → half-open); sheds load from a
  failing venue and probes recovery.
- **Rate limiting** — token bucket on the REST edge (429 on exhaustion).
- **Graceful degradation** — a routing failure lands the order in a safe terminal
  `REJECTED` state with an AI explanation, never a lost/ambiguous order.

## 🔭 Observability

- **Metrics** (Prometheus, `/metrics`): orders placed/rejected, fills, place
  latency histogram, venue latency, circuit-breaker state, events published,
  in-flight gauge.
- **Tracing** (OpenTelemetry): OTLP/HTTP export, parent-based ratio sampling.
- **Logging** (`slog`): structured JSON, request/RPC latency, breaker transitions.
- **Dashboards & alerts**: Grafana dashboard + Alertmanager rules (breaker open,
  high reject rate, p99 latency SLO, target down) in [`monitoring/`](monitoring/).

## 🗄 Database: Partitioning & Sharding

[`migrations/0001_init.sql`](migrations/0001_init.sql) demonstrates the strategy
the in-memory store models at runtime:
- `orders` is **RANGE-partitioned by `created_at`** (monthly) — hot partitions
  stay small; old ones detach/archive.
- Each monthly partition is **HASH-subpartitioned by `account_id`** — a single
  busy account's writes spread across shards.
- A **transactional outbox** (`order_events_outbox`) gives at-least-once event
  delivery to downstream services.

At runtime the `ShardedOrderRepository` hash-shards orders across independently
locked partitions, with a separately-sharded idempotency index enforcing global
`(account, client_order_id)` uniqueness.

## ✅ Test Results

Run with the race detector; generated protobuf excluded from coverage.

```bash
make test     # go test -race -covermode=atomic ...
make cover    # total coverage of hand-written code
```

| Package | Coverage |
|---|---|
| `internal/adapters/ai` | 100.0% |
| `internal/adapters/sys` | 100.0% |
| `internal/adapters/events` | 97.1% |
| `internal/platform/config` | 92.9% |
| `internal/adapters/store` | 91.4% |
| `internal/adapters/venue` | 90.6% |
| `internal/platform/resilience` | 86.6% |
| `internal/domain` | 85.3% |
| `internal/adapters/risk` | 80.8% |
| `internal/app` | 75.4% |
| `internal/adapters/restapi` | 72.3% |
| `internal/adapters/grpcapi` | 52.4% |
| **Total (hand-written)** | **72.1%** |

All tests pass under `-race`. Coverage concentrates on business logic; transport
mapping and the composition root are intentionally thinner. Test types: unit
(domain, money, risk, resilience), adapter (store, venue, events, config), and
integration (REST via `httptest`, gRPC via `bufconn`, full lifecycle via the app
harness).

## 📊 Benchmarks & Complexity

`make bench` (Go 1.26, `-benchmem`):

| Benchmark | ns/op | ops/sec | B/op | allocs/op |
|---|---|---|---|---|
| `BenchmarkPlaceOrder` | ~3,195 | ~313k | 2,322 | 21 |
| `BenchmarkPlaceOrderParallel` | ~1,455 | ~687k | 2,324 | 21 |

**Operation complexity:**

| Operation | Time | Notes |
|---|---|---|
| Place / Get / Update | O(1) | Hash-sharded map access |
| Idempotency lookup | O(1) | Separate sharded index |
| Risk evaluation | O(r) | r = number of rules (fixed) |
| Route + fills | O(f) | f = fills per order (typically 1) |
| ListByAccount | O(n log n) | Scans + sorts; production uses the DB index |

Parallel placement is ~2.2× faster per op than serial, confirming the sharded
lock design scales across cores.

## 🔎 Self-Evaluation

See [`EVALUATION.md`](EVALUATION.md) for a candid review of BrokerCore against the
engineering standards, including known trade-offs and the roadmap to a real
Postgres adapter, Kafka outbox relay, and gRPC-gateway.

## 📄 License

MIT — see [`LICENSE`](LICENSE).
