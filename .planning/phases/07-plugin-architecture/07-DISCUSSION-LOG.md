# Phase 7: Plugin Architecture - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-05-14
**Phase:** 7-Plugin Architecture
**Mode:** `/gsd-discuss-phase 7` (default interactive)
**Areas discussed:** Tier A vs Tier B scope, Registration & lifecycle model, DeviceDriver / ProbeProvider surface, PLUG-05 refactor blast radius
**Questions asked:** 16 (4 per area)

---

## Tier A vs Tier B scope

### Q1 — Tier B scope decision

| Option | Description | Selected |
|--------|-------------|----------|
| Ship Tier A + B in Phase 7 | One milestone, plugin architecture fully realized, NVIDIA proves the contract. Risk: ~2x phase size, longest open-PR window before Phase 8 K8s work. | ✓ |
| Split into Phase 7 (Tier A) + Phase 7.x (Tier B) | Phase 7 = interfaces, registration, lifecycle, graceful degradation. Phase 7.x = NVIDIA refactor + 3 probes. Inserted-phase pattern (matches 2.0.5/2.1 precedent). | |
| Tier A in v1, Tier B deferred to v2 | Define interfaces now, leave NVIDIA in-place behind them via adapter, defer the actual refactor + probes. Lowest risk; the plugin contract becomes aspirational until v2. | |
| Drop the probes, keep PLUG-05 | Ship NVIDIA-as-plugin (proves the contract end-to-end) but skip MON-01/02/03. | |

**User's choice:** Ship Tier A + B in Phase 7
**Notes:** Phases 1–6 stability test passes per ROADMAP rule (no plan-level rework; inserted phases 2.0.5/2.1 were additive). NVIDIA proves the contract end-to-end.

---

### Q2 — Package layout

| Option | Description | Selected |
|--------|-------------|----------|
| pkg/plugins/{nvidia, probes/scheduler, probes/memory, probes/thermal}/ | Single 'plugins' root, sub-packages by vendor and probe type. | |
| pkg/drivers/{nvidia,amd,intel}/ + pkg/probes/{scheduler,memory,thermal}/ | Two separate trees, driver vs probe, vendor-orthogonal. REQUIREMENTS hint at this with 'pkg/probes/{scheduler,memory,thermal}/'. | ✓ |
| Keep pkg/gpumon/ as orchestrator, add pkg/nvidia/ + pkg/probes/{scheduler,memory,thermal}/ | Smallest move from current layout. | |

**User's choice:** pkg/drivers/{nvidia,...}/ + pkg/probes/{scheduler,memory,thermal}/

---

### Q3 — MON-01/02/03 destination

| Option | Description | Selected |
|--------|-------------|----------|
| Move out of commonmon entirely — pkg/probes/{scheduler,memory,thermal}/ owns BPF program, attach, collect, expose | Each probe is a self-contained ProbeProvider package. | ✓ |
| Keep commonmon as the eBPF host, pkg/probes/ holds only the registration shim | BPF programs + attach stays in pkg/commonmon. | |
| Replace pkg/commonmon with pkg/probes/network/ + 3 new sibling probe packages | Sweeping rename. | |

**User's choice:** Move out of commonmon entirely
**Notes:** The 3 stubs at pkg/commonmon/collectors.go:530/548/566 will be deleted; pkg/commonmon stays focused on TCP/network kprobes.

---

### Q4 — PLUG-05 NVIDIA refactor sequencing

| Option | Description | Selected |
|--------|-------------|----------|
| Single big PLUG-05 plan: move everything NVIDIA in one atomic phase | Faster end-state, one PR to review. Risk: enormous diff, hard to bisect. | |
| Split into 3 sequenced plans: NVML → CUDA-uprobe → vLLM monitors | Each move is a smaller atomic commit. Plan-level rollback. Matches D-25 per-package discipline. | ✓ |
| Split into 2 plans: NVML → everything-eBPF (CUDA + vLLM together) | Halfway split. | |
| Adapter-first: keep code in pkg/gpumon/, write pkg/drivers/nvidia/ as a thin facade | Locks the interface against existing behavior. Doubles the work. | |

**User's choice:** Split into 3 sequenced plans

---

## Registration & lifecycle model

### Q1 — Plugin registration pattern

| Option | Description | Selected |
|--------|-------------|----------|
| Explicit Register() from main.go, mirror pkg/aimon MonitorRegistry | Single-codebase precedent already shipped. Failure surfaces cleanly at startup. | ✓ |
| init() auto-register (sql.Register-style) | Less wiring, but errors in init() panic the binary and tests get noisy. | |
| Hybrid — init() registers a factory, main.go invokes factories with config | Lets config gate which plugins run without compile-time changes. | |

**User's choice:** Explicit Register() from main.go

---

### Q2 — Plugin failure handling

| Option | Description | Selected |
|--------|-------------|----------|
| Degrade-and-continue, increment agent_errors_total{component="plugin"} | Each plugin's Initialize() returns error; core logs, increments Phase 6 counter, keeps running. Preserves NVML-missing graceful boot. | ✓ |
| Fail-fast at startup unless explicitly opted out via config | Safer for production but breaks Phase 3 NVML graceful-boot semantics. | |
| Per-plugin Required flag with sensible defaults | Most flexible; slight YAML schema bloat. | |

**User's choice:** Degrade-and-continue
**Notes:** Adds 9th value 'plugin' to the Phase 6 D-11 component allow-list. Researcher must flag as Phase 6 amendment.

---

### Q3 — Plugin health visibility

| Option | Description | Selected |
|--------|-------------|----------|
| agent_plugin_health{name,kind,state} gauge + slog.Warn on transition | Dedicated metric, bounded cardinality (registered plugins are finite). | ✓ |
| Fold plugin status into /readyz body — 200 stays binary, body lists failed plugins | Probe stays binary; humans curling /readyz get detail. | |
| Both — metric for Prometheus alerting + /readyz body for human curl | Doubles maintenance surface. | |

**User's choice:** agent_plugin_health gauge

---

### Q4 — Plugin enumeration

| Option | Description | Selected |
|--------|-------------|----------|
| All-registered-active-by-default; per-plugin Enabled in config disables | Symmetric with Phase 5 D-19 backward-compat. | ✓ |
| Config-driven explicit list — drivers: ["nvidia"], probes: ["scheduler"] | Most explicit, but upgrades might silently disable a newly-added plugin. | |
| Preserve --enable-* CLI flags, drive enabled/disabled state through them | Smallest behavior change but logic scatters. | |

**User's choice:** Registered = active; per-plugin Enabled disables
**Notes:** Drivers default true; probes default false (preserves opt-in pattern). Researcher maps legacy CLI flags onto new config keys with Phase 5 CONF-03 precedence.

---

## DeviceDriver / ProbeProvider surface

### Q1 — DeviceDriver granularity

| Option | Description | Selected |
|--------|-------------|----------|
| Slim per REQUIREMENTS (5 methods) + driver-specific extensions via type assertion | Minimal core coupling. | |
| Faithful — DeviceDriver absorbs all of NVMLMonitor (~10 methods) | Simpler call sites; forces AMD/Intel to fake unsupported methods. | |
| Layered — DeviceDriver core (5 methods) + optional sub-interfaces (DeviceThermals, DeviceProcessMetrics, DeviceECC) | Go-idiomatic; drivers cherry-pick what they support. | ✓ |

**User's choice:** Layered interface
**Notes:** io.Reader/io.ReaderAt-style. Core consumers use type assertions to gate vendor-specific metric emission.

---

### Q2 — ProbeProvider event delivery

| Option | Description | Selected |
|--------|-------------|----------|
| Pull — ReadEvents(ctx) ([]Event, error) called from collect loop | Simplest contract. Risk: 5s buffering on high-event-rate probes. | |
| Push — each probe runs its own ring-buffer goroutine that calls a sink interface | Lowest latency; matches existing pkg/aimon/vllm pattern. | ✓ |
| Iterator — EventStream() returns iter.Seq[Event] (Go 1.23+ range-over-func) | Modern but less precedent. | |

**User's choice:** Push model with per-probe goroutine + sink

---

### Q3 — Interface package location

| Option | Description | Selected |
|--------|-------------|----------|
| pkg/drivers/ (interface + registry) and pkg/probes/ (interface + registry) — sibling packages | Cleanest separation; matches D-02 layout. | ✓ |
| Single pkg/plugin/ with shared registry interface | Less boilerplate but drivers and probes have different lifecycle. | |
| pkg/aimon/common/ extended — reuse the existing precedent | Blurs aimon-vs-everything-else boundary. | |

**User's choice:** Sibling pkg/drivers/ + pkg/probes/

---

### Q4 — Relationship to FrameworkMonitor

| Option | Description | Selected |
|--------|-------------|----------|
| Leave FrameworkMonitor independent — it predates plugin work and serves a different concern | Three sibling plugin systems coexist. | ✓ |
| Absorb FrameworkMonitor into ProbeProvider — vLLM marker monitor becomes a probe | Unifies the plugin tree; big scope creep. | |
| Move FrameworkMonitor under pkg/probes/aimon/ as a third probe category | Cosmetic move. | |

**User's choice:** Leave FrameworkMonitor independent
**Notes (user verbatim):** "These are application level probes and can extend to more other applications also. So independent is better for extensibility."

---

## PLUG-05 refactor blast radius

### Q1 — pkg/gpumon's post-PLUG-05 role

| Option | Description | Selected |
|--------|-------------|----------|
| Keep gpumon as the orchestrator+exporter+gRPC; only NVIDIA-specific files leave | Smallest-disruption refactor. | ✓ |
| Rename pkg/gpumon to pkg/agent (it's now multi-vendor) | Mostly cosmetic; adds churn. | |
| Dissolve pkg/gpumon — monitor.go to pkg/agent/, prometheus.go to pkg/export/, grpc.go to pkg/api/, health_score.go to pkg/drivers/nvidia/ | Most architecturally pure; ~3x scope. | |

**User's choice:** Keep gpumon as orchestrator+exporter+gRPC

---

### Q2 — Stub pattern preservation

| Option | Description | Selected |
|--------|-------------|----------|
| Stubs move with their linux pairs — pkg/drivers/nvidia/{nvml_linux.go, nvml_stub.go, ...} | Each driver package owns its platform pair. Preserves Phase 4 STUB-01 audit. | ✓ |
| Stubs collapse — only linux variants move, stubs replaced by 'not registered on this platform' | Smaller stub surface but breaks Phase 4 STUB-01 invariant. | |
| Top-level stub — pkg/drivers/registry.go owns a 'no-op driver' for non-linux | Doesn't compose well with degrade-and-continue. | |

**User's choice:** Stubs move with their linux pairs

---

### Q3 — health_score.go location

| Option | Description | Selected |
|--------|-------------|----------|
| Stays in pkg/gpumon/ — operates on canonical DeviceDriver fields, sub-interfaces gate optional terms | Vendor-neutral but driver-capability-aware. Loxilb gRPC contract preserved. | ✓ |
| Moves into pkg/drivers/nvidia/ as a per-driver Score() method | Pure plugin design but loxilb's HealthScore semantics varies by vendor. | |
| Pluggable scoring strategy in pkg/health/ — weights become configurable | Most flexible; biggest scope creep. | |

**User's choice:** Stays in pkg/gpumon, uses canonical fields + sub-interface assertions
**Notes:** Renormalization formula must be deterministic so golden fixtures don't break.

---

### Q4 — Test coverage strategy

| Option | Description | Selected |
|--------|-------------|----------|
| Wave-0 t.Skip scaffolds per plan, real un-gating as each plan lands, full Phase 9-style coverage NOT in scope | Pattern proven through 5 prior phases. | ✓ |
| Aggressive — Phase 7 includes TEST-06 (plugin lifecycle integration tests) inline | Higher quality bar; conflicts with Phase 9's role. | |
| Just the golden fixture diff — if testdata/golden/grpc_*.json doesn't regress, ship | Minimal gate; skips contract tests. | |

**User's choice:** Wave-0 t.Skip scaffolds per plan

---

## Claude's Discretion

- Exact go.mod/import paths for `pkg/drivers/` and `pkg/probes/` (researcher will derive from current module path)
- Internal layout within each driver package (flat vs sub-dirs)
- Whether `pkg/commonmon/` TCP probe relocates to `pkg/probes/network/` in Phase 7 (researcher reports blast radius)
- Exact `Sink` interface signature beyond `Emit(Event)`
- Empty `pkg/drivers/{amd,intel}/doc.go` content

## Deferred Ideas

- AMD/Intel driver implementations (HW-01/02/03) — v2 placeholders only in Phase 7
- Pluggable / operator-configurable health-score weights — v2
- Unify drivers/probes/aimon under a single Plugin abstraction — v2
- `pkg/commonmon/` TCP probe relocation — open question for researcher
- MCP server unification with plugin registry — v2
- gRPC protobuf IDL — v2 (debt stays)
- Plugin hot-reload via SIGHUP — open question for researcher
