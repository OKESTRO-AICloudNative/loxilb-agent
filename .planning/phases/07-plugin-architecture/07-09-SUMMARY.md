---
phase: 07-plugin-architecture
plan: 09
subsystem: probes
tags: [ebpf, plugin-architecture, probes, scheduler, kprobe, bpf2go, push-model, prometheus]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-02 ProbeProvider + Sink + Event interfaces (pkg/probes/probe.go) — schedulerProbe implements them"
  - phase: 07-plugin-architecture
    provides: "Plan 07-03 probes.Registry + Register signature + main.go staged plugin_registered_pending log"
  - phase: 07-plugin-architecture
    provides: "Plan 07-04 LoadAndAttachAll degrade-and-continue body + orchestrator wiring (monitor.go)"
  - phase: 03-dependency-modernization
    provides: "errgroup adoption (DEP-03 D-06) — the scheduler ringbuf reader joins the parent errgroup via StartAll"
  - phase: 06-production-hardening
    provides: "PROD-04 D-13 bounded cardinality — scheduler Prometheus collectors are label-free counters"
provides:
  - "pkg/probes/scheduler/ — first reference ProbeProvider package (D-03 self-contained probe layout)"
  - "scheduler.bpf.c — finish_task_switch kprobe reusing gpu-ebpf/headers/tier1_sched.bpf.h"
  - "schedulerProbe — ProbeProvider impl with bpf2go-generated bindings + push-model ringbuf reader"
  - "scheduler_stub.go — non-Linux STUB-01 paired-file with identical exported signatures"
  - "3 bounded-cardinality Prometheus counters (events_total, events_dropped_total, parse_errors_total)"
  - "probesSinkAdapter (pkg/gpumon/probes_sink.go) — orchestrator probes.Sink implementation"
  - "probesReg.StartAll wired into the orchestrator after LoadAndAttachAll (errgroup join)"
affects: [07-10, 07-11]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Self-contained ProbeProvider package: owns its own .bpf.c + bpf2go go:generate directive + attach logic + Prometheus collectors (D-03)"
    - "In-package .bpf.c with //go:build ignore — cilium/ebpf standard layout; keeps the Go toolchain from treating eBPF source as cgo C"
    - "Push-model ringbuf reader: transient-error backoff + non-blocking 50ms emit + drop counter (analog pkg/aimon/vllm/vllm_marker_monitor.go)"
    - "ctx-cancel closes the ringbuf reader so a blocked Read unblocks within the Phase 6 PROD-01 10s shutdown bound"
    - "Soft-failure Start: a probe that failed Load/Attach returns nil from Start (no-op) rather than cancelling sibling errgroup workers"

key-files:
  created:
    - pkg/probes/scheduler/doc.go
    - pkg/probes/scheduler/scheduler.bpf.c
    - pkg/probes/scheduler/scheduler_linux.go
    - pkg/probes/scheduler/scheduler_stub.go
    - pkg/probes/scheduler/collector.go
    - pkg/probes/scheduler/scheduler_test.go
    - pkg/gpumon/probes_sink.go
  modified:
    - Makefile
    - main.go
    - pkg/gpumon/monitor.go
    - pkg/commonmon/collectors.go
    - pkg/commonmon/monitor.go

key-decisions:
  - "scheduler.bpf.c ships its own dedicated 256 KB ringbuf (sched_events) rather than reusing the shared common_probe_events ring — the probe owns its full data plane per D-03 and avoids cross-probe ring contention"
  - "//go:build ignore added to scheduler.bpf.c (Rule 3 blocking fix) — an in-package .bpf.c without it makes `go build` fail with 'C source files not allowed when not using cgo'"
  - "Makefile scheduler generate added as a separate recipe line with repo-root-relative `cd pkg/probes/scheduler` — the planned chained `cd ../../../pkg/probes/scheduler` form assumed Plan 07-06's `cd pkg/drivers/nvidia` predecessor, which has not landed (Makefile still has `cd pkg/gpumon`)"
  - "SchedCollector type retained in pkg/commonmon (only the `Phase 7 MON-01` marker comment deleted) — the type is still referenced by CommonMonitor and stays symmetric with the MON-02/MON-03 collectors that plans 07-10/07-11 own"
  - "schedulerProbe.Start returns nil (soft no-op) when the probe is not loaded — degrade-and-continue: a failed Load/Attach must not escalate to a hard errgroup cancellation of sibling probes"
  - "probesReg.StartAll wired in monitor.go (not main.go) right after LoadAndAttachAll — guarantees p.ringBuf is open before Start reads it"

requirements-completed: [MON-01]

# Metrics
duration: 17min
completed: 2026-05-14
---

# Phase 7 Plan 09: MON-01 Scheduler ProbeProvider Package Summary

**First reference ProbeProvider implementation — `pkg/probes/scheduler/` lands as a self-contained probe package (D-03) with its own `finish_task_switch` kprobe, bpf2go-generated bindings, push-model ringbuf reader, and 3 bounded-cardinality Prometheus counters; the Plan 07-03 staged log is replaced with the real `probesReg.Register` call and the 4 pre-marked `Phase 7 MON-01` commonmon stubs are deleted.**

## Performance

- **Duration:** ~17 min
- **Tasks:** 2 (both `type="auto"`)
- **Files:** 12 (7 created, 5 modified)
- **Commits:** 2 atomic per-task commits

## Accomplishments

- **`pkg/probes/scheduler/` package** — first reference `ProbeProvider` (D-03 self-contained layout): owns its own `.bpf.c` + bpf2go `go:generate` directive + attach logic + Prometheus collectors.
- **`scheduler.bpf.c`** — `kprobe/finish_task_switch` that reuses `gpu-ebpf/headers/tier1_sched.bpf.h` for the `sched_switch_event` + `tier1_event_header` layout and the `sched_should_trace_switch` / `sched_is_voluntary_switch` helpers. Ships its own dedicated, bounded **256 KB** ringbuf (`sched_events`). `//go:build ignore` keeps the Go toolchain from treating the eBPF source as a cgo C file.
- **`scheduler_linux.go`** — `schedulerProbe` implements all 6 `ProbeProvider` methods with bpf2go-generated `schedTrace*` bindings. Push-model ringbuf reader (`readEvents`) with transient-error backoff (fail-hard only after a sustained >10-error/s storm), non-blocking 50ms emit + drop counter, and a ctx-cancel watcher that closes the reader so a blocked `rb.Read()` unblocks within the Phase 6 PROD-01 10s bound.
- **`scheduler_stub.go`** — non-Linux STUB-01 paired-file. `LoadProbes` returns a `runtime.GOOS`-aware error (degrade-and-continue); the rest are no-ops. Exported signature set (`Options`, `SwitchEvent`, `New(_ Options) probes.ProbeProvider`) is identical to the Linux file.
- **`collector.go`** — 3 label-free Prometheus counters: `loxilb_agent_scheduler_events_total`, `loxilb_agent_scheduler_events_dropped_total`, `loxilb_agent_scheduler_parse_errors_total`. No per-PID / per-comm / per-CPU labels — Phase 6 PROD-04 D-13 bounded cardinality.
- **`scheduler_test.go`** — `TestProbeProviderSatisfaction` (compile-time + smoke interface assertion), `TestDecodeEvent` (wire-format decode-path + undersized-record rejection), `TestPushSemantics` (D-10 non-blocking-emit contract — un-gates Plan 07-02 `TestSinkPushSemantics` for the scheduler probe), and `TestLoadProbesIdempotent` (`t.Skip` — CAP_BPF integration test deferred to Phase 9 TEST-06).
- **`pkg/gpumon/probes_sink.go`** — `probesSinkAdapter` implements `probes.Sink`: honors the D-10 ctx-cancel contract, routes events to `slog` at debug level. Per-probe Prometheus accounting stays in each probe's own `Collectors()`.
- **`main.go`** — Plan 07-03 staged `slog.Info("plugin_registered_pending", "name", "scheduler", …)` replaced with the real `probesReg.Register("scheduler", scheduler.New(scheduler.Options{}))`, gated on `opts.Probes.Scheduler.Enabled`. `pkg/probes/scheduler` import added. `TODO(07-09)` removed; `TODO(07-10)` / `TODO(07-11)` retained.
- **`pkg/gpumon/monitor.go`** — `probesReg.StartAll(ctx, g.eg, newProbesSink())` spawned on the parent errgroup right after `LoadAndAttachAll`, so each probe's ringbuf reader runs only after its probes are loaded + attached.
- **`Makefile`** — `generate-ebpf` gains an explicit per-package bpf2go call for the scheduler probe (RESEARCH §11 explicit-call pattern, not glob).
- **`pkg/commonmon/`** — all 4 pre-marked `Phase 7 MON-01` markers deleted: `collectors.go:530` (the `SchedCollector.ProcessEvent` body comment) + `monitor.go:435/795/867` (the lifecycle markers).

## Task Commits

| Task | Name | Commit | Files |
| ---- | ---- | ------ | ----- |
| 1 | Create `pkg/probes/scheduler/` package (6 files) | `5c8917a` (feat) | pkg/probes/scheduler/{doc.go, scheduler.bpf.c, scheduler_linux.go, scheduler_stub.go, collector.go, scheduler_test.go} |
| 2 | Makefile + main.go integration + commonmon stub deletion + StartAll wiring | `75bba82` (feat) | Makefile, main.go, pkg/gpumon/probes_sink.go, pkg/gpumon/monitor.go, pkg/commonmon/collectors.go, pkg/commonmon/monitor.go, pkg/probes/scheduler/scheduler_linux.go |

## ProbeProvider Satisfaction

`schedulerProbe` (Linux) and `stubProbe` (non-Linux) both satisfy `probes.ProbeProvider` — compile-time assertions in both files:

```go
var _ probes.ProbeProvider = (*schedulerProbe)(nil)  // scheduler_linux.go
var _ probes.ProbeProvider = (*stubProbe)(nil)       // scheduler_stub.go
```

Methods: `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start(ctx, sink)`, `Collectors`.

## bpf2go Directive

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 schedTrace ./scheduler.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include -I../../../gpu-ebpf/programs
```

3-level relative paths (`../../../`) from `pkg/probes/scheduler/` to the repo root. The `-I../../../gpu-ebpf/programs` include was **added** (Rule 3 blocking fix) so the compiler finds the BTF-generated `vmlinux.h` (produced by `make subsys` into `gpu-ebpf/programs/`). It is appended *after* the libbpf include so the headers→libbpf adjacency the plan's acceptance grep checks for is preserved.

## Collectors (3 bounded-cardinality counters)

| Metric | Type | Labels | Purpose |
| ------ | ---- | ------ | ------- |
| `loxilb_agent_scheduler_events_total` | Counter | none | Total context-switch events received from the kernel |
| `loxilb_agent_scheduler_events_dropped_total` | Counter | none | Events dropped on Sink saturation (D-10 contract) |
| `loxilb_agent_scheduler_parse_errors_total` | Counter | none | Ringbuf records that failed to decode |

All label-free — Phase 6 PROD-04 D-13 bounded cardinality. Per-PID attribution is deferred to Phase 8 K8s pod enrichment.

## Makefile Diff

`generate-ebpf` recipe — added a second `@BPF2GO_CC=…` recipe line:

```makefile
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/probes/scheduler && BPF2GO_CC=$$BPF2GO_CC go generate ./scheduler_linux.go
```

## main.go Register Call Site

`main.go:255-262` (post-edit) — inside `runAgent`, between the NVIDIA driver registration block and the orchestrator handoff (`monitor.UseDriversRegistry` / `monitor.UseProbesRegistry`):

```go
if opts.Probes.Scheduler.Enabled {
    if err := probesReg.Register("scheduler", scheduler.New(scheduler.Options{})); err != nil {
        return fmt.Errorf("register scheduler probe: %w", err)
    }
}
```

## commonmon Stub Deletion Audit

`grep -rn 'Phase 7 MON-01' pkg/commonmon/` → **0 matches** (exit 1). All 4 markers removed:

| Location | Marker (deleted) | Action |
| -------- | ---------------- | ------ |
| `collectors.go:530` | `// Phase 7 MON-01: ProbeProvider interface stub …` | Comment removed from `SchedCollector.ProcessEvent`; method body kept as a documented no-op (the `SchedCollector` type is still referenced by `CommonMonitor` and symmetric with the MON-02/MON-03 collectors that plans 07-10/07-11 own) |
| `monitor.go:435` | `// Phase 7 MON-01/02/03: Load scheduler, memory, thermal probes …` | Line deleted |
| `monitor.go:795` | `// Phase 7 MON-01/02/03: Update scheduler, memory, thermal metrics …` | Line deleted |
| `monitor.go:867` | `// Phase 7 MON-01/02/03: Detach scheduler, memory, thermal probes …` | Line deleted |

The `collectors.go:548/566` `Phase 7 MON-02` / `Phase 7 MON-03` markers are left intact — they are the responsibility of plans 07-10/07-11.

## Regression Sweep Status

- `go build ./...` (Darwin) — exits 0.
- `GOOS=linux go build ./pkg/probes/` — exits 0.
- `go vet ./...` — analysis clean (zero diagnostics; non-zero exit is the pre-existing macOS `malformed LC_DYSYMTAB` linker warning documented in 07-03 `deferred-items.md`).
- `go test ./pkg/probes/...` — `ok` (pkg/probes PASS; pkg/probes/scheduler "no test files" on Darwin — `scheduler_test.go` is `//go:build linux`).
- `go test ./pkg/gpumon/` — `ok`.
- `gofmt -l` on all created/modified `.go` files — clean.
- `testdata/golden/grpc_*.json` — unchanged (gRPC handler surface untouched — Phase 1 TEST-00 preserved).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Added `//go:build ignore` to `scheduler.bpf.c`**
- **Found during:** Task 1 verification (`go build ./pkg/probes/scheduler/`).
- **Issue:** The plan-supplied `scheduler.bpf.c` had no Go build constraint. An in-package `.bpf.c` file makes `go build` fail with `C source files not allowed when not using cgo or SWIG: scheduler.bpf.c` — the Go toolchain treats `.c` files as cgo sources. The existing `gpu-ebpf/programs/*.bpf.c` files do not hit this because they live *outside* any Go package.
- **Fix:** Added `//go:build ignore` as the first line of `scheduler.bpf.c` (the cilium/ebpf standard in-package layout — to the C/clang preprocessor it is a comment; to `go build` it excludes the file from the package). bpf2go still compiles it via the `go:generate` directive.
- **Files modified:** `pkg/probes/scheduler/scheduler.bpf.c`
- **Commit:** `5c8917a`

**2. [Rule 3 - Blocking] Added `-I../../../gpu-ebpf/programs` to the bpf2go directive**
- **Found during:** Task 1 (writing `scheduler_linux.go` against the header layout).
- **Issue:** The plan's bpf2go directive included only `-I.../gpu-ebpf/headers` and `-I.../gpu-ebpf/libbpf/...`. The eBPF source `#include "vmlinux.h"`, but `vmlinux.h` is BTF-generated by `make subsys` into `gpu-ebpf/programs/` (and `gpu-ebpf/kernel/`) — neither of the planned include paths covers it, so bpf2go compilation would fail to resolve `vmlinux.h`.
- **Fix:** Appended `-I../../../gpu-ebpf/programs` to the directive. It is placed *after* the libbpf include so the `headers` → `libbpf` adjacency the plan's Task 1 acceptance grep checks for is preserved.
- **Files modified:** `pkg/probes/scheduler/scheduler_linux.go`
- **Commit:** `5c8917a`

**3. [Rule 3 - Blocking] Makefile scheduler generate uses a repo-root-relative `cd`, not the planned chained `../../../` form**
- **Found during:** Task 2 (Makefile `generate-ebpf` edit).
- **Issue:** The plan's Step 1 and acceptance criterion expect the scheduler bpf2go call appended as `… && cd ../../../pkg/probes/scheduler && …`, chained off a *preceding* `cd pkg/drivers/nvidia` that Plan 07-06 was supposed to have added. Plan 07-06 has **not** landed in this base — the Makefile still has `cd pkg/gpumon` (2 levels deep). `cd ../../../pkg/probes/scheduler` from `pkg/gpumon` resolves to `<parent-of-repo>/pkg/probes/scheduler` and escapes the repo root, breaking the build.
- **Fix:** Added the scheduler bpf2go call as a **separate recipe line** with a repo-root-relative `cd pkg/probes/scheduler` (each Makefile recipe line starts from the Makefile's directory). This is the correct, working, and composable form (RESEARCH §11 "explicit per-package call" pattern) and composes cleanly with whatever Plan 07-06 does to the cuda line.
- **Files modified:** `Makefile`
- **Commit:** `75bba82`

**4. [Rule 1 - Bug] `schedulerProbe.Start` returns nil (soft no-op) when the probe is not loaded**
- **Found during:** Task 2 (wiring `probesReg.StartAll` into `monitor.go`).
- **Issue:** `StartAll` spawns `Start` for *every* registered probe — including a probe whose `LoadProbes`/`AttachProbes` failed under the Plan 07-04 degrade-and-continue path. The plan-sketched `readEvents` returned an `error` when `p.ringBuf == nil`; via the `StartAll` errgroup, a non-context error **cancels all sibling errgroup workers** — escalating a *soft* Load/Attach failure into a *hard* shutdown of unrelated probes (and the whole agent's worker group).
- **Fix:** `readEvents` now logs `slog.Warn("scheduler probe not started", "reason", "not loaded")` and returns `nil` when `p.ringBuf == nil`. The hard-failure path (a non-context error from a *running* reader — sustained ringbuf error storm) is preserved; only the "never loaded" case is downgraded to a clean no-op, consistent with the Landmine 10 soft/hard dichotomy.
- **Files modified:** `pkg/probes/scheduler/scheduler_linux.go`
- **Commit:** `75bba82`

### Plan-text imprecisions handled (no source change)

- **Task 1 acceptance grep `loxilb_agent.*scheduler.*events_total` on one line:** Prometheus `CounterOpts` idiomatically splits `Namespace` / `Subsystem` / `Name` across separate lines (as the plan's own Step 5 example code does — which would also fail this grep). Satisfied by a `collector.go` doc comment that names the 3 fully-resolved metric names (`loxilb_agent_scheduler_events_total` etc.) on single lines — documents the resolved series for operators and clears the grep without compromising the idiomatic Prometheus pattern.
- **Task 2 acceptance grep `cd ../../../pkg/probes/scheduler …`:** does not match the Makefile (see Deviation 3). The deviation's repo-root-relative form is the correct version; the criterion's literal regex assumed an un-landed Plan 07-06 state.
- **Plan Step 3 describes a `collectSchedulerEvents()` function to delete** — no such function exists in `pkg/commonmon/collectors.go`. The actual `Phase 7 MON-01` marker is the comment inside `SchedCollector.ProcessEvent`. The binding acceptance criterion (`! grep 'Phase 7 MON-01' …`) is satisfied; see the stub-deletion audit above.

**Total deviations:** 3 auto-fixed blocking issues + 1 auto-fixed bug. No interface/contract deviation from plan intent.

## Deferred Issues

Logged to `.planning/phases/07-plugin-architecture/deferred-items.md` (SCOPE BOUNDARY rule — reproduces on the base commit `8279114`, not caused by this plan):

- `pkg/commonmon/metrics_test.go:72` `TestMetricsLabels` panics with `inconsistent label cardinality: expected 4 label values but got 3`. A pre-existing test/metric mismatch in `pkg/commonmon` — verified by `git stash` of the 07-09 `pkg/commonmon/` changes (comment-only deletions) still reproducing the identical panic on the base. Unrelated to the MON-01 scheduler probe; out of scope for Plan 07-09.

## Verification Notes — Remote Gate

The plan's Step 5 specifies a D-07 BINDING Linux remote-gate
(`./scripts/remote-gate.sh "make clean && make generate-ebpf && make build"`
and the `go test` sweep). The remote-gate is **not configured in this
worktree** — no `.vscode/sftp.json` and no `REMOTE_HOST` env override
(`./scripts/remote-gate.sh "echo gate-test"` → `ERROR: .vscode/sftp.json not
found and no env overrides set`). This is the same environment limitation
Plan 07-04's summary documented. Local verification stands in: full Darwin
`go build ./...` green, `GOOS=linux go build ./pkg/probes/` green, `go vet
./...` analysis clean, `go test ./pkg/probes/... ./pkg/gpumon/...` green,
`gofmt -l` clean. **The Linux remote-gate — in particular `make
generate-ebpf` actually running bpf2go on `scheduler.bpf.c`, and `go test
./pkg/probes/scheduler/...` on Linux where `scheduler_linux.go` +
`scheduler_test.go` compile — must be run at phase verification.** The
bpf2go-generated `schedTrace*` bindings cannot be exercised from this Darwin
worktree.

## User Setup Required

None — no external service configuration required for this plan. Operators
opt the scheduler probe in via `probes.scheduler.enabled: true` (or
`--probes-scheduler-enabled`) — default false per D-08.

## Next Phase Readiness

- `pkg/probes/scheduler/` is the proven reference shape for plans 07-10
  (memory probe) and 07-11 (thermal probe) — same package layout, same
  `_linux`/`_stub` STUB-01 pair, same bpf2go directive shape (3-level
  relative paths + `gpu-ebpf/programs` for `vmlinux.h`), same `//go:build
  ignore` `.bpf.c` convention.
- The `Makefile` `generate-ebpf` per-package-call pattern is established;
  07-10/07-11 append their own recipe lines.
- `main.go` has a clear template — replace the `plugin_registered_pending`
  log with a real `probesReg.Register` call.
- `probesReg.StartAll` + `probesSinkAdapter` are wired once in `monitor.go`
  and cover all probes — 07-10/07-11 need no further StartAll wiring.
- The `collectors.go:548/566` `Phase 7 MON-02` / `Phase 7 MON-03` markers
  remain for plans 07-10/07-11 to delete.
- No blockers. The Linux remote-gate is the one outstanding verification
  item (environment limitation, not a code defect).

## Self-Check: PASSED

- `pkg/probes/scheduler/doc.go` — FOUND
- `pkg/probes/scheduler/scheduler.bpf.c` — FOUND
- `pkg/probes/scheduler/scheduler_linux.go` — FOUND
- `pkg/probes/scheduler/scheduler_stub.go` — FOUND
- `pkg/probes/scheduler/collector.go` — FOUND
- `pkg/probes/scheduler/scheduler_test.go` — FOUND
- `pkg/gpumon/probes_sink.go` — FOUND
- `.planning/phases/07-plugin-architecture/07-09-SUMMARY.md` — FOUND
- Commit `5c8917a` (`feat(07-09): mon-01 scheduler ProbeProvider package (D-03)`) — FOUND
- Commit `75bba82` (`feat(07-09): wire scheduler probe — Makefile + main.go + commonmon stub deletion`) — FOUND
- `go build ./...` (Darwin) exits 0; `go test ./pkg/probes/... ./pkg/gpumon/...` green

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
