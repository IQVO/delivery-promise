# ADR 0037: a customer-requested reschedule of the last leg

## Status

Accepted (2026-12-26). Part 1 (the read) and part 2 (the reschedule, 2026-12-27) are implemented.

## Context

After checkout a shopper can only cancel. The retail network will let a shopper move the delivery of a shipment group to
a later day. customer-ordering owns the request and its eligibility table (its ADR 0023), last-mile-delivery holds the
package before induction, and this context owns the promised window. Before offering a day, customer-ordering needs to
know which days the delivery station can take.

## Decision

### Part 1: the later days (read)

1. `GET /promises/{promiseId}/later-days` answers `{"days":[{deliveryDay, windowStart, windowEnd, timeZone}]}`. It is
   the only synchronous read of the flow; it writes, holds and reserves nothing and publishes no event.
2. A day is a local date of the delivery station of the promise's wave. It is after the local date of the promised
   window and at most **7 days after today**, so it stays inside the eight days the read models are loaded for.
3. A day is listed when the station has a wave that day that is scheduled, not cancelled, has room and has an induct
   cutoff still ahead. Its window is that of the first such wave (induct cutoff, then window end). The room is
   advisory.
4. `days` is empty when the promise is not CONFIRMED (AT_RISK included), is CONSOLIDATED, has no delivery wave
   (carrier hand-off, ADR 0026, or NOMINAL), or was quoted to a pickup point (ADR 0027). The only error is
   `not-found`.
5. To know the last one, the offer now records that its quote named a pickup point (a boolean in the offer snapshot;
   no migration, no id). Offers persisted before this read as home deliveries; customer-ordering also excludes pickup
   orders.
6. No MCP tool and no A2A skill: the only caller is customer-ordering over REST. The curated tool set of ADR 0007 and
   its amendments is unchanged.

### Part 2: the reschedule

7. The only trigger is customer-ordering's `DeliveryChangeApplied`, consumed with the inbox. It names `promiseId`,
   `orderId`, `groupNo` and `notBeforeDate`; a date that is not a date or a `groupNo` below 1 is dead-lettered.
8. `Promise.Reschedule` moves only a CONFIRMED promise with a delivery wave that is not CONSOLIDATED. Same tier,
   `shipBy`, basis, legs and PromiseBook, so no capacity moves.
9. The new `deliveryWaveId` and window are those of the first wave on that station local day that the read of part 1
   would take (scheduled, not cancelled, room, induct cutoff ahead). If the offered wave vanished, the current clock
   window is shifted to the day and the witness keeps its wave.
10. It appends a revision and publishes `PromiseRevised` with reason `CUSTOMER_REQUESTED`.
11. The change is skipped with a warning, and the old window stands, when the promise is unknown or names another order
    or group, is not CONFIRMED (AT_RISK included), is already on or after that day, or the window would not end later.
    A redelivery or a second event for the same day therefore changes nothing.
12. The new window is the one judged KEPT or BROKEN. A rescheduled promise is never a calibration sample, even if a
    later re-promise moves it again.

## Consequences

- A listed day is not a reservation: it can be gone when the change is applied.
- Reported keeping can improve by rescheduling; the revision reason makes it countable.
- Redirecting to another destination is out of scope.
