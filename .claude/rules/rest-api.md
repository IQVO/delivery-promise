---
paths:
  - "internal/adapters/inbound/http/**"
  - "apis/openapi*.yaml"
  - "apis/openapi/**"
---

# REST API (inbound adapter)

Route -> use case, kept in sync with `apis/openapi.yaml`. Routes are registered in
`internal/adapters/inbound/http/server.go` `NewRouter`, handlers are in `handlers.go`,
the wiring is `cmd/api/main.go` `run`:

- `POST /delivery-quotes` -> `QuoteDeliveryOffers` (200; `Idempotency-Key` optional)
- `POST /delivery-estimates` -> `EstimateDeliveries` (200; SAFE, stores nothing, registered WITHOUT the
  Idempotency-Key middleware: a sent key is ignored; up to 50 items; ADR 0019)
- `GET /delivery-offers/{offerId}` -> `GetOffer`
- `POST /promises` -> `MakePromise` (201; a replay of the same offer answers 200)
- `GET /promises/{promiseId}` -> `GetPromise`
- `GET /promises?orderId=` -> `ListPromisesByOrder` (`{"items":[...]}`)
- `GET /promises/{promiseId}/later-days` -> `LaterDays` (`{"days":[...]}`; read only, empty when the promise cannot move; ADR 0037)
- `POST /promises/{promiseId}/confirmations` -> `ConfirmPromise` (body `{orderId, groupNo}`; repeating it is a no-op)
- `POST /promises/{promiseId}/cancellations` -> `CancelPromise` (no body; CONFIRMED/AT_RISK -> CANCELLED and the confirmed hold is released; an already CANCELLED promise is a 200 no-op; PROVISIONAL, KEPT, BROKEN or RELEASED is 409 `illegal-transition`; ADR 0002 A30)
- `GET /promise-books?nodeId=&date=` -> `ListPromiseBooks`
- `POST /promise-policies` -> `PublishPromisePolicy` (201)
- `GET /promise-policies/current` -> `CurrentPolicy`
- `GET /healthz` (liveness), `GET /readyz` (readiness): not business operations.
- Not served by `cmd/api`: the read-only `GET /reports/...` routes (tag `reports`, `cmd/dp-reports`, `internal/adapters/inbound/reportshttp`, ADR 0018; rules in `.claude/rules/analytics.md`).

## Conventions

- **Errors** are RFC 9457 `application/problem+json`: `type` is
  `https://retailnetwork.example/problems/<slug>` (`errors.go` `problemCatalogue`),
  plus `title`, `status`, `detail`, `instance`. Shared: `not-found` 404,
  `illegal-transition` 409, `concurrent-update` 409, `validation-failed` 422; one
  slug per model `Err...` (`promise-capacity-exhausted`, `book-closed`,
  `offer-not-quotable`, `promise-hold-expired`, `promise-closed`,
  `revision-moves-earlier`, `group-spans-nodes`, `invalid-promise-terms`,
  `nominal-basis-not-allowed-for-tier`); an unmapped error is an opaque 500
  `internal-error`. A new `Err` needs a catalogue row and a row in
  `handlers_test.go` `TestEveryDomainErrorIsItsDocumentedProblem`.
- **Idempotency-Key** is required on `POST /promises`, `POST /promises/{id}/confirmations`,
  `POST /promises/{id}/cancellations` and `POST /promise-policies` (`idempotency.go`), optional on the quote. The key is
  global (looked up by key alone); same key + same body replays the first response with
  `Idempotency-Replayed: true`, same key + other body is 409
  `idempotency-key-reused`, a missing key 400 `idempotency-key-required`; keys live
  24 h in `idempotency_keys`. The handler runs in a SAVEPOINT. Every catalogue entry
  declares a replay class (`errors.go`, ADR 0031; no class fails
  `TestEveryCatalogueEntryDeclaresAReplayClass`): a FINAL refusal is stored but leaves no
  writes, an OUTCOME refusal commits its writes with the stored answer, a RETRYABLE refusal
  releases the key (rollback, nothing stored, a retry executes), and a 5xx is never stored.
  Classify a new `Err` in the catalogue row, ADR 0031's table and the `release the key
  (RETRYABLE)` sentence of `apis/openapi.yaml`. A new state-changing route registers
  through `Server.idempotent`, never a bare `r.Post`; only a SAFE route that stores
  nothing (`POST /delivery-estimates`) is a bare `r.Post`.
- **NUL** (U+0000) is rejected before anything else (`nul.go`).
- Bodies are decoded strictly (`decodeJSON`): unknown fields are 400
  `malformed-request`; a value the domain refuses is 422.
- **Handlers hold no business logic**: decode, call a use case, encode the view.
- **Middleware** order (`NewRouter`, ADR 0009): `RequestID`, otelchi, otelchimetric,
  `requestlog.RequestLogger`, then this adapter's `Recoverer` (a panic becomes a 500
  problem and is logged as such), then `rejectNUL` and the routes.
- **Auth**: none. REST is unauthenticated, as in the rest of the network
  (`internal/architecture/fitness_test.go` `TestNoAuthMiddlewareReintroduced` keeps it so).
- Unit tests (`handlers_test.go`) drive the router over a fake `API`; the real
  middleware is proven on Postgres in `idempotency_integration_test.go`, the whole
  service in `cmd/api/e2e_integration_test.go`.
