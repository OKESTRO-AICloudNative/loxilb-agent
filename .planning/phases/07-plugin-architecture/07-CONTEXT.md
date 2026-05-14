# Phase 7: Plugin Architecture - Context

**Gathered:** 2026-05-14
**Status:** Ready for planning
**Mode:** `/gsd-discuss-phase 7` — interactive default mode; full audit trail in 07-DISCUSSION-LOG.md.

<domain>
## Phase Boundary

The agent gains an extensible plugin architecture so additional GPU/NPU/IPU vendors and kernel-side probes can be added by dropping in a new package — without touching the orchestrator, exporter, or gRPC layer. Existing NVIDIA code is the first plugin to prove the contract. Nine requirements:

**Tier A — interfaces + lifecycle (PLUG-01..04):**
- **PLUG-01** — `DeviceDriver` interface with a layered surface: core 5 methods (`Initialize`, `GetDeviceCount`, `GetDeviceInfo`, `GetDeviceStats`, `Shutdown`) per REQUIREMENTS; optional sub-interfaces (`DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics`) surface vendor-specific capability. Core consumers use Go-idiomatic type assertions (D-09).
- **PLUG-02** — `ProbeProvider` interface with `LoadProbes` / `AttachProbes` / `DetachProbes` / `Start`. Event delivery is **push** — each probe owns a ringbuf goroutine and emits to a `Sink` interface implemented by core (D-10). Probe goroutines join the Phase 3 errgroup; Phase 6 PROD-01 10s shutdown applies.
- **PLUG-03** — Explicit `Register()` from `main.go`, mirroring `pkg/aimon/common/MonitorRegistry` (RWMutex-protected map per `FrameworkType`). Errors surface at startup; build-tag gating via `_linux`/`_stub` pairs continues to work (D-05).
- **PLUG-04** — Lifecycle + health: degrade-and-continue on plugin failure (D-06); `agent_plugin_health{name, kind, state}` gauge with bounded cardinality (D-07); `/readyz` predicate unchanged from Phase 6 D-01.

**Tier B — NVIDIA refactor + reference probes (PLUG-05/06, MON-01/02/03):**
- **PLUG-05** — Existing NVIDIA code (`pkg/gpumon/{nvml_linux,gpuebpf_linux,cuda_uprobe,cuda_types,vllm_hello_*,vllm_marker_wrapper*,common_probe_wrapper*}.go`, ~3–4k LOC) moves to `pkg/drivers/nvidia/` in **3 sequenced plans**: NVML → CUDA uprobe → vLLM monitors (D-04). Matches Phase 02-06 D-25 per-package atomic-commit discipline. Stubs migrate with their linux pairs (D-14).
- **PLUG-06** — Package layout: `pkg/drivers/{nvidia,amd,intel}/` + `pkg/probes/{scheduler,memory,thermal,network}/` (D-02). PLUG-06 success criterion ("new hardware type as single new package, no core changes") validated by the layout.
- **MON-01/02/03** — Scheduler, memory-pressure, thermal-pressure probes land as **self-contained ProbeProvider packages** in `pkg/probes/{scheduler,memory,thermal}/`. Each owns its `.bpf.c` (reusing `gpu-ebpf/headers/tier1_{sched,memory,thermal}.bpf.h`), attach logic, and Prometheus collectors. The 3 pre-marked stubs at `pkg/commonmon/collectors.go:530/548/566` are deleted; `pkg/commonmon/` stays focused on TCP/network kprobes (D-03).

**Tier scope is confirmed GO:** Phases 1–6 closed cleanly. The 2 inserted phases (2.0.5 build-gate closure, 2.1 kernel metrics recovery) were additive, not rework of an already-closed phase. Phase 6 shipped 9/9 plans. By the ROADMAP "Tier B proceeds only if Phases 1–6 completed cleanly" rule, both tiers ship in Phase 7 (D-01).

**Not in this phase:**
- AMD/Intel driver implementations — HW-01/02/03 in v2 (only NVIDIA in v1; plugin contract is the deliverable)
- FrameworkMonitor unification — `pkg/aimon/` stays independent as the application-level probe tier (D-12)
- Full TEST-06 plugin lifecycle integration tests — Phase 9 (TEST-06 explicitly listed there)
- K8s pod/label enrichment, marker InitContainer, fleet controller — Phase 8 K8S-00..08
- Packaging changes for plugin-aware Helm charts — Phase 10 PKG-04/05
- CI lint/test/release pipeline updates for plugins — Phase 11 CICD-07
- Pluggable / operator-configurable health-score weights — defer to v2 (Phase 7 keeps NVIDIA-anchored weights, gated by sub-interface availability per D-15)

</domain>

<decisions>
## Implementation Decisions

### Tier Scope & Layout

- **D-01: Ship Tier A + Tier B in Phase 7 (single milestone).** NVIDIA proves the contract end-to-end. Phases 1–6 stability test passes per the ROADMAP rule (no plan-level rework in any of the 6 phases; inserted phases 2.0.5 and 2.1 were additive). Bigger phase than 5/6 but lower risk than shipping a plugin contract without an end-to-end consumer.
- **D-02: Package layout = `pkg/drivers/{nvidia, amd, intel}/` + `pkg/probes/{scheduler, memory, thermal, network}/`.** Two sibling trees: drivers (device hardware) and probes (kernel-side observers). Vendor-orthogonal. Mirrors REQUIREMENTS PLUG-06 wording ("driver/probe interfaces"). AMD/Intel are empty placeholder directories with a stub `doc.go` only — they exist to anchor the import-path contract for v2.
- **D-03: MON-01/02/03 are self-contained ProbeProvider packages.** `pkg/probes/{scheduler, memory, thermal}/` each own their `.bpf.c` (reusing existing `gpu-ebpf/headers/tier1_{sched,memory,thermal}.bpf.h`), attach logic, Prometheus collectors. The 3 stubs at `pkg/commonmon/collectors.go:530/548/566` are deleted. `pkg/commonmon/` stays focused on TCP/network kprobes (which will themselves move to `pkg/probes/network/` if the researcher confirms low blast radius — open question).
- **D-04: PLUG-05 NVIDIA refactor splits into 3 sequenced plans.** Plan A: NVML move (smallest — no eBPF, no CGO link to libgpudp.a). Plan B: CUDA uprobe move (CGO + bpf2go go:generate path rewrite + libgpudp.a link). Plan C: vLLM monitors move (depends on A+B; `vllm_hello_*`, `vllm_marker_wrapper*`, `common_probe_wrapper*`). Each plan is atomic; rollback at plan granularity. Matches Phase 02-06 D-25 per-package atomic-commit discipline.

### Registration & Lifecycle

- **D-05: Explicit `Register()` from `main.go`, mirror `pkg/aimon/common/MonitorRegistry`.** RWMutex-protected map per plugin kind. `main.go` does `drivers.Register("nvidia", nvidia.New(opts))` + `probes.Register("scheduler", scheduler.New(opts))`. Errors surface at startup (return value, not panic). Build-tag gating via `_linux`/`_stub` pairs continues to work because the Register call sites can be in either file.
- **D-06: Degrade-and-continue on plugin failure.** Each plugin's `Initialize()` returns an error. Core logs `slog.Warn("plugin disabled", "name", X, "kind", Y, "err", err)`, increments `agent_errors_total{component="plugin"}`, marks the plugin as `Failed` in the registry, and the rest of the agent keeps running. Preserves Phase 3 DEP-01 D-02 NVML graceful-boot semantics. **AMENDS Phase 6 D-11** — the component allow-list grows from 8 values to 9 (`nvml | ebpf | grpc | mcp | prometheus | kubernetes | config | cardinality | plugin`). Researcher MUST flag this as a Phase 6 amendment and update both `pkg/gpumon/prometheus.go` recordError validator + the Phase 6 docs touchpoint.
- **D-07: `agent_plugin_health{name, kind, state}` gauge for visibility.** Labels: `name` ∈ registered plugin names; `kind` ∈ {`driver`, `probe`}; `state` ∈ {`healthy`, `degraded`, `failed`}. Bounded cardinality (registered plugin set is finite + known at startup → label cardinality = |plugins| × 3 states). slog.Warn on state transitions. `/readyz` predicate stays as Phase 6 D-01 (≥1 collection cycle complete = 200) — degrade-and-continue means a failed plugin does NOT flip the agent to NotReady.
- **D-08: Registered = active by default; per-plugin `Enabled` flag in config disables.** Drivers: `drivers.nvidia.enabled` defaults `true` (NVIDIA is always-on today). Probes: `probes.{scheduler, memory, thermal, network}.enabled` default `false` (preserves the existing `--enable-common-probe` opt-in pattern + Phase 5 D-19 backward-compat). Researcher MUST map legacy CLI flags (`--enable-common-probe`, `--enable-vllm-monitoring`, `--enable-mcp-server`) onto the new config keys with CLI > env > YAML > default precedence (Phase 5 CONF-03 D-13).

### Interface Surface

- **D-09: Layered DeviceDriver interface.** Core (5 methods per REQUIREMENTS PLUG-01): `Initialize(ctx) error`, `GetDeviceCount() (int, error)`, `GetDeviceInfo(id) (*DeviceInfo, error)`, `GetDeviceStats(id) (*DeviceStats, error)`, `Shutdown(ctx) error`. Optional sub-interfaces:
  - `DeviceThermals` — `GetThrottlingState() (*ThrottlingState, error)`
  - `DeviceECC` — `GetECCErrors() (*ECCStats, error)`
  - `DeviceProcessMetrics` — `GetProcessMetrics() (map[uint32]*ProcessMetrics, error)`
  Core consumers (`prometheus.go`, `health_score.go`, `grpc.go`) use type assertion (`if d, ok := drv.(DeviceThermals); ok { ... }`) to gate vendor-specific metric emission. Go-idiomatic (io.Reader / io.ReaderAt pattern). Future AMD/Intel drivers cherry-pick what they support. Existing NVMLMonitor surface (~10 methods at `pkg/gpumon/types.go:216`) maps onto core + all 3 sub-interfaces — NVIDIA implements everything.
- **D-10: ProbeProvider push model.** Verbs: `LoadProbes(ctx) error`, `AttachProbes(ctx) error`, `DetachProbes(ctx) error`, `Start(ctx, sink Sink) error`. (Replaces REQUIREMENTS' `ReadEvents` — push semantics make 'Read' the wrong verb.) Each probe owns its ringbuf goroutine, decodes events, calls `sink.Emit(Event)` per event. `Sink` is a core-implemented interface (typically pushes to a Prometheus counter/histogram or fanout channel). Probe goroutines join the Phase 3 errgroup; Phase 6 PROD-01 10s bounded shutdown applies. Matches existing `pkg/aimon/vllm/vllm_marker_monitor.go` pattern.
- **D-11: `pkg/drivers/` and `pkg/probes/` each own their interface + Registry as sibling packages.** Layout:
  ```
  pkg/drivers/
    driver.go         # DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics
    registry.go       # Registry + Register/Get/GetAll/StartAll/ShutdownAll (RWMutex)
    nvidia/
      nvml_linux.go nvml_stub.go cuda_uprobe.go cuda_types.go ...
  pkg/probes/
    probe.go          # ProbeProvider + Sink + Event types
    registry.go       # Registry + Register/Get/GetAll/StartAll/StopAll (RWMutex)
    scheduler/        # scheduler.bpf.c, scheduler_linux.go, scheduler_stub.go
    memory/
    thermal/
    network/          # (TBD by researcher — current pkg/commonmon TCP probe may relocate here)
  ```
- **D-12: FrameworkMonitor (`pkg/aimon/`) stays independent.** Phase 7 does NOT touch it. Three sibling plugin systems coexist by conceptual layer: `pkg/drivers/` (device hardware: NVIDIA, AMD, Intel), `pkg/probes/` (kernel probes: scheduler, memory, thermal, network), `pkg/aimon/` (application-level probes: vLLM, TFServing, Triton, extensible to future userspace frameworks). **Rationale (user):** application-level probes are intentionally extensible to other applications — keeping them independent preserves that extensibility. Future v2 could unify if the pattern proves out; not Phase 7's job.

### PLUG-05 Refactor Mechanics

- **D-13: `pkg/gpumon/` stays as orchestrator + exporter + gRPC.** Files staying: `monitor.go`, `prometheus.go`, `grpc.go`, `health_score.go`, `types.go` (now slim — only `GPUMonitor` + shared types like `DeviceStats`, `ProcessMetrics`; the `EBPFMonitor` + `NVMLMonitor` interfaces are deleted in favor of the new `DeviceDriver`), `golden_test.go`. NVIDIA-specific files (NVML, CUDA uprobe, vLLM wrappers) leave. gRPC/Prometheus consumers depend on `DeviceDriver` (via the drivers registry), not concrete NVIDIA types. Phase 8 K8s integration plugs into the same orchestrator. Smallest disruption refactor.
- **D-14: Stubs migrate with their linux pairs.** `pkg/drivers/nvidia/{nvml_linux.go, nvml_stub.go, cuda_uprobe_linux.go, cuda_uprobe_stub.go, ...}`. Each driver package owns its own platform split. Build tags continue to gate. RegisterDriver in `_linux.go` registers the real impl; `_stub.go` either registers a no-op driver or skips registration cleanly. Preserves Phase 4 STUB-01/02/03 invariants (every `_linux.go` has a corresponding `_stub.go` with identical exported signatures). Same convention for `pkg/probes/{scheduler, memory, thermal}/`.
- **D-15: `health_score.go` stays in `pkg/gpumon/`, uses canonical DeviceDriver fields + sub-interface assertions.** Weights stay 25% temp + 30% memory + 20% utilization + 15% throttling + 10% ECC for NVIDIA-anchored backward compatibility (Phase 1 TEST-00 golden fixture contract preserved). Throttle term gated by `DeviceThermals` assertion; ECC term gated by `DeviceECC` assertion. **Renormalization must be deterministic** — if a future driver omits a sub-interface, the remaining weights re-normalize predictably (e.g., temp 25% / mem 30% / util 20% normalizes to 33% / 40% / 27% when both throttle and ECC are absent). Researcher MUST document the renormalization formula so future drivers don't accidentally break the loxilb routing semantic.
- **D-16: Wave-0 t.Skip scaffold per plan.** Pattern proven through 5 prior phases (02-00, 02.1-01, 03-01, 05-01, 06-01). Each PLUG plan ships a `_test.go` with `t.Skip`-named tests; subsequent waves/plans un-gate them. Tests cover: (a) registry behavior (Register/Get/GetAll/concurrent access), (b) DeviceDriver interface contract (including sub-interface type assertion behavior), (c) ProbeProvider sink contract (push semantics, errgroup join, shutdown), (d) NVIDIA driver still satisfies `testdata/golden/grpc_*.json` after the move. Full TEST-06 plugin lifecycle integration tests stay in Phase 9 (already in REQUIREMENTS).

### Claude's Discretion

- Exact go.mod/import paths for `pkg/drivers/` and `pkg/probes/` (researcher will derive from current module path)
- Exact internal layout within each driver package (e.g., whether `pkg/drivers/nvidia/` has sub-dirs for nvml/cuda/vllm or flat files) — researcher should propose based on file count
- Whether `pkg/probes/network/` absorbs `pkg/commonmon/`'s TCP probe in Phase 7 or stays out of scope — researcher must report blast radius; if non-trivial, defer to a follow-up plan with explicit user approval
- Exact `Sink` interface signature beyond `Emit(Event)` — researcher should propose based on what `pkg/aimon/vllm` and `pkg/commonmon` already emit
- The empty `pkg/drivers/{amd,intel}/doc.go` content — researcher should propose minimal content that anchors the contract without misleading future implementers

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase Scope & Requirements (Authoritative)
- `.planning/ROADMAP.md` §Phase 7 — Tier A/B split, scope decision rule, success criteria 1–5
- `.planning/REQUIREMENTS.md` §Plugin Architecture (PLUG-01..06, MON-01..03) — locked requirement text including MON-03 Tier-B-conditional language

### Cross-Phase Decisions That Constrain Phase 7
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` D-02 — NVML graceful-boot path; D-06/D-07 errgroup adoption pattern
- `.planning/phases/04-build-system-stub-consistency/04-CONTEXT.md` — STUB-01/02/03 audit; every `_linux.go` has matching `_stub.go` with identical signatures (PRESERVE during plugin move per D-14)
- `.planning/phases/05-dynamic-configuration/05-CONTEXT.md` D-13/D-15/D-19 — CLI>env>YAML>default precedence (Phase 5 CONF-03); SIGHUP allow-list (UNSAFE keys); backward-compat invariant
- `.planning/phases/06-production-hardening/06-CONTEXT.md` D-01 (`/readyz` predicate, MUST stay unchanged), D-11 (component allow-list — **MUST AMEND** per D-06: add `plugin` value), D-12 (PROD-04 cardinality LRU — `agent_plugin_health` is bounded so does NOT route through it)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` D-19 — gRPC golden fixture protocol; `testdata/golden/grpc_GetEndpointHealth.json` + `testdata/golden/grpc_QueryCapacity.json` MUST NOT regress during PLUG-05

### Existing Precedents in this Codebase
- `pkg/aimon/common/monitor_interface.go:154` — `FrameworkMonitor` interface; lines 202+ `MonitorRegistry` (RWMutex + map[FrameworkType]FrameworkMonitor) — the registration shape Phase 7 mirrors per D-05
- `pkg/aimon/vllm/vllm_marker_monitor.go` — push-model ringbuf consumer reference for ProbeProvider per D-10
- `pkg/gpumon/types.go:206` — existing `EBPFMonitor` interface (to be subsumed by `ProbeProvider`)
- `pkg/gpumon/types.go:216` — existing `NVMLMonitor` interface (to be subsumed by `DeviceDriver` + sub-interfaces per D-09)
- `pkg/commonmon/collectors.go:530/548/566` — 3 pre-marked Phase 7 MON-01/02/03 stubs (to be deleted per D-03)
- `pkg/commonmon/monitor.go:435/795/867` — 3 additional Phase 7 markers in CommonMonitor lifecycle (to be deleted per D-03)
- `pkg/gpumon/health_score.go` — `CalculateHealthScoreFromMetrics` weight breakdown (must preserve under D-15)
- `pkg/gpumon/golden_test.go` — gRPC golden fixture harness (TEST-00 contract guard during PLUG-05)

### eBPF Header Reuse for MON-01/02/03
- `gpu-ebpf/headers/tier1_sched.bpf.h` — scheduler probe event/map definitions (MON-01)
- `gpu-ebpf/headers/tier1_memory.bpf.h` — memory-pressure probe event/map definitions (MON-02)
- `gpu-ebpf/headers/tier1_thermal.bpf.h` — thermal-pressure probe event/map definitions (MON-03)
- `gpu-ebpf/headers/common_probe_events.h` + `gpu-ebpf/headers/common_probe_maps.h` — shared event header pattern (reference for new BPF programs)

### Build System & CGO
- `gpu-ebpf/kernel/gpu_libdp.c` + `gpu-ebpf/kernel/Makefile` — `libgpudp.a` build (CUDA uprobe move in Plan B touches this CGO link)
- `pkg/gpumon/cuda_uprobe.go` — `bpf2go` go:generate directive; relocates to `pkg/drivers/nvidia/cuda_uprobe.go` in Plan B
- `Makefile` — top-level eBPF build orchestration; researcher MUST verify no Phase-7-breaking path assumptions

### Codebase Maps
- `.planning/codebase/ARCHITECTURE.md` — current GPUMonitor component graph
- `.planning/codebase/STRUCTURE.md` — package layout (current state before Phase 7 move)
- `.planning/codebase/CONCERNS.md` — known technical debts (e.g., gRPC without protobuf IDL — NOT addressed in Phase 7, debt rolls)

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets

- **`pkg/aimon/common/MonitorRegistry`** (`monitor_interface.go:202`): Direct template for `pkg/drivers/Registry` and `pkg/probes/Registry`. Copy the RWMutex + map shape + Register/Get/GetAll/StartAll/StopAll method set. Note its locking conventions docstring (lines 196–201).
- **`pkg/aimon/vllm/vllm_marker_monitor.go`**: Push-model ringbuf consumer — the existing template for `ProbeProvider.Start(ctx, sink)`. Each probe goroutine reads from a `*ringbuf.Reader`, decodes events, calls a fanout. Replicate this with the new `Sink` interface.
- **`pkg/gpumon/types.go` interfaces (lines 206/216)**: `EBPFMonitor` and `NVMLMonitor` show what method sets the orchestrator actually needs. Use these as the starting point for the layered `DeviceDriver` core + sub-interfaces.
- **`gpu-ebpf/headers/tier1_{sched,memory,thermal}.bpf.h`**: Already exist with event types and map layouts. MON-01/02/03 probes reuse them; no new header design needed.

### Established Patterns

- **Linux/stub file pair** (Phase 4 STUB-01/02/03): Every `*_linux.go` has matching `*_stub.go` with identical exported signatures; uses `//go:build linux` / `//go:build !linux`. Phase 7 plugin packages MUST preserve this — `pkg/drivers/nvidia/{nvml_linux.go, nvml_stub.go}`, etc.
- **Wave-0 t.Skip scaffold** (Phases 02-00, 02.1-01, 03-01, 05-01, 06-01): Each plan ships compiling `_test.go` with `t.Skip`-named tests; later waves un-gate them. PLUG plans follow this pattern (D-16).
- **D-25 per-package atomic-commit discipline** (Phases 02-06): When source change touches multiple files in one package and they cannot compile independently, ship them in a single atomic commit. NVML move, CUDA-uprobe move, vLLM move each obey this internally (D-04).
- **Phase 3 errgroup join** (DEP-03 D-06): Every long-lived goroutine joins `main.go`'s `errgroup.WithContext`; Phase 6 PROD-01 D-13 widened this through `GPUMonitor.Start`. Probe goroutines from D-10 follow the same pattern.
- **Phase 5 CONF-03 precedence** (D-13): CLI flag > env var > YAML > default. New `drivers.X.enabled` / `probes.X.enabled` keys honor this; legacy `--enable-*` CLI flags map to the new keys.
- **`recordError(component, err)` validator** (Phase 6 D-11): Compile-time-enforced typed component name. Phase 7 adds a 9th value: `plugin`.

### Integration Points

- **`main.go` startup sequence**: After Phase 5 D-11 single-install `slog.SetDefault` + Phase 5 D-12 effective-configuration banner, before `GPUMonitor.Start`. Insert: `drivers.Register(...)` calls + `probes.Register(...)` calls. Errors return from runAgent.
- **`GPUMonitor` construction** (`pkg/gpumon/monitor.go`): Currently takes concrete NVMLMonitor + EBPFMonitor. Refactors to consume the drivers + probes registries; `collectAndProcess()` iterates `drivers.GetAll()` for `GetDeviceStats` and optional sub-interface methods.
- **Prometheus exporter** (`pkg/gpumon/prometheus.go`): Phase 6 D-10/D-11 `agent_errors_total` extends; new `agent_plugin_health` registers alongside `agent_build_info`/`agent_uptime_seconds`. Existing kernel/process metrics still flow through the Phase 6 D-12 cardinality LRU.
- **gRPC server** (`pkg/gpumon/grpc.go`): Phase 6 D-04 interceptor untouched. `GetEndpointHealth`/`QueryCapacity` continue to call `GPUMonitor.GetGPUMetrics()`; the orchestrator hides the drivers-registry detail. Golden fixtures (TEST-00) guard the contract.
- **eBPF build pipeline** (`gpu-ebpf/`): `pkg/probes/{scheduler, memory, thermal}/` each ship their own `.bpf.c` with `bpf2go` go:generate directives. Top-level Makefile may need a glob update if it currently enumerates eBPF source files.
- **Phase 5 SIGHUP allow-list** (CONF-06 D-15): New `drivers.X.enabled` / `probes.X.enabled` keys default UNSAFE (cannot toggle live — would require attach/detach lifecycle). Researcher confirms this matches the Phase 5 D-15 deferred-for-Phase-7 promotion that ROADMAP referenced.

</code_context>

<specifics>
## Specific Ideas

- **Three sibling plugin systems by conceptual layer** (user-stated rationale during D-12): pkg/drivers/ for device hardware, pkg/probes/ for kernel-side observers, pkg/aimon/ for application-level probes. User explicitly preferred independence over unification: "These are application level probes and can extend to more other applications also. So independent is better for extensibility." This rationale flows into Phase 7's decision NOT to refactor aimon, and into v2's optionality on unifying them.
- **NVIDIA is the contract validator, not the goal.** PLUG-05's purpose is to prove the interface design by forcing existing NVIDIA code through it, not to deliver new NVIDIA features. Any NVIDIA behavior change during the move is a regression — researcher and planner should treat the Phase 1 TEST-00 golden fixtures + Phase 2.1 kernel-metrics tests + Phase 3 NVML-graceful-boot tests as load-bearing invariants.

</specifics>

<deferred>
## Deferred Ideas

- **AMD/Intel driver implementations (HW-01/02/03):** v2. Phase 7 ships empty `pkg/drivers/{amd,intel}/doc.go` only — placeholders to anchor the contract.
- **Pluggable / operator-configurable health-score weights:** v2. Phase 7 keeps NVIDIA-anchored weights with deterministic sub-interface-driven renormalization (D-15). Future weight configurability is a separate phase.
- **Unify drivers/probes/aimon under a single Plugin abstraction:** v2 only if the three-registry pattern proves redundant in practice. Per D-12 the three are independent by design for extensibility.
- **`pkg/commonmon/` TCP probe relocation to `pkg/probes/network/`:** Open question for researcher. If blast radius is low (mostly file moves + import rewrites), include in Phase 7 plans as a follow-on. If high (Phase 2/2.1 metrics live in commonmon, BUG-05 mutex fixes etc.), defer with explicit user approval — Phase 7 still delivers PLUG-04 success criterion via the 3 new probe packages.
- **MCP server unification with plugin registry:** `pkg/mcp/` is already its own subsystem with its own lifecycle. Phase 7 does NOT plug MCP into the drivers/probes registries. v2 if pattern proves useful.
- **gRPC protobuf IDL** (CONCERNS.md "gRPC without protobuf IDL"): Stays a v2 debt. Phase 7 PLUG-05 must preserve current JSON-over-gRPC contract via the TEST-00 golden fixtures; protobuf migration is its own phase.
- **Plugin hot-reload via SIGHUP** (re-register / detach-attach without restart): Open question. Phase 5 D-15 left this UNSAFE-on-SIGHUP; researcher should confirm whether Phase 7 promotes any plugin keys to SIGHUP-safe. If not, restart-required is the v1 contract.

</deferred>

---

*Phase: 7-Plugin-Architecture*
*Context gathered: 2026-05-14*
