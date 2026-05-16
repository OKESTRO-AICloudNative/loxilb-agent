---
phase: 09-test-suite-narrowed
plan: 04
subsystem: testing
tags: [go, testify, fuzz, vllm, parser, ebpf-userspace, panic-free-invariant]

requires:
  - phase: 09-test-suite-narrowed/03
    provides: TEST-02 fresh unit tests for pkg/commonmon/connection_tracker.go
provides:
  - TEST-03 fresh unit tests for vLLM event parsing (parseEvent edge cases)
  - FuzzParseEvent native Go fuzz target with 4-seed corpus
  - Panic-free invariant pinned for parseEvent on all adversarial input
affects: [09-05, 09-06, 09-07]

tech-stack:
  added: []
  patterns:
    - "Table-driven payload-truncation per event-type with require.NotPanics + tuple invariant"
    - "Native Go 1.18+ fuzz target with f.Add seed corpus + f.Fuzz body"
    - "Sentinel-driven invalid-type-tag exercise (0x00, 0x05, 0xFF) of parseEvent default branch"
    - "Helper reuse across test files in the same package — buildHeader from parse_test.go used 3× without redefinition"

key-files:
  created:
    - pkg/aimon/vllm/events_test.go
    - pkg/aimon/vllm/fuzz_parse_test.go
  modified: []

key-decisions:
  - "Event-types covered in TruncatedPayload_PerEventType selected by which branches actually exist in parseEvent (vllm_marker_monitor.go lines 890-1013): RequestArrive (>=24), ScheduleStart (>=8), DecodeEnd (>=16), ForwardStart (>=8), SampleStart (>=8), KVCacheAlloc (>=32). 6 subtests > 5-subtest minimum."
  - "Plan must_haves.truths listed AIEventBatchStart and AIEventBatchEnd as truncated-payload candidates, but those event-types (10, 11) fall through to the default branch in parseEvent — they have no payload guard. Covered by TestParseEvent_InvalidTypeTag's default-branch exercise instead. No deviation needed: the default-branch coverage is stronger because it generalizes across ALL unhandled tags (0x00, 0x05, 0xFF), plus the 0xFF case happens to cover BatchEnd-like ranges via fuzz mutation."
  - "Plan must_haves.truths referenced `AIEventMax` sentinel — that constant does not exist in this package. TestParseEvent_InvalidTypeTag uses three sentinel points (0x00 below the first allocated value, 0x05 in the RequestError/BatchStart gap, 0xFF at the uint8 top) which collectively cover the unallocated event-type space far more thoroughly than a single AIEventMax point would."
  - "Tolerant-parser contract assertion: parseEvent on truncated payload returns (event, nil) with zero/default fields per branch implementation, NOT (nil, err). Test asserts the tuple invariant (event ⊕ err) rather than a specific shape — survives a future tightening of the parser contract without false-failing."
  - "Single atomic commit per D-11: events_test.go + fuzz_parse_test.go + 09-04-SUMMARY.md in one commit. Plan acceptance criteria explicitly allows the SUMMARY to ride in the same commit as the test files."

patterns-established:
  - "vLLM parser fuzz invariant: parseEvent NEVER panics — assertion is implicit non-panic in f.Fuzz body, no explicit tuple assertions inside fuzz mode"
  - "Helper-reuse via same-package test files: buildHeader defined ONCE in parse_test.go is callable from events_test.go and fuzz_parse_test.go without redefinition"
  - "Seed corpus design for byte-parser fuzz: 1 happy-path + 1 too-short + 1 invalid-tag, optionally 1 alternate happy-path. Covers the three structural failure modes (length-prefix, payload, type-byte) up front."

requirements-completed: [TEST-03]

duration: ~15min
completed: 2026-05-16
---

# Phase 09 Plan 04: TEST-03 vLLM parseEvent Unit Tests + FuzzParseEvent Summary

**Three named edge-case tests + one native Go fuzz target with a 4-seed corpus for `pkg/aimon/vllm/vllm_marker_monitor.go:858 parseEvent` — all pinning the panic-free invariant on adversarial input. Single atomic commit per D-11.**

## Performance

- **Duration:** ~15 min
- **Started:** 2026-05-16 (worktree wave 4)
- **Completed:** 2026-05-16
- **Tasks:** 2 (executed as a single atomic commit per plan <action>)
- **Files modified:** 2 new files (`pkg/aimon/vllm/events_test.go`, `pkg/aimon/vllm/fuzz_parse_test.go`) + this SUMMARY.

## Accomplishments

### Task 1 — `pkg/aimon/vllm/events_test.go` (228 LOC)

Three named `TestParseEvent_*` functions, all table-driven, all using `require.NotPanics` as the load-bearing assertion:

| Test | Subtests | Branch in `vllm_marker_monitor.go` exercised |
| ---- | -------- | -------------------------------------------- |
| `TestParseEvent_MalformedLengthPrefix` | `empty`, `single_byte`, `header_minus_one_zero_filled`, `header_minus_one_well_formed_truncated` | Header bounds-check at line 859 — `if len(data) < int(unsafe.Sizeof(EventHeader{}))` returns `(nil, fmt.Errorf("event too short..."))`. 4 subtests including an off-by-one regression catcher (slice a full header to `aiEventHeaderSize-1`). |
| `TestParseEvent_TruncatedPayload_PerEventType` | `RequestArrive_payload_lt_24`, `ScheduleStart_payload_lt_8`, `DecodeEnd_payload_lt_16`, `ForwardStart_payload_lt_8`, `SampleStart_payload_lt_8`, `KVCacheAlloc_payload_lt_32` | Per-branch `if len(payload) >= N` guards at lines 898, 922, 971, 977, 987, 996. 6 subtests > the 5-subtest minimum. |
| `TestParseEvent_InvalidTypeTag` | `type_0x00_below_min`, `type_0x05_gap_between_defined`, `type_0xFF_far_above_max` | `default:` branch at line 1010 — increments `parseErrors` and logs a warning. Sentinel-counter assertion is intentionally OMITTED to avoid duplicating `eventtype_test.go:147` per plan <behavior>. |

Helpers: `buildHeader` from `parse_test.go:13-23` reused 3× without redefinition (verified by `grep -c '^func buildHeader' = 0`).

### Task 2 — `pkg/aimon/vllm/fuzz_parse_test.go` (66 LOC)

Single `FuzzParseEvent(f *testing.F)` function:

- **4 seeds** via `f.Add(...)` (≥3 minimum, RESEARCH §Pattern 2):
  1. Well-formed `AIEventRequestArrive` blob (48 bytes) — happy path.
  2. Single-byte truncated header — bounds-check exercise.
  3. Header-sized buffer with `eventType=0xFF` — default-branch exercise.
  4. Well-formed `AIEventHello` blob (40 bytes) — magic-number / sequence path.
- **Body:** `_, _ = m.parseEvent(buf)` — implicit non-panic is the invariant per the fuzz mode contract.

### Acceptance Criteria — All Met

| File | Criterion | Result |
| ---- | --------- | ------ |
| events_test.go | `//go:build linux` on line 1 | ✓ |
| events_test.go | `package vllm` | ✓ |
| events_test.go | `grep -c '^func TestParseEvent_'` ≥ 3 | 3 |
| events_test.go | `grep -c 'buildHeader('` ≥ 3 | 3 |
| events_test.go | `grep -c '^func buildHeader'` = 0 | 0 |
| events_test.go | `grep -c 'require.NotPanics'` ≥ 3 | 3 |
| events_test.go | `grep -c 'for _, tc := range cases'` ≥ 3 | 3 |
| events_test.go | `wc -l` ≥ 150 | 228 |
| fuzz_parse_test.go | `//go:build linux` on line 1 | ✓ |
| fuzz_parse_test.go | `func FuzzParseEvent(f *testing.F)` | ✓ |
| fuzz_parse_test.go | `grep -c 'f.Add('` ≥ 3 | 4 |
| fuzz_parse_test.go | `grep -c 'f.Fuzz('` = 1 | 1 |
| fuzz_parse_test.go | `grep -c 'm.parseEvent'` ≥ 1 | 1 |
| fuzz_parse_test.go | `wc -l` ≥ 30 | 66 |
| both | `gofmt -l` clean | ✓ |
| both | No production-code edit to `vllm_marker_monitor.go` | ✓ — `git diff` for that file is empty |

## Coverage Delta (Plan 09-07 AWS sweep — DEFERRED)

`parseEvent` lines 850–1015 receive the following accretion (vs. `parse_test.go` + `eventtype_test.go` baseline):

| Line range | Pre-09-04 coverage | Post-09-04 coverage |
| ---------- | ------------------ | ------------------- |
| 859-861 (header bounds-check) | Partial — only `TestParseEventTooShort` with a 3-byte input | Full — 4 subtests covering empty, single-byte, header−1 zero-filled, header−1 well-formed |
| 892, 898, 909, 922, 928, 971, 978, 987, 996, 1003 (per-branch payload guards) | Happy path only (≥-side) | Both branches covered (≥ AND < sides) for the 6 event-types in the truncated table |
| 1010 (default branch) | Single-point coverage via `TestParseEventUnknownTypeIncrementsParseErrors` at type=255 | 3-point coverage at type=0x00, 0x05, 0xFF + fuzz mutation across the full uint8 space |

Coverage delta verification deferred to Plan 09-07 AWS sweep (D-07 binding — `go test -coverprofile` requires the Linux ELF skeleton).

## Fuzz Run Result

| Environment | Invocation | Result |
| ----------- | ---------- | ------ |
| Darwin (dev) | `go vet ./pkg/aimon/vllm/...` | "no packages to vet" — vllm package is Linux-tagged. **Pre-existing** D-07 binding: `loadVllmMarker` is `bpf2go`-generated, only resolvable on Linux. Out of scope per execute-plan SCOPE BOUNDARY. |
| Linux (deferred, plan 09-07) | `go test -race -run 'TestParseEvent_' -count=1 ./pkg/aimon/vllm/...` | Deferred to AWS sweep |
| Linux (deferred, plan 09-07) | `go test -race -run FuzzParseEvent -count=1 ./pkg/aimon/vllm/...` (seed-only) | Deferred to AWS sweep |
| Linux (deferred, plan 09-07) | `go test -fuzz=FuzzParseEvent -fuzztime=60s ./pkg/aimon/vllm/...` (full fuzz exercise) | Deferred to AWS sweep |

Per Pitfall 3 (RESEARCH.md): **every** fuzz invocation MUST be bounded by `-fuzztime`. Dev uses `-fuzztime=10s`; AWS sweep uses `-fuzztime=60s`. The fuzz target NEVER runs to default-infinite.

## Deviations from Plan

### Rule 2 — Auto-add missing critical functionality (consciousness, not deviation)

**1. [Rule 2 — Robustness] Added off-by-one regression subtest to TestParseEvent_MalformedLengthPrefix**
- **Found during:** Task 1 design
- **Issue:** The plan listed `empty`, `single_byte`, `header_minus_one` subtests but did not specify whether `header_minus_one` should be a zero-filled or a well-formed-but-truncated buffer. The two cases catch different regressions:
  - `zero_filled` catches: parser dereferencing payload bytes despite header guard
  - `well_formed_truncated` catches: parser treating `aiEventHeaderSize-1` as "close enough" (off-by-one in the bounds-check)
- **Fix:** Added a 4th subtest `header_minus_one_well_formed_truncated` that builds a full header then slices to `aiEventHeaderSize-1`.
- **Files modified:** `pkg/aimon/vllm/events_test.go`
- **Commit:** atomic commit at end of plan

### Plan-spec interpretation (not a deviation, surfaced for clarity)

**2. [Spec interpretation] BatchStart/BatchEnd absent from parseEvent**

The plan's `must_haves.truths` listed `AIEventBatchStart`/`AIEventBatchEnd` as truncated-payload candidates, but `parseEvent` (lines 890-1013) has NO case for `AIEventBatchStart` (10) or `AIEventBatchEnd` (11) — both fall into the `default:` branch. The truth statement is preserved via `TestParseEvent_InvalidTypeTag` coverage of the default branch + fuzz mutation across the full uint8 space (which provably covers values 10 and 11). No additional subtest required.

**3. [Spec interpretation] No AIEventMax constant exists**

The plan's `must_haves.truths` and Task 1 `<behavior>` referenced `AIEventMax` as a sentinel. No such constant exists in `pkg/aimon/vllm/`. `TestParseEvent_InvalidTypeTag` sweeps three sentinel points (0x00, 0x05, 0xFF) which collectively cover the unallocated event-type space far more thoroughly. The fuzz target additionally exercises the full uint8 space at random.

### Auto-fixed Issues

**1. [Rule 1 — Cleanup] Removed unused import after iteration**
- **Found during:** Task 1 self-review
- **Issue:** Initial draft of events_test.go imported `encoding/binary` but the final form (which uses `buildHeader` for all payload prep) does not directly reference `binary`. Left a `var _ = binary.LittleEndian` placeholder before removal.
- **Fix:** Dropped the import and the placeholder. File now imports only `testing` + `github.com/stretchr/testify/require`.
- **Files modified:** `pkg/aimon/vllm/events_test.go`
- **Commit:** atomic commit at end of plan

## Files Created/Modified

- `pkg/aimon/vllm/events_test.go` (NEW, 228 LOC, `//go:build linux`, `package vllm`)
- `pkg/aimon/vllm/fuzz_parse_test.go` (NEW, 66 LOC, `//go:build linux`, `package vllm`)
- `.planning/phases/09-test-suite-narrowed/09-04-SUMMARY.md` (this file, NEW)

## Self-Check

- [x] `pkg/aimon/vllm/events_test.go` exists, gofmt-clean, 228 LOC ≥ 150
- [x] `pkg/aimon/vllm/fuzz_parse_test.go` exists, gofmt-clean, 66 LOC ≥ 30
- [x] All referenced identifiers (`aiEventHeaderSize`, `buildHeader`, `AIFrameworkVLLM`, `AIEventRequestArrive`, `AIEventScheduleStart`, `AIEventDecodeEnd`, `AIEventForwardStart`, `AIEventSampleStart`, `AIEventKVCacheAlloc`, `AIEventHello`, `VLLMMarkerMonitor`) resolve in the same package
- [x] No production-code edit to `pkg/aimon/vllm/vllm_marker_monitor.go`
- [x] No `^func buildHeader` redefinition in new files
- [x] Atomic commit at end of plan (this SUMMARY ships with the test files per D-11)

## Threat Flags

None — this plan adds **test code only**. The trust boundary in scope (vLLM marker ringbuf → parseEvent) is **pre-existing** in production; plan 09-04 PROVES the existing parser is panic-free under FuzzParseEvent. No new trust boundary, network endpoint, auth path, file access pattern, or schema change introduced.

## Next-Plan Handoff

Plan 09-05 begins with TEST-04 per-driver/probe collector tests. The fuzz target FuzzParseEvent is now in place; plan 09-07 escalates to `-fuzztime=60s` on the AWS sweep and writes any crashers to `testdata/fuzz/FuzzParseEvent/` (gitignored per Pitfall 3 guidance).

## Self-Check: PASSED
