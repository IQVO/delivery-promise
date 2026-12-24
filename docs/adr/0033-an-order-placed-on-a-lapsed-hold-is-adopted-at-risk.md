# ADR 0033: An order placed on a lapsed hold is adopted at risk

## Status

Accepted (2026-12-13). Refines ADR 0002 (E7, the reconciling ConfirmPromise) and builds on the at-risk revise loop
(RepromiseOnRisk, ADR 0002 G10). This change is additive:
- `PromiseAtRisk.reason` gets one new free-text value, `HOLD_LAPSED`.
- No event, field, topic, REST route, table or migration is added.
- The promise snapshot shape is unchanged.

## Context

customer-ordering confirms a promise synchronously when the order is placed. `CustomerOrderPlaced` then reconciles that
confirm (E7). When the order arrives after the hold lapsed, the confirm is refused (`ErrPromiseHoldExpired` while the
promise is still PROVISIONAL, `ErrPromiseClosed` once the release sweep has made it RELEASED). The consumer only logged
"order placed on a dead promise" and went on. The order kept a group whose promise would never be shipped, revised or
judged. Nobody told the customer, and no capacity was held for the group. The event storming board listed this as a hot
spot.

Three options:

1. Re-promise synchronously in the consumer.
2. Answer with `PromiseUnkeepable` at once.
3. Adopt the promise into the existing at-risk revise loop.

Option 1 duplicates the search-and-book logic of RevisePromise. Option 2 gives up on groups that still have a feasible
path.

## Decision

### 1. `AdoptLapsed`

A new promise command, `AdoptLapsed(orderId, groupNo, now)`, is allowed from two states:
- RELEASED with release reason `HOLD_EXPIRED`;
- PROVISIONAL past `holdExpiresAt`, when the release sweep has not run yet.

The PROVISIONAL promise is released first, in the same unit of work. The use case calls the release (`PromiseReleased`,
the provisional unit goes back to its book) and saves before it adopts, because each Save takes the next version only.

`AdoptLapsed` then does four things:
- sets the order and group;
- records `confirmedAt` as the adoption instant. Stock netting (ADR 0015, `ConfirmedHolds`) then counts the order's units
  until a listing figure newer than that instant plus the reservation lag lands. Without it, netting would fall back to
  `holdExpiresAt`, an instant before the order existed, and a figure computed before the warehouse reserved the order
  would be trusted;
- moves the promise to AT_RISK with reason `HOLD_LAPSED`;
- raises `PromiseAtRisk`.

A repeat for the same order and group is a no-op. Any other order or group, or a PROVISIONAL promise still inside its
hold, is an illegal transition. CANCELLED, KEPT and BROKEN promises are closed: the consumer still logs them at WARN and
goes on.

### 2. The revise loop takes it from there

`OnCustomerOrderPlaced` returns the adopted ids, and `ReviseAll` runs on them after the commit. A failure is left to the
`RepriceAtRisk` sweeper. RevisePromise either finds a path and books it (`PromiseRevised`, back to CONFIRMED), or raises
`PromiseUnkeepable` once. customer-ordering then cancels the group, and its `CustomerOrderCancelled` cancels the promise.

### 3. A promise that holds no capacity

An adopted promise holds nothing in any book: its provisional unit was given back on release. It keeps
`releaseReason = HOLD_EXPIRED` as the marker (`HoldsCapacity()` is false). Restore accepts a release reason on an active
promise only when the promise is AT_RISK with `HOLD_LAPSED`.

Before this decision, three paths assumed every active promise held a confirmed unit:
- `moveCapacity` booked nothing when the candidate book was the promise's own book. Otherwise it called
  `ReleaseConfirmed` on the old book, which fails with `ErrCapacityUnderflow` or takes another promise's unit.
- `cancel` released a confirmed unit.
- `moveChargeTo` (rehome on lock) moved a charge.

For a promise that holds no capacity:
- `moveCapacity` books the candidate book (Hold, then ConfirmHold), the same book included, and releases nothing.
- `cancel` cancels without touching a book.
- `moveChargeTo` does nothing. The re-promise books on the locked node (`reviseOptions.onlyNode`).
- `Revise` clears the marker once capacity is booked.

### 4. Metric

The counter `deliverypromise.lapsed_hold.adopted` (Prometheus `deliverypromise_lapsed_hold_adopted_total`) counts one
per adopted promise. It is an optional `ports.RecoveryMetrics` implemented by the telemetry `LateRiskMetrics`, so a Deps
without it records nothing.

## Consequences

- An order placed late gets a live promise or an explicit `PromiseUnkeepable`, never a silent dead one.
- Consumers see `HOLD_LAPSED` in `PromiseAtRisk.reason`. customer-ordering stores the reason as free text
  (`reasonOrDefault`), and no other context consumes `PromiseAtRisk` in code.
- An adopted promise can be revised onto the same witness it was quoted on, if that book still has room.
- The snapshot is unchanged: an adopted promise written by this version restores in an older one only as AT_RISK. An
  older version would still mis-handle its capacity, so do not roll back across this change while adopted promises are
  open.
