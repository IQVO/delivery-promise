---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

The decisions of `delivery-promise`, in the order they were taken. The ADR bodies are immutable; a changed decision gets a new ADR that supersedes the old one. The *Status* column is copied from each ADR's own `## Status` section.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](./0001-delivery-promise-bounded-context.md) | Delivery Promise is a bounded context of the retail network | Accepted (bootstrap) |
| [0002](./0002-aggregates-and-invariants.md) | the DeliveryOffer, Promise, PromiseBook and PromisePolicy aggregates, their invariants and the assumptions the model left open | Accepted (2026-10-23) |
| [0003](./0003-consumed-contracts-and-local-read-models.md) | consumed contracts, local read models and relationships | Accepted (2026-10-23) |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-23) |
| [0005](./0005-outbox-relay-and-attempt-cap.md) | the outbox relay, its attempt cap and the CloudEvents encoder | Accepted (2026-10-23) |
| [0006](./0006-http-adapter-consumer-and-readiness.md) | the HTTP adapter, the consumer, the sweeper and readiness | Accepted (2026-10-23) |
| [0007](./0007-mcp-server-adoption.md) | a read-only MCP server | Accepted (2026-10-24) |
| [0008](./0008-console-remote.md) | a warehouse-console web remote | Accepted (2026-10-24) |
| [0009](./0009-fleet-observability-standard.md) | the fleet observability standard (logs, metrics, traces) | Accepted (2026-10-26) |
| [0010](./0010-a2a-inbound-adapter.md) | A2A inbound adapter | Accepted (2026-10-29) |
| [0011](./0011-the-delivery-window-names-its-local-time-zone.md) | the delivery window names its local time zone | Accepted (2026-10-30) |
| [0012](./0012-adopt-the-fleet-rest-api-guideline.md) | adopt the fleet REST API guideline | Accepted (2026-11-01) |
| [0013](./0013-agent-authority-levels-and-complete-mcp-surface.md) | agent authority levels and complete MCP surface | Accepted (2026-11-02) |
| [0014](./0014-measured-transit-basis.md) | measured-transit promising (basis MEASURED) | Accepted (2026-11-05) |
| [0015](./0015-confirmed-units-stay-decremented.md) | confirmed units stay decremented until the feed that accounts for them lands | Accepted (2026-11-05) |
| [0016](./0016-book-charge-follows-the-locked-node.md) | the PromiseBook charge follows the node order-sourcing locks | Accepted (2026-11-05) |
| [0017](./0017-owner-aware-availability-and-promise-netting.md) | Owner-aware availability and promise netting | Accepted (2026-11-08) |
| [0018](./0018-analytics-read-side.md) | Analytics read side | Accepted (2026-11-09) |
| [0019](./0019-batch-delivery-estimates-for-listing-pages.md) | Batch delivery estimates for listing pages | Accepted (2026-11-09) |
| [0020](./0020-promise-calibration-from-the-services-own-judgement.md) | promise calibration from the service's own judgement | Accepted (2026-11-09) |
| [0021](./0021-a-sweep-flags-promises-whose-locked-path-is-running-late.md) | a sweep flags promises whose locked path is running late | Accepted (2026-11-09) |
| [0022](./0022-fast-tier-candidates-are-filtered-on-node-eligibility.md) | fast-tier candidates are filtered on node eligibility | Accepted (2026-11-09) |
| [0023](./0023-offers-carry-a-capacity-band.md) | Offers carry a capacity band | Accepted (2026-11-09) |
| [0024](./0024-an-opt-in-consolidated-tier-with-a-customer-chosen-delivery-day.md) | An opt-in CONSOLIDATED tier with a customer-chosen delivery day | Accepted (2026-11-10) |
| [0025](./0025-a-tracking-number-may-belong-to-several-assignments.md) | A tracking number may belong to several assignments | Accepted (2026-11-10) |
| [0026](./0026-a-carrier-handoff-service-area-is-promised-without-a-delivery-wave.md) | A carrier-handoff service area is promised without a delivery wave | Accepted (2026-11-13) |
| [0027](./0027-a-pickup-point-as-the-quoted-destination.md) | A pickup point as the quoted destination | Accepted (2026-11-13) |
| [0028](./0028-out-of-order-capacity-and-scorecard-facts-never-overwrite-a-newer-one.md) | Out-of-order capacity and scorecard facts never overwrite a newer one | Accepted (2026-11-14) |
| [0029](./0029-node-status-and-listing-suppression-newer-time-wins-retired-is-terminal.md) | Node status and listing suppression follow "newer time wins", and a retired node is terminal | Accepted (2026-11-15) |
| [0030](./0030-promise-coverage-per-region-in-the-quote-conversion-report.md) | Promise coverage per region in the quote-conversion report | Accepted (2026-11-18) |
| [0031](./0031-every-problem-type-has-a-replay-class.md) | Every problem type has a replay class; a retryable refusal is not stored under its Idempotency-Key | Accepted (2026-11-18) |
| [0032](./0032-request-level-promise-coverage-from-a-best-effort-fact.md) | Request-level promise coverage from a best-effort fact | Accepted (2026-11-19) |
| [0033](./0033-an-order-placed-on-a-lapsed-hold-is-adopted-at-risk.md) | An order placed on a lapsed hold is adopted at risk | Accepted (2026-12-13) |
| [0034](./0034-a-predicted-late-risk-that-recovers-is-cleared.md) | A predicted-late risk that recovers is cleared | Accepted (2026-12-13) |
| [0035](./0035-consumers-wait-for-their-topics-before-joining.md) | the two Kafka group consumers wait for their topics to exist before building their reader and joining their group (kafka-go joins inside `NewReader`; a topic missing then is never picked up): metadata poll, 250 ms to 5 s backoff, no upper bound, never creates the topic, `/readyz` unchanged; red-first integration test | Accepted (2026-12-14) |
| [0036](./0036-observability-standard-v2.md) | Observability standard v2: traced pools, producer and MCP tool spans, probe exclusion, decode errors that never quote a payload | Accepted (2026-12-25) |
| [0037](./0037-a-customer-requested-reschedule-of-the-last-leg.md) | A customer-requested reschedule of the last leg: the later-days read (reschedule not yet implemented) | Accepted (2026-12-26) |
| [0038](./0038-disruption-delay-and-a-clearable-disruption-risk.md) | Disruption delay in quotes and a clearable DISRUPTION risk (policy `disruptions`, off by default) | Accepted (2026-12-26) |
