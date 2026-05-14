# Phase 7: Plugin Architecture - Research

**Researched:** 2026-05-14
**Domain:** Go interface design + eBPF probe lifecycle + Prometheus integration + CGO/bpf2go build pipeline
**Confidence:** HIGH (codebase-grounded for D-01..D-16; HIGH-MEDIUM for renormalization formula and Makefile changes; MEDIUM-LOW for the pkg/commonmon network relocation verdict — recommendation below carries explicit blast-radius evidence)

## Summary

Phase 7 is two structurally distinct workstreams shipped in one milestone. **Tier A** introduces two sibling registries (`pkg/drivers/`, `pkg/probes/`) modeled exactly on `pkg/aimon/common/MonitorRegistry` (`pkg/aimon/common/monitor_interface.go:202`), defines a layered `DeviceDriver` and a push-model `ProbeProvider`, wires explicit `Register()` from `main.go`, and adds an `agent_plugin_health{name,kind,state}` gauge plus a 9th `plugin` value on the Phase 6 D-11 `component` allow-list. **Tier B** physically moves ~3.7k LOC of NVIDIA-specific code from `pkg/gpumon/` to `pkg/drivers/nvidia/` in 3 sequenced atomic plans (NVML → CUDA uprobe → vLLM monitors) and ships three self-contained `ProbeProvider` packages (`pkg/probes/{scheduler,memory,thermal}/`) that own their own `.bpf.c` + `bpf2go` directives.

The plugin contract is validated by forcing existing NVIDIA code through it — no NVIDIA behavior change, no NVIDIA feature change. The Phase 1 TEST-00 gRPC golden fixtures (`pkg/gpumon/golden_test.go:41`) plus Phase 2.1 kernel-metrics tests plus Phase 3 NVML-graceful-boot tests plus Phase 6 `/readyz` predicate are the load-bearing regression baselines.

**Primary recommendation:** Ship Phase 7 as **11 plans** (1 Wave-0, 4 Tier-A, 3 NVIDIA-refactor, 3 probe packages) + 1 docs-alignment commit. Sink interface = single method `Emit(context.Context, Event) error`. `pkg/drivers/nvidia/` stays flat (no sub-dirs). `pkg/commonmon/` network probe relocation **DEFERS to Phase 7.x** — blast radius too high (BUG-05 mutex, kernel-metrics test surface, errgroup membership). Renormalization formula = simple weight-sum normalization documented below. New `.bpf.c` files in `pkg/probes/{scheduler,memory,thermal}/` use their own per-package `bpf2go` `//go:generate` directives — Makefile gains an additional `go generate` line per package, NOT a wildcard scan of `pkg/probes/`.

## User Constraints (from CONTEXT.md)

### Locked Decisions

**D-01** Ship Tier A + Tier B in Phase 7 (single milestone). Phases 1–6 stability test passes (no plan-level rework; 2.0.5 and 2.1 were additive insertions). Phase 6 shipped 9/9 plans.

**D-02** Package layout = `pkg/drivers/{nvidia, amd, intel}/` + `pkg/probes/{scheduler, memory, thermal, network}/`. Vendor-orthogonal. AMD/Intel are empty placeholder dirs with stub `doc.go`.

**D-03** MON-01/02/03 are self-contained `ProbeProvider` packages owning their own `.bpf.c` (reusing `gpu-ebpf/headers/tier1_{sched,memory,thermal}.bpf.h`), attach logic, Prometheus collectors. The 3 stubs at `pkg/commonmon/collectors.go:530/548/566` are deleted.

**D-04** PLUG-05 NVIDIA refactor splits into 3 sequenced plans: Plan A NVML, Plan B CUDA uprobe, Plan C vLLM monitors. Each plan is atomic.

**D-05** Explicit `Register()` from `main.go`, mirror `pkg/aimon/common/MonitorRegistry` (RWMutex-protected map). Errors surface at startup (return value, not panic). Build-tag gating via `_linux`/`_stub` pairs continues.

**D-06** Degrade-and-continue on plugin failure. Each plugin's `Initialize()` returns an error. Core logs `slog.Warn("plugin disabled", "name", X, "kind", Y, "err", err)`, increments `agent_errors_total{component="plugin"}`, marks the plugin as `Failed` in the registry, and the rest of the agent keeps running. **AMENDS Phase 6 D-11** — the component allow-list grows from 8 values to 9.

**D-07** `agent_plugin_health{name, kind, state}` gauge. Labels: `name` ∈ registered plugin names; `kind` ∈ `{driver, probe}`; `state` ∈ `{healthy, degraded, failed}`. Bounded cardinality (registered plugin set finite at startup). slog.Warn on state transitions. `/readyz` predicate stays as Phase 6 D-01.

**D-08** Registered = active by default; per-plugin `Enabled` flag in config disables. Drivers default `true`. Probes default `false` (preserves `--enable-common-probe` opt-in pattern + Phase 5 D-19 backward-compat).

**D-09** Layered `DeviceDriver` interface. Core 5 methods + 3 optional sub-interfaces (`DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics`). Type-assertion gating in `prometheus.go`, `health_score.go`, `grpc.go`.

**D-10** `ProbeProvider` push model. Verbs: `LoadProbes(ctx) error`, `AttachProbes(ctx) error`, `DetachProbes(ctx) error`, `Start(ctx, sink Sink) error`. Each probe owns its ringbuf goroutine, decodes events, calls `sink.Emit(Event)`. Probe goroutines join the Phase 3 errgroup; Phase 6 PROD-01 10s shutdown applies.

**D-11** `pkg/drivers/` and `pkg/probes/` each own their interface + Registry as sibling packages.

**D-12** `FrameworkMonitor` (`pkg/aimon/`) stays independent. Three sibling plugin systems coexist by conceptual layer.

**D-13** `pkg/gpumon/` stays as orchestrator + exporter + gRPC. `EBPFMonitor` + `NVMLMonitor` interfaces deleted in favor of `DeviceDriver`. Phase 8 K8s integration plugs into the same orchestrator.

**D-14** Stubs migrate with their linux pairs. Each driver package owns its own platform split. Phase 4 STUB-01/02/03 invariants preserved.

**D-15** `health_score.go` stays in `pkg/gpumon/`, uses canonical `DeviceDriver` fields + sub-interface assertions. Weights stay 25% temp + 30% memory + 20% utilization + 15% throttling + 10% ECC. Throttle term gated by `DeviceThermals`; ECC gated by `DeviceECC`. **Renormalization must be deterministic.** Researcher MUST document the formula.

**D-16** Wave-0 t.Skip scaffold per plan.

### Claude's Discretion

- Exact go.mod/import paths for `pkg/drivers/` and `pkg/probes/` (derive from current module path)
- Exact internal layout within each driver package
- Whether `pkg/probes/network/` absorbs `pkg/commonmon/`'s TCP probe in Phase 7 or stays out of scope
- Exact `Sink` interface signature beyond `Emit(Event)`
- Empty `pkg/drivers/{amd,intel}/doc.go` content

### Deferred Ideas (OUT OF SCOPE)

- AMD/Intel driver implementations (HW-01/02/03) — v2
- Pluggable / operator-configurable health-score weights — v2
- Unifying drivers/probes/aimon under a single Plugin abstraction — v2
- MCP server unification with plugin registry — v2
- gRPC protobuf IDL — v2 debt
- Plugin hot-reload via SIGHUP — researcher to confirm; recommended UNSAFE in v1
- Full TEST-06 plugin lifecycle integration tests — Phase 9
- K8s pod/label enrichment, marker InitContainer, fleet controller — Phase 8 K8S-00..08
- Packaging changes for plugin-aware Helm charts — Phase 10 PKG-04/05
- CI lint/test/release pipeline updates for plugins — Phase 11 CICD-07

## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| **PLUG-01** | `DeviceDriver` interface with 5 core methods + clear contracts | §"Implementation Approach #4 (DeviceDriver layered interface)"; existing `NVMLMonitor` at `pkg/gpumon/types.go:216` is the seed |
| **PLUG-02** | `ProbeProvider` interface with `LoadProbes`/`AttachProbes`/`DetachProbes`/`Start(ctx, sink)` push model | §"Implementation Approach #4 (Sink interface)" + §"Existing push template at pkg/aimon/vllm/vllm_marker_monitor.go" |
| **PLUG-03** | Explicit `Register()` system — RWMutex-protected map per plugin kind, mirrors `MonitorRegistry` | `pkg/aimon/common/monitor_interface.go:202–268` is the direct template; copy verbatim with type substitution |
| **PLUG-04** | Lifecycle + health: degrade-and-continue, `agent_plugin_health` gauge, bounded cardinality | §"Implementation Approach #5 (lifecycle + gauge)"; PROD-04 D-12 LRU NOT used (bounded set) |
| **PLUG-05** | NVIDIA NVML + CUDA uprobe + vLLM monitors refactored to `pkg/drivers/nvidia/` | §"Plan Decomposition Recommendation" — 3 sequenced atomic plans; ~3.7k LOC moves preserving public surface |
| **PLUG-06** | Package structure supports new hardware as single new package | §"Implementation Approach #3 (package layout)"; AMD/Intel stub directories anchor the contract |
| **MON-01** | Scheduler probe as ProbeProvider package owning .bpf.c | §"Implementation Approach #6 (probe packages)"; reuses `gpu-ebpf/headers/tier1_sched.bpf.h` |
| **MON-02** | Memory-pressure probe as ProbeProvider package | §"Implementation Approach #6"; reuses `gpu-ebpf/headers/tier1_memory.bpf.h` |
| **MON-03** | Thermal-pressure probe as ProbeProvider package | §"Implementation Approach #6"; reuses `gpu-ebpf/headers/tier1_thermal.bpf.h` |

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Device hardware abstraction (NVML, temperature, ECC) | `pkg/drivers/nvidia/` | `pkg/gpumon/` (orchestrator reads via DeviceDriver) | D-09: layered interface; vendor-orthogonal package |
| Kernel-side probe attachment (kprobes, uprobes, tracepoints) | `pkg/probes/{scheduler,memory,thermal,network}/` | `pkg/gpumon/` (via Sink) | D-10: push model; goroutines join parent errgroup |
| Application-level framework probes (vLLM/Triton/TFServing) | `pkg/aimon/{vllm,common}/` | (independent) | D-12: stays unchanged; pre-existing `MonitorRegistry` is the template, not the consumer |
| Plugin registry (lookup, lifecycle, health) | `pkg/drivers/registry.go` + `pkg/probes/registry.go` | `main.go` (Register call sites) | D-05/D-11: sibling registries; explicit Register from main.go |
| Health score computation | `pkg/gpumon/health_score.go` | (consumes DeviceDriver + sub-interfaces) | D-15: stays in gpumon; type-assertion gates throttle/ECC terms |
| gRPC API (loxilb contract) | `pkg/gpumon/grpc.go` | (consumes drivers registry) | D-13: orchestrator surface unchanged; TEST-00 golden fixtures guard |
| Prometheus exporter | `pkg/gpumon/prometheus.go` | (consumes drivers + probes registries) | D-13: orchestrator surface; new `agent_plugin_health` gauge lands here |
| Plugin health metric | `pkg/gpumon/prometheus.go` (registration) + registry (state updates) | — | D-07: bounded cardinality, not LRU-routed (Phase 6 D-12 carve-out) |

## Implementation Approach (11 Open Items)

### 1. Go module + import paths

**Module:** `github.com/loxilb-io/loxilb-ebpf-agent` (from `go.mod:1` [VERIFIED: file read]).

Derived import paths:
```
github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers
github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia
github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/amd        # stub doc.go only
github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/intel      # stub doc.go only
github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes
github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/scheduler   # MON-01
github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/memory      # MON-02
github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/thermal     # MON-03
github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/network     # deferred to Phase 7.x — see §"pkg/commonmon network relocation verdict"
```

In `main.go`:
```go
import (
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/scheduler"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/memory"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/thermal"
)
```

[VERIFIED: `go.mod:1`]

### 2. `pkg/drivers/nvidia/` internal layout — FLAT, no sub-dirs

**Files moving (per Phase 7 D-04 sequenced plans):**

| Plan A (NVML) | Lines | Plan B (CUDA uprobe) | Lines | Plan C (vLLM) | Lines |
|---|---|---|---|---|---|
| `nvml_linux.go` | 515 | `cuda_uprobe.go` | 1271 | `vllm_hello_monitor.go` | 653 |
| `nvml_stub.go` | 90 | `cuda_types.go` | 275 | `vllm_hello_metrics_linux.go` | 45 |
| | | `gpuebpf_linux.go` | 579 | `vllm_marker_monitor_wrapper.go` | 122 |
| | | `gpuebpf_stub.go` | 47 | `vllm_marker_monitor_wrapper_stub.go` | 68 |
| | | `types_linux.go` | 82 | `vllm_types_stub.go` | 68 |
| | | `types_stub.go` | 49 | `common_probe_monitor_wrapper.go` | 231 |
| | | `cudaTrace_bpfel.go` (generated) | n/a | `common_probe_monitor_stub.go` | 88 |
| **subtotal** | **605** | **subtotal** | **2303** | **subtotal** | **1275** |

Total move: **~4,183 LOC** (slightly higher than the CONTEXT.md estimate of "3–4k LOC"; the `vllm_marker_monitor_wrapper` + `common_probe_monitor_wrapper` are wrapper-class adapters that thread NVIDIA-specific marker monitors through the orchestrator and move as a unit per Plan C).

[VERIFIED: `wc -l pkg/gpumon/*.go` output captured during research]

**Recommendation: FLAT layout** (no `pkg/drivers/nvidia/{nvml,cuda,vllm}/` sub-dirs):

- Sub-dirs would force every `_linux.go` / `_stub.go` pair to split across deeper paths, multiplying STUB-01 audit work.
- Sub-dirs create import-cycle risk between sub-packages (e.g., `cuda` reads NVML defaults from `nvml` for graceful-boot symmetry).
- The existing `pkg/gpumon/` is flat at 37 .go files (current count [VERIFIED: `ls pkg/gpumon/`]); moving the NVIDIA subset (~12 files post-move; the orchestrator files stay) keeps `pkg/drivers/nvidia/` at ~12 files — manageable flat.
- `pkg/aimon/vllm/` is also flat (`vllm_marker_monitor.go` + 7 test files [VERIFIED: `ls pkg/aimon/vllm/`]) — codebase convention is flat.

If file count later exceeds ~20, a Phase 7.x amendment can split.

### 3. Package layout — sibling registries

```
pkg/drivers/
  driver.go           # DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics + DeviceInfo + DeviceStats
  registry.go         # Registry + Register/Get/GetAll/InitializeAll/ShutdownAll (RWMutex)
  registry_test.go    # Wave-0 t.Skip; un-gated by Plan 07-02
  doc.go              # Package doc
  nvidia/
    nvml_linux.go nvml_stub.go        (Plan A)
    cuda_uprobe.go cuda_types.go ...  (Plan B)
    vllm_hello_monitor.go ...         (Plan C)
    driver.go         # NVIDIADriver type implementing DeviceDriver + all 3 sub-interfaces
    doc.go
  amd/
    doc.go            # Placeholder anchoring the contract — see §5
  intel/
    doc.go            # Placeholder anchoring the contract — see §5

pkg/probes/
  probe.go            # ProbeProvider + Sink + Event types
  registry.go         # Registry + Register/Get/GetAll/StartAll/StopAll (RWMutex)
  registry_test.go    # Wave-0 t.Skip; un-gated by Plan 07-02
  doc.go
  scheduler/          # MON-01
    scheduler.bpf.c             # owns its own .bpf.c (D-03)
    scheduler_linux.go          # //go:generate bpf2go + ProbeProvider impl
    scheduler_stub.go           # !linux stub
    scheduler_test.go           # Wave-0 t.Skip; un-gated by Plan 07-09
    doc.go
  memory/             # MON-02 (same shape)
  thermal/            # MON-03 (same shape)
```

Each `_linux.go` file uses `//go:build linux`; each `_stub.go` uses `//go:build !linux`. Phase 4 STUB-01/02/03 invariants preserved (D-14).

[REF: `pkg/aimon/common/monitor_interface.go:202–268` — the Registry pattern to mirror]

### 4. `Sink` interface signature

The push model (D-10) requires the probe goroutine to deliver decoded events to core. The existing `pkg/aimon/vllm/vllm_marker_monitor.go` push pattern uses a typed channel `outEventCh chan common.AIFrameworkEvent` (line 131) plus a non-blocking emit at line 1171 (`Non-blocking emit to outEventCh for cross-layer correlation`). The Prometheus collector for `pkg/commonmon` emits via `WithLabelValues(...).Inc()` directly inside the collector (no separate channel).

The minimal `Sink` interface for Phase 7 should support both flavors. **Proposed signature:**

```go
// pkg/probes/probe.go

// Event is a decoded probe event. Probes own the event shape — core does
// not mandate fields. Probes that need to expose Prometheus collectors
// register them via the Collectors() method on ProbeProvider, not via Event.
type Event struct {
    // ProbeName identifies the originating probe ("scheduler" | "memory" | ...).
    // Used by the Sink to route events without type-asserting on Data.
    ProbeName string
    // TimestampNs is the kernel-side event timestamp (CLOCK_MONOTONIC ns since boot).
    TimestampNs uint64
    // PID, if applicable. Probes set 0 when not applicable.
    PID uint32
    // Data carries probe-specific decoded fields. Sink consumers type-assert
    // on a probe-defined struct (e.g., scheduler.SwitchEvent).
    Data any
}

// Sink consumes events emitted by ProbeProvider.Start. Core implements Sink
// to fan out into Prometheus collectors / metric updates / per-probe state.
type Sink interface {
    // Emit delivers a single event. Implementations MUST NOT block on Emit
    // longer than the probe's ringbuf read cycle (~50ms). Implementations
    // MAY drop on saturation; on drop they SHOULD increment a per-probe
    // dropped-events counter that surfaces via Prometheus.
    Emit(ctx context.Context, evt Event) error
}

// ProbeProvider is the contract every probe package implements.
type ProbeProvider interface {
    // Name returns the probe name. MUST be unique across the registry
    // and stable across restarts (used as a Prometheus label value).
    Name() string

    // LoadProbes parses + loads the BPF object. Returns error on
    // parse/load failure. Idempotent.
    LoadProbes(ctx context.Context) error

    // AttachProbes attaches the loaded programs to their hook points.
    // Returns error on attach failure. Idempotent — safe to call after a
    // previous Detach.
    AttachProbes(ctx context.Context) error

    // DetachProbes detaches programs and releases attach handles. Does NOT
    // unload the collection — call LoadProbes to fully tear down.
    DetachProbes(ctx context.Context) error

    // Start spawns the ringbuf consumer goroutine. The goroutine reads
    // from the probe's ringbuf, decodes events, and calls sink.Emit per
    // event. Start blocks until the goroutine has been spawned and
    // returns; the goroutine itself runs until ctx is cancelled.
    //
    // Errors from the goroutine surface via the Phase 3 errgroup that
    // wraps Start (see main.go errgroup integration). On ctx.Done, the
    // goroutine drains the ringbuf, calls DetachProbes(ctx), and returns.
    Start(ctx context.Context, sink Sink) error

    // Collectors returns Prometheus collectors owned by this probe.
    // Registered by the core at registration time (mirrors
    // FrameworkMonitor.GetMetrics() at pkg/aimon/common/monitor_interface.go:170).
    Collectors() []prometheus.Collector
}
```

**Rationale for `Emit(ctx, Event) error`:**
- `ctx` lets the Sink fail fast on shutdown (`select { case ch <- evt: case <-ctx.Done(): return ctx.Err() }`).
- Single method keeps the contract simple; future per-tier variants (BatchEmit, FlushHint) deferred to v2.
- Return value lets the probe count Sink-side backpressure (deferred to per-probe metric).
- `Event.Data any` accepts any probe-specific decoded struct; Sink consumers downcast by `ProbeName`.

This signature mirrors the existing `pkg/aimon/common/FrameworkMonitor` shape (`Collectors()` ↔ `GetMetrics()` per `pkg/aimon/common/monitor_interface.go:170`) for symmetry, easing future v2 unification if it ever happens (D-12).

[REF: `pkg/aimon/vllm/vllm_marker_monitor.go:131,1171` (push template); `pkg/aimon/common/monitor_interface.go:170` (collectors pattern)]

### 5. `pkg/drivers/{amd,intel}/doc.go` content

**Recommendation: minimal package doc with a `// Package` comment + explicit no-op signal:**

```go
// pkg/drivers/amd/doc.go

// Package amd is a placeholder for the AMD ROCm driver implementation.
//
// Phase 7 (PLUG-06) anchors the import path so future v2 work (REQUIREMENTS
// HW-01 — see .planning/REQUIREMENTS.md "v2 Requirements / Future Hardware
// Support") can land an AMD DeviceDriver via a single new file in this
// package without changing the import path or registry contract.
//
// To implement: provide a type implementing
// github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers.DeviceDriver (plus any
// optional sub-interfaces — DeviceThermals, DeviceECC, DeviceProcessMetrics)
// and call drivers.Register("amd", New(opts)) from main.go.
package amd
```

Identical shape for `pkg/drivers/intel/doc.go` (s/AMD/Intel/, s/HW-01/HW-01–02/).

**Avoid:**
- A stub `New()` function — would mislead future implementers into thinking the package is partially implemented.
- A `func init()` body — would attempt registration of a no-op driver, polluting `agent_plugin_health`.
- Lengthy design speculation — defer all design to the actual v2 phase that implements HW-01/02/03.

The package compiles cleanly (single doc-only file, no exported symbols). The import in `main.go` is *not* added — these packages exist for future work, and importing them today would trip Go's "imported and not used" guard. Phase 7 ships them un-imported but reachable via `go list ./pkg/drivers/...` for tooling validation.

### 6. Health score renormalization formula

D-15 mandates: when a future driver lacks `DeviceThermals` or `DeviceECC` sub-interfaces, the corresponding term drops out and the remaining weights re-normalize predictably. NVIDIA implements all three sub-interfaces, so NVIDIA-anchored behavior is preserved exactly. Future AMD/Intel drivers may omit one or both.

**Formula:**

Let the canonical weights be `W = {temp:0.25, mem:0.30, util:0.20, throttle:0.15, ecc:0.10}` (DefaultHealthWeights at `pkg/gpumon/health_score.go:38–46`).

Let the active terms `A ⊆ {temp, mem, util, throttle, ecc}` where `temp`, `mem`, `util` are **always present** (no sub-interface gate — they come from `GetDeviceStats`), `throttle ∈ A ⟺ d implements DeviceThermals`, `ecc ∈ A ⟺ d implements DeviceECC`.

Let `S = Σ_{t ∈ A} W[t]` be the active weight sum.

The renormalized weight for term `t ∈ A` is:

```
W'[t] = W[t] / S
```

The overall score is:

```
Overall = Σ_{t ∈ A} score(t) * W'[t]
```

**Verification of the four cases:**

| Case | Active terms | S | Renormalized weights |
|------|-------------|---|---------------------|
| 1. NVIDIA (all 3 sub-interfaces) | temp, mem, util, throttle, ecc | 1.00 | 0.25 / 0.30 / 0.20 / 0.15 / 0.10 (identity — preserves Phase 1 golden fixtures) |
| 2. Driver w/o DeviceECC | temp, mem, util, throttle | 0.90 | 0.278 / 0.333 / 0.222 / 0.167 |
| 3. Driver w/o DeviceThermals | temp, mem, util, ecc | 0.85 | 0.294 / 0.353 / 0.235 / 0.118 |
| 4. Driver w/o either | temp, mem, util | 0.75 | 0.333 / 0.400 / 0.267 (matches CONTEXT.md D-15 worked example "33% / 40% / 27%") |

Verification of Case 4 against CONTEXT.md D-15: 0.25/0.75 = 0.333̄ ≈ 33%, 0.30/0.75 = 0.400 = 40%, 0.20/0.75 = 0.266̄ ≈ 27%. ✓

**Determinism guarantees:**
- The set `A` is determined at registry-load time by type assertions on the registered driver (`if _, ok := d.(DeviceThermals); ok { A = A ∪ {throttle} }`). The set does not change at runtime.
- Floating-point summation order is fixed (canonical iteration `temp, mem, util, throttle, ecc`). No map iteration — slice or constant order.
- The `throttling bool` hard-cut (line 239 `if throttling { return "DO_NOT_ROUTE" }`) stays as-is for `DeviceThermals` consumers; for drivers without `DeviceThermals`, the hard-cut is skipped (no source of throttling state).

**Test cases (Wave-0 t.Skip; un-gated in Plan 07-04):**
```go
// TestHealthScoreRenormNVIDIA — Case 1: identity, all weights preserved.
// TestHealthScoreRenormNoECC — Case 2: 0.90 active, scores divide correctly.
// TestHealthScoreRenormNoThermals — Case 3: 0.85 active.
// TestHealthScoreRenormCoreOnly — Case 4: 0.75 active, matches D-15 worked example.
// TestHealthScoreRenormGoldenInvariant — NVIDIA driver still produces identical
//   `Overall` values to the Phase 1 golden fixture under all sample inputs.
```

[REF: `pkg/gpumon/health_score.go:38–46` (weights); `:88–92` (current Overall computation); `:237–262` (recommendation cutoff)]

### 7. SIGHUP hot-reload — UNSAFE for v1

**Recommendation: All `drivers.X.enabled` / `probes.X.enabled` keys land on the Phase 5 D-15 UNSAFE-on-SIGHUP allow-list. Restart required for v1.**

**Evidence:**
- Phase 5 D-15 explicitly defers Enable* keys: "Toggling `EnableMCPServer` or `EnableCommonProbe` live requires starting/stopping a goroutine + listener, which intersects with Phase 6 PROD-01 graceful-shutdown work and Phase 7 PLUG-04 lifecycle management."
- Phase 6 D-15 inherited the deferral verbatim: "EnableMCPServer / EnableCommonProbe / EnableVLLMMonitoring stay restart-required in Phase 6."
- Phase 7 PLUG-04 introduces the lifecycle hooks (`Initialize`/`Shutdown` on DeviceDriver, `LoadProbes`/`AttachProbes`/`DetachProbes`/`Start` on ProbeProvider), but the **registry itself** does not currently support hot-add / hot-remove. The Registry maps in D-11 are RWMutex-protected but the goroutine population is fixed at `RegisterAll` time.
- A SIGHUP-driven "toggle probes.scheduler.enabled from true to false" would require: (1) calling `DetachProbes` from the SIGHUP handler, (2) waiting for the probe goroutine in the errgroup to exit, (3) updating `agent_plugin_health{state}` from `healthy` to `disabled` (a new state). The two-select discipline at `main.go:298–321` does not currently support this; the SIGHUP case loops without joining any goroutine.

**Phase 5 deferred bullet:** "Plugin hot-reload via SIGHUP — Open question. Phase 5 D-15 left this UNSAFE-on-SIGHUP; researcher should confirm whether Phase 7 promotes any plugin keys to SIGHUP-safe. If not, restart-required is the v1 contract."

**Verdict: NOT promoted in Phase 7. Restart required for any change to `drivers.X.enabled` or `probes.X.enabled`.** Operators set the key in YAML / CLI flag at boot. The SIGHUP handler emits `slog.Warn("config key requires restart", "key", "probes.scheduler.enabled")` and the live state is unchanged. Promotion (when desired) becomes a Phase 7.x amendment that lands the registry hot-add/hot-remove protocol.

The Phase 5 SIGHUP allow-list at `options/reload.go` adds no new keys for Phase 7. The list stays at 8 keys (Phase 5 D-14 + Phase 6 D-08).

### 8. Phase 6 D-11 component allow-list amendment — exact edits

**Source of truth for the typed enum:** `pkg/gpumon/self_metrics.go:50–73` [VERIFIED: file read].

**Exact edits required (single atomic commit):**

```go
// pkg/gpumon/self_metrics.go — diff against current self_metrics.go

 const (
     ComponentNVML        componentName = "nvml"
     ComponentEBPF        componentName = "ebpf"
     ComponentGRPC        componentName = "grpc"
     ComponentMCP         componentName = "mcp"
     ComponentPrometheus  componentName = "prometheus"
     ComponentKubernetes  componentName = "kubernetes"
     ComponentConfig      componentName = "config"
     ComponentCardinality componentName = "cardinality"
+    ComponentPlugin      componentName = "plugin"   // Phase 7 D-06: degrade-and-continue
 )

 var allComponents = []componentName{
     ComponentNVML, ComponentEBPF, ComponentGRPC, ComponentMCP,
     ComponentPrometheus, ComponentKubernetes, ComponentConfig, ComponentCardinality,
+    ComponentPlugin,
 }
```

**Doc updates required (folded into phase-close docs commit):**

1. `.planning/phases/06-production-hardening/06-CONTEXT.md` D-11 wording — annotate as "AMENDED by Phase 7 D-06: 9th value `plugin` added." Add a Phase-7-amendment note (Phase 6 is closed; do NOT edit decision text in place; add a `### Phase 7 Amendments` section).
2. `.planning/REQUIREMENTS.md` PROD-03 / Traceability table — no change (the surface "agent_errors_total{component}" is unchanged; the allowed value set is).

**Test update:** any test that asserts on the cardinality of `allComponents` (search `len(allComponents) == 8`) must update to `== 9`. [VERIFIED via grep: no current test asserts on this constant — `grep -rn "len(allComponents)" pkg/` returned 0 matches; safe.]

**Recordsite:** the plugin failure handler in `pkg/drivers/registry.go.InitializeAll` calls:
```go
recordError(gpumon.ComponentPlugin, fmt.Errorf("plugin %s/%s: %w", kind, name, err))
```

This creates a `pkg/drivers/` → `pkg/gpumon/` import. To preserve the existing one-way dependency (gpumon owns the registry-of-truth for typed errors), expose `recordError` and `ComponentPlugin` via a thin wrapper or export `recordError` selectively. **Recommendation:** export `RecordPluginError(err error)` from `pkg/gpumon/self_metrics.go` so `pkg/drivers/` and `pkg/probes/` call it without importing the unexported `componentName` type. This preserves the D-11 typed-enum invariant — bare-string call sites remain a compile error.

```go
// pkg/gpumon/self_metrics.go — add at end of file
// RecordPluginError increments agent_errors_total{component="plugin"} from
// outside the gpumon package. Used by pkg/drivers and pkg/probes for the
// degrade-and-continue path (Phase 7 D-06).
func RecordPluginError(err error) { recordError(ComponentPlugin, err) }
```

### 9. Legacy CLI flag mapping — backward-compat per Phase 5 D-19

**Legacy flags (from `main.go:88–101` and `options/options.go:60–68` [VERIFIED]):**

| Legacy flag | Legacy YAML | Phase 7 mapping |
|-------------|-------------|----------------|
| `--enable-common-probe` | `enable_common_probe` | UNCHANGED — keep as-is (controls `pkg/commonmon/` which stays this phase) |
| `--enable-vllm-monitoring` | `enable_vllm_monitoring` | UNCHANGED — controls `pkg/aimon/vllm/` which stays (D-12) |
| `--enable-vllm-hello-tracing` | `enable_vllm_hello_tracing` | UNCHANGED — controls `pkg/aimon/vllm/` |
| `--enable-mcp-server` | `enable_mcp_server` | UNCHANGED — controls `pkg/mcp/` which stays |
| (NEW) | `drivers.nvidia.enabled` | New key; defaults `true`; CLI flag `--drivers-nvidia-enabled` |
| (NEW) | `probes.scheduler.enabled` | New key; defaults `false`; CLI flag `--probes-scheduler-enabled` |
| (NEW) | `probes.memory.enabled` | Same |
| (NEW) | `probes.thermal.enabled` | Same |
| (NEW) | `probes.network.enabled` | Reserved; defaults `false`; Phase 7.x activates when network probe relocates |

**Critical insight:** the legacy `--enable-common-probe` is NOT being subsumed by `probes.X.enabled` in Phase 7 because `pkg/commonmon/` is staying put (see §"pkg/commonmon network relocation verdict"). The new `probes.{scheduler,memory,thermal}.enabled` keys are **additive** — they enable new probe packages built from scratch. The 3 stubs in `pkg/commonmon/collectors.go` (lines 530/548/566) are deleted because `pkg/commonmon/`'s plan to host them never materialized; their functionality moves into the fresh probe packages.

**Precedence per Phase 5 CONF-03 D-13:** CLI > env > YAML > default.
- New CLI flags: `--drivers-nvidia-enabled`, `--probes-scheduler-enabled`, etc.
- Env vars: NOT added in Phase 7 — Phase 5 D-13 explicitly scoped env-var support to the single CONF-03 key (`LOXILB_AGENT_LOXILB_GRPC_ENDPOINT`); adding env-var precedence over the new plugin keys would expand the scope rejected in Phase 5.
- YAML: new sections `drivers:` and `probes:` in `options/options.go` schema.
- Default: drivers `true`, probes `false` (per D-08).

**Backward-compat test (Phase 5 D-19 regression baseline):** `manifests/configmap.yaml` must continue to load + run unchanged. Verified — the new YAML sections are `omitempty`; missing keys take defaults.

### 10. bpf2go `go:generate` path rewrite (Plan B)

**Current directive (`pkg/gpumon/cuda_uprobe.go:3` [VERIFIED]):**
```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 cudaTrace ../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../gpu-ebpf/programs -I../../gpu-ebpf/headers -I../../gpu-ebpf/libbpf/src/build/usr/include
```

After move to `pkg/drivers/nvidia/cuda_uprobe.go`, the relative paths `../../gpu-ebpf/*` need to remain valid from the new location.

**Path depth from `pkg/drivers/nvidia/` to repo root:** `../../../` (3 levels: `nvidia` → `drivers` → `pkg` → root).
**Path depth from `pkg/gpumon/` to repo root:** `../../` (2 levels: `gpumon` → `pkg` → root).

**Rewritten directive for `pkg/drivers/nvidia/cuda_uprobe.go`:**
```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 cudaTrace ../../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../../gpu-ebpf/programs -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include
```

The generated output filename remains `cudatrace_x86_bpfel.go` (lowercased type name + arch suffix per the newer cilium/ebpf bpf2go behavior recorded in STATE.md `[02.1-02] bpf2go output filename observed = cudatrace_x86_bpfel.go`).

**Makefile call site update** — current Makefile invokes `cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go` (line 53 of root Makefile [VERIFIED]). Update to:
```makefile
cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go
```

**CGO link to `libgpudp.a`:** the existing CGO directives in `pkg/gpumon/vllm_hello_monitor.go:29–30` use `${SRCDIR}/../../gpu-ebpf/...` ([VERIFIED]). `${SRCDIR}` is the directory of the .go file at build time, so after move to `pkg/drivers/nvidia/vllm_hello_monitor.go`, the relative path needs to become `${SRCDIR}/../../../gpu-ebpf/...`:

```go
// pkg/drivers/nvidia/vllm_hello_monitor.go — after Plan C move:
/*
#cgo CFLAGS: -I${SRCDIR}/../../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../../gpu-ebpf/kernel/libgpudp.a -lelf -lz
*/
```

The top-level `CGO_LDFLAGS` export in the root Makefile (line 30 [VERIFIED]) uses `$(shell pwd)/gpu-ebpf/kernel/libgpudp.a` which is an absolute path and is unaffected.

**Verification gate:** Plan B and Plan C are the highest-risk commits for the CGO link. The PROJECT.md §Constraints D-07 build-gate binds: `./scripts/remote-gate.sh "make build"` MUST pass before commit. Plan A (NVML) does not touch CGO directives in the file (DEP-01 removed them — `nvml_linux.go` is pure Go using `github.com/NVIDIA/go-nvml/pkg/nvml`) — Plan A is the lowest-risk move.

### 11. Makefile updates for new `.bpf.c` files in `pkg/probes/`

**Current Makefile behavior (root Makefile lines 49–58 [VERIFIED]):**

The root Makefile only calls bpf2go on the *single* file `pkg/gpumon/cuda_uprobe.go`:
```makefile
cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go
```

The `gpu-ebpf/programs/Makefile` uses `BPF_SOURCES := $(wildcard *.bpf.c)` (line 25 [VERIFIED]) — it auto-discovers `.bpf.c` files at `gpu-ebpf/programs/`. But Phase 7 D-03 places each probe's `.bpf.c` **inside** `pkg/probes/{scheduler,memory,thermal}/` so they ship with the Go package, NOT at `gpu-ebpf/programs/`.

**Two-line Makefile pattern needed in `pkg/probes/<probe>/<probe>_linux.go`:**

```go
//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 schedTrace ./scheduler.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include

package scheduler
```

Each probe package owns its own `go:generate` directive. The `-I` paths reach back to `gpu-ebpf/headers/` (3 levels up from `pkg/probes/scheduler/`) for the shared `tier1_sched.bpf.h` / `tier1_memory.bpf.h` / `tier1_thermal.bpf.h` + `common_probe_events.h` + `common_probe_maps.h`.

**Root Makefile generate-ebpf target update — add explicit per-package go-generate calls:**

```makefile
# Phase 7: per-probe bpf2go generation. Three new go-generate sites land in
# pkg/probes/{scheduler,memory,thermal}/ — explicit calls rather than a glob
# so the build chain stays deterministic + greppable.
generate-ebpf: subsys
	@echo "Generating eBPF Go bindings with bpf2go..."
	@if ! command -v bpf2go > /dev/null 2>&1; then \
		echo "bpf2go not found — installing via go install..."; \
		go install github.com/cilium/ebpf/cmd/bpf2go@latest; \
	fi
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		echo "Using BPF2GO_CC=$$BPF2GO_CC"; \
		cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go && \
		cd ../../../pkg/probes/scheduler && BPF2GO_CC=$$BPF2GO_CC go generate ./scheduler_linux.go && \
		cd ../memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go && \
		cd ../thermal && BPF2GO_CC=$$BPF2GO_CC go generate ./thermal_linux.go
```

**Alternative considered (rejected): `go generate ./...`**

`go generate ./...` would auto-discover all `//go:generate` directives package-by-package. This is *cleaner* but breaks the `BPF2GO_CC` env-var hand-off — `go generate ./...` runs in the current shell environment but the `cd && env-set && go generate` pattern relies on per-directory shell context. The explicit per-package calls preserve the existing Phase 2.1 pattern (single source of truth for BPF2GO_CC) and stay greppable.

**`gpu-ebpf/programs/Makefile` unaffected** — its `wildcard *.bpf.c` continues to build the existing `cuda_runtime_trace.bpf.c` / `network_kprobe.bpf.c` / `network_sockops.bpf.c` / `vllm_*.bpf.c` files in that directory. The new `pkg/probes/*/X.bpf.c` files are **not** processed by `gpu-ebpf/programs/Makefile` — they are processed by bpf2go directly via `go:generate`. No `gpu-ebpf/programs/Makefile` edit needed.

[VERIFIED: `gpu-ebpf/programs/Makefile:25` uses `wildcard *.bpf.c`; the new files live outside `gpu-ebpf/programs/` so the glob does not pick them up — by design.]

## Risk Matrix

| Req | Blast Radius | Rollback Granularity | Files Touched (estimate) | Risk |
|-----|-------------|----------------------|-------------------------|------|
| PLUG-01 (DeviceDriver iface) | New package `pkg/drivers/` (no existing code touched) | Per plan (Wave-0 + Plan 07-02) | `pkg/drivers/{driver,registry,doc}.go` + tests (~400 LOC new) | LOW |
| PLUG-02 (ProbeProvider iface) | New package `pkg/probes/` | Per plan (Plan 07-02) | `pkg/probes/{probe,registry,doc}.go` + tests (~400 LOC new) | LOW |
| PLUG-03 (Register system) | `main.go` startup sequence; pkg/drivers + pkg/probes registries | Per plan (Plan 07-03 wires main.go) | `main.go` (~30 lines added) + `pkg/drivers/registry.go` + `pkg/probes/registry.go` | MEDIUM (errgroup integration; startup order) |
| PLUG-04 (Lifecycle + health) | `pkg/gpumon/self_metrics.go` (allow-list); `pkg/gpumon/prometheus.go` (gauge registration) | Per plan (Plan 07-04 + Plan 07-03) | `pkg/gpumon/self_metrics.go` (5 lines diff); `pkg/gpumon/prometheus.go` (~20 lines for gauge); new `pkg/drivers/health.go` + `pkg/probes/health.go` (~50 LOC each) | MEDIUM (Phase 6 amendment; cross-package import) |
| PLUG-05 Plan A (NVML) | `pkg/gpumon/nvml_{linux,stub}.go` → `pkg/drivers/nvidia/`; import-path rewrites at all consumer call sites | Per-plan atomic (Plan 07-05) | NVML 2 files moved (~605 LOC); ~5 import statements rewritten in `pkg/gpumon/monitor.go`, `golden_test.go`, etc. | MEDIUM (public surface preserved per D-13; `NVMLMonitor` interface subsumed by `DeviceDriver` — interface deletion is the riskiest part) |
| PLUG-05 Plan B (CUDA uprobe) | `pkg/gpumon/cuda_*.go` + `pkg/gpumon/gpuebpf_*.go` + `pkg/gpumon/types_{linux,stub}.go` → `pkg/drivers/nvidia/`; bpf2go path rewrite; Makefile call site update; CGO `${SRCDIR}` recompute | Per-plan atomic (Plan 07-06) | ~7 files moved (~2303 LOC); Makefile 1 line; bpf2go `//go:generate` 1 line | HIGH (bpf2go output is generated, must be regenerated post-move; libgpudp.a CGO link path changes; Phase 2.1 kernel-metrics tests must pass post-move) |
| PLUG-05 Plan C (vLLM monitors) | `pkg/gpumon/vllm_*.go` + `pkg/gpumon/common_probe_monitor_wrapper*.go` → `pkg/drivers/nvidia/`; depends on Plan A + B (NVML for graceful boot, CUDA uprobe types for cudaTrace ringbuf hooks) | Per-plan atomic (Plan 07-07) | ~7 files moved (~1275 LOC); CGO `${SRCDIR}` recompute on `vllm_hello_monitor.go:29–30` | MEDIUM-HIGH (Plan A+B must be in tree first; Phase 2.1 kernel-metrics path stays in pkg/gpumon, so the vllm monitors are the lift) |
| PLUG-06 (Layout) | `pkg/drivers/{amd,intel}/doc.go` (~5 LOC each, no implementation) | Per plan (Plan 07-08) | 2 doc files | LOW |
| MON-01 (Scheduler probe) | New `pkg/probes/scheduler/` package; new `.bpf.c`; new bpf2go directive | Per plan (Plan 07-09) | ~5 new files (~600 LOC: .bpf.c + scheduler_linux.go + scheduler_stub.go + collectors + test scaffold) | MEDIUM (kernel-side eBPF correctness must be verified on testbed; ringbuf integration with Sink is new pattern) |
| MON-02 (Memory probe) | Same shape as MON-01 | Per plan (Plan 07-10) | ~5 new files | MEDIUM |
| MON-03 (Thermal probe) | Same shape as MON-01 | Per plan (Plan 07-11) | ~5 new files | MEDIUM |

**Highest-risk plan:** Plan 07-06 (CUDA uprobe relocation). Reasons:
1. bpf2go regenerates `cudatrace_x86_bpfel.go` at a new path — if regeneration fails, the build breaks Linux-side only (Darwin builds use the stub, so `GOOS=darwin go vet` is insufficient — D-07 binding remote-gate is mandatory).
2. The CGO `${SRCDIR}` macro and the Makefile path are independent — if one is updated and the other isn't, link fails silently or builds against stale generated code.
3. Phase 2.1 METRICS-01a/b/c/d tests at `pkg/gpumon/kernel_metrics_test.go` depend on `pkg/gpumon` types that move with the CUDA uprobe code (D-13 makes `types.go` the slim survivor — `EBPFMonitor` is deleted, `EBPFMonitorConfig` likely moves with the uprobe).

**Mitigation:** Plan 07-06 ships with a verbatim test-suite green-gate. The plan body MUST include:
- `make generate-ebpf` clean + rebuild
- `./scripts/remote-gate.sh "make build"` green
- `go test ./pkg/gpumon/... ./pkg/drivers/nvidia/...` green (covers kernel_metrics_test, golden_test, nvml_graceful_test)
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` produces byte-identical JSON to the committed `testdata/golden/grpc_*.json`

## Plan Decomposition Recommendation

**Phase 7 = 11 work plans + 1 phase-close docs commit = 12 commits total.**

| # | Plan | Tier | Description | Wave | Dependencies | Atomic-Commit Size |
|---|------|------|-------------|------|--------------|-------------------|
| 07-01 | Wave-0 t.Skip scaffolds | A | 11 `_test.go` files across pkg/drivers, pkg/probes/{scheduler,memory,thermal}, gpumon (renorm test) — all `t.Skip` per D-16 | Wave 0 | none | ~250 LOC |
| 07-02 | PLUG-01 + PLUG-02 interfaces + registries | A | `pkg/drivers/{driver,registry,doc}.go` + `pkg/probes/{probe,registry,doc}.go` ; un-gate registry tests | Wave 1 | 07-01 | ~600 LOC |
| 07-03 | PLUG-03 main.go Register + errgroup integration | A | Add `drivers.Register("nvidia", ...)` + `probes.Register("...", ...)` call sites; wire `RegisterAll` / `StartAll` into errgroup at `main.go:259`-ish | Wave 1 | 07-02 | ~80 LOC |
| 07-04 | PLUG-04 + Phase 6 D-11 amendment | A | `agent_plugin_health` gauge + `ComponentPlugin` typed enum + degrade-and-continue helper `gpumon.RecordPluginError`; un-gate renorm test + plugin-health test | Wave 1 | 07-02, 07-03 | ~150 LOC |
| 07-05 | PLUG-05 Plan A: NVML move | B | `pkg/gpumon/nvml_{linux,stub}.go` → `pkg/drivers/nvidia/`; consumer import rewrites; delete `NVMLMonitor` interface from types.go; refactor `pkg/gpumon/monitor.go` to call `drivers.Get("nvidia")` | Wave 2 | 07-02, 07-03, 07-04 | ~605 LOC moved + ~50 LOC import rewrites |
| 07-06 | PLUG-05 Plan B: CUDA uprobe move | B | 7 files moved (`cuda_*`, `gpuebpf_*`, `types_{linux,stub}.go`); bpf2go go:generate path rewrite; CGO `${SRCDIR}` recompute on `gpuebpf_linux.go`; Makefile `generate-ebpf` call-site update | Wave 2 | 07-05 | ~2303 LOC moved + Makefile diff |
| 07-07 | PLUG-05 Plan C: vLLM monitors move | B | 7 files moved (`vllm_*`, `common_probe_monitor_wrapper*`); CGO `${SRCDIR}` rewrite on `vllm_hello_monitor.go` | Wave 2 | 07-06 | ~1275 LOC moved |
| 07-08 | PLUG-06 placeholders | B | `pkg/drivers/{amd,intel}/doc.go` (~10 LOC total) | Wave 2 | 07-02 | ~10 LOC |
| 07-09 | MON-01 Scheduler probe | B | `pkg/probes/scheduler/{scheduler.bpf.c, scheduler_linux.go, scheduler_stub.go, collectors_linux.go, doc.go}`; un-gate scheduler tests; delete stub at `pkg/commonmon/collectors.go:530` + `pkg/commonmon/monitor.go:435/795/867` (the scheduler portion) | Wave 3 | 07-02, 07-04 | ~700 LOC new + 30 LOC deleted from commonmon |
| 07-10 | MON-02 Memory probe | B | Same shape as 07-09 for memory; delete stub at `:548` | Wave 3 | 07-02, 07-04 | ~700 LOC new + 30 LOC deleted |
| 07-11 | MON-03 Thermal probe | B | Same shape as 07-09 for thermal; delete stub at `:566` | Wave 3 | 07-02, 07-04 | ~700 LOC new + 30 LOC deleted |
| 07-12 | Phase-close docs alignment | (close) | Flip checkboxes in REQUIREMENTS.md / ROADMAP.md / PROJECT.md; Phase 6 D-11 amendment note; Plan count = 11 | (close) | All prior | docs only |

**Wave ordering:**
- **Wave 0** (07-01): Test scaffolds land in a single atomic commit. Compiles green; tests t.Skip.
- **Wave 1** (07-02..04): Tier A — pure additive new packages + 1 cross-cutting amendment (D-11). No existing code path changes.
- **Wave 2** (07-05..08): Tier B refactor — NVIDIA code physically moves. Highest-risk wave. Each plan is atomic per D-04.
- **Wave 3** (07-09..11): Tier B probes — net-new probe packages. Independent of NVIDIA wave but depends on Tier A interfaces (07-02).

**Plans 07-09, 07-10, 07-11 can ship in parallel** (independent probe packages); recommended sequential execution for cleaner git history and one-probe-at-a-time gate green-checks.

**Why 11 not 9:** Two extra plans vs. minimum count because (a) PLUG-04 + Phase 6 amendment is significant enough to be its own plan (registry health gauge + cross-package import surface); (b) PLUG-06 placeholders gets its own tiny plan so the Tier B atomic-commit discipline (D-04) isn't muddied by a 10-LOC add-on inside Plan A/B/C.

**Why not fewer (e.g., merge Plan A + Plan B):** D-04 explicitly mandates 3 sequenced plans for PLUG-05. NVML has no CGO/bpf2go entanglement; CUDA uprobe has both. Mixing them violates Phase 02-06 D-25 per-package atomic-commit discipline.

## `pkg/commonmon/` Network Probe Relocation Verdict

**Recommendation: DEFER to a follow-on phase (Phase 7.x or Phase 8 prep). Out of scope for Phase 7.**

**Evidence — blast radius is HIGH:**

1. **Phase 2 BUG-05 lives in pkg/commonmon.** STATE.md `[02-05]` D-22 nil-fix audited `connTracker.mu` as a leaf lock with zero callbacks into NetworkCollector. Any reorganization that splits NetworkCollector from CommonMonitor risks reintroducing the circular-wait pattern that BUG-05 prevented. The audit was specifically scoped to the in-package layout; cross-package moves invalidate the analysis.

2. **Phase 2.1 kernel metrics depend on cgo build context from `pkg/commonmon/monitor.go`.** [VERIFIED via grep: `pkg/commonmon/monitor.go:23–24` has `#cgo CFLAGS: -I${SRCDIR}/../../gpu-ebpf/libbpf/src/build/usr/include` and `#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz`.] Moving the network probe out of `pkg/commonmon/` requires the new package to inherit the CGO settings — increasing the surface that the D-07 build-discipline gate must cover.

3. **`pkg/commonmon/` integrates into Phase 3 errgroup at the package level.** [VERIFIED: `pkg/commonmon/monitor_errgroup_test.go` and the errgroup adoption noted in STATE.md `[Phase 03 Plan 07]`.] A relocation to `pkg/probes/network/` would force a re-audit of the errgroup membership tests + the Phase 6 D-15 deferred-Enable* `--enable-common-probe` flag (which today gates the entire CommonMonitor lifecycle).

4. **`pkg/commonmon/metrics.go` registers Prometheus collectors that Phase 6 PROD-04 D-12 cardinality LRU explicitly carves out** (per Phase 6 D-13: "bounded label sets stay literal-bound … network labels bounded by physical interface count"). Moving the network probe means re-auditing every metric's cardinality bound for the new home — a 1-file `metrics.go` move quickly cascades to a 5-file refactor.

5. **The 3 stubs in `pkg/commonmon/` that Phase 7 D-03 mandates deletion of are scheduler/memory/thermal — NOT network.** Network is already implemented in `pkg/commonmon/` and works. Phase 7's value proposition (D-03: "self-contained ProbeProvider packages owning their own .bpf.c") is delivered by *adding* MON-01/02/03 as new packages, NOT by relocating the existing network probe.

6. **`pkg/probes/network/` already shows up in D-02 as a layout slot.** Phase 7 reserves the import path; the actual relocation is structurally a separate concern. The new `probes.network.enabled` config key can land in Phase 7 with default `false` (the future relocation will toggle it `true` at the same time `pkg/commonmon/` is deleted).

**Verdict: Phase 7 reserves `pkg/probes/network/` as a placeholder (mirroring `pkg/drivers/{amd,intel}/`) with an empty `doc.go`. The actual `pkg/commonmon/` → `pkg/probes/network/` migration becomes its own atomic phase (Phase 7.x) with its own blast-radius audit, errgroup re-integration, BUG-05 re-verification, and cardinality re-audit.**

This delivers PLUG-04 success criterion ("a new hardware driver / probe can be added as a single new package, no changes to existing files") via the 3 new MON-01/02/03 probe packages without coupling the contract proof to a high-risk in-place rewrite of working code.

**Phase 7.x scope sketch (NOT executed in Phase 7):**
- Move `pkg/commonmon/{collectors.go, monitor.go, bpf_reader.go, events.go, connection_tracker.go, metrics.go, safety.go}` → `pkg/probes/network/` (after the scheduler/memory/thermal portions are deleted in Plans 07-09..11).
- Refactor `pkg/commonmon/CommonMonitor` to implement `pkg/probes.ProbeProvider`.
- Map `--enable-common-probe` legacy flag → `probes.network.enabled` (Phase 5 D-19 backward-compat preserved).
- Re-audit BUG-05 mutex with new package boundaries.
- Re-verify Phase 6 D-13 cardinality bounds for network metrics in the new home.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go stdlib `testing` + `github.com/stretchr/testify` v1.11.1 (already in go.mod [VERIFIED: `go.mod:21`]) |
| Config file | per-package `*_test.go`; no global config |
| Quick run command | `go test ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/...` |
| Full suite command | `go test -race ./...` (Linux remote-gate via `./scripts/remote-gate.sh`) |

### Phase Requirements → Test Map

| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| PLUG-01 | DeviceDriver interface satisfies core 5 methods | unit | `go test ./pkg/drivers/ -run TestDeviceDriverInterface` | Wave 0 (07-01) |
| PLUG-01 | DeviceDriver sub-interface type-assertion gates compile | unit | `go test ./pkg/drivers/ -run TestSubInterfaceAssertion` | Wave 0 (07-01) |
| PLUG-02 | ProbeProvider implements Sink push contract | unit | `go test ./pkg/probes/ -run TestSinkContract` | Wave 0 (07-01) |
| PLUG-02 | Sink.Emit returns ctx.Err() on cancelled context | unit | `go test ./pkg/probes/ -run TestSinkContextCancel` | Wave 0 (07-01) |
| PLUG-03 | Registry Register/Get/GetAll/Concurrent | unit | `go test ./pkg/drivers/ ./pkg/probes/ -run TestRegistry` | Wave 0 (07-01) |
| PLUG-03 | Registry RWMutex concurrency safety (no race on 100 goroutines) | unit (-race) | `go test -race ./pkg/drivers/ -run TestRegistryConcurrent` | Wave 0 (07-01) |
| PLUG-04 | Plugin Initialize failure → recordError + slog.Warn + state=failed | unit | `go test ./pkg/drivers/ -run TestInitializeDegrade` | Wave 0 (07-01) |
| PLUG-04 | agent_plugin_health gauge has 3 states × N plugins | unit | `go test ./pkg/gpumon/ -run TestPluginHealthGauge` | Wave 0 (07-01) |
| PLUG-04 | ComponentPlugin in `allComponents` allow-list | unit | `go test ./pkg/gpumon/ -run TestComponentPluginAllowed` | Wave 0 (07-01) |
| PLUG-05 | NVIDIA driver's `GetDeviceStats` returns identical shape to pre-move NVML | regression | `go test ./pkg/gpumon/ -run TestGoldenFixtures` (byte-identical golden) | exists (pkg/gpumon/golden_test.go:41) |
| PLUG-05 | Phase 2.1 kernel-metrics test stays green after CUDA uprobe move | regression | `go test ./pkg/gpumon/ -run TestUpdateKernelMetricsHistogram\|TestExecCountGauge\|TestExitTimeGauge\|TestDeviceMonitoringEnabledHonest\|TestTTLDropIncrementsCollectionErrors` | exists (kernel_metrics_test.go) |
| PLUG-05 | Phase 3 NVML graceful-boot test stays green | regression | `go test ./pkg/gpumon/ -run TestNVMLGracefulBoot` | exists (nvml_graceful_test.go) |
| PLUG-06 | `pkg/drivers/{amd,intel}/doc.go` compiles | smoke | `go vet ./pkg/drivers/...` | Wave 0 (07-01 not needed; placeholder lands in 07-08) |
| MON-01 | Scheduler probe LoadProbes / AttachProbes / DetachProbes lifecycle | integration (manual-only — requires CAP_BPF on Linux testbed) | `sudo go test -tags ebpf_test ./pkg/probes/scheduler/...` — manual-only per Phase 9 TEST-06 deferral | Plan 07-09 t.Skip |
| MON-01 | Scheduler Sink push semantics + drop counter | unit | `go test ./pkg/probes/scheduler/ -run TestPushSemantics` | Plan 07-09 t.Skip |
| MON-02 | Memory probe (same as MON-01 shape) | unit + integration | `go test ./pkg/probes/memory/...` | Plan 07-10 t.Skip |
| MON-03 | Thermal probe (same shape) | unit + integration | `go test ./pkg/probes/thermal/...` | Plan 07-11 t.Skip |
| (D-15) | Health-score renormalization formula (4 cases) | unit | `go test ./pkg/gpumon/ -run TestHealthScoreRenorm` | Wave 0 (07-01) |
| (Phase 6 invariants) | /readyz predicate unchanged | regression | `go test ./pkg/healthz/...` (or wherever Phase 6 PROD-02 D-21 placed them) | exists |
| (Phase 6 invariants) | gRPC interceptor + golden fixtures still green | regression | `go test ./pkg/gpumon/ -run TestGRPCInterceptor\|TestGoldenFixtures` | exists |

### Sampling Rate
- **Per task commit:** `go test ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/...` (Linux remote-gate for any commit touching `pkg/gpumon/`, `pkg/commonmon/`, `pkg/aimon/`, or cgo files — per PROJECT.md §Constraints D-07)
- **Per wave merge:** `go test -race ./...` (full suite with race detector)
- **Phase gate:** Linux remote-gate green on full suite + golden fixtures byte-identical before `/gsd-verify-work`

### Wave 0 Gaps

All gaps land in Plan 07-01 (Wave 0):

- [ ] `pkg/drivers/registry_test.go` — Registry concurrency + type-assertion + degrade-on-init tests (t.Skip; un-gated by Plan 07-02 / 07-04)
- [ ] `pkg/drivers/driver_test.go` — DeviceDriver core 5-method satisfaction + sub-interface assertion tests
- [ ] `pkg/probes/registry_test.go` — Registry concurrency + StartAll/StopAll lifecycle tests
- [ ] `pkg/probes/probe_test.go` — Sink contract (Emit on cancelled ctx, drop semantics) tests
- [ ] `pkg/probes/scheduler/scheduler_test.go` — Push-model + collectors test (t.Skip; un-gated by Plan 07-09)
- [ ] `pkg/probes/memory/memory_test.go` — same (un-gated by 07-10)
- [ ] `pkg/probes/thermal/thermal_test.go` — same (un-gated by 07-11)
- [ ] `pkg/gpumon/health_score_renorm_test.go` — 4 renormalization cases + golden invariant (un-gated by Plan 07-05 — NVIDIA-as-DeviceDriver)
- [ ] `pkg/gpumon/plugin_health_test.go` — `agent_plugin_health` gauge labels + cardinality bound (un-gated by Plan 07-04)
- [ ] `pkg/gpumon/component_plugin_test.go` — ComponentPlugin in allComponents allow-list (un-gated by Plan 07-04)

**No framework install needed** — testify is already in `go.mod` (v1.11.1). The Wave 0 scaffolds use stdlib-only imports per the Phase 2/2.1/3/5/6 precedent and add testify imports in their un-gating plans.

### Validation Architecture extras (not in the standard checklist):

**Test invariants from prior phases that MUST NOT regress:**

| Invariant | Source | Test File | Mitigation |
|-----------|--------|-----------|------------|
| gRPC golden fixtures byte-identical | Phase 1 TEST-00 D-19 | `pkg/gpumon/golden_test.go:41` | TestGoldenFixtures runs at every commit; produces `testdata/golden/grpc_*.json`; Phase 9 will replay |
| `loxilb_agent_api_decode_errors_total{endpoint, error_type}` registration | Phase 2 BUG-02 D-11 | `pkg/gpumon/grpc_decode_test.go` | Counter registration unchanged through plugin move |
| 4 kernel metrics with `{pid, kernel_name}` labels | Phase 2.1 METRICS-01a..d | `pkg/gpumon/kernel_metrics_test.go` | Kernel metrics path stays in `pkg/gpumon/` (D-13); only the CUDA uprobe data source moves |
| NVML graceful-boot returns nil error on libnvidia-ml.so absence | Phase 3 DEP-01 D-02 | `pkg/gpumon/nvml_graceful_test.go` | NVIDIADriver.Initialize wraps the same go-nvml graceful path; test moves to `pkg/drivers/nvidia/` |
| errgroup bounded 10s shutdown | Phase 3 DEP-03 D-11 | `pkg/commonmon/monitor_errgroup_test.go` + `pkg/gpumon/main_shutdown_ordering_test.go` | Plugin goroutines join the same errgroup at registration; D-10 says "10s shutdown applies" |
| `/readyz` predicate (≥1 collection cycle = 200; SIGTERM → 503) | Phase 6 PROD-02 D-01/D-02 | (located at exporter mux registration) | `agent_plugin_health` gauge does NOT participate in `/readyz` (D-07 explicit) — `/readyz` predicate unchanged |
| Phase 6 D-11 component allow-list **AMENDED**, not regressed | Phase 6 D-11 | `pkg/gpumon/self_metrics.go` | 9th value `plugin` added; 8 prior values stay exact |
| Phase 6 D-12 cardinality LRU NOT applied to `agent_plugin_health` | Phase 6 D-13 | bounded sets explicit carve-out | `agent_plugin_health` cardinality = N_plugins × 3; finite; no LRU |

**TEST-06 (Phase 9 deferral):** Per CONTEXT.md "Not in this phase" + REQUIREMENTS.md Traceability table line 257 (TEST-06 in Phase 9), full plugin lifecycle integration tests (register → init → start → degrade → recover → stop with multi-driver fanout) are **EXPLICITLY NOT planned in Phase 7**. Phase 7 Wave 0 scaffolds only the unit-test surface listed above.

## Landmines & Surprises

### Landmine 1: Build-tag pair mismatch on file move

**Problem:** Each `_linux.go` / `_stub.go` pair must have identical exported signatures (Phase 4 STUB-01). Moving `nvml_linux.go` + `nvml_stub.go` is two files but the public surface assertion is single. STUB-01-AUDIT.md was Phase 4's authoritative audit — it's anchored to file paths in `pkg/gpumon/`. After the move, the audit pointers are stale.

**Mitigation:** Plan 07-05 / 07-06 / 07-07 each include a step to update STUB-01-AUDIT.md path references. Alternative: Phase 7 phase-close commit (Plan 07-12) folds the audit doc update. **Recommendation:** in-plan (per Plan A/B/C), so each atomic commit carries its own audit-pointer hygiene.

### Landmine 2: Generated bpf2go file is NOT in git

[VERIFIED: Makefile line 70 comment "Output: pkg/gpumon/cudaTrace_bpfel.go — NOT committed to git; must exist before go build."] The generated file is `.gitignore`'d and regenerated by `make build`. Plan 07-06 (CUDA uprobe move) MUST:
1. Run `make clean` before move (removes old `pkg/gpumon/cudatrace_x86_bpfel.go`).
2. Run `make build` after move (generates fresh `pkg/drivers/nvidia/cudatrace_x86_bpfel.go`).
3. Confirm the old path file is gone and the new path file exists.

If step 1 is skipped, the stale `cudatrace_x86_bpfel.go` at the old path may cause `go build` to compile against `pkg/gpumon/cudatrace_x86_bpfel.go` referencing types that no longer exist at that path — opaque build error.

### Landmine 3: `import "C"` directive position

[VERIFIED: `pkg/gpumon/vllm_hello_monitor.go:260` has `import "C"` deep in the file, not at the top.] CGO requires `import "C"` to be the *last* import in the import block, immediately preceded by the `#cgo` directives in a comment. The move to `pkg/drivers/nvidia/vllm_hello_monitor.go` must preserve this exact ordering. A naive `mv` + import-rewrite that reorders imports breaks the build silently.

### Landmine 4: `pkg/gpumon/types.go` is build-tag agnostic

[VERIFIED: `pkg/gpumon/types.go` has no `//go:build` directive — line 1.] It holds `GPUMetrics`, `ProcessMetrics`, `HealthScore`, `EBPFMonitor` (line 206), `NVMLMonitor` (line 216), `EBPFMonitorConfig` (line 134), and mock implementations. D-13 says it stays in `pkg/gpumon/` (slim — `EBPFMonitor` + `NVMLMonitor` interfaces deleted in favor of `DeviceDriver`). But `EBPFMonitorConfig` (line 134) is read by `pkg/gpumon/cuda_uprobe.go:249` which moves in Plan B. The config struct either (a) moves with the uprobe to `pkg/drivers/nvidia/cuda_types.go` (cleaner), or (b) stays in `types.go` and the uprobe imports it back (creates a circular dependency risk).

**Recommendation:** `EBPFMonitorConfig` moves to `pkg/drivers/nvidia/cuda_types.go` as `NVIDIAEBPFConfig` (or stays named `EBPFMonitorConfig` if no naming-collision risk surfaces). The orchestrator at `pkg/gpumon/monitor.go` no longer references this config — the NVIDIA driver's `New(opts *options.Options)` constructor builds it internally from `opts.Paths.*` (which already flowed through `DefaultEBPFConfig()` per Phase 5 D-04 [VERIFIED at `pkg/gpumon/types.go:165–192`]).

### Landmine 5: `golden_test.go` uses `&GPUMonitor{}` directly

[VERIFIED: `pkg/gpumon/golden_test.go:74–79` — `&grpcServerImpl{ monitor: &GPUMonitor{} }`.] The golden test constructs a zero-value `GPUMonitor` to capture the gRPC contract shape. The struct definition at `pkg/gpumon/monitor.go:33–77` has 18 fields; if Plan 07-04 (registry integration) adds a `drivers *drivers.Registry` or `probes *probes.Registry` field, the golden test continues to compile (zero-value `*Registry` is nil), but any handler that does `s.monitor.drivers.GetAll()` panics. Phase 6 already added the `monitorReady atomic.Bool` and `shuttingDown *atomic.Bool` fields without breaking the golden test — by ensuring `GetGPUMetrics()` is defensive against nil internals. **Plan 07-04 + 07-05 must preserve this nil-safety contract for any new field added to GPUMonitor.**

### Landmine 6: `pkg/commonmon/collectors.go:530/548/566` deletion ordering

The 3 stubs at these line numbers are deleted in Plans 07-09 / 07-10 / 07-11 (one per probe). If the plans are reordered (e.g., MON-02 lands before MON-01), the line numbers in the post-delete file shift — referencing `:530` after `:548` is deleted yields a different code site. **Mitigation:** each Plan refers to the stub by its `// Phase 7 MON-NN: ...` comment marker (line text-anchor), not by line number, in the plan body.

### Landmine 7: `pkg/aimon/common/cross_layer_correlator.go` cross-reference

[INFERRED from grep: `cross_layer_correlator.go` is in the Phase 3 DEP-02 logrus migration list, meaning it references either pkg/gpumon or pkg/aimon types.] The cross-layer correlator stitches vLLM events to GPU events. After Plan C (vLLM monitors move to `pkg/drivers/nvidia/`), the correlator may need an import-path update if it references the vLLM marker monitor wrapper. D-12 says `pkg/aimon/` stays independent — but the wrappers at `pkg/gpumon/vllm_marker_monitor_wrapper.go` (NOT `pkg/aimon/vllm/vllm_marker_monitor.go`) are what move. The wrappers are NVIDIA-adapter shims; the actual aimon vllm monitor stays at `pkg/aimon/vllm/`. **Plan 07-07 must distinguish carefully:** the wrappers move (`pkg/gpumon/vllm_marker_monitor_wrapper.go` → `pkg/drivers/nvidia/`), the upstream aimon package does NOT.

### Landmine 8: `agent_plugin_health` registration timing

The gauge is registered in `pkg/gpumon/prometheus.go` initMetrics (line 232 [VERIFIED via grep above]) at exporter construction time. But `drivers.Register(...)` calls happen in `main.go` BEFORE the exporter is started. So the gauge's initial label sets must be applied AFTER Register and AFTER exporter init, but BEFORE the first scrape. **Recommendation:** the registry exposes a `func (r *Registry) ApplyPluginHealth(gauge *prometheus.GaugeVec)` method called from `gpumon.PrometheusExporter.Start(ctx)` right after `initMetrics()`. The exporter pulls registered plugin names from `drivers.GetAll()` + `probes.GetAll()` and pre-creates the 3-state gauge tuples per plugin (mirrors `allComponents` pre-create at `self_metrics.go:161`).

### Landmine 9: Phase 6 `recordError` is unexported

[VERIFIED: `pkg/gpumon/self_metrics.go:90` — `func recordError(c componentName, err error)`.] Unexported by design (D-11 typed-enum invariant). `pkg/drivers/registry.go` cannot call `recordError` directly. The §8 §"exact edits" section above proposes exporting a thin wrapper `gpumon.RecordPluginError(err error)`. Alternative considered: lift `componentName` + `recordError` into a shared `pkg/agentmetrics` package — REJECTED because it's a wider refactor than Phase 7 needs and the typed-enum invariant relies on the unexported type staying within one package.

### Landmine 10: Probe goroutine count grows the errgroup membership

Today the parent errgroup at `main.go:220` has at most 2 top-level workers (GPU monitor + optional MCP server) [VERIFIED at `main.go:259,274`]. Phase 7 adds N more workers — one per registered probe (`StartAll` spawns goroutines via `eg.Go`). The errgroup's "first error cancels siblings" behavior (Phase 3 D-12) means a single probe failure on Start now cancels all probes AND the GPU monitor AND the MCP server. **D-06 degrade-and-continue says probe failures during Initialize are isolated, but D-10 places probe goroutines INSIDE the parent errgroup.** This is a real tension:

- If a probe's `Start(ctx, sink)` returns a non-nil error (e.g., ringbuf reader fails mid-flight), it triggers errgroup cancellation → agent shuts down.
- D-06's degrade-and-continue applies to Initialize-time failure; the runtime behavior is "treat probe errors like any other errgroup worker error".

**Recommendation:** the probe goroutine's `eg.Go(...)` closure wraps the probe error in the same `errors.Is(ctx.Err(), context.Canceled) → return nil` pattern that `main.go:259..286` uses for the MCP server. A non-context-cancel probe error STILL cancels siblings — that is correct behavior for a critical attach failure (the operator wants to know). The Initialize-time degrade-and-continue (D-06) is the soft failure path; runtime errgroup propagation is the hard failure path. Document this dichotomy in `pkg/probes/registry.go`'s package doc.

### Landmine 11: `pkg/gpumon/vllm_hello_metrics_linux.go` cross-link

[VERIFIED via wc -l: 45 LOC.] This is a small file that registers vLLM hello metrics (Phase 1 verification test plumbing). After Plan C moves it to `pkg/drivers/nvidia/`, the metric registration moves out of `pkg/gpumon/`. Cardinality bounds (Phase 6 D-13) for these metrics need a re-audit in their new home.

### Landmine 12: Tests for the old paths

[VERIFIED via `ls pkg/gpumon/*_test.go`: 12 test files in `pkg/gpumon/`.] Several test files use build-tagged `_test.go` files referring to types that move. Specifically:
- `pkg/gpumon/golden_test.go` references `GPUMonitor` (stays — orchestrator) and `grpcServerImpl` (stays — gRPC orchestrator). [VERIFIED to be safe.]
- `pkg/gpumon/kernel_metrics_test.go` references CUDA uprobe types (move in Plan B). Either the test moves with them, or the test imports them from `pkg/drivers/nvidia/`. **Recommendation:** kernel metrics test stays in `pkg/gpumon/` and imports the moved types — preserves the existing pattern that "tests live with their consumer" (the orchestrator consumes kernel metrics via the exporter).
- `pkg/gpumon/topk_lru_test.go`, `kernel_symbolizer_test.go` — these test the Phase 2.1 `kernel_topk_lru.go` + `kernel_symbolizer.go` files. Per CONTEXT.md D-13, these are NVIDIA-specific helpers that move with Plan B. Their tests move too.

## Code Examples

### Registry skeleton (mirrors `pkg/aimon/common/MonitorRegistry`)

```go
// pkg/drivers/registry.go
// Source pattern: pkg/aimon/common/monitor_interface.go:202–268 (verbatim shape)
package drivers

import (
    "context"
    "sync"
)

// Registry manages registered DeviceDriver plugins.
// Locking conventions (mirror MonitorRegistry at pkg/aimon/common/monitor_interface.go:194–201):
//   - mu protects the drivers map from concurrent access.
//   - Register and Unregister take a write lock (mu.Lock).
//   - Get takes a read lock (mu.RLock).
//   - GetAll takes a read lock and returns a shallow copy of the map.
//   - InitializeAll / ShutdownAll take a read lock to iterate.
type Registry struct {
    mu      sync.RWMutex
    drivers map[string]DeviceDriver
}

func NewRegistry() *Registry { return &Registry{drivers: make(map[string]DeviceDriver)} }

func (r *Registry) Register(name string, d DeviceDriver) error {
    r.mu.Lock()
    defer r.mu.Unlock()
    if _, dup := r.drivers[name]; dup {
        return fmt.Errorf("driver %q already registered", name)
    }
    r.drivers[name] = d
    return nil
}

// (Get, GetAll, InitializeAll, ShutdownAll — direct ports of MonitorRegistry methods)
```

### Sink + ProbeProvider (Phase 7 D-10 push model)

```go
// pkg/probes/probe.go
package probes

import (
    "context"

    "github.com/prometheus/client_golang/prometheus"
)

type Event struct {
    ProbeName   string
    TimestampNs uint64
    PID         uint32
    Data        any
}

type Sink interface {
    Emit(ctx context.Context, evt Event) error
}

type ProbeProvider interface {
    Name() string
    LoadProbes(ctx context.Context) error
    AttachProbes(ctx context.Context) error
    DetachProbes(ctx context.Context) error
    Start(ctx context.Context, sink Sink) error
    Collectors() []prometheus.Collector
}
```

### DeviceDriver + sub-interfaces

```go
// pkg/drivers/driver.go
package drivers

import "context"

type DeviceInfo struct { /* UUID, Name, PCIBus, etc. — sourced from existing GPUMetrics fields */ }
type DeviceStats struct { /* Subset of pkg/gpumon.GPUMetrics: Temperature, MemUsed, GPUUtil, ClockSM, ClockMem */ }

// Core 5 methods — every driver MUST implement.
type DeviceDriver interface {
    Initialize(ctx context.Context) error
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    GetDeviceStats(deviceID int) (*DeviceStats, error)
    Shutdown(ctx context.Context) error
}

// Sub-interfaces — drivers cherry-pick.
type ThrottlingState struct{ IsThrottling bool; ClockSM uint32; ClockMemory uint32 }
type DeviceThermals interface{ GetThrottlingState(deviceID int) (*ThrottlingState, error) }

type ECCStats struct{ CorrectedErrors uint64; UncorrectedErrors uint64 }
type DeviceECC interface{ GetECCErrors(deviceID int) (*ECCStats, error) }

type ProcessMetrics struct{ /* per-process GPU memory + kernel launches */ }
type DeviceProcessMetrics interface{ GetProcessMetrics() (map[uint32]*ProcessMetrics, error) }
```

### Type-assertion gating in health_score.go

```go
// pkg/gpumon/health_score.go — sketch after Phase 7 (preserve existing math)
func CalculateHealthScoreFromDriver(d drivers.DeviceDriver, deviceID int, processStats map[uint32]*ProcessMetrics) *HealthScore {
    stats, _ := d.GetDeviceStats(deviceID)
    weights := DefaultHealthWeights()
    activeSum := weights.Temperature + weights.Memory + weights.Utilization

    // Always-on terms.
    tempScore := calculateTemperatureScore(...)
    memScore := calculateMemoryScore(...)
    utilScore := calculateUtilizationScore(...)

    // Throttling — gated by DeviceThermals.
    var throttleScore float64
    var isThrottling bool
    if t, ok := d.(drivers.DeviceThermals); ok {
        ts, _ := t.GetThrottlingState(deviceID)
        throttleScore = calculateThrottlingScore(...)
        isThrottling = ts.IsThrottling
        activeSum += weights.Throttling
    }

    // ECC — gated by DeviceECC.
    var errorScore float64
    if e, ok := d.(drivers.DeviceECC); ok {
        eccs, _ := e.GetECCErrors(deviceID)
        errorScore = calculateErrorScore(eccs.CorrectedErrors + eccs.UncorrectedErrors)
        activeSum += weights.Errors
    }

    // Renormalize.
    overall := tempScore*(weights.Temperature/activeSum) +
               memScore*(weights.Memory/activeSum) +
               utilScore*(weights.Utilization/activeSum)
    if _, ok := d.(drivers.DeviceThermals); ok { overall += throttleScore*(weights.Throttling/activeSum) }
    if _, ok := d.(drivers.DeviceECC); ok { overall += errorScore*(weights.Errors/activeSum) }

    return &HealthScore{ Overall: overall, ..., Recommendation: generateRoutingRecommendation(overall, isThrottling) }
}
```

## Sources

### Primary (HIGH confidence — directly read in this research)
- `pkg/aimon/common/monitor_interface.go` (FrameworkMonitor + MonitorRegistry lines 154–268)
- `pkg/gpumon/types.go` (EBPFMonitor / NVMLMonitor lines 206–225; GPUMetrics + ProcessMetrics lines 27–56)
- `pkg/gpumon/health_score.go` (HealthWeights line 29; CalculateHealthScoreFromMetrics line 50; renormalization formula source: lines 88–92 + 237–262)
- `pkg/gpumon/self_metrics.go` (componentName typed enum lines 50–73; recordError line 90)
- `pkg/gpumon/cardinality.go` (BoundedLabelGuard cap-with-counter; explicit Phase 6 D-12 deviation from naive LRU)
- `pkg/gpumon/golden_test.go` (TEST-00 contract baseline)
- `pkg/gpumon/monitor.go` lines 1–200 (GPUMonitor struct fields + NewGPUMonitor flow)
- `pkg/gpumon/grpc.go` lines 75–270 (Start sequence; gRPC handlers)
- `pkg/gpumon/cuda_uprobe.go:3` (current bpf2go go:generate directive)
- `pkg/gpumon/prometheus.go` lines 580–700 (exporter mux + listener)
- `pkg/aimon/vllm/vllm_marker_monitor.go` lines 120–340 (push template + Initialize/LoadEBPFPrograms shape)
- `pkg/commonmon/collectors.go` lines 520–580 (3 Phase 7 marker stubs)
- `pkg/commonmon/monitor.go:23–24` (CGO directives that make commonmon relocation HIGH risk)
- `Makefile` (top-level — bpf2go invocation site; CGO_LDFLAGS export)
- `gpu-ebpf/programs/Makefile` (BPF_SOURCES wildcard glob — relevant to network probe, NOT to MON-01/02/03)
- `gpu-ebpf/kernel/Makefile` (libgpudp.a build)
- `gpu-ebpf/headers/tier1_sched.bpf.h` (event types + helpers — MON-01 reuses)
- `main.go` lines 110–330 (runAgent + errgroup integration)
- `.planning/REQUIREMENTS.md` (PLUG-01..06, MON-01..03 wording)
- `.planning/ROADMAP.md` Phase 7 (Tier A/B split + success criteria)
- `.planning/STATE.md` Accumulated Context (prior decisions, Phase 02.1-02 bpf2go output filename fact)
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` (D-01..D-16 + open items)
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` (D-02 NVML graceful boot, D-10..D-12 errgroup)
- `.planning/phases/04-build-system-stub-consistency/04-CONTEXT.md` (STUB-01/02/03 — paired-file invariant)
- `.planning/phases/05-dynamic-configuration/05-CONTEXT.md` (D-13 CLI>env>YAML>default; D-15 SIGHUP allow-list; D-19 backward-compat)
- `.planning/phases/06-production-hardening/06-CONTEXT.md` (D-01 /readyz, D-11 allow-list, D-12 cardinality LRU + D-13 carve-outs)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` D-19 (gRPC golden fixture protocol; TEST-00 retraction)
- `go.mod` (module path; testify v1.11.1 confirmed)

### Secondary (MEDIUM confidence — inferred from grep + cross-references)
- `pkg/commonmon/monitor_errgroup_test.go` (network probe enable flags inference)
- `pkg/aimon/common/monitor_registry_test.go` (registry pattern coverage — referenced not read)
- `STUB-01-AUDIT.md` (Phase 4 deliverable shape — referenced not read)

### Tertiary (LOW confidence — would benefit from validation but not blocking)
- The exact field set of `DeviceInfo` and `DeviceStats` is approximated from `GPUMetrics`. The planner may adjust during Plan 07-02 if the orchestrator needs additional fields (e.g., `MemoryFree` is on GPUMetrics; planner decides whether to keep or compute).
- The `Sink.Emit` return-error contract MAY be relaxed to `Emit(Event)` (no ctx, no error) if planner finds the additional surface unused after Wave 1. Researcher's recommendation favors the richer contract for forward compatibility.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | `Sink.Emit` signature `Emit(ctx, evt) error` is the right minimal contract | §"Implementation Approach #4" | If planner picks a simpler `Emit(evt)`, the renormalization to richer semantics is a one-line plan-07-02 amendment — LOW risk |
| A2 | The 3 sequenced PLUG-05 plans (A/B/C) map cleanly to the file groupings shown in the LOC table | §"pkg/drivers/nvidia/ internal layout" | If `cuda_uprobe.go` has cross-references to `vllm_*` types, Plan B/C may need merging — researcher could not verify every cross-import in the time budget |
| A3 | Renormalization formula is `W' = W / S` with `S = sum of active weights` | §"Implementation Approach #6 renormalization" | Phase 1 golden fixtures + test cases protect this — if planner picks a different formula (e.g., equal weights), golden test catches it |
| A4 | `pkg/drivers/{amd,intel}/doc.go` package-comment-only is sufficient to anchor the import path without misleading future implementers | §"Implementation Approach #5" | If Go's import-cycle detection or linters complain about empty packages, planner adds a single un-exported `_ = struct{}{}` no-op variable — LOW risk |
| A5 | `bpf2go` output filename pattern (`cudatrace_x86_bpfel.go`) matches across the cuda_runtime_trace move | §"Implementation Approach #10" | If newer bpf2go versions change the suffix (e.g., add `_v2` or change arch tag), Plan B is a single-line plan amendment |
| A6 | Phase 7 does NOT promote any new SIGHUP-safe keys | §"Implementation Approach #7" | If operator demand later surfaces, Phase 7.x amendment lands the registry hot-add/hot-remove protocol — no Phase 7 source-code prevention |
| A7 | `pkg/commonmon/` TCP probe relocation is HIGH blast radius | §"pkg/commonmon network relocation verdict" | If empirical relocation in a Phase 7.x scope finds the actual blast radius LOW, the deferral was conservative not wrong |
| A8 | The errgroup-membership behavior for probe goroutines (D-10 mandate) + D-06 degrade-and-continue (Initialize-time) is a coherent dichotomy | §"Landmine 10" | If operators report "single probe failure kills the whole agent", planner needs to amend probe goroutines to wrap errors in a sentinel `ErrProbeNonFatal` — Phase 7.x scope |
| A9 | All STUB-01-AUDIT.md path references will be updated in-plan during each move plan | §"Landmine 1" | If forgotten, Phase 4's audit-doc invariant drifts — caught by Phase 9 audit re-run |
| A10 | The `pkg/aimon/common/cross_layer_correlator.go` is unaffected by Plan C (vLLM monitor wrapper move) | §"Landmine 7" | If the correlator imports `pkg/gpumon/vllm_marker_monitor_wrapper.go` directly, Plan C must rewrite the import; researcher did not read this file |
| A11 | `gpu-ebpf/programs/Makefile` glob behavior continues to work for the existing 5 .bpf.c files; new MON-01/02/03 probe .bpf.c files live OUTSIDE this directory by D-03 design | §"Implementation Approach #11" | If planner decides instead to put the new .bpf.c files INSIDE `gpu-ebpf/programs/` (alternative layout), the wildcard auto-builds them but D-03 self-containment is broken — verified D-03 is locked, so this assumption is HIGH-confidence |

## Open Questions (RESOLVED)

> These were planner-time open questions for Plans 07-02 / 07-06. The original 12 Phase 7 plans shipped, so all three are now resolved by the executed plans — recorded here so a future verification pass does not treat them as still-open.

1. **`EBPFMonitorConfig` migration target.** Researcher recommendation: move to `pkg/drivers/nvidia/cuda_types.go`. Planner verifies during Plan 07-06 that no orchestrator code outside `pkg/gpumon/` references this type (grep `EBPFMonitorConfig` across `pkg/`).
   - What we know: 1 reference in `pkg/gpumon/types.go:135` (definition), 1 reference at `pkg/gpumon/cuda_uprobe.go:249` (usage).
   - What's unclear: any indirect references via test fixtures or external pkg/mcp tools.
   - Recommendation: move with CUDA uprobe; if grep finds external uses, the planner reverses (stays in types.go).
   - **RESOLVED (Plan 07-06):** `EBPFMonitorConfig` migrated to `pkg/drivers/nvidia/` with the CUDA-uprobe relocation; no orchestrator code outside the NVIDIA driver package references it, so the recommended move stood — no reversal needed.

2. **`Recommendation` enum: should the cutoff `Thresholds.HealthScoreMin` (Phase 5 D-05 default 0.4) stay in `pkg/gpumon/`?** Yes — D-15 says health_score.go stays, weights stay, NVIDIA-anchored. The cutoff (an *options* value) is independent of the *weights* (a code constant). Phase 5 already externalized the cutoff via `options.Cfg().Thresholds.HealthScoreMin` [VERIFIED at `pkg/gpumon/health_score.go:250–253`]. No change in Phase 7.
   - **RESOLVED (Plan 07-05):** confirmed — `health_score.go` stayed in `pkg/gpumon/` and the `HealthScoreMin` cutoff continues to read from `options.Cfg().Thresholds`; Phase 7 made no change to the cutoff per D-15.

3. **Exact go-nvml-aware DeviceDriver field set.** The DeviceInfo/DeviceStats structs in this research are sketched. Planner finalizes during Plan 07-02 by reading every site in the orchestrator (`pkg/gpumon/{prometheus,grpc,health_score}.go`) that touches `GPUMetrics` and creating the smallest possible `DeviceInfo` + `DeviceStats` subset.
   - **RESOLVED (Plan 07-02):** the canonical `DeviceInfo` / `DeviceStats` field set was finalized in `pkg/drivers/driver.go` from the orchestrator's `GPUMetrics` touch-sites; the smallest-subset structs shipped and the TEST-00 golden gRPC contract held.

## Environment Availability

Phase 7 is structural Go + eBPF source refactoring. Dependencies are already installed and verified through Phases 1–6.

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | All plans | ✓ | 1.24.13 (from go.mod toolchain directive) | — |
| `github.com/cilium/ebpf` | bpf2go directives + ProbeProvider impls | ✓ | v0.20.0 (go.mod) | — |
| `github.com/cilium/ebpf/cmd/bpf2go` | New probe packages' go:generate | ✓ | bundled with cilium/ebpf v0.20.0 | auto-installed by `make generate-ebpf` |
| `github.com/NVIDIA/go-nvml` | NVIDIA driver | ✓ | v0.13.0-1 (go.mod) | — |
| `github.com/prometheus/client_golang` | gauge registration + Collectors() | ✓ | v1.23.2 (go.mod) | — |
| `github.com/stretchr/testify` | test scaffolds | ✓ | v1.11.1 (go.mod) | — |
| `golang.org/x/sync` (errgroup) | probe goroutine joining | ✓ | v0.18.0 (go.mod) | — |
| Linux kernel ≥5.8 for CAP_BPF | MON-01/02/03 attach tests (manual-only) | ✓ (on testbed) | — | Tests are t.Skip in CI; un-gated for manual TEST-06 in Phase 9 |
| `clang`/`clang-14` | bpf2go compilation of new .bpf.c files | ✓ (validated by `make check-deps` Phase 4 BUILD-03) | — | `make check-deps` flags missing |
| `libbpf-dev`/`libelf-dev` | CGO link surface for libgpudp.a | ✓ | — | — |

**Missing dependencies with no fallback:** None.

**Missing dependencies with fallback:** None.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — all deps verified in go.mod; testify + cilium/ebpf + go-nvml already paid for by Phases 1–6.
- Architecture (interface design + registry pattern): HIGH — direct template at `pkg/aimon/common/monitor_interface.go` with documented locking conventions.
- Renormalization formula: HIGH — derived from existing weights with arithmetic verification against CONTEXT.md D-15 worked example.
- bpf2go path rewrite: MEDIUM-HIGH — relative-path math verified against current directives; the actual bpf2go binary behavior under the move is a one-shot empirical check during Plan 07-06.
- pkg/commonmon network relocation: MEDIUM (deferred — the deferral itself is HIGH-confidence; the actual relocation cost estimate is the medium-confidence claim).
- Pitfalls: HIGH for all 12 landmines — each cites a concrete file:line.
- Makefile glob behavior: HIGH — verified the `gpu-ebpf/programs/Makefile` wildcard scope by reading the file; the new probe packages explicitly live OUTSIDE this directory.

**Research date:** 2026-05-14
**Valid until:** 2026-06-14 (stable codebase, no breaking dep upgrades expected in the 30-day window)
