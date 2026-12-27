# Delivery Promise

[![CI](https://github.com/IQVO/delivery-promise/actions/workflows/ci.yml/badge.svg?branch=develop)](https://github.com/IQVO/delivery-promise/actions/workflows/ci.yml?query=branch%3Adevelop) [![coverage gate](https://img.shields.io/badge/coverage%20gate-90%25-brightgreen)](https://github.com/IQVO/delivery-promise/blob/develop/Makefile) [![Go](https://img.shields.io/badge/go-1.27.3-00ADD8?logo=go&logoColor=white)](https://github.com/IQVO/delivery-promise/blob/develop/go.mod) [![release](https://img.shields.io/github/v/release/IQVO/delivery-promise?sort=semver)](https://github.com/IQVO/delivery-promise/releases) [![docs](https://img.shields.io/badge/docs-iqvo.github.io-blue)](https://iqvo.github.io/delivery-promise/) [![license](https://img.shields.io/badge/license-MIT-blue)](https://github.com/IQVO/delivery-promise/blob/develop/LICENSE)

Retail network, bounded context **Delivery Promise** (Core Subdomain,
commerce tier). Tells a shopper, before and at purchase, the date a package
will arrive, and makes that date true by construction: a delivery offer is
quoted only from a feasible witness path (node cutoff, scheduled departures,
delivery wave) that has remaining capacity, and a promise holds that capacity
until the order is placed or the hold expires. Judges every promise kept or
broken. It owns offers, promises, capacity books and promise policies — not
sourcing (that is `order-sourcing`), not transport execution
(`linehaul-transportation`, `last-mile-delivery`, `shipping-and-tracking`):
every input is a local read model kept from events, and the service makes no
synchronous call. This repository is a service of the retail network, not of
the warehouse-systems fleet; the fleet reaches the network only through the
`vendor-connectivity` Vendor API.

## Disclaimer

This project is a domain-driven design study. It is not associated with, endorsed by or affiliated with any company, and it uses no company's code, data, logos or trademarks. All names, figures and examples are illustrative or synthetic.

## Documentation

The service has its own documentation site: **<https://iqvo.github.io/delivery-promise/>**
(built from `docs/`, source of the pages is the code on `develop`). The
retail-network model it implements is also on the fleet-wide warehouse-docs
site, under
[`network/contexts/delivery-promise`](https://iqvo.github.io/warehouse-docs/network/contexts/delivery-promise)
(model: `network/model/model.yaml` in IQVO/warehouse-docs). Fleet-wide network
pages:
[strategic design](https://iqvo.github.io/warehouse-docs/network/strategic-design/subdomain-classification),
[the CloudEvents event standard](https://iqvo.github.io/warehouse-docs/network/strategic-design/event-standard-cloudevents),
the [promise model](https://iqvo.github.io/warehouse-docs/network/network-model/promise-model),
and the [WMS/WES integration seam](https://iqvo.github.io/warehouse-docs/network/integration/wms-wes-integration).

| Area | Pages |
| --- | --- |
| Overview | [Introduction](https://iqvo.github.io/delivery-promise/docs/overview/introduction), [Architecture](https://iqvo.github.io/delivery-promise/docs/overview/architecture), [Runtime](https://iqvo.github.io/delivery-promise/docs/overview/runtime), [Quickstart](https://iqvo.github.io/delivery-promise/docs/overview/quickstart) |
| Operations | [Configuration](https://iqvo.github.io/delivery-promise/docs/operations/configuration), [Runbook](https://iqvo.github.io/delivery-promise/docs/operations/runbook), [Observability](https://iqvo.github.io/delivery-promise/docs/operations/observability), [Troubleshooting](https://iqvo.github.io/delivery-promise/docs/operations/troubleshooting), [Before the first release](https://iqvo.github.io/delivery-promise/docs/operations/before-first-release) |
| Development | [Testing](https://iqvo.github.io/delivery-promise/docs/development/testing) |
| Domain-driven design | [Ubiquitous language](https://iqvo.github.io/delivery-promise/docs/ddd/ubiquitous-language), [Use cases](https://iqvo.github.io/delivery-promise/docs/ddd/use-cases), [Subdomain classification](https://iqvo.github.io/delivery-promise/docs/ddd/subdomain-classification), [DDD artifacts](https://iqvo.github.io/delivery-promise/docs/ddd/ddd-artifacts): [core domain chart](https://iqvo.github.io/delivery-promise/docs/ddd/core-domain-chart), [bounded context canvas](https://iqvo.github.io/delivery-promise/docs/ddd/bounded-context-canvas), [context map](https://iqvo.github.io/delivery-promise/docs/ddd/context-map), [aggregate design canvas](https://iqvo.github.io/delivery-promise/docs/ddd/aggregate-design-canvas), [domain message flow](https://iqvo.github.io/delivery-promise/docs/ddd/domain-message-flow), [EventStorming](https://iqvo.github.io/delivery-promise/docs/ddd/eventstorming), [class diagram](https://iqvo.github.io/delivery-promise/docs/ddd/class-diagram), [entity relationship](https://iqvo.github.io/delivery-promise/docs/ddd/entity-relationship), [sequence diagrams](https://iqvo.github.io/delivery-promise/docs/ddd/sequence-diagrams), [domain events](https://iqvo.github.io/delivery-promise/docs/ddd/domain-events) |
| API reference | [Overview](https://iqvo.github.io/delivery-promise/docs/api-reference), [Events](https://iqvo.github.io/delivery-promise/docs/api-reference/events), REST pages generated from `apis/openapi.yaml` |
| Ecosystem | [Integration](https://iqvo.github.io/delivery-promise/docs/ecosystem/integration), [MCP tools](https://iqvo.github.io/delivery-promise/docs/mcp/tools) |
| Decisions | [ADR index](https://iqvo.github.io/delivery-promise/docs/adr) |

## What it does

A quote asks: when can these lines arrive at this destination, per tier (`SAME_DAY`, `NEXT_DAY`, `TWO_DAY`, `STANDARD`, plus the opt-in `CONSOLIDATED` tier of a chosen delivery day)? The answer is built from a feasible witness path: a node cutoff, scheduled departures with room, a delivery wave with stops left. Every input is a local read model kept from events; the service makes no synchronous call.

| Aggregate | Role |
| --- | --- |
| `DeliveryOffer` | A quoted offer per shipment group and tier, with its witness path, `basis` and `policyVersion`; expires or is consumed by a promise. |
| `Promise` | `PROVISIONAL` holds capacity until the hold expires; `CONFIRMED` once the order is placed; then `AT_RISK`, `KEPT`, `BROKEN`, `RELEASED` or `CANCELLED`. A revision moves the hold to a new book in one transaction; the delivery window names its local time zone ([ADR 0011](docs/adr/0011-the-delivery-window-names-its-local-time-zone.md)). |
| `PromiseBook` | The capacity of one (node, pickup departure) cutoff, opened lazily on the first hold and closed at the cutoff by the sweeper. |
| `PromisePolicy` | Versioned tier deadlines, offer and hold TTLs, `packagesPerOrder`, book share. |

It judges every promise: `PromiseKept` when the last package is delivered by `deliverByLatest`, `PromiseBroken` with cause `LATE`, `LOST` or `RETURNED` otherwise. When re-promising finds no path it raises `PromiseUnkeepable`.

## Architecture

Hexagonal / ports & adapters; dependencies point inward only:

```
cmd/api/                      composition root: REST adapter, the Kafka consumer, the sweeper and the outbox relay
cmd/mcp/                      read-only MCP server (Streamable HTTP, ADR 0007)
cmd/a2a/                      read-only A2A agent (JSON-RPC over HTTP, ADR 0010)
internal/
  domain/                     pure business logic — book, calendar, offer, policy, promise, search, shared
  application/                ports, readmodel, repository, usecases, views
  adapters/
    inbound/http/             chi handlers, DTOs, problem+json mapping, readiness
    inbound/kafka/            the consumers feeding the local read models
    inbound/mcp/              MCP tools (read-only)
    inbound/a2a/              A2A skills (read-only)
    inbound/requestlog/       request logging middleware
    kafka/cloudevents/        CloudEvents 1.0 codec
    outbound/postgres/        repos, embedded migrations, pgtx UnitOfWork
    outbound/outbox/          transactional outbox + relay with attempt cap
    outbound/kafka/           integration and analytics publishers
    outbound/memory/          test doubles only, never linked into a binary
    outbound/clock/, ids/, repocontract/, telemetry/
  architecture/               the fitness tests
  bootretry/                  bounded boot retry
web/                          the delivery_promise_mfe Module Federation remote
features/                     godog BDD
```

The layering is enforced as an executable test, not a convention:
`internal/architecture` (`make arch-test`) fails the build if the domain ever
imports an outer layer or an adapter reaches sideways into its sibling.

## Domain events

Every message is a **CloudEvents 1.0** event in structured content mode:
`source` `/retailnetwork/delivery-promise`, `dataschema`
`urn:retailnetwork:delivery-promise:<stream>:<EventName>:v1`, Kafka key =
subject (the aggregate root id), type
`com.retailnetwork.commerce.delivery-promise.<entity>.<EventName>` with
entity `promise`, `promisebook`, `deliveryoffer` or `promisepolicy`
(ADR 0004). Published events go through the **transactional outbox**
(ADR 0005). Contract: [`apis/asyncapi.yaml`](apis/asyncapi.yaml).

**Published** — fourteen events:

| Topic | Events |
|---|---|
| `retailnetwork.delivery-promise.events` (integration) | `PromiseAtRisk`, `PromiseRevised`, `PromiseKept`, `PromiseBroken`, `PromiseUnkeepable`, `PromiseRiskCleared` (ADR 0034), `PromiseBookExhausted` |
| `retailnetwork.delivery-promise.analytics` (analytics only) | `PromiseMade`, `PromiseConfirmed`, `PromiseReleased`, `PromiseCancelled`, `DeliveryOfferQuoted`, `PromisePolicyPublished`, `DeliveryRequestAnswered` (best effort, only with `DELIVERY_REQUEST_FACTS_ENABLED=true`, ADR 0032) |

**Consumed** — 39 event types from eight producer topics (ADR 0003), kept as
event-fed local read models or driving RepromiseOnRisk, JudgeOnDelivery and
CancelPromise; every consumer is idempotent on the CloudEvents `id` (inbox
table) and dispatches on the full `type`:

| Topic | Events |
|---|---|
| `retailnetwork.customer-ordering.events` | `CustomerOrderPlaced`, `CustomerOrderCancelled`, `DeliveryChangeApplied` (ADR 0037) |
| `retailnetwork.order-sourcing.events` | `FulfillmentLocked`, `FulfillmentShipped`, `FulfillmentUnsourceable` |
| `retailnetwork.shipping-and-tracking.events` | `PackageDelivered`, `PackageExceptionRaised`, `PackageLost`, `PackageReturned` |
| `retailnetwork.linehaul-transportation.events` | `DepartureScheduled`, `DepartureCancelled`, `DepartureCapacityChanged`, `BookingFailed`, `BookingMoved` |
| `retailnetwork.last-mile-delivery.events` | `DeliveryWaveScheduled`, `DeliveryWaveCancelled`, `DeliveryWaveCapacityChanged`, `PackageInductionDeferred` |
| `retailnetwork.node-performance.events` | `NodeScorecardUpdated` |
| `retailnetwork.node-topology.events` | `NodeRegistered`, `NodeOperationalProfileDeclared`, `NodeActivated`, `NodeSuspended`, `NodeRetired`, `LaneOpened`, `LaneClosed`, `ServiceAreaAssigned`, `RegionDefined` |
| `retailnetwork.offer-availability.events` | `CatalogItemCreated`, `CatalogItemDiscontinued`, `ListingCreated`, `ListingAvailabilityChanged`, `ListingSuppressed`, `ListingRestored` |

## Running it

Real PostgreSQL and Kafka only (there is no in-memory mode and no compose
file in this repository); the embedded migrations run at boot, the consumer,
the sweeper and the outbox relay are always on:

```sh
export DATABASE_URL="postgres://user:pass@localhost:5432/delivery_promise?sslmode=disable"
export KAFKA_BROKERS="localhost:9092"
export DELIVERY_PROMISE_CONSUMER_GROUP="delivery-promise-consumer"
go run ./cmd/api                  # listens on :8080 (HTTP_ADDR)
```

`DATABASE_URL`, `KAFKA_BROKERS` and `DELIVERY_PROMISE_CONSUMER_GROUP` are
mandatory; a missing one is a boot error naming it. `cmd/mcp` and `cmd/a2a`
need only `DATABASE_URL` — they never dial Kafka.

### Configuration

| Env var | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | **required** | Postgres DSN of the service's pool |
| `MIGRATIONS_DATABASE_URL` | `DATABASE_URL` | Direct DSN for the boot migrations (golang-migrate holds a session advisory lock, which breaks behind a transaction-pooling proxy) |
| `KAFKA_BROKERS` | **required** | Comma-separated `host:port` list (consumer, relay and `/readyz`) |
| `DELIVERY_PROMISE_CONSUMER_GROUP` | **required** | Stable group id of the consumer of the eight producer topics (a chart value, never derived from the pod name) |
| `EVENT_PUBLISHER` | `kafka` | Only `kafka` is accepted; any other value is a boot error |
| `HTTP_ADDR` | `:8080` | Listen address |
| `SWEEP_INTERVAL` | `15s` | How often the sweeper runs its five passes (Go duration or seconds) |
| `OUTBOX_RELAY_INTERVAL` | `1s` | Poll interval of the relay (Go duration or seconds) |
| `DELIVERY_REQUEST_FACTS_ENABLED` | `false` | Records one best-effort `DeliveryRequestAnswered` fact per answered quote or estimate (ADR 0032); off unless `true`, a value that is not a boolean is off with a warning |
| `DELIVERY_REQUEST_FACTS_QUEUE_SIZE` | `1000` | Capacity of the in-memory queue of those facts, 1 to 100000; a full queue drops the newest fact and counts it |
| `DELIVERY_REQUEST_FACTS_FLUSH_INTERVAL` | `1s` | How often the single background worker writes the queued facts (Go duration or seconds) |
| `OUTBOX_MAX_ATTEMPTS` | `20` | Failures before the relay excludes a row; `0` = unlimited (ADR 0005) |
| `SHUTDOWN_DRAIN_DELAY` | `5s` | Wait between flipping `/readyz` to 503 and closing the listener; `0` disables |
| `LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |
| `OTEL_SERVICE_NAME` | `delivery-promise` | `service.name` of spans and metrics (ADR 0009) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `localhost:4317` | Collector OTLP/gRPC; export never blocks |
| `SERVICE_VERSION` / `ENVIRONMENT` | `dev` / `local` | `service.version` / `deployment.environment.name` |

`cmd/mcp` adds `MCP_ADDR` (`:8090`); `cmd/a2a` adds `A2A_ADDR` (`:8093`) and
the mandatory `A2A_AGENT_URL` (the absolute URL advertised on the Agent
Card). Both read `DATABASE_URL`, the optional `MIGRATIONS_DATABASE_URL`,
`LOG_LEVEL`, `SERVICE_VERSION`, `ENVIRONMENT` and the OTel endpoint, and
nothing else.

## Observability

Logs, metrics and traces follow the fleet standard ([ADR 0009](docs/adr/0009-fleet-observability-standard.md)): JSON logs on stdout carry `trace_id`/`span_id`
and a `request_id`; `cmd/api`, `cmd/mcp` and `cmd/a2a` export OTLP/gRPC to the Collector (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME`, `SERVICE_VERSION`, `ENVIRONMENT`;
export never blocks, so no Collector costs telemetry, nothing else) with HTTP request duration, Go runtime metrics and the business counter
`promising.promises.made` (`outcome`, `reason`); the trace continues across Kafka in the `traceparent` header of each published event and is picked up by the
consumer. The chart's `otel.*` values render the env.

## API

Contract: [`apis/openapi.yaml`](apis/openapi.yaml). Errors are RFC 9457
`application/problem+json` (`type` is
`https://retailnetwork.example/problems/<slug>`): `not-found` (404);
`offer-not-quotable`, `nominal-basis-not-allowed-for-tier`,
`idempotency-key-reused`, `validation-failed` (422). Every state-changing
POST takes an `Idempotency-Key`; a repeat with the same key and body replays
the first response when it is final: a 2xx, or a refusal the same request cannot pass later. A refusal that depends
on state that can change (`not-found`, `promise-capacity-exhausted`, `book-closed`, `offer-not-quotable`,
`illegal-transition`, `concurrent-update`, `group-spans-nodes`) is not stored: the key is released and a retry under
the same key runs again (ADR 0031; `POST /promises/{promiseId}/cancellations` requires the key).

| Route | Use case |
| --- | --- |
| `POST /delivery-quotes` | quote offers per group and tier (optional `Idempotency-Key`) |
| `POST /delivery-estimates` | advisory estimates for up to 50 listing items, nothing stored, no `Idempotency-Key` (ADR 0019) |
| `GET /delivery-offers/{offerId}` | read an offer |
| `POST /promises` | make a PROVISIONAL promise from an offer, holding capacity |
| `POST /promises/{promiseId}/confirmations` | confirm it for an order group (called inside checkout) |
| `POST /promises/{promiseId}/cancellations` | cancel a confirmed promise and release its capacity (checkout compensation; no body, `Idempotency-Key` required) |
| `GET /promises/{promiseId}`, `GET /promises?orderId=` | read promises |
| `GET /promises/{promiseId}/later-days` | the later days a delivery could move to (ADR 0037) |
| `GET /promise-books?nodeId=&date=` | capacity books of a node and day |
| `POST /promise-policies`, `GET /promise-policies/current` | publish and read the policy |

### MCP server (read-only)

`cmd/mcp` (ADR 0007) exposes the five REST reads and the stored-nothing estimate (ADR 0019) to AI agents over the Model Context Protocol, Streamable HTTP on `:8090`:

| Tool | Reads |
| --- | --- |
| `get_delivery_offer` | `GET /delivery-offers/{offerId}` |
| `get_promise` | `GET /promises/{promiseId}` |
| `list_promises_by_order` | `GET /promises?orderId=` |
| `list_promise_books` | `GET /promise-books?nodeId=&date=` |
| `get_current_policy` | `GET /promise-policies/current` |
| `estimate_delivery` | `POST /delivery-estimates` (stores nothing) |

Every tool is **authority `L1`** (Agentic Standard v2, [ADR 0013](docs/adr/0013-agent-authority-levels-and-complete-mcp-surface.md)): a pure read that changes nothing, declared in `tools/list` `_meta` under `com.warehouse/authority`. The server is stateless (no `Mcp-Session-Id`; legacy `initialize` and 2026-07-28 `server/discover` both answer) and also serves the `promise://books/{nodeId}/{date}` resource and the `check_order_promises` operator prompt.

It drives the same use cases as the REST adapter, writes nothing (no outbox, no consumer, no sweeper, never dials Kafka) and carries **no auth** — the fleet-wide decision; the in-cluster ClusterIP boundary is the access control. Run it locally:

```
DATABASE_URL=postgres://... go run ./cmd/mcp    # MCP_ADDR :8090, LOG_LEVEL, SERVICE_VERSION, ENVIRONMENT
```

### A2A agent (read-only)

`cmd/a2a` (ADR 0010) makes the context reachable as an Agent2Agent agent: JSON-RPC 2.0 on `/` and `/a2a` (`:8093`), the Agent Card at `/.well-known/agent-card.json`. It carries the *delegation of a goal*, never data sync (facts stay CloudEvents on Kafka). Two goal-shaped skills, both reads derived from the MCP tools (the MCP charter is read-only, so the agent is too):

| Skill | Arguments | Reads |
| --- | --- | --- |
| `promise_status` | exactly one of `orderId`, `promiseId` | the promises of an order, or one promise: state, terms, witness path, revisions, judgement |
| `book_capacity` | `nodeId`, `date` (YYYY-MM-DD) | the node's promise books on that day: share, provisional and confirmed holds |

Both skills carry the `authority:L1` tag — the level of the tool each fronts ([ADR 0013](docs/adr/0013-agent-authority-levels-and-complete-mcp-surface.md)).

A request is a message whose first part is `{"skill":"promise_status","arguments":{"orderId":"ord-1001"}}` (Data part, or Text part holding that JSON); unknown fields are refused. The answer is one message: a Data part `{skill, data | problem}` and a one-line Text summary. Rejections are RFC 7807-style `problem`s inside the message with the REST status classification (400 request shape, 404 `not-found`, 422 `validation-failed`, 500 `internal-error`), never JSON-RPC errors. Like MCP it writes nothing and carries **no auth**. `A2A_AGENT_URL` (absolute http(s) URL advertised on the card) is mandatory; the binary refuses to boot without it.

```
DATABASE_URL=postgres://... A2A_AGENT_URL=http://localhost:8093/ go run ./cmd/a2a    # A2A_ADDR :8093, LOG_LEVEL, SERVICE_VERSION, ENVIRONMENT
```

## Helm chart

The Helm chart is [`charts/delivery-promise`](charts/delivery-promise) (the `api` component only: Deployment, Service, ConfigMap, Secret or `database.existingSecret`, ServiceAccount, and an optional HPA, Ingress and Gateway API HTTPRoute, all off by default). It renders exactly the variables `cmd/api` reads and refuses to render without `database.url` or `database.existingSecret`, `kafka.brokers` and `config.consumerGroup`, with a `*_MODE` or a non-`kafka` `EVENT_PUBLISHER` in `extraEnv`, or with a `terminationGracePeriodSeconds` that does not exceed the shutdown bounds. See [`docs/docs/overview/runtime.md`](docs/docs/overview/runtime.md#deployment-helm-chart).

```
helm template delivery-promise charts/delivery-promise \
  --set database.existingSecret=delivery-promise-db \
  --set kafka.brokers=kafka:9092 \
  --set config.consumerGroup=delivery-promise-consumer
bash charts/delivery-promise/tests/render_test.sh
python3 charts/delivery-promise/tests/test_service_selectors.py
```

The CI `helm-lint` job runs `ct lint` (pull requests); `chart-tests` runs the
render and selector tests.

### Running the MCP server in Kubernetes

The chart deploys the MCP server with `mcp.enabled=true` (plus `mcp.route.enabled=true` for the Kong route `/api/mcp/delivery-promise` -> `/mcp`) and the A2A agent with `a2a.enabled=true` (it defaults `A2A_AGENT_URL` to the release's in-cluster Service DNS; `a2a.agentUrl` overrides it; `a2a.route.enabled=true` adds the Kong route `/api/a2/delivery-promise` -> `/`). Both are read-only and unauthenticated by fleet decision — the in-cluster ClusterIP boundary is the access control.

## Operator micro-frontend (web/)

`web/` (ADR 0008) is the `delivery_promise_mfe` Module Federation remote for the warehouse console: four read-only screens (Promises of an order, one Offer, a node's capacity Books, the current Policy) over the REST GETs above. Dev/preview port **4013**, production base `/mfes/delivery-promise/` behind the Nginx web gateway, API base from the shell's `/config.json` (`apiOrigin` + `/api/delivery-promise`). `npm` runs only inside `web/`; `@warehouse/ui-kit` is a sibling checkout:

```
cd web && npm install && npm run dev     # :4013, proxies nothing; run cmd/api for data
npm run lint && npx tsc -b && npm test && npm run build
```

## Local development / quality gate

```
make check          # format, vet, build, lint, unit + handler + BDD tests (the pre-push gate)
make check-fast     # fmt-check, vet, arch-test + changed-package tests (Stop hook)
make coverage       # >= 90% over internal/domain and internal/application
make mutation       # gremlins, one run per internal/domain package but shared, plus analytics/report and application/requestfacts
make arch-test      # fitness tests
make integration    # testcontainers Postgres and Kafka (needs Docker)
make vuln           # govulncheck
```

lefthook (`lefthook install` once per clone) runs `fmt-check`, `vet`, `lint`
on pre-commit and `make check` on pre-push.

## Tests

- unit + handler tests: `make test` (`go test ./... -race`, CI job `test`,
  with the 90 % coverage gate in the same job)
- BDD acceptance: godog/Gherkin in `features/` (`make bdd`, CI job `bdd`)
- integration: testcontainers Postgres + Kafka (`make integration`, CI job
  `integration`; needs only Docker)
- mutation: gremlins per `internal/domain` package except `shared`, plus
  `internal/analytics/report` and `internal/application/requestfacts` (CI job `mutation-fast`;
  the exhaustive `mutation` job is scheduled)
- architecture fitness: `internal/architecture` (CI job `arch-test`)
- API contract lint (CI job `api-lint`), spec/model drift (`drift`,
  scheduled), `lint`, `guide-lint`, `complexity`, `vuln`, `web` (the
  vitest/oxlint/tsc suite of `web/`), `helm-lint` + `chart-tests` (chart),
  `docker-publish` + `release` (main only)

## Architecture Decision Records

Index: [`docs/adr/index.md`](docs/adr/index.md) — 29 ADRs (0001–0029): the
bounded context (0001), the aggregates, invariants and numbered assumptions
(0002), consumed contracts and local read models (0003), the CloudEvents
catalogue (0004), the outbox relay (0005), the HTTP adapter, consumer,
sweeper and readiness (0006), the read-only MCP server (0007), the console
remote (0008), the fleet observability standard (0009), the A2A agent (0010),
the delivery window's local time zone (0011), the fleet REST API guideline
(0012), agent authority levels and the complete MCP surface (0013), the
measured transit basis (0014), confirmed units staying decremented (0015),
the book charge following the locked node (0016), owner-aware availability and
promise netting (0017), the analytics read side (0018), batch delivery
estimates for listing pages (0019), promise calibration from the service's own
judgement (0020), the late-path sweep (0021), node eligibility for fast-tier
candidates (0022), the capacity band on offers (0023), the opt-in consolidated
tier (0024), a tracking number belonging to several assignments (0025), the
carrier-handoff service area promised without a delivery wave (0026), a pickup
point as the quoted destination (0027), out-of-order capacity and scorecard
facts never overwriting a newer one (0028), node status and listing
suppression following "newer time wins" with a terminal retired node (0029),
promise coverage per region in the quote-conversion report (0030), request-level
promise coverage from a best-effort fact (0032).

## License

[MIT](LICENSE).
