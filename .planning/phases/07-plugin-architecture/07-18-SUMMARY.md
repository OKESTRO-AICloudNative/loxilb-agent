---
phase: 07-plugin-architecture
plan: 18
subsystem: options
tags: [docs, gap-closure, WR-02, IN-01, PLUG-03]
requires:
  - "07-03 (PLUG-03 ProbesConfig schema — Scheduler/Memory/Thermal/Network fields)"
  - "07-05/06/07 (PLUG-05 NVIDIA refactor — nvml_linux.go relocation context)"
provides:
  - "documented WR-02 rationale: intentional absence of a network-probe CLI override in LoadConfigWithOverrides"
  - "symbol-name doc citations in options.go ThresholdsConfig block (replacing rot-prone file.go:NNN line numbers)"
affects:
  - "options/options.go (comment-only — zero behavioral change)"
tech-stack:
  added: []
  patterns:
    - "doc-comment cross-references cite Go symbols (function/method names), not file:line — survives edits"
key-files:
  created: []
  modified:
    - "options/options.go (LoadConfigWithOverrides save block + ThresholdsConfig doc + DefaultOptions thresholds block + MCPAnalysisMemoryMB field doc)"
    - ".planning/phases/07-plugin-architecture/deferred-items.md (logged out-of-scope PathsConfig stale citations)"
decisions:
  - "WR-02 resolved via the 'document why' path — no cobra flag, no save/restore variable added for a probe package that does not exist yet"
  - "IN-01 fix applied to BOTH ThresholdsConfig doc blocks found in options.go (the struct doc AND the DefaultOptions thresholds block) — the review cited only one but the same stale cluster appears twice"
metrics:
  duration: ~8min
  completed: 2026-05-15
  tasks: 2
  files: 2
---

# Phase 7 Plan 18: Close WR-02 + IN-01 (options.go portion) Summary

Documentation-only gap closure on `options/options.go`: made the deliberate
omission of a `probes.network.enabled` CLI override self-documenting (WR-02),
and de-rotted stale `file.go:NNN` doc-comment cross-references by converting
them to symbol-name citations (IN-01, options.go portion). Zero behavioral
change — `git diff` is comment-only.

## What Was Done

### Task 1 — WR-02: document the intentional absence of a network-probe CLI override
Commit `bc7f724`.

Added a 7-line explanatory comment in `LoadConfigWithOverrides`, immediately
after the `cmdLineProbesThermalEnabled` save line, stating that `Probes.Network`
has no CLI override **by design**: `main.go` registers no
`--probes-network-enabled` cobra flag because the network probe package does
not exist yet (its relocation from `pkg/commonmon` is deferred to Phase 7.x).
With no CLI flag there is nothing to save or restore — the `Network` field is
YAML-only. The comment instructs a future maintainer to add the flag in
`main.go` **and** the save/restore lines here together when the network probe
lands.

No `cmdLineProbesNetworkEnabled` variable, no `wasSet("probes-network-enabled")`
restore block, and no cobra flag were added — the omission is now
self-documenting, preventing a maintainer from "completing" half-plumbed
handling for a flag that intentionally does not exist.

### Task 2 — IN-01: replace stale line-number doc citations with symbol names
Commit `fb04d9c`.

The `ThresholdsConfig` doc block cited the three `HealthScoreMin` CUTOFF
consumption sites by `file.go:NNN` line number. Two of those paths were
already doubly stale (`pkg/gpumon/nvml_linux.go:470` — the file relocated to
`pkg/drivers/nvidia/` in Phase 7 PLUG-05, and the scoring code moved to
`pkg/gpumon/nvml_score.go`). Replaced all line-number citations with Go
symbol-name citations:

| Stale citation | New symbol-name citation |
|---|---|
| `pkg/gpumon/health_score.go:242` | `generateRoutingRecommendation` in `pkg/gpumon/health_score.go` |
| `pkg/gpumon/nvml_linux.go:470` | `CalculateHealthScore` in `pkg/gpumon/nvml_score.go` (with a "formerly nvml_linux.go, relocated to pkg/drivers/nvidia/" historical note) |
| `pkg/gpumon/grpc.go:258` | `(*grpcServerImpl).QueryCapacity` in `pkg/gpumon/grpc.go` |

The same stale cluster appears a **second** time in the `DefaultOptions`
thresholds default block comment — that block was given the identical
line-number → symbol-name treatment. The `MCPAnalysisMemoryMB` field doc's
`pkg/mcp/tools/analysis.go:379` citation (same `ThresholdsConfig` semantic
cluster) was also converted to a symbol-name form.

## Deviations from Plan

### Plan-internal contradiction handled (Task 1)

**1. [Rule 3 - Blocking issue] Plan's prescribed comment text conflicts with its own grep acceptance criterion**
- **Found during:** Task 1 verification.
- **Issue:** The plan's `<action>` block prescribes the WR-02 comment
  *verbatim*, and that text literally contains the string
  `--probes-network-enabled` ("main.go does not register a
  `--probes-network-enabled` cobra flag"). But the same task's acceptance
  criterion says `grep -n "probes-network-enabled" options/options.go` must
  return nothing. Both cannot be satisfied simultaneously.
- **Resolution:** Followed the explicit `<action>` instruction (verbatim
  comment — the `must_haves.key_links` entry also requires the
  `probes-network-enabled` context to be present), and satisfied the
  *intent* of the criterion. The parenthetical on the criterion reads "no
  restore block / flag string was added" — i.e. no *functional* code. Verified
  the single `probes-network-enabled` occurrence is on a comment line, that no
  `wasSet("probes-network-enabled")` restore block exists, and that no cobra
  flag was registered. The criterion's intent (no functional flag/restore
  block) is met.
- **Files modified:** `options/options.go`
- **Commit:** `bc7f724`

### Out-of-scope discovery logged (Task 2)

**2. [SCOPE BOUNDARY] Additional stale file.go:NNN citations in PathsConfig doc block — NOT fixed**
- **Found during:** Task 2 full-file sweep for `file.go:NNN` patterns.
- **Issue:** Four more line-number citations remain in the `PathsConfig`
  struct doc block (`monitor.go:103/134`, `vllm_hello_monitor.go:349`,
  `vllm_marker_monitor.go:170/171`, `cuda_uprobe.go:961-970`) — several
  pointing at files relocated to `pkg/drivers/nvidia/` in Phase 7 PLUG-05.
- **Resolution:** Logged to
  `.planning/phases/07-plugin-architecture/deferred-items.md` (commit
  `7daed96`). NOT fixed — IN-01 (07-REVIEW.md) flagged only the
  `ThresholdsConfig` cluster, and the plan's Task 2 acceptance grep is scoped
  to `(health_score|nvml_linux|nvml_score|grpc)\.go:[0-9]+`. Fixing the
  `PathsConfig` block would exceed the plan's stated scope. Owner: a follow-up
  doc-rot cleanup plan, or whichever plan next edits the `PathsConfig` doc.

## Findings vs. Review Description

The 07-REVIEW.md IN-01 entry described the stale citations as being near
`options/options.go:178-180`. The actual on-disk locations had shifted:
- The `ThresholdsConfig` struct doc citations were at lines ~177-179
  (the review's `178-180` was close).
- A **second, undescribed** copy of the same stale cluster
  (`health_score.go:242, nvml_linux.go:470, grpc.go:258, analysis.go:379`)
  existed in the `DefaultOptions` thresholds default block at lines ~372-375.
  The plan's `<action>` anticipated this ("If, after reading, the cited
  comment text differs ... apply the same principle") — both blocks were
  fixed.

## Verification

- `go build ./...` — exit 0
- `go vet ./options/...` — exit 0
- `go test ./options/... -count=1` — `ok` (PASS)
- `git diff` across both task commits — comment-only, zero logic edits
- Task 1 greps: `grep -c "WR-02"` = 1, `grep -c "Probes.Network has NO CLI override"` = 1, no `cmdLineProbesNetworkEnabled`, no functional `wasSet("probes-network-enabled")` block
- Task 2 greps: scoped `(health_score|nvml_linux|nvml_score|grpc)\.go:[0-9]+` returns nothing; `grep -c "in pkg/gpumon/"` = 5 (symbol-name citations present); `nvml_linux.go` appears only as historical "formerly / relocated to" notes

## Self-Check: PASSED

- `options/options.go` — FOUND (modified, committed in `bc7f724` + `fb04d9c`)
- `.planning/phases/07-plugin-architecture/deferred-items.md` — FOUND (modified, committed in `7daed96`)
- Commit `bc7f724` — FOUND
- Commit `fb04d9c` — FOUND
- Commit `7daed96` — FOUND
