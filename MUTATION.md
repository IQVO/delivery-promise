# Mutation testing

> Tool: gremlins v0.6.0, settings in `.gremlins.yaml` (one worker, timeout coefficient 30, thresholds
> `efficacy: 87`, `mutant-coverage: 94`, plain numbers). Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`
> section 4. Run: `make mutation` (the PR gate; CI job `mutation-fast` runs exactly this target) and
> `make mutation-full` (the whole `./internal/domain` tree; CI job `mutation`, weekly and on dispatch).

## What runs on every PR

`make mutation` runs gremlins once per package, each against the thresholds:

| Package | Class (PBT.md) | Why it is gated |
|---|---|---|
| `internal/domain/book` | A | PromiseBook aggregate |
| `internal/domain/offer` | A | DeliveryOffer aggregate |
| `internal/domain/promise` | A | Promise aggregate |
| `internal/domain/calendar` | B | business-time arithmetic |
| `internal/domain/policy` | B | versioned policy value |
| `internal/domain/requestfact` | B | request-fact reduction |
| `internal/domain/search` | B | witness-path search |
| `internal/analytics/report` | C | analytics read-model rules |
| `internal/application/requestfacts` | - | request-fact hand-off (queue, recorder) |

The domain list is a Make wildcard (`./internal/domain/*/` minus `shared`), so a new domain package is gated the day
it appears. `internal/domain/shared` is not gated on PRs (see below); it still runs in `make mutation-full`.

## The gate was dormant until this change

Until 2026-12-19 `.gremlins.yaml` held `efficacy: "87"` and `mutant-coverage: "94"`. gremlins v0.6.0 reads a quoted
threshold as 0, so the gate passed whatever the score. In that time `search` slipped to 85.56% efficacy and `shared`
to 91.30% mutator coverage, both under the documented gate, without a red build. The thresholds are now plain numbers
(same values, nothing lowered) and the measured scores below clear them. Proof that the gate is live now: gremlins on
`./internal/domain/shared` with the plain thresholds exits 11 with `ERROR: below mutant coverage-threshold`
(91.30% <= 94); with the quoted values the same run exited 0.

## Before and after (2026-12-19, `go clean -testcache` first, private GOCACHE, macOS)

Before = origin/develop at 44607f6; after = this branch.

| Package | Before killed/lived/not-covered | Before efficacy / coverage | After killed/lived/not-covered | After efficacy / coverage |
|---|---|---|---|---|
| book | 73 / 3 / 0 | 96.05% / 100% | 73 / 3 / 0 | 96.05% / 100% |
| calendar | 73 / 6 / 0 | 92.41% / 100% | 73 / 6 / 0 | 92.41% / 100% |
| offer | 32 / 2 / 0 | 94.12% / 100% | 34 / 0 / 0 | 100% / 100% |
| policy | 95 / 3 / 0 | 96.94% / 100% | 95 / 3 / 0 | 96.94% / 100% |
| promise | 133 / 2 / 0 | 98.52% / 100% | 134 / 1 / 0 | 99.26% / 100% |
| requestfact | 12 / 0 / 0 | 100% / 100% | 12 / 0 / 0 | 100% / 100% |
| search | 160 / 27 / 8 | **85.56%** / 95.90% | 171 / 18 / 6 | 90.48% / 96.92% |
| analytics/report | 91 / 0 / 0 | 100% / 100% | 91 / 0 / 0 | 100% / 100% |
| application/requestfacts | 25 / 0 / 1 | 100% / 96.15% | 25 / 0 / 1 | 100% / 96.15% |
| shared (not gated) | 104 / 1 / 10 | 99.05% / **91.30%** | 104 / 1 / 10 | 99.05% / 91.30% |

Counts with one TIMED OUT mutant (calendar `calendar.go:282:28`, search `consolidated.go:57:73`) leave it out of both
ratios, as gremlins does. The gated loop takes 9 minutes locally (`make mutation`, exit 0 with the plain thresholds) and took 7 minutes on the CI runner (develop, 2026-12-18, shared included); the CI job has `timeout-minutes: 30`.

What moved the numbers:

- offer: `TestNewAcceptsExactlyTheBoundedQuotesProp` draws the policy version length (0, 1, 64, 65) and the group
  number (0, 1, 100, 101) at their bounds: kills `validate.go:13:51` and `validate.go:32:32`.
- promise: the model draws `groupNo` at 0, `MaxLines` and `MaxLines+1`: kills `promise_recovery.go:34:56`.
- search: `TestAssessPathMatchesItsOracleProp` (dwell of the station's own leg, `lateness.go:87`, three mutants),
  `TestCarrierTransitIsOneSidedProp` (an equal measured carrier transit is not "measured", `carrier.go:64:65`),
  `TestRankHoldIsTheDocumentedLexicographicOrderProp` (legs and grade tie-breaks, `consolidated.go:131/133/137`, seven
  mutants, two of them formerly NOT COVERED).

## Mutants left alive, and why

Equivalent (no input can tell them apart) or message-only:

| Package | Location | Mutator | Reason |
|---|---|---|---|
| book | `book.go:107:19`, `book.go:107:21` | ARITHMETIC_BASE | `len(node)+1+len(pickup) > 2*MaxID+1` can never be true: both ids already passed `ValidID` (at most 64 each). Dead defensive guard, kept. |
| book | `share.go:20:16` | CONDITIONALS_BOUNDARY | `dayMinutes < 1` vs `<= 1`: with one day minute the DAY cap formula gives `min(value*window, value) = value`, the same as the early return. |
| policy | `policy.go:220:17`, `policy.go:223:17` (x2) | BOUNDARY / NEGATION | `sortedDeadlines` comparator: equal (tier, region) pairs cannot exist (validated), and Go's `slices.SortFunc` only asks `cmp < 0`, so the `> 0` branch never decides an order. |
| promise | `promise_restore.go:71:88` | ARITHMETIC_BASE | `i+1` inside the error message of a misnumbered revision: message-only. |
| calendar | `calendar.go:59:8`, `190:16`, `190:28`, `228:30`, `268:38`, `282:16` | BOUNDARY / INCREMENT / ARITHMETIC | unchanged by this PR; the 400-day horizon walks and the zero-minute edge (PBT.md Observations) where `<` and `<=` meet on the same instant. Not re-audited here. |
| search | `rank.go:25:13` | BOUNDARY | `len(cs) > MaxCandidates` vs `>=`: trimming exactly MaxCandidates candidates to MaxCandidates is the identity. |
| search | `search.go:96:68` (x2) | ARITHMETIC / INVERT | the tier-sort comparator of `requestedTiers`: every result is keyed by tier in a map, so the order and a duplicate tier are invisible. |
| search | `nominal.go:33:47`, `nominal.go:47:*`, `path.go:121:72`, `nominal.go:91:10`, `candidates.go:64:10`, `candidates.go:68:18`, `consolidated.go:111:26` | BOUNDARY / NEGATION | Dijkstra equal-key order and map-iteration tie-breaks on unique ids, `skip >= len` vs `>` where the slice below is empty either way, and the day-offset bound of the nominal window; equivalent or map-order dependent (one of them flips run to run). |
| search | `carrier.go:93:57`, `carrier.go:99:94`, `carrier.go:100:*` | ARITHMETIC / NEGATION | carrier-handoff candidate fields (buffer arithmetic with a zero buffer in every carrier fixture, `Direct`, `InRegion`) that no search test reads yet. Killable: a gap, listed for the next pass. |
| shared | `owner.go:35:92` | BOUNDARY | the owner-ref tie-break on unique refs. |

Not covered:

| Package | Location | Reason |
|---|---|---|
| search | `lateness.go:7:26`, `opening.go:53:*`, `search.go:21:25`, `search.go:22:26` | constant-folded expressions (`15*time.Minute`, `9*60`, `21*60`, `-24*time.Hour`): no runtime instruction to cover. |
| shared | `band.go:39:*`, `band.go:41:*` (6), `confidence.go:26:34`, `confidence.go:28:13` (4) | `case` expressions of tagless switches in `CapacityBandFor` and `NewConfidence`: Go's coverage profile does not instrument them, so gremlins counts them NOT COVERED although `TestCapacityBandForProp` and `TestConfidenceProp` exercise every arm. This caps shared at 91.30% mutator coverage, under 94. |
| application/requestfacts | `logsafe.go:35:22` | same tagless-switch artefact. |

## Open decision: `internal/domain/shared`

shared cannot reach the 94% mutator-coverage gate by testing: its ten NOT COVERED mutants are a coverage-profile
artefact. The fleet's fix is a behaviour-preserving rewrite of the two switches as if-chains (measured elsewhere at
89.91% -> 97.17%, HARNESS.md "Pitfall"), which is a production change and so not part of this test-only PR. Until the
owner takes that rewrite, shared stays out of `make mutation` and runs only in `make mutation-full`.
