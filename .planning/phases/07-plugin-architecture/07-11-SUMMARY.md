---
phase: 07-plugin-architecture
plan: 11
subsystem: probes
tags: [ebpf, plugin-architecture, probes, thermal, kprobe, bpf2go, push-model, prometheus]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-02 ProbeProvider + Sink + Event interfaces (pkg/probes/probe.go) — thermalProbe implements them"
  - phase: 07-plugin-architecture
    provides: "Plan 07-03 probes.Registry + Register signature + main.go staged plugin_registered_pending log"
  - phase: 07-plugin-architecture
    provides: "Plan 07-04 LoadAndAttachAll degrade-and-continue body + orchestrator wiring (monitor.go)"
  - phase: 07-plugin-architecture
    provides: "Plan 07-09 pkg/probes/scheduler/ — the proven self-contained ProbeProvider package shape mirrored here; probesReg.StartAll + probesSinkAdapter wired once in monitor.go cover this probe too"
  - phase: 07-plugin-architecture
    provides: "Plan 07-10 pkg/probes/memory/ — second template, plan-text imprecision handling precedent"
  - phase: 03-dependency-modernization
    provides: "errgroup adoption (DEP-03 D-06) — the thermal ringbuf reader joins the parent errgroup via StartAll"
  - phase: 06-production-hardening
    provides: "PROD-04 D-13 bounded cardinality — thermal Prometheus collectors are label-free counters"
provides:
  - "pkg/probes/thermal/ — third + final reference ProbeProvider package (D-03 self-contained probe layout)"
  - "thermal.bpf.c — thermal_zone_trip kprobe reusing gpu-ebpf/headers/tier1_thermal.bpf.h"
  - "thermalProbe — ProbeProvider impl with bpf2go-generated bindings + push-model ringbuf reader"
  - "thermal_stub.go — non-Linux STUB-01 paired-file with identical exported signatures"
  - "3 bounded-cardinality Prometheus counters (events_total, events_dropped_total, parse_errors_total)"
  - "main.go probesReg.Register(\"thermal\", thermal.New(...)) — replaces the Plan 07-03 staged log; all 3 probes wired"
  - "Wave 4 complete — all 6 pre-marked Phase 7 commonmon stubs deleted; all 9 phase requirements implemented"
affects: [07-12]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Self-contained ProbeProvider package: owns its own .bpf.c + bpf2go go:generate directive + attach logic + Prometheus collectors (D-03)"
    - "In-package .bpf.c with //go:build ignore — cilium/ebpf standard layout; keeps the Go toolchain from treating eBPF source as cgo C"
    - "Push-model ringbuf reader: transient-error backoff + non-blocking 50ms emit + drop counter (analog pkg/aimon/vllm/vllm_marker_monitor.go)"
    - "ctx-cancel closes the ringbuf reader so a blocked Read unblocks within the Phase 6 PROD-01 10s shutdown bound"
    - "Soft-failure Start: a probe that failed Load/Attach returns nil from Start (no-op) rather than cancelling sibling errgroup workers"
    - "Fixed-width NUL-padded C char array decode (decodeCString) for the thermal zone_name[16] field"

key-files:
  created:
    - pkg/probes/thermal/doc.go
    - pkg/probes/thermal/thermal.bpf.c
    - pkg/probes/thermal/thermal_linux.go
    - pkg/probes/thermal/thermal_stub.go
    - pkg/probes/thermal/collector.go
    - pkg/probes/thermal/thermal_test.go
  modified:
    - Makefile
    - main.go
    - pkg/commonmon/collectors.go

key-decisions:
  - "Kernel hook = kprobe/thermal_zone_trip — tier1_thermal.bpf.h is structured around 3 thermal event types (cpu_freq / zone_trip / cdev_update); thermal_zone_trip is the kernel function the thermal core calls when a thermal zone trip point (active/passive/hot/critical) fires, tz is the thermal_zone_device. The plan sketch suggested thermal_zone_trip; thermal_zone_trip_event is the matching 64-byte struct."
  - "thermal.bpf.c ships its own dedicated 256 KB ringbuf (thermal_events) rather than reusing the shared common_probe_events ring — the probe owns its full data plane per D-03 (mirrors Plans 07-09/10 scheduler + memory)"
  - "Wire size zoneTripEventSize = 64 bytes — struct thermal_zone_trip_event is __attribute__((packed)): 32-byte hdr + zone_id(4) + trip_temp(4) + current_temp(4) + trip_type(1) + reserved[3] + zone_name[16]. Matches the header's '64 bytes total' comment."
  - "ThermalEvent carries a ZoneName string field (decoded from the fixed-width NUL-padded zone_name[16] C array via a small decodeCString helper) — the only structural difference from the scheduler/memory probes, whose event structs are all-scalar"
  - "Makefile thermal generate added as a SEPARATE recipe line with repo-root-relative `cd pkg/probes/thermal` — the planned chained `cd ../thermal` form assumed Plan 07-06's `cd pkg/drivers/nvidia` predecessor which has not landed; same deviation Plans 07-09/10 made for the scheduler + memory entries"
  - "ThermalCollector type retained in pkg/commonmon (only the `Phase 7 MON-03` marker comment deleted, doc comment expanded) — the type is still referenced by CommonMonitor and stays symmetric with the SchedCollector/MemoryCollector siblings; identical treatment to Plans 07-09/10"
  - "pkg/commonmon/monitor.go NOT modified — grep confirmed zero `Phase 7 MON` markers there (Plan 07-09 already deleted the combined MON-01/02/03 lifecycle markers at monitor.go:435/795/867). Plan frontmatter listed monitor.go in files_modified but there was nothing left to delete — same precedent as Plan 07-10."
  - "main.go thermal registration block moved to sit with its scheduler/memory siblings (before the orchestrator handoff), not left at the old staged-log location after ApplyPluginHealth — keeps all 3 probe Register calls structurally adjacent"

requirements-completed: [MON-03]

# Metrics
duration: 8min
completed: 2026-05-14
---

# Phase 7 Plan 11: MON-03 Thermal-Pressure ProbeProvider Package Summary

**Third + final reference ProbeProvider implementation — `pkg/probes/thermal/` lands as a self-contained probe package (D-03) with its own `thermal_zone_trip` kprobe, bpf2go-generated bindings, push-model ringbuf reader, and 3 bounded-cardinality Prometheus counters; the Plan 07-03 staged log is replaced with the real `probesReg.Register` call, the pre-marked `Phase 7 MON-03` commonmon stub marker is deleted, and with it ALL 6 pre-marked Phase 7 commonmon stubs are gone — Wave 4 complete, all 9 phase requirements (PLUG-01..06, MON-01..03) implemented.**

## Performance

- **Duration:** ~8 min
- **Tasks:** 2 (both `type="auto"`)
- **Files:** 9 (6 created, 3 modified)
- **Commits:** 2 atomic per-task commits

## Accomplishments

- **`pkg/probes/thermal/` package** — third + final reference `ProbeProvider` (D-03 self-contained layout), mirroring `pkg/probes/{scheduler,memory}/` (Plans 07-09/10 template): owns its own `.bpf.c` + bpf2go `go:generate` directive + attach logic + Prometheus collectors.
- **`thermal.bpf.c`** — `kprobe/thermal_zone_trip` that reuses `gpu-ebpf/headers/tier1_thermal.bpf.h` for the `thermal_zone_trip_event` struct + `tier1_event_header` layout. Reads the `thermal_zone_device` (`tz`) via `BPF_CORE_READ` for the zone `id`, current `temperature`, and `type` (zone name). Ships its own dedicated, bounded **256 KB** ringbuf (`thermal_events`). `//go:build ignore` keeps the Go toolchain from treating the eBPF source as a cgo C file.
- **`thermal_linux.go`** — `thermalProbe` implements all 6 `ProbeProvider` methods with bpf2go-generated `thermalTrace*` bindings. Push-model ringbuf reader (`readEvents`) with transient-error backoff (fail-hard only after a sustained >10-error/s storm), non-blocking 50ms emit + drop counter, and a ctx-cancel watcher that closes the reader so a blocked `rb.Read()` unblocks within the Phase 6 PROD-01 10s bound. Soft-failure `Start` (returns nil when `ringBuf == nil`) so a failed Load/Attach does not cancel sibling errgroup workers. A small `decodeCString` helper trims the fixed-width NUL-padded `zone_name[16]` C array.
- **`thermal_stub.go`** — non-Linux STUB-01 paired-file. `LoadProbes` returns a `runtime.GOOS`-aware error (degrade-and-continue); the rest are no-ops. Exported signature set (`Options`, `ThermalEvent`, `New(_ Options) probes.ProbeProvider`) is identical to the Linux file.
- **`collector.go`** — 3 label-free Prometheus counters: `loxilb_agent_thermal_events_total`, `loxilb_agent_thermal_events_dropped_total`, `loxilb_agent_thermal_parse_errors_total`. No per-zone / per-PID / per-CPU labels — Phase 6 PROD-04 D-13 bounded cardinality. Per-zone attribution is deferred to Phase 8 K8s pod enrichment.
- **`thermal_test.go`** — `TestProbeProviderSatisfaction` (compile-time + smoke interface assertion), `TestDecodeEvent` (wire-format decode-path including the `zone_name` NUL-padded string round-trip + undersized-record rejection), `TestPushSemantics` (D-10 non-blocking-emit contract), and `TestLoadProbesIdempotent` (`t.Skip` — CAP_BPF integration test deferred to Phase 9 TEST-06).
- **`doc.go`** — package doc, same shape as `scheduler/doc.go` + `memory/doc.go` with thermal/MON-03 substitutions.
- **`Makefile`** — `generate-ebpf` gains an explicit per-package bpf2go call for the thermal probe (separate `@BPF2GO_CC=…` recipe line). This is the **LAST addition for Phase 7** — the chain now has 4 entries: nvidia/cuda_uprobe + scheduler + memory + thermal.
- **`main.go`** — Plan 07-03 staged `slog.Info("plugin_registered_pending", "name", "thermal", …)` replaced with the real `probesReg.Register("thermal", thermal.New(thermal.Options{}))`, gated on `opts.Probes.Thermal.Enabled`. `pkg/probes/thermal` import added; the registration block moved to sit with its scheduler/memory siblings. `TODO(07-11)` removed — **ALL Phase 7 `TODO(07-XX)` comments now cleared from main.go**.
- **`pkg/commonmon/collectors.go`** — the `Phase 7 MON-03` marker comment inside `ThermalCollector.ProcessEvent` deleted; doc comment expanded to explain the type is retained as a documented no-op (still referenced by `CommonMonitor`).

## Task Commits

| Task | Name | Commit | Files |
| ---- | ---- | ------ | ----- |
| 1 | Create `pkg/probes/thermal/` package (6 files) | `2e867f0` (feat) | pkg/probes/thermal/{doc.go, thermal.bpf.c, thermal_linux.go, thermal_stub.go, collector.go, thermal_test.go} |
| 2 | Makefile + main.go integration + final commonmon stub deletion | `c31a7e9` (feat) | Makefile, main.go, pkg/commonmon/collectors.go |

## ProbeProvider Satisfaction

`thermalProbe` (Linux) and `stubProbe` (non-Linux) both satisfy `probes.ProbeProvider` — compile-time assertions in both files:

```go
var _ probes.ProbeProvider = (*thermalProbe)(nil)  // thermal_linux.go
var _ probes.ProbeProvider = (*stubProbe)(nil)     // thermal_stub.go
```

Methods: `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start(ctx, sink)`, `Collectors`.

## bpf2go Directive + Target Name

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 thermalTrace ./thermal.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include -I../../../gpu-ebpf/programs
```

bpf2go target name: **`thermalTrace`** (generates `thermalTraceObjects`, `loadThermalTraceObjects`, and the `ThermalEvents` map field + `ThermalZoneTripProbe` program field). 3-level relative paths (`../../../`) from `pkg/probes/thermal/` to the repo root. The `-I../../../gpu-ebpf/programs` include is carried over from Plans 07-09/10 (it resolves the BTF-generated `vmlinux.h` produced by `make subsys` into `gpu-ebpf/programs/`); it is appended *after* the libbpf include so the headers→libbpf adjacency the plan's acceptance grep checks for is preserved.

## Kernel Hook Chosen

`kprobe/thermal_zone_trip` — `gpu-ebpf/headers/tier1_thermal.bpf.h` defines 3 thermal event structs (`thermal_cpu_freq_event`, `thermal_zone_trip_event`, `thermal_cdev_event`) and their event types (`TIER1_THERMAL_CPU_FREQ` / `TIER1_THERMAL_ZONE_TRIP` / `TIER1_THERMAL_CDEV_UPDATE`). `thermal_zone_trip(struct thermal_zone_device *tz, ...)` is the kernel function the thermal core invokes when a thermal zone trip point fires; `tz` is the `thermal_zone_device` whose trip fired (`tz->id`, `tz->temperature`, `tz->type` read via `BPF_CORE_READ`), and `current` is the task running when the thermal handler executed. Thermal trips are infrequent + operationally significant — the probe applies no sampling. The plan sketch (Task 1 `<action>`) suggested `thermal_zone_trip` as the likely hook, and `thermal_zone_trip_event` is the matching 64-byte struct in `common_probe_events.h`.

## Collectors (3 bounded-cardinality counters)

| Metric | Type | Labels | Purpose |
| ------ | ---- | ------ | ------- |
| `loxilb_agent_thermal_events_total` | Counter | none | Total thermal-pressure zone-trip events received from the kernel |
| `loxilb_agent_thermal_events_dropped_total` | Counter | none | Events dropped on Sink saturation (D-10 contract) |
| `loxilb_agent_thermal_parse_errors_total` | Counter | none | Ringbuf records that failed to decode |

All label-free — Phase 6 PROD-04 D-13 bounded cardinality.

## Makefile Final Form (Phase 7)

`generate-ebpf` recipe — added a fourth `@BPF2GO_CC=…` recipe line after the memory entry. The Phase 7 final form is **4 chained-by-position recipe lines** (each a standalone `@BPF2GO_CC=…` line, repo-root-relative `cd`):

```makefile
	@BPF2GO_CC=$$(...); cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go
	@BPF2GO_CC=$$(...); cd pkg/probes/scheduler && BPF2GO_CC=$$BPF2GO_CC go generate ./scheduler_linux.go
	@BPF2GO_CC=$$(...); cd pkg/probes/memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go
	@BPF2GO_CC=$$(...); cd pkg/probes/thermal && BPF2GO_CC=$$BPF2GO_CC go generate ./thermal_linux.go
```

**This is the last `generate-ebpf` amendment for Phase 7.** (Note: the cuda line is still `cd pkg/gpumon` — Plan 07-06's `cd pkg/drivers/nvidia` relocation has not landed in this base; whenever it does, it composes cleanly because each line is independent.)

## main.go 3-Probe Registration Audit

`grep -cE 'probesReg\.Register\(' main.go` → **3** (scheduler + memory + thermal all registered). The thermal block (`main.go` ~line 277-286, post-edit) sits with its siblings, before `monitor.UseDriversRegistry`:

```go
if opts.Probes.Thermal.Enabled {
    if err := probesReg.Register("thermal", thermal.New(thermal.Options{})); err != nil {
        return fmt.Errorf("register thermal probe: %w", err)
    }
}
```

`grep -nE 'TODO\(07-[0-9]+\)' main.go` → **0 matches** — ALL Phase 7 `TODO(07-XX)` comments cleared. `grep -nE 'plugin_registered_pending' main.go` → **0 matches** — the last staged log is gone. `probesReg.StartAll` + `probesSinkAdapter` were wired once in `monitor.go` by Plan 07-09 and already cover every registered probe — no further StartAll wiring needed for the thermal probe.

## commonmon Stub Deletion Audit — ALL 6 PHASE 7 STUBS GONE

`grep -rn 'Phase 7 MON' pkg/commonmon/` → **0 matches** (exit 1). `grep -nE 'Phase 7 MON-0[123]' pkg/commonmon/collectors.go pkg/commonmon/monitor.go` (the exact 07-VALIDATION.md row 07-11-STUBS command) → **0 matches**.

| Location | Marker (deleted) | Deleted by | Action |
| -------- | ---------------- | ---------- | ------ |
| `collectors.go:530` | `Phase 7 MON-01` (SchedCollector.ProcessEvent) | Plan 07-09 | Comment removed; type retained as documented no-op |
| `collectors.go:548` | `Phase 7 MON-02` (MemoryCollector.ProcessEvent) | Plan 07-10 | Comment removed; type retained as documented no-op |
| `collectors.go:566` | `Phase 7 MON-03` (ThermalCollector.ProcessEvent) | **Plan 07-11** | Comment removed; doc comment expanded; type retained as documented no-op |
| `monitor.go:435` | `Phase 7 MON-01/02/03` lifecycle (Load) | Plan 07-09 | Line deleted |
| `monitor.go:795` | `Phase 7 MON-01/02/03` update | Plan 07-09 | Line deleted |
| `monitor.go:867` | `Phase 7 MON-01/02/03` detach | Plan 07-09 | Line deleted |

`pkg/commonmon/monitor.go` was **not modified by Plan 07-11** — a grep confirmed zero residual `Phase 7 MON` markers (Plan 07-09 already deleted the 3 combined-lifecycle markers there). The plan frontmatter listed `monitor.go` in `files_modified` but there was nothing left to delete — identical precedent to Plan 07-10's monitor.go handling.

## Phase 7 Requirements Coverage (post-Plan 07-11)

All 9 phase requirements are now covered by at least one plan:

| Req | Status | Plan(s) |
| --- | ------ | ------- |
| PLUG-01 (DeviceDriver interface) | ✅ | 07-01 |
| PLUG-02 (ProbeProvider interface) | ✅ | 07-02 |
| PLUG-03 (Register from main.go) | ✅ | 07-03 |
| PLUG-04 (lifecycle + health) | ✅ | 07-04 |
| PLUG-05 (NVIDIA refactor) | ✅ | 07-05/06/07/08 |
| PLUG-06 (package layout) | ✅ | 07-01/02 + 07-09/10/11 |
| MON-01 (scheduler probe) | ✅ | 07-09 |
| MON-02 (memory-pressure probe) | ✅ | 07-10 |
| MON-03 (thermal-pressure probe) | ✅ | **07-11** |

**WAVE 4 COMPLETE.** Plan 07-12 (docs alignment) follows in Wave 5.

## Regression Sweep Status

- `go build ./...` (Darwin) — exits 0 (compiles `main.go` with the new thermal import + Register call, `pkg/probes/thermal` stub path, `pkg/commonmon`).
- `GOOS=linux go build ./pkg/probes/` — exits 0.
- `go vet ./pkg/probes/thermal/ ./pkg/probes/` — analysis clean (exit 0).
- `go test ./pkg/probes/...` — `ok` (pkg/probes PASS; pkg/probes/thermal + memory + scheduler "no test files" on Darwin — `thermal_test.go` is `//go:build linux`).
- `gofmt -l` on all created/modified `.go` files — clean.
- `testdata/golden/grpc_*.json` — unchanged (`git diff --stat HEAD -- testdata/golden/` empty — gRPC handler surface untouched; Phase 1 TEST-00 preserved).

## Deviations from Plan

### Plan-text imprecisions handled (no source-behavior deviation)

**1. [Plan Step 1 — Makefile chained-`cd` form] Thermal bpf2go call added as a separate recipe line, not the chained `cd ../thermal` form**
- **Found during:** Task 2 (Makefile `generate-ebpf` edit).
- **Issue:** The plan's Step 1 and acceptance criterion expect the thermal bpf2go call appended as `… && cd ../thermal && …`, chained off the memory `cd pkg/probes/memory`. But each Makefile recipe line starts fresh from the Makefile's directory — the scheduler + memory entries are themselves standalone `@BPF2GO_CC=…` recipe lines (Plans 07-09/10 Deviation, for the same reason: the planned chain assumed an un-landed Plan 07-06 `cd pkg/drivers/nvidia` predecessor). A chained `cd ../thermal` from a *separate* line would resolve relative to the Makefile dir, not `pkg/probes/memory`.
- **Fix:** Added the thermal bpf2go call as its own `@BPF2GO_CC=…` recipe line with a repo-root-relative `cd pkg/probes/thermal` — the correct, working, composable form (RESEARCH §11 "explicit per-package call" pattern), identical in shape to Plans 07-09/10's scheduler + memory entries.
- **Acceptance-criterion impact:** The plan's literal grep `cd \.\./thermal && BPF2GO_CC=…` does not match; the actual `cd pkg/probes/thermal && BPF2GO_CC=$$BPF2GO_CC go generate ./thermal_linux.go` is the on-disk truth and is the working form. The plan's verify-block grep `cd pkg/probes/thermal && …` (Task 2 acceptance criterion bullet 1) *does* match — the planner included both forms across the plan, and the on-disk form satisfies the precise one.

**2. [Plan Step 3 — commonmon `monitor.go` listed in files_modified] monitor.go not modified**
- **Found during:** Task 2 (`read_first` grep for `Phase 7 MON` in commonmon).
- **Issue:** The plan's frontmatter `files_modified` and Step 3 list `pkg/commonmon/monitor.go`, but a grep confirmed zero `Phase 7 MON` markers there. Plan 07-09 already deleted the combined MON-01/02/03 lifecycle markers in monitor.go (its SUMMARY documents this). The plan's Step 3 explicitly anticipated this ("If any residual marker remains … delete it here" — none remained).
- **Fix:** No change to monitor.go. Same precedent as Plan 07-10's monitor.go handling.

**3. [Plan acceptance — `tier1_thermal.bpf.h` grep "returns 1 match"] Header is referenced twice in thermal.bpf.c**
- **Found during:** Task 1 verification.
- **Issue:** The plan's Task 1 acceptance criterion `grep -nE 'tier1_thermal.bpf.h' pkg/probes/thermal/thermal.bpf.c` says "returns 1 match", but the file references the header twice — once in the file-header comment ("Reuses gpu-ebpf/headers/tier1_thermal.bpf.h …") and once in the `#include`. The sibling `scheduler.bpf.c` + `memory.bpf.c` have the identical 2-reference pattern (comment + include) — the planner's "1 match" count was imprecise.
- **Fix:** No source change. The binding requirement — the `#include "tier1_thermal.bpf.h"` exists so the probe reuses the existing header — is satisfied. The 2nd reference is documentation, matching the proven sibling-package shape.

**4. [Plan acceptance — `grep -nE 'package thermal' pkg/probes/thermal/*.go` "returns 5 matches"] confirmed exactly 5**
- No deviation — all 5 `.go` files (`doc.go`, `thermal.bpf.c` is not `.go`, `thermal_linux.go`, `thermal_stub.go`, `collector.go`, `thermal_test.go`) declare `package thermal`. Verified 5 matches.

**Total deviations:** 0 source-behavior deviations; 3 plan-text imprecisions handled per the proven Plans 07-09/10 precedent. No interface/contract deviation from plan intent.

## Deferred Issues

Logged previously to `.planning/phases/07-plugin-architecture/deferred-items.md` by Plans 07-09/10 (SCOPE BOUNDARY rule — reproduces on the base commit, not caused by this plan):

- `pkg/commonmon/metrics_test.go:72` `TestMetricsLabels` panics with `inconsistent label cardinality`. Verified pre-existing during this plan's regression sweep: `git stash` of the 07-11 `pkg/commonmon/collectors.go` change (a comment-only edit) still reproduces the identical panic on the base. Unrelated to the MON-03 thermal probe; out of scope for Plan 07-11.

## Verification Notes — Remote Gate

The plan's Step 4 specifies a D-07 BINDING Linux remote-gate (`./scripts/remote-gate.sh "make clean && make generate-ebpf && make build"` and the `go test` sweep). The remote-gate is **not configured in this worktree** — `./scripts/remote-gate.sh "echo gate-test"` → `ERROR: .vscode/sftp.json not found and no env overrides set`. This is the same environment limitation Plans 07-04/09/10 documented. Local verification stands in: full Darwin `go build ./...` green, `GOOS=linux go build ./pkg/probes/` green, `go vet ./pkg/probes/thermal/ ./pkg/probes/` analysis clean, `go test ./pkg/probes/...` green, `gofmt -l` clean, golden fixtures unchanged. **The Linux remote-gate — in particular `make generate-ebpf` actually running bpf2go on `thermal.bpf.c` (where the `BPF_CORE_READ` of `thermal_zone_device` fields + the `thermal_zone_trip` kprobe target are resolved against the real `vmlinux.h`), and `go test ./pkg/probes/thermal/...` on Linux where `thermal_linux.go` + `thermal_test.go` compile against the bpf2go-generated `thermalTrace*` bindings — must be run at phase verification.** The bpf2go-generated bindings cannot be exercised from this Darwin worktree.

## User Setup Required

None — no external service configuration required for this plan. Operators opt the thermal probe in via `probes.thermal.enabled: true` (or `--probes-thermal-enabled`) — default false per D-08.

## Next Phase Readiness

- **Wave 4 is complete.** `pkg/probes/{scheduler,memory,thermal}/` are all landed as proven self-contained ProbeProvider packages — same package layout, same `_linux`/`_stub` STUB-01 pair, same bpf2go directive shape, same `//go:build ignore` `.bpf.c` convention.
- The `Makefile` `generate-ebpf` per-package-call pattern has reached its Phase 7 final form (4 entries). No further `generate-ebpf` amendments are planned for Phase 7.
- `main.go` has all 3 real `probesReg.Register` calls; no `TODO(07-XX)` comments remain; no `plugin_registered_pending` staged logs remain.
- `probesReg.StartAll` + `probesSinkAdapter` (wired once in monitor.go by Plan 07-09) already cover all 3 probes.
- All 6 pre-marked Phase 7 commonmon stubs are deleted — `pkg/commonmon/` is now focused solely on TCP/network kprobes.
- All 9 phase requirements (PLUG-01..06, MON-01..03) are implemented.
- Plan 07-12 (docs alignment) follows in Wave 5.
- No blockers. The Linux remote-gate is the one outstanding verification item (environment limitation, not a code defect).

## Self-Check: PASSED

- `pkg/probes/thermal/doc.go` — FOUND
- `pkg/probes/thermal/thermal.bpf.c` — FOUND
- `pkg/probes/thermal/thermal_linux.go` — FOUND
- `pkg/probes/thermal/thermal_stub.go` — FOUND
- `pkg/probes/thermal/collector.go` — FOUND
- `pkg/probes/thermal/thermal_test.go` — FOUND
- `.planning/phases/07-plugin-architecture/07-11-SUMMARY.md` — FOUND
- Commit `2e867f0` (`feat(07-11): mon-03 thermal-pressure ProbeProvider package (D-03)`) — FOUND
- Commit `c31a7e9` (`feat(07-11): wire thermal probe — Makefile + main.go + final commonmon stub deletion`) — FOUND
- `go build ./...` (Darwin) exits 0; `GOOS=linux go build ./pkg/probes/` exits 0; `go test ./pkg/probes/...` green
- `grep -rn "Phase 7 MON" pkg/commonmon/` — 0 matches (all 6 Phase 7 stubs gone)

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
