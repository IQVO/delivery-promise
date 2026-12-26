# ADR 0038: disruption delay in quotes and a clearable DISRUPTION risk

## Status

Accepted (2026-12-26). Extends the hold-and-clear rule of ADR 0021 and ADR 0034 to a second reason. ADR number 0037 is
reserved for another item in flight.

## Context

node-topology now publishes `DisruptionDeclared`, `DisruptionRevised` and `DisruptionEnded` (its ADR 0024): a scope of
node, lane and region ids, a span and an expected delay. A span that runs out publishes nothing. A candidate's witness
names its departures, and every departure carries a lane, so this service can tell what a path uses. Before this ADR only
a PREDICTED_LATE risk could be cleared: any other AT_RISK promise was re-promised at once, which moves its date later for
good.

## Decision

1. **Read model** `rm_disruptions` (migration 0011), always projected. The higher revision wins; an ending is terminal,
   even when it arrives before the declaration.
2. **Policy field** `disruptions`: `off` (default, also when omitted) or `apply`. Off, quotes, promises and published
   bytes are as before.
3. **Matching.** A path is disrupted when a span overlaps the time it uses an element: a departure's lane while it moves,
   its origin from cutoff to departure, its destination at arrival; the fulfilment node from now to the pickup cutoff; the
   delivery station's window (or a carrier's handoff node while the carrier has the parcel); a region through its member
   nodes and the destination area's region. The delay is the **maximum** of the matching disruptions, applied once to the
   final arrival, where the calibration buffer is added. A delayed offer carries no confidence. No search for another
   route: ranking picks among pickups and nodes.
4. **Existing promises.** A disruption sweep (each sweeper tick, before the re-promise) flags `DISRUPTION` the CONFIRMED
   promises whose delayed arrival misses `deliverByLatest`. Flagging and clearing are done by the sweep only, so one
   place covers new declarations, revisions, promises confirmed later and a policy switched on. It takes at most one
   sweep interval.
5. **Hold and clear.** A DISRUPTION promise is not re-promised while the delay still makes it miss and
   `now < deliverByLatest`. When the window is reachable again (ending, revision, span run out, or policy `off`) it is
   CONFIRMED on the same terms and `PromiseRiskCleared` (`clearedReason: DISRUPTION`) is published. Otherwise the normal
   re-promise runs.
6. **Precedence.** A harder reason replaces DISRUPTION; DISRUPTION replaces PREDICTED_LATE; PREDICTED_LATE never replaces
   DISRUPTION.
7. **CLOSURE** excludes no path: hard stops remain `LaneClosed` and `NodeSuspended`.
8. **Calibration** ignores the judgement of a promise whose path a declared disruption touched since it was made, while
   the policy applies disruptions.

## Consequences

- A held promise may miss its date; nothing is re-promised while the disruption may still end.
- A NOMINAL path names no departure, so a lane disruption does not reach it; node and region disruptions do.
- A span that ran out while a load is really late does not clear the risk: the promise is re-promised or flagged as late
  in the usual way.
- Disruption events published before this is deployed are not replayed: they were skipped as unknown types.
- The sweep reads every CONFIRMED promise while a disruption is active, as the late-risk sweep already does.
- Not done: a disruption flag on the analytics judgement facts (the "late with a disruption declared first" figure).
