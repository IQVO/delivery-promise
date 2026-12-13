# ADR 0034: A predicted-late risk that recovers is cleared

## Status

Accepted (2026-12-13). Refines ADR 0021 (the late-risk sweep). It replaces that ADR's rule that a PREDICTED_LATE promise
stays AT_RISK until it is judged. Additive: one new integration event, `PromiseRiskCleared`. No field, topic, REST route,
table or migration is added.

## Context

ADR 0021 flags a CONFIRMED promise AT_RISK with reason `PREDICTED_LATE` when a departure of its witness path is past its
expected arrival plus `search.LateRiskGrace` with no arrival seen. `RepriceAtRisk` leaves such a promise alone while its
window is still reachable. It re-promises the promise only once the window is not reachable any more.

Nothing ever took the flag back. When the late load did arrive (a `LoadArrived` with its `departureId`), `reachable()`
saw a path that was no longer late and kept the promise alone. The promise stayed AT_RISK until it was judged. A
customer-facing at-risk signal stayed on for an order that was on time again.

## Decision

### 1. `ClearRisk`

A new promise command, `ClearRisk(reason, now)`, moves an AT_RISK promise back to CONFIRMED on the same terms and raises
`PromiseRiskCleared`. The rules:
- Only `PREDICTED_LATE` can be cleared: any other reason is a validation error.
- The promise must be AT_RISK with that reason. It must not be unkeepable: once `PromiseUnkeepable` was raised, the
  answer stands.
- A promise already CONFIRMED is a no-op.
- Any other state is an illegal transition, or closed.

### 2. The late-risk sweep clears what recovered

`FlagPredictedLate` gets a second half. After it flags, it pages through the AT_RISK promises and clears each one that
meets every condition below:
- it is flagged `PREDICTED_LATE` and is not unkeepable;
- it has no carrier witness (ADR 0026: those are never flagged here);
- its witness path is intact: every departure it names is still scheduled and not cancelled;
- its path is no longer late (`search.AssessPath` at the pass's `now`).

Each clear is its own unit of work and re-reads the promise first. A path that lost a leg is left to RevisePromise. A
`legs()` view that skips a cancelled departure would otherwise look on time. Paging steps back by the number cleared on
the page, because a cleared promise leaves the AT_RISK list.

### 3. `PromiseRiskCleared`

The event is `com.retailnetwork.commerce.delivery-promise.promise.PromiseRiskCleared`:
- stream `events`;
- subject and key = `promiseId`;
- dataschema `urn:retailnetwork:delivery-promise:events:PromiseRiskCleared:v1`;
- data `{promiseId, orderId, groupNo, clearedReason, clearedAt}`.

It is in the ADR 0004 catalogue and in `apis/asyncapi.yaml` with `x-no-consumer-reason`. A customer-ordering consumer
that clears its at-risk signal is a separate follow-up in that context. The analytics projector acknowledges the event
without projecting it.

### 4. Metric

The counter `deliverypromise.predicted_late.cleared` (Prometheus `deliverypromise_predicted_late_cleared_total`) counts
one per risk cleared. Read it next to `deliverypromise_predicted_late_flagged_total`: when the ratio is high, most late
loads catch up within their slack.

## Consequences

- A promise flagged on a late load that then arrives is CONFIRMED again in the next sweep (`SWEEP_INTERVAL`).
- A promise can be flagged and cleared more than once if its path keeps going late and recovering. Each flag and each
  clear is an event.
- A second risk replaces a `PREDICTED_LATE` flag. Suppose a promise is AT_RISK only because its path runs late, and
  another risk arrives (`NODE_UNSOURCEABLE`, `PACKAGE_EXCEPTION`, `BOOKING_*`, a cancelled departure or wave). FlagAtRisk
  then takes the new reason and raises `PromiseAtRisk` again, as it does for any new flag. Consumers keep reading the last
  reason. The clear pass only ever clears `PREDICTED_LATE`, so a real risk whose revise failed is left to the
  `RepriceAtRisk` sweeper, never cleared away. Any other AT_RISK reason, `HOLD_LAPSED` included, keeps its first reason as
  before.
- Until customer-ordering consumes `PromiseRiskCleared`, its at-risk signal for the group stays on after a clear, as it
  did before this decision.
