# ADR 0036: Observability standard v2

## Status

Accepted (2026-12-25). Extends ADR 0009.

## Context

ADR 0009 gave every binary OTel setup, trace ids in logs, one HTTP chain,
outbox trace headers and consumer spans. It left gaps: Postgres queries and MCP
tool calls had no span, neither the relay nor the dead-letter writer opened a
producer span, `/readyz` polls were traced and measured, a client-chosen A2A
skill id could become a span name, and a payload that failed to decode was
quoted whole (by the CloudEvents SDK's error) in logs, spans and the
`x-dlq-error` header.

## Decision

- **Postgres.** Every pgxpool has the `otelpgx` tracer (statement text, never
  bound values) and `otelpgx.RecordStats`.
- **Kafka.** One `<topic> publish` producer span per published message: the relay
  parents it to the trace stored on the outbox row, a dead letter to the failed
  consume span. The message's `traceparent` is replaced by that span.
- **Failures.** A failed consume or publish carries its span context out
  (`adapters/tracectx`), so the caller's log line has `trace_id`.
- **Agents.** One `mcp.tool <name>` span per `tools/call` and one
  `a2a.skill <id>` span per skill run. Names outside the advertised sets become
  `unknown`, and no error text that can quote the caller goes on the span.
- **Probes.** `/healthz` and `/readyz` open no span, no request metric and no
  access line.
- **Decode errors** name the field and expected type, or the syntax offset,
  never the content.
- This service makes no outbound HTTP call, so there is no HTTP client to wrap.
  A future one must use `otelhttp.NewTransport` and keep query strings and
  personal data out of `url.full`.

## Consequences

- A request, its queries, the events it published and their consumers are one
  trace.
- The relay rewrites `traceparent` on publish; the payload and CloudEvents
  attributes are unchanged.
