---
phase: 07-plugin-architecture
plan: 10
subsystem: probes
tags: [ebpf, plugin-architecture, probes, memory, oom, kprobe, bpf2go, push-model, prometheus]

# Dependency graph
requires:
  - phase: 07-plugin-architecture
    provides: "Plan 07-02 ProbeProvider + Sink + Event interfaces (pkg/probes/probe.go) — memoryProbe implements them"
  - phase: 07-plugin-architecture
    provides: "Plan 07-03 probes.Registry + Register signature + main.go staged plugin_registered_pending log"
  - phase: 07-plugin-architecture
    provides: "Plan 07-04 LoadAndAttachAll degrade-and-continue body + orchestrator wiring (monitor.go)"
  - phase: 07-plugin-architecture
    provides: "Plan 07-09 pkg/probes/scheduler/ — the proven self-contained ProbeProvider package shape mirrored here; probesReg.StartAll + probesSinkAdapter wired once in monitor.go cover this probe too"
  - phase: 03-dependency-modernization
    provides: "errgroup adoption (DEP-03 D-06) — the memory ringbuf reader joins the parent errgroup via StartAll"
  - phase: 06-production-hardening
    provides: "PROD-04 D-13 bounded cardinality — memory Prometheus collectors are label-free counters"
provides:
  - "pkg/probes/memory/ — second reference ProbeProvider package (D-03 self-contained probe layout)"
  - "memory.bpf.c — oom_kill_process kprobe reusing gpu-ebpf/headers/tier1_memory.bpf.h"
  - "memoryProbe — ProbeProvider impl with bpf2go-generated bindings + push-model ringbuf reader"
  - "memory_stub.go — non-Linux STUB-01 paired-file with identical exported signatures"
  - "3 bounded-cardinality Prometheus counters (events_total, events_dropped_total, parse_errors_total)"
  - "main.go probesReg.Register(\"memory\", memory.New(...)) — replaces the Plan 07-03 staged log"
affects: [07-11]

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
    - pkg/probes/memory/doc.go
    - pkg/probes/memory/memory.bpf.c
    - pkg/probes/memory/memory_linux.go
    - pkg/probes/memory/memory_stub.go
    - pkg/probes/memory/collector.go
    - pkg/probes/memory/memory_test.go
  modified:
    - Makefile
    - main.go
    - pkg/commonmon/collectors.go

key-decisions:
  - "Kernel hook = kprobe/oom_kill_process — tier1_memory.bpf.h is structured around OOM events (mem_oom_event struct, mem_init_oom_event helper, TIER1_MEM_OOM_KILL event type); oom_kill_process is the kernel function the OOM killer calls to terminate a victim, oc->chosen is the victim task_struct"
  - "memory.bpf.c ships its own dedicated 256 KB ringbuf (memory_events) rather than reusing the shared common_probe_events ring — the probe owns its full data plane per D-03 (mirrors Plan 07-09 scheduler)"
  - "Wire size oomEventSize = 84 bytes — struct mem_oom_event is __attribute__((packed)): 32-byte hdr + killed_pid(4) + triggered_pid(4) + total_vm_kb(8) + rss_kb(8) + oom_score_adj(2) + reserved(2) + comm[16] + pages_freed(8). The header's '80 bytes total' comment is stale; packed layout is 84"
  - "Makefile memory generate added as a SEPARATE recipe line with repo-root-relative `cd pkg/probes/memory` — the planned chained `cd ../memory` form assumed Plan 07-06's `cd pkg/drivers/nvidia` predecessor which has not landed; same deviation Plan 07-09 made for the scheduler entry"
  - "MemoryCollector type retained in pkg/commonmon (only the `Phase 7 MON-02` marker comment deleted, doc comment expanded) — the type is still referenced by CommonMonitor and stays symmetric with the MON-03 collector that plan 07-11 owns; identical treatment to Plan 07-09's SchedCollector"
  - "pkg/commonmon/monitor.go NOT modified — grep confirmed zero `Phase 7 MON-02` markers there (the memoryCollector field + NewMemoryCollector init stay; the MemoryCollector type still exists). Plan 07-09 already deleted the combined MON-01/02/03 lifecycle markers in monitor.go"

requirements-completed: [MON-02]

# Metrics
duration: 14min
completed: 2026-05-14
---

# Phase 7 Plan 10: MON-02 Memory-Pressure ProbeProvider Package Summary

**Second reference ProbeProvider implementation — `pkg/probes/memory/` lands as a self-contained probe package (D-03) with its own `oom_kill_process` kprobe, bpf2go-generated bindings, push-model ringbuf reader, and 3 bounded-cardinality Prometheus counters; the Plan 07-03 staged log is replaced with the real `probesReg.Register` call and the pre-marked `Phase 7 MON-02` commonmon stub marker is deleted.**

## Performance

- **Duration:** ~14 min
- **Tasks:** 2 (both `type="auto"`)
- **Files:** 9 (6 created, 3 modified)
- **Commits:** 2 atomic per-task commits

## Accomplishments

- **`pkg/probes/memory/` package** — second reference `ProbeProvider` (D-03 self-contained layout), mirroring `pkg/probes/scheduler/` (Plan 07-09 template): owns its own `.bpf.c` + bpf2go `go:generate` directive + attach logic + Prometheus collectors.
- **`memory.bpf.c`** — `kprobe/oom_kill_process` that reuses `gpu-ebpf/headers/tier1_memory.bpf.h` for the `mem_oom_event` struct + `tier1_event_header` layout. Reads `oc->chosen` (the OOM-killer's victim `task_struct`) via `BPF_CORE_READ` for the killed PID + comm; `current` PID is the triggering process. Ships its own dedicated, bounded **256 KB** ringbuf (`memory_events`). `//go:build ignore` keeps the Go toolchain from treating the eBPF source as a cgo C file.
- **`memory_linux.go`** — `memoryProbe` implements all 6 `ProbeProvider` methods with bpf2go-generated `memoryTrace*` bindings. Push-model ringbuf reader (`readEvents`) with transient-error backoff (fail-hard only after a sustained >10-error/s storm), non-blocking 50ms emit + drop counter, and a ctx-cancel watcher that closes the reader so a blocked `rb.Read()` unblocks within the Phase 6 PROD-01 10s bound. Soft-failure `Start` (returns nil when `ringBuf == nil`) so a failed Load/Attach does not cancel sibling errgroup workers.
- **`memory_stub.go`** — non-Linux STUB-01 paired-file. `LoadProbes` returns a `runtime.GOOS`-aware error (degrade-and-continue); the rest are no-ops. Exported signature set (`Options`, `OOMEvent`, `New(_ Options) probes.ProbeProvider`) is identical to the Linux file.
- **`collector.go`** — 3 label-free Prometheus counters: `loxilb_agent_memory_events_total`, `loxilb_agent_memory_events_dropped_total`, `loxilb_agent_memory_parse_errors_total`. No per-PID / per-comm / per-CPU labels — Phase 6 PROD-04 D-13 bounded cardinality. Per-PID attribution is deferred to Phase 8 K8s pod enrichment.
- **`memory_test.go`** — `TestProbeProviderSatisfaction` (compile-time + smoke interface assertion), `TestDecodeEvent` (wire-format decode-path including `oom_score_adj` signed-int round-trip + undersized-record rejection), `TestPushSemantics` (D-10 non-blocking-emit contract), and `TestLoadProbesIdempotent` (`t.Skip` — CAP_BPF integration test deferred to Phase 9 TEST-06).
- **`doc.go`** — package doc, same shape as `scheduler/doc.go` with memory/MON-02 substitutions.
- **`Makefile`** — `generate-ebpf` gains an explicit per-package bpf2go call for the memory probe (separate `@BPF2GO_CC=…` recipe line).
- **`main.go`** — Plan 07-03 staged `slog.Info("plugin_registered_pending", "name", "memory", …)` replaced with the real `probesReg.Register("memory", memory.New(memory.Options{}))`, gated on `opts.Probes.Memory.Enabled`. `pkg/probes/memory` import added. `TODO(07-10)` removed; `TODO(07-11)` retained.
- **`pkg/commonmon/collectors.go`** — the `Phase 7 MON-02` marker comment inside `MemoryCollector.ProcessEvent` deleted; doc comment expanded to explain the type is retained as a documented no-op (still referenced by `CommonMonitor`).

## Task Commits

| Task | Name | Commit | Files |
| ---- | ---- | ------ | ----- |
| 1 | Create `pkg/probes/memory/` package (6 files) | `161be4d` (feat) | pkg/probes/memory/{doc.go, memory.bpf.c, memory_linux.go, memory_stub.go, collector.go, memory_test.go} |
| 2 | Makefile + main.go integration + commonmon stub deletion | `68c993e` (feat) | Makefile, main.go, pkg/commonmon/collectors.go |

## ProbeProvider Satisfaction

`memoryProbe` (Linux) and `stubProbe` (non-Linux) both satisfy `probes.ProbeProvider` — compile-time assertions in both files:

```go
var _ probes.ProbeProvider = (*memoryProbe)(nil)  // memory_linux.go
var _ probes.ProbeProvider = (*stubProbe)(nil)    // memory_stub.go
```

Methods: `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start(ctx, sink)`, `Collectors`.

## bpf2go Directive

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 memoryTrace ./memory.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include -I../../../gpu-ebpf/programs
```

bpf2go target name: **`memoryTrace`** (generates `memoryTraceObjects`, `loadMemoryTraceObjects`, and the `MemoryEvents` / `MemoryOomKill` map+program fields). 3-level relative paths (`../../../`) from `pkg/probes/memory/` to the repo root. The `-I../../../gpu-ebpf/programs` include is carried over from Plan 07-09 (it resolves the BTF-generated `vmlinux.h` produced by `make subsys` into `gpu-ebpf/programs/`); it is appended *after* the libbpf include so the headers→libbpf adjacency the plan's acceptance grep checks for is preserved.

## Kernel Hook Chosen

`kprobe/oom_kill_process` — `gpu-ebpf/headers/tier1_memory.bpf.h` is structured entirely around OOM events: it provides `struct mem_oom_event`, the `mem_init_oom_event` helper, and the `TIER1_MEM_OOM_KILL` event type. `oom_kill_process(struct oom_control *oc)` is the kernel function the OOM killer invokes to terminate a victim; `oc->chosen` is the victim `task_struct` (read via `BPF_CORE_READ` for `tgid` + `comm`), and `current` is the task that triggered the allocation driving the system OOM. OOM kills are rare + critical — the probe applies no sampling.

## Collectors (3 bounded-cardinality counters)

| Metric | Type | Labels | Purpose |
| ------ | ---- | ------ | ------- |
| `loxilb_agent_memory_events_total` | Counter | none | Total memory-pressure OOM-kill events received from the kernel |
| `loxilb_agent_memory_events_dropped_total` | Counter | none | Events dropped on Sink saturation (D-10 contract) |
| `loxilb_agent_memory_parse_errors_total` | Counter | none | Ringbuf records that failed to decode |

All label-free — Phase 6 PROD-04 D-13 bounded cardinality.

## Makefile Diff

`generate-ebpf` recipe — added a third `@BPF2GO_CC=…` recipe line after the scheduler entry:

```makefile
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/probes/memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go
```

## main.go Register Call Site

`main.go:266-275` (post-edit) — inside `runAgent`, immediately after the scheduler probe registration block:

```go
if opts.Probes.Memory.Enabled {
    if err := probesReg.Register("memory", memory.New(memory.Options{})); err != nil {
        return fmt.Errorf("register memory probe: %w", err)
    }
}
```

The Plan 07-03 staged `slog.Info("plugin_registered_pending", "name", "memory", …)` block (formerly after `ApplyPluginHealth`) was deleted. `probesReg.StartAll` + `probesSinkAdapter` were wired once in `monitor.go` by Plan 07-09 and already cover every registered probe — no further StartAll wiring needed for the memory probe.

## commonmon Stub Deletion Audit

`grep -rn 'Phase 7 MON-02' pkg/commonmon/collectors.go pkg/commonmon/monitor.go` → **0 matches** (exit 1).

| Location | Marker (deleted) | Action |
| -------- | ---------------- | ------ |
| `collectors.go` `MemoryCollector.ProcessEvent` | `// Phase 7 MON-02: ProbeProvider interface stub — memory-pressure probe implemented in plugin architecture phase` | Comment removed; method body kept as a documented no-op (the `MemoryCollector` type is still referenced by `CommonMonitor` and symmetric with the MON-03 collector that plan 07-11 owns — identical treatment to Plan 07-09's `SchedCollector`) |
| `monitor.go` | _(none)_ | No change — grep confirmed zero `Phase 7 MON-02` markers in monitor.go. The `memoryCollector` field + `NewMemoryCollector` init stay (the type still exists). Plan 07-09 already deleted the combined MON-01/02/03 lifecycle markers in monitor.go |

The `collectors.go` `Phase 7 MON-03` marker (inside `ThermalCollector.ProcessEvent`) is left intact — it is the responsibility of plan 07-11.

## Regression Sweep Status

- `go build ./...` (Darwin) — exits 0.
- `GOOS=linux go build ./pkg/probes/` — exits 0.
- `go vet ./pkg/probes/memory/ ./pkg/probes/` — analysis clean (exit 0).
- `go test ./pkg/probes/...` — `ok` (pkg/probes PASS; pkg/probes/memory + pkg/probes/scheduler "no test files" on Darwin — `memory_test.go` is `//go:build linux`).
- `gofmt -l` on all created/modified `.go` files — clean.
- `testdata/golden/grpc_*.json` — unchanged (`git diff --stat HEAD -- testdata/golden/` empty — gRPC handler surface untouched; Phase 1 TEST-00 preserved).

## Deviations from Plan

### Plan-text imprecisions handled (no source change beyond the documented form)

**1. [Plan Step 1 — Makefile chained-`cd` form] Memory bpf2go call added as a separate recipe line, not the chained `cd ../memory` form**
- **Found during:** Task 2 (Makefile `generate-ebpf` edit).
- **Issue:** The plan's Step 1 and acceptance criterion expect the memory bpf2go call appended as `… && cd ../memory && …`, chained off the scheduler `cd pkg/probes/scheduler`. But each Makefile recipe line starts fresh from the Makefile's directory — the scheduler entry is itself a standalone `@BPF2GO_CC=…` recipe line (Plan 07-09 Deviation 3, for the same reason: the planned chain assumed an un-landed Plan 07-06 `cd pkg/drivers/nvidia` predecessor). A chained `cd ../memory` from a *separate* line would resolve relative to the Makefile dir, not `pkg/probes/scheduler`.
- **Fix:** Added the memory bpf2go call as its own `@BPF2GO_CC=…` recipe line with a repo-root-relative `cd pkg/probes/memory` — the correct, working, composable form (RESEARCH §11 "explicit per-package call" pattern), identical in shape to Plan 07-09's scheduler entry.
- **Acceptance-criterion impact:** The plan's literal grep `cd \.\./memory && BPF2GO_CC=…` does not match; the actual `cd pkg/probes/memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go` is the on-disk truth and is the working form.

**2. [Plan Step 3 — commonmon `monitor.go` listed in files_modified] monitor.go not modified**
- **Found during:** Task 2 (`read_first` grep for `Phase 7 MON-02` in commonmon).
- **Issue:** The plan's frontmatter `files_modified` and Step 3 list `pkg/commonmon/monitor.go`, but a grep confirmed zero `Phase 7 MON-02` markers there. Plan 07-09 already deleted the combined MON-01/02/03 lifecycle markers in monitor.go (its SUMMARY documents this). The `memoryCollector` field + `NewMemoryCollector` init are kept — the `MemoryCollector` type still exists.
- **Fix:** No change to monitor.go. The plan's Step 3 explicitly anticipated this ("Plan 07-10 may have nothing to delete in monitor.go — verify by grep before the plan runs").

**3. [Plan acceptance — `MemoryCollector` deletion] Type retained as a documented no-op, only the marker comment deleted**
- **Found during:** Task 2 (reading `pkg/commonmon/collectors.go:540-556`).
- **Issue:** The plan's objective says "deletes pre-marked Phase 7 MON-02 stub at `pkg/commonmon/collectors.go:548`". The actual `Phase 7 MON-02` marker is a single comment line *inside* `MemoryCollector.ProcessEvent` — not a deletable standalone function. The `MemoryCollector` type + `NewMemoryCollector` constructor are still referenced by `CommonMonitor` (monitor.go:326/400).
- **Fix:** Deleted only the marker comment; expanded the doc comment to explain the type is retained as a documented no-op. This is the exact same treatment Plan 07-09 gave `SchedCollector` (its SUMMARY documents the identical rationale). The binding acceptance criterion `! grep 'Phase 7 MON-02' pkg/commonmon/…` is satisfied (0 matches).

**Total deviations:** 0 source-behavior deviations; 3 plan-text imprecisions handled per the proven Plan 07-09 precedent. No interface/contract deviation from plan intent.

## Deferred Issues

Logged previously to `.planning/phases/07-plugin-architecture/deferred-items.md` by Plan 07-09 (SCOPE BOUNDARY rule — reproduces on the base commit, not caused by this plan):

- `pkg/commonmon/metrics_test.go:72` `TestMetricsLabels` panics with `inconsistent label cardinality`. Verified pre-existing during this plan's regression sweep: `git stash` of the 07-10 `pkg/commonmon/collectors.go` change (a comment-only edit) still reproduces the identical panic on the base. Unrelated to the MON-02 memory probe; out of scope for Plan 07-10.

## Verification Notes — Remote Gate

The plan's Step 4 specifies a D-07 BINDING Linux remote-gate
(`./scripts/remote-gate.sh "make clean && make generate-ebpf && make build"`
and the `go test` sweep). The remote-gate is **not configured in this
worktree** — `./scripts/remote-gate.sh "echo gate-test"` →
`ERROR: .vscode/sftp.json not found and no env overrides set`. This is
the same environment limitation Plans 07-04 and 07-09 documented. Local
verification stands in: full Darwin `go build ./...` green, `GOOS=linux
go build ./pkg/probes/` green, `go vet ./pkg/probes/memory/
./pkg/probes/` analysis clean, `go test ./pkg/probes/...` green, `gofmt
-l` clean. **The Linux remote-gate — in particular `make generate-ebpf`
actually running bpf2go on `memory.bpf.c`, and `go test
./pkg/probes/memory/...` on Linux where `memory_linux.go` +
`memory_test.go` compile against the bpf2go-generated `memoryTrace*`
bindings — must be run at phase verification.** The bpf2go-generated
bindings cannot be exercised from this Darwin worktree.

## User Setup Required

None — no external service configuration required for this plan.
Operators opt the memory probe in via `probes.memory.enabled: true` (or
`--probes-memory-enabled`) — default false per D-08.

## Next Phase Readiness

- `pkg/probes/memory/` joins `pkg/probes/scheduler/` as a proven
  reference shape for plan 07-11 (thermal probe) — same package layout,
  same `_linux`/`_stub` STUB-01 pair, same bpf2go directive shape.
- The `Makefile` `generate-ebpf` per-package-call pattern now has two
  entries (scheduler + memory); 07-11 appends its own recipe line.
- `main.go` has two real `probesReg.Register` calls; only the
  `TODO(07-11)` thermal staged log remains.
- `probesReg.StartAll` + `probesSinkAdapter` (wired once in monitor.go
  by Plan 07-09) already cover the memory probe — 07-11 needs no further
  StartAll wiring.
- The `collectors.go` `Phase 7 MON-03` marker remains for plan 07-11 to
  delete.
- No blockers. The Linux remote-gate is the one outstanding
  verification item (environment limitation, not a code defect).

## Self-Check: PASSED

- `pkg/probes/memory/doc.go` — FOUND
- `pkg/probes/memory/memory.bpf.c` — FOUND
- `pkg/probes/memory/memory_linux.go` — FOUND
- `pkg/probes/memory/memory_stub.go` — FOUND
- `pkg/probes/memory/collector.go` — FOUND
- `pkg/probes/memory/memory_test.go` — FOUND
- `.planning/phases/07-plugin-architecture/07-10-SUMMARY.md` — FOUND
- Commit `161be4d` (`feat(07-10): mon-02 memory-pressure ProbeProvider package (D-03)`) — FOUND
- Commit `68c993e` (`feat(07-10): wire memory probe — Makefile + main.go + commonmon stub deletion`) — FOUND
- `go build ./...` (Darwin) exits 0; `GOOS=linux go build ./pkg/probes/` exits 0; `go test ./pkg/probes/...` green

---
*Phase: 07-plugin-architecture*
*Completed: 2026-05-14*
