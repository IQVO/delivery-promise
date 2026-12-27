# ADR 0037: a customer-requested reschedule of the last leg

## Status

Accepted (2026-12-26). Part 1 (the read) is implemented; part 2 (the reschedule) is decided and not yet implemented.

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

### Part 2: the reschedule (not yet implemented)

`Promise.Reschedule` moves only a CONFIRMED promise, never earlier and never to a faster tier, triggered only by
customer-ordering's `DeliveryChangeApplied`. Same tier, `shipBy`, legs and PromiseBook, so no capacity moves; the new
`deliveryWaveId` and window are those of the first wave with room on the chosen local day, or the same clock window on
that day if the wave vanished. It publishes `PromiseRevised` with reason `CUSTOMER_REQUESTED`. The new window is the one
judged KEPT or BROKEN, and these promises are excluded from calibration samples.

## Consequences

- A listed day is not a reservation: it can be gone when the change is applied.
- Reported keeping can improve by rescheduling; the revision reason makes it countable.
- Redirecting to another destination is out of scope.
