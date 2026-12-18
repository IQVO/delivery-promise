# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzParseSkillRequestText` | `internal/adapters/inbound/a2a` | FuzzParseSkillRequestText: a text part holding any string never panics the request parser; an accepted request names a skill and came from valid JSON (or blank, which is the empty object and so carries no skill); a rejected one is |
| `FuzzSkillArguments` | `internal/adapters/inbound/a2a` | FuzzSkillArguments: arbitrary argument bytes to either skill never panic and always come back as a problem or a result, never both missing: unusable arguments are 400 and reach no use case; usable ones reach exactly one. |
| `FuzzParseBooksURI` | `internal/adapters/inbound/mcp` | FuzzParseBooksURI: an accepted URI names a non-empty node and a non-empty date without a slash and rebuilds to the same URI, so what a client sends is exactly what was parsed; everything else is an error that carries no ids. |
| `FuzzToolCallRawArguments` | `internal/adapters/inbound/mcp` | FuzzToolCallRawArguments: any JSON arguments to any tool name never panic the server and never poison the session: a well-formed call afterwards still comes back as the tool-level not-found of the read side, never a transport erro |
| `FuzzListPromiseBooksArguments` | `internal/adapters/inbound/mcp` | FuzzListPromiseBooksArguments: the node id and the date reach the use case exactly as sent (validation is the use case's job, not the adapter's), and a refusal from it is a tool error with its slug, never a transport error. |
| `FuzzEstimateDeliveryArguments` | `internal/adapters/inbound/mcp` | FuzzEstimateDeliveryArguments: the destination prefix, quantity and tier reach the use case exactly as sent; the adapter adds, drops and rewrites nothing. |
| `FuzzDecodeJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzContainsNULAgreesWithJSONStrings` | `internal/adapters/inbound/http` | FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by "u0000" is not a NUL). |
| `FuzzParseLocalTime` | `internal/adapters/inbound/http` | FuzzParseLocalTime: parseLocalTime accepts exactly what the OpenAPI pattern of localTime accepts, and the accepted value is the minute of the day it spells; nothing panics. |
| `FuzzValidKey` | `internal/adapters/inbound/http` | FuzzValidKey: an Idempotency-Key is valid exactly when it is 1-128 printable ASCII characters. |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzConsumerHandleEventData` | `internal/adapters/inbound/kafka` | FuzzConsumerHandleEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload never panics the domain consumer, and with a dead-letter sink the outcome is either handled (nil) or classified as poison (errPoison, whic |
| `FuzzConsumerHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzConsumerHandleRawMessage: any bytes at all on a topic never panic the domain consumer and are skipped (nil). |
| `FuzzAnalyticsConsumerHandleEventData` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerHandleEventData: a well-formed envelope around ANY data payload never panics the analytics consumer and never makes it return an error while the projection and the dead-letter topic never fail (a poison messag |
| `FuzzAnalyticsConsumerHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerHandleRawMessage: any bytes on the topic never panic the analytics consumer and never make it return an error (a non-CloudEvent is logged and skipped); nothing that is not a valid CloudEvent reaches the projec |
| `FuzzParseClock` | `internal/domain/calendar` | FuzzParseClock: an accepted clock is "HH:mm" with 00..23 and 00..59, and re-formats to itself; nothing panics. |
| `FuzzParseWeekday` | `internal/domain/calendar` | FuzzParseWeekday: only the seven English names, in any case, parse, and the result is the weekday of that name. |
| `FuzzValidID` | `internal/domain/shared` | FuzzValidID: any string either is a valid id by the grammar or is refused, and it never panics. |
| `FuzzValidPostalPrefixAndTimeZone` | `internal/domain/shared` | FuzzValidPostalPrefixAndTimeZone: the shape checks never panic and agree with their stated alphabets. |
| `FuzzConfidenceUnmarshalJSON` | `internal/domain/shared` | FuzzConfidenceUnmarshalJSON: any bytes either fail or give a confidence in [0,1] (or unknown for null), never a panic. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestPromiseStatusArgumentRulesProp` | `internal/adapters/inbound/a2a` | TestPromiseStatusArgumentRulesProp: promise_status needs exactly one of orderId and promiseId that is not blank, and calls the matching read with the value untouched; anything else is a 400 that reaches no read. |
| `TestBookCapacityArgumentRulesProp` | `internal/adapters/inbound/a2a` | TestBookCapacityArgumentRulesProp: book_capacity needs both nodeId and date not blank and passes both untouched. |
| `TestPaginateWalksEveryRowOnceProp` | `internal/adapters/inbound/http` | TestPaginateWalksEveryRowOnceProp: paginate takes rows in ANY order (the books handler hands it the repository's list), orders them by (sort, id), and walking its cursors from the first page returns every row exactly once, in that |
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestRedeliveryChangesNothingProp` | `internal/adapters/inbound/kafka` | TestRedeliveryChangesNothingProp: the topics are at-least-once. Any sequence of consumed topology events, with messages redelivered later in any order and any number of times (a stale NodeActivated after a NodeSuspended, say), lea |
| `TestOfferLifecycleModelProp` | `internal/domain/offer` | TestOfferLifecycleModelProp: a QUOTED offer is consumed only before it expires, expired only from expiresAt on, never both and never again; a refused call changes nothing and the persisted form always restores. |
| `TestClockRoundTripProp` | `internal/domain/calendar` | TestClockRoundTripProp: Clock and ParseClock are inverse on every minute of the day. |
| `TestBusinessTimeArithmeticProp` | `internal/domain/calendar` | TestBusinessTimeArithmeticProp: with operating time as the only clock, - AddBusinessMinutes(from, n) is never before from and the operating minutes in [from, result) are exactly n; - it is additive: adding a then b (b >= 1) equals |
| `TestDaysBetweenProp` | `internal/domain/calendar` | TestDaysBetweenProp: whole local calendar days are antisymmetric and additive along a chain of instants. |
| `TestValidIDMatchesItsGrammarProp` | `internal/domain/shared` | TestValidIDMatchesItsGrammarProp: an id is 1..64 characters of A-Z a-z 0-9 . _ : -, starting with a letter or a digit; the oracle is the regular expression of that sentence. |
| `TestValidTextNProp` | `internal/domain/shared` | TestValidTextNProp: text is valid exactly when it is non-empty, trimmed, within the rune limit and free of control characters. |
| `TestCapacityBandForProp` | `internal/domain/shared` | TestCapacityBandForProp: the band is decided by the exact rational used/share against 60% and 85% (big-integer oracle, so no rounding creeps in), is monotone in the use, and is refused when the book has no finite capacity. |
| `TestConfidenceProp` | `internal/domain/shared` | TestConfidenceProp: a known confidence is the clamped share rounded to three decimals, always in [0,1]; it survives a JSON round trip; the zero value and null are unknown, not zero. |
| `TestTierOrderProp` | `internal/domain/shared` | TestTierOrderProp: the ranks of the known tiers are 0..4 in order, the fallbacks obey propCheckFallbacks, and an unknown tier has rank -1 and no fallbacks. |
| `TestCalibrationBufferQuantileProp` | `internal/domain/search` | TestCalibrationBufferQuantileProp: the buffer is the smallest b >= 0 such that at least targetPercent% of the observations (a negative one counts as 0) have lateBy <= b; the oracle counts, it does not sort. |
| `TestGroupLinesPartitionProp` | `internal/domain/search` | TestGroupLinesPartitionProp: when grouping succeeds the groups obey propCheckGroups; when it fails some line is covered by no node, and no groups come back. |
| `TestChooseCarrierProp` | `internal/domain/search` | TestChooseCarrierProp: the chosen option is the best by propBetterCarrier, the input order is irrelevant, the input is not modified, and 0 or more than four options choose nothing. |
| `TestExpectedArrivalIsOneSidedProp` | `internal/domain/search` | TestExpectedArrivalIsOneSidedProp: a measured transit never promises earlier than the timetable, an adjusted arrival is exactly the timetable plus the extra measured minutes, and a pair with no measurement is never adjusted. |
| `TestHandicapProp` | `internal/domain/search` | TestHandicapProp: grade A, PROVISIONAL and no scorecard add nothing; B stretches the handling by a quarter, rounded up, and never shortens it; C and D skip one and two pickups and keep the handling. |
| `TestBookCapacityLedgerProp` | `internal/domain/book` | TestBookCapacityLedgerProp drives a book through arbitrary holds, confirmations, releases and closes. |
| `TestShareProp` | `internal/domain/book` | TestShareProp: the share is the tighter of the two bounds scaled by the percentage and rounded up, at least 1, at most MaxShare, and never shrinks when the percentage grows. |
| `TestThroughputOrdersProp` | `internal/domain/book` | TestThroughputOrdersProp: a cap carries nothing without a value or a window, at least one order otherwise, never shrinks when the window grows, and a DAY cap never carries more than its own value. |
| `TestPromiseLifecycleModelProp` | `internal/domain/promise` | TestPromiseLifecycleModelProp drives a promise through arbitrary sequences of every command with a clock that only moves forward, against the transition table written out as an oracle. |
| `TestMakeTermsProp` | `internal/domain/promise` | TestMakeTermsProp: Make accepts exactly the terms the invariants allow (valid tier and basis, NOMINAL only for STANDARD and CONSOLIDATED, shipBy before deliverByEarliest, deliverByEarliest <= deliverByLatest, a hold that is positi |
| `TestChooseOwnersProp` | `internal/domain/promise` | TestChooseOwnersProp: every line is covered by ONE owner that holds enough stock of its item (never a sum across owners); the operator wins when it covers; otherwise the covering seller with the most stock (ties: lowest ref); the  |
| `TestPublishAcceptsExactlyTheBoundedInputsProp` | `internal/domain/policy` | TestPublishAcceptsExactlyTheBoundedInputsProp: Publish accepts an input exactly when every parameter sits in its documented range (an omitted optional one takes its default) and no tier and region carry two deadlines; a refusal is |
| `TestPastDeadlineProp` | `internal/domain/policy` | TestPastDeadlineProp: the deadline of a tier in a region is the region's own if it has one, else the all-region one; with neither the tier is never past; a minute is past exactly when it is after the deadline. |

## Not covered, and why

- `search.Run` (the whole witness-path search) and `requestfact` have example, scenario and BDD tests only; the pure pieces around `Run` (grouping, calibration buffer, carrier choice, measured arrival, handicap) are covered above.
- REST handlers wired to Postgres (idempotency middleware, transactions, savepoints), the outbox relay and the Kafka run loop: integration tests (testcontainers) cover them; the property tests use the in-memory doubles.
- The projector's ordering across topics and partitions: not reproducible without a broker.

## Findings

- decodeJSON (REST) and the A2A decodeStrict accepted a body with a stray closing bracket (`{}}`); fixed with the second-token-is-EOF check.
- parseLocalTime (REST `orderDeadlines[].localTime`) took a signed hour or minute (`+1:05`, `01:+5`) because `strconv.Atoi` accepts a sign, although the OrderDeadline pattern of apis/openapi.yaml is `^([01][0-9]|2[0-3]):[0-5][0-9]$`; fixed in its own commit, crashers kept as seeds in `internal/adapters/inbound/http/testdata/fuzz/FuzzParseLocalTime`. Found by `FuzzParseLocalTime`.

## Observations (behaviour kept; not changed by this PR)

- `calendar.Schedule.AddBusinessMinutes(x, 0)` at an instant of closed time (including exactly the closing minute) waits for the next opening, and `SubBusinessMinutes(to, 0)` of an instant before that day's opening returns the previous day's closing instant. Consequences: `Add(Add(x, a), 0) != Add(x, a)` when the sum lands exactly on closing, and `Add(Sub(to, 0), 0)` can be after `to`. The two are stated as inverse for at least one minute and the properties assert exactly that; nothing in the repo relies on the zero case today (`search.OpeningFor` passes the node's declared handling time). Whether a zero handling time should be a no-op instead is a behaviour decision for the owner.
- Additivity of `AddBusinessMinutes` holds only inside the 400-day `Horizon` of each call (a sum that does not fit answers false while the parts may succeed); the property is stated for sums that fit.
- The Kafka consumer fuzz targets use in-memory doubles that never fail, so every non-nil outcome must be `errPoison`. Nothing retryable was found in the first sessions (no oracle exception was needed here, unlike a consumer that retries an unknown id).
