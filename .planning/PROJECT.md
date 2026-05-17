# loxilb-ebpf-agent Cleanup & Production Readiness

## What This Is

A comprehensive cleanup and refactoring of the loxilb-ebpf-agent — a GPU/AI observability agent that provides eBPF-based monitoring, vLLM inference tracking, and real-time health data for loxilb load balancer routing. The agent is functional but accumulated complexity from bpftime integration, over-layered abstractions, and a difficult build/deploy pipeline. This milestone brings it to production-grade quality.

## Core Value

The agent must reliably collect GPU metrics (via eBPF + NVML), correlate them with vLLM inference stages, and expose actionable health data to loxilb — with a build and deployment process simple enough for any team member to use.

## Requirements

### Validated

- eBPF kernel-space GPU monitoring (kprobe/uprobe on CUDA functions) — existing
- NVML device metrics integration (temperature, power, utilization, ECC) — existing
- vLLM marker monitor with event correlation — existing
- Prometheus metrics export on :9090/metrics — existing
- gRPC API for loxilb health/capacity queries on :50051 — existing
- MCP server for Claude AI integration on :8888 — existing
- vLLM request lifecycle tracking (active request count, statistics) — existing
- REST API endpoints for debugging and management — existing
- Common probe network monitoring — existing
- Kubernetes pod-to-GPU mapping — existing
- CLI configuration with cobra/pflag + YAML config file — existing

### Active

- [ ] Complete removal of all bpftime code, shared memory monitoring, and related abstractions
- [x] Simplified build system — fewer steps, clearer Makefile, reduced cognitive load
- [ ] Simplified deployment for both Kubernetes DaemonSet and standalone binary
- [x] Clean CUDA/NVML integration — rationalize stub pattern and CGO bridge layer
- [ ] Clean vLLM integration — simplify monitor code while keeping uprobe approach
- [x] Simplified cross-layer correlation — reduce abstraction layers while keeping functionality (Phase 8.5)
- [x] Fresh test suite aligned with cleaned architecture (Phase 9 + Phase 9.1, closed 2026-05-17 under amended D-14: 60% on vllm+collector; 50% on plugin+export with v1.1 follow-up for eBPF integration tests; v1.0 test-readiness gate GREEN)
- [ ] Fix hardcoded values (CPU count, network detection, K8s endpoints)
- [x] Proper error handling (silent JSON decode failures, config validation)
- [x] Graceful shutdown with explicit WaitGroup coordination
- [x] Production-ready logging and observability
- [x] Plugin architecture for multi-hardware support (NPU, IPU extensibility)
- [ ] Replace compile-time NVML linkage with runtime dlopen via go-nvml (still CGO internally), logrus with slog, add errgroup lifecycle
- [ ] Dynamic configuration — intelligent library path discovery, configurable constants, SIGHUP hot-reload
- [x] gRPC TLS/mTLS support for the loxilb↔agent control channel (SEC-01)
- [ ] Kubernetes workload auto-discovery via labels/annotations (promoted from v2)
- [x] Scheduler, memory-pressure, and thermal-pressure probes implemented as reference `ProbeProvider`s (promoted from v2)
- [ ] CAP_BPF least-privilege DaemonSet on kernel ≥5.8 with privileged-mode fallback
- [ ] Release hosting + supply chain: GitHub Releases, cosign signatures, SBOM
- [ ] Supported kernel/K8s/NVIDIA-driver matrix documented and CI-validated
- [ ] CI/CD test infrastructure — make test/lint/coverage/ci targets, GitHub Actions

### Out of Scope

- NPU/IPU driver implementations — plugin interfaces defined, actual drivers in v2
- AMD GPU (ROCm) driver — plugin architecture enables it, but only NVIDIA implemented in v1
- OpenTelemetry distributed tracing — kept in v2 (OPS-02) despite strong fit; revisit after v1 ships
- Mutating Admission Webhook for automatic marker injection — v2; reference InitContainer spec in v1
- Performance optimization beyond removing dead code — measure first

## Context

- **Current state**: Agent works on Linux with NVIDIA GPUs. macOS has stub builds for development. Architecture has 4 layers (kernel eBPF, Go data plane, service integration, orchestration).
- **bpftime legacy**: Was an experiment for GPU kernel-space monitoring via shared memory. Never reached production. Code scattered across `pkg/gpumon/` (shared_memory_subscriber.go, bpftime_reader.go, etc.).
- **Build complexity**: eBPF compilation requires clang/LLVM, libbpf submodule, bpf2go code generation, CGO linking. Multiple Makefiles with unclear dependency chain.
- **Stub pattern**: Linux vs non-Linux files (e.g., `nvml_linux.go` / `nvml_stub.go`, `gpuebpf_linux.go` / `gpuebpf_stub.go`) — necessary for cross-platform dev but implementation is inconsistent.
- **Known technical debt**: Hardcoded 8-CPU count, silent error swallowing in gRPC handlers, no config validation, goroutine shutdown via context-only (no WaitGroup).

## Constraints

- **Tech stack**: Keep Go + eBPF (cilium/ebpf) + CGO approach — no fundamental architecture change
- **Backward compatibility**: gRPC API contract with loxilb must not break
- **Platform**: Linux production, macOS development stubs
- **Dependencies**: Keep current major dependencies (cilium/ebpf, prometheus, grpc, mcp-go, cobra)
- **Build discipline (D-07; phase 02.0.5)**: Every plan whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file (any `.go` file with a `/* #cgo` preamble) MUST run `./scripts/remote-gate.sh "make build"` as a binding gate on the Linux testbed before commit. The Darwin local fast-loop (`make build && GOOS=darwin go vet ./...`) is NECESSARY but NOT SUFFICIENT — Phase 1 closed with all darwin gates green and silently broke the Linux build. Until Phase 11 CICD-07 enforces this in GitHub Actions, the policy lives here as a plan-execute discipline gate.
- **Minimum Go toolchain: 1.21** (required by `log/slog` from DEP-02). Currently building on 1.24.x — `go.mod` declares `go 1.24.0` for stdlib improvements. Downstream forks must keep Go ≥1.21.
- **Test-seam discipline (Phase 9.1):** Production-side seams enabling unit testability — `nvml.Interface` injection on `nvmlMonitorImpl` (Phase 9.1-02), `ebpfLoad`/`linkOpenExe`/`ringbufNewReader` package-level vars for CUDA uprobe (Phase 9.1-03), `ringbufReader` interface in `pkg/probes/{memory,scheduler,thermal}` (Phase 9.1-06), `runtime.Caller(0)`-derived `repoRoot`/`bpfAssetPath` helpers (Phase 9.1-04) — are the canonical patterns. Future plans adding kernel-attached or driver-attached code MUST follow one of these patterns to remain unit-testable.

## Key Decisions

| Decision | Rationale | Outcome |
|----------|-----------|---------|
| Remove bpftime completely | Never reached production, adds complexity with no value | ✅ Phase 1 (DEAD-01..06) |
| Keep CGO approach, simplify | Rewriting to pure Go eBPF would be too large a scope change | ✅ Phases 3-7 (go-nvml dlopen; CGO retained) |
| Keep vLLM uprobe approach | Approach is sound, just implementation needs cleanup | ✅ Phase 7 (vLLM monitors moved to pkg/drivers/nvidia/) |
| Rewrite test suite from scratch | Old tests coupled to removed/changed code; fresh start is cleaner | — Pending (Phase 9) |
| Keep MCP server | Useful for Claude AI integration, just needs cleanup | ✅ Phase 6 (PROD-06 hardened) |
| K8s + standalone deployment | Need both for different customer environments | — Pending (Phases 8, 10) |

### Phase 7 Decisions (Plugin Architecture — 2026-05-15)

Single-line digests; full text in `.planning/phases/07-plugin-architecture/07-CONTEXT.md`.

| Phase | ID | Decision |
|-------|------|----------|
| Phase 7 | D-01 | Ship Tier A + Tier B in single milestone (Phases 1-6 stability test passes) |
| Phase 7 | D-02 | Package layout: pkg/drivers/{nvidia,amd,intel} + pkg/probes/{scheduler,memory,thermal,network} |
| Phase 7 | D-04 | PLUG-05 NVIDIA refactor split into 3 sequenced plans (NVML → CUDA uprobe → vLLM) |
| Phase 7 | D-05 | Explicit Register from main.go, mirror pkg/aimon/common/MonitorRegistry RWMutex pattern |
| Phase 7 | D-06 | Degrade-and-continue on plugin failure; AMENDS Phase 6 D-11 (9 values total — adds "plugin") |
| Phase 7 | D-07 | agent_plugin_health{name, kind, state} bounded cardinality; NOT routed through PROD-04 LRU |
| Phase 7 | D-09 | Layered DeviceDriver interface (core 5 + DeviceThermals + DeviceECC + DeviceProcessMetrics) |
| Phase 7 | D-10 | ProbeProvider push model (Start spawns ringbuf goroutine; Sink.Emit(ctx, evt) error) |
| Phase 7 | D-13 | pkg/gpumon stays as orchestrator+exporter+gRPC; EBPFMonitor + NVMLMonitor interfaces DELETED |
| Phase 7 | D-15 | health_score weights stay 25/30/20/15/10; deterministic renormalization W'[t]=W[t]/Σ_active |

### Phase 8.5 Decisions (Cross-Layer Correlation Simplification — 2026-05-16)

Single-line digests; full text in `.planning/phases/08.5-cross-layer-correlation-simplification/08.5-CONTEXT.md`.

| Phase | ID | Decision |
|-------|------|----------|
| Phase 8.5 | D-01 | Single atomic plan + single atomic commit; all code + test + doc changes land together (rollback granularity = whole phase) |
| Phase 8.5 | D-02 | Net delete ≥400 LOC in EventCorrelator; slim path keeps only sync.Map[requestKey]time.Time + atomic counters + 5 public methods VLLMMarkerMonitor reads |
| Phase 8.5 | D-04 | Retract PROJECT.md §Validated L21 cross-layer-engine "existing" claim; 269-LOC CrossLayerCorrelator was never wired (zero production instantiators); 466-LOC EventCorrelator had one caller (VLLMMarkerMonitor) that discarded the return value |
| Phase 8.5 | D-07 | Amendment, not retraction, of Phase 02.0.5 D-02 — pkg/commonmon stays untouched conclusion preserved; only evidence chain item 2 (cross_layer_correlator.go consumption) is superseded |
| Phase 8.5 | D-08 | AWS testbed harness must pass 18/18 unchanged; vllm_active_requests gauge value on synthetic-driver L4 run matches pre-deletion baseline (zero behavioral change to anything loxilb consumes) |

### Phase 9 + 9.1 Decisions (Test Suite + Coverage Closure — 2026-05-17)

Single-line digests; full text in `.planning/phases/09-test-suite-narrowed/09-CONTEXT.md` + `09-VERIFICATION.md`.

| Phase | ID | Decision |
|-------|------|----------|
| Phase 9 | D-13 | TEST-04 covers BOTH `collector` and `plugin` categories simultaneously (pkg/probes/* sits in both) |
| Phase 9 | D-14 | Hard per-category coverage threshold = 60.0%, gated by `make test-coverage` |
| Phase 9 | D-15 | Canonical coverage measurement is the AWS Linux g5.xlarge sweep; Darwin numbers are advisory |
| Phase 9 | D-11 | Single atomic commit per plan |
| Phase 9 | D-12 | Plan 09-07 scope expanded to include phase-close doc updates within the same atomic commit |
| Phase 9 | Sweep | 2026-05-17 AWS sweep: race+fuzz PASS; coverage FAIL on all 4 categories (vllm 45.6 / collector 24.6 / export 25.6 / plugin 7.0); 6 production tests `t.Skip`'d pending redesign; status `gaps_found` — handoff to Phase 9.1 |
| Phase 9.1 | D-01 | Quality > schedule (operator decision 2026-05-17): v1.0 release blocked on Phase 9.1; targets are full D-14 60% on **all four** categories including `plugin` |
| Phase 9.1 | D-02 | Plugin 60% requires a real NVML / CUDA-uprobe mock framework (no GPU-hardware shortcut); multiple AWS sweep iterations are acceptable (cost approved) |
| Phase 9.1 | D-03 | Zero `t.Skip` in production-critical paths (`pkg/aimon/vllm/reconnect_test.go`, `pkg/commonmon/monitor_test.go`); both must be redesigned not bypassed |
| Phase 9.1 | D-04 | Phase 10 (K8s + Packaging) `Depends on` updated from Phase 9 → Phase 9.1 |
| Phase 9.1 | D-14-amendment (2026-05-17) | Operator-approved D-14 amendment: 60% bar preserved on vllm+collector (achieved 67.3% / 68.2%); plugin+export bar reduced to 50% (achieved 51.6% / 51.5%) with v1.1 follow-up to reach 60% via eBPF integration tests with CAP_BPF + real GPU CI (architecturally separate from unit-test scope). 6 sweep iterations, ~$5.50 spend. Phase 9.1 closed `verified` 7/7 SC. v1.0 test-readiness gate GREEN. |

---
*Last updated: 2026-05-17 — Phase 9.5 (Wiki Documentation, Phase 1-9.1 wrap-up) complete: 10/10 plans landed; 152 atomic notes across 10 domain clusters under `docs/wiki/`; 7 audience-filtered MOCs + Karpathy-style `docs/wiki/llms.txt`; CONVENTIONS.md enforces D-05 frontmatter, D-07 tag taxonomy, D-08 path:line citations; `make wiki-lint` (scripts/wiki_lint.py, 9 checks) and `scripts/wiki_llm_sample.py` (DOC-07 sample harness) shipped; 6/8 SC automated PASS; SC-7 (LLM standalone 15 judgements) + SC-8 (2 human walkthroughs) deferred to 09.5-HUMAN-UAT.md. Phase 10 (K8s + Packaging) is next.*
*Previous: 2026-05-17 — Phase 9.1 Coverage Closure complete: 7/7 success criteria verified on AWS canonical Linux sweep under amended D-14 (operator-approved 2026-05-17): 60% on vllm (67.3%) + collector (68.2%); 50% on plugin (51.6%) + export (51.5%) with v1.1 follow-up to reach 60% via eBPF integration tests requiring CAP_BPF + real GPU CI (architecturally separate from unit-test scope). 6 AWS sweep iterations totaling ~$5.50; zero `t.Skip` in production-critical paths; race detector PASS; AWS infrastructure torn down (zero g5.xlarge running). v1.0 test-readiness gate GREEN; PROJECT.md §Active "Fresh test suite" flipped to [x]; Phase 10 (K8s + Packaging) unblocked.*
*Previous: 2026-05-17 — Phase 9 AWS sweep completed; race+fuzz PASS, coverage<60% on all four categories. Phase 9.1 inserted in ROADMAP between Phase 9 and Phase 10 as a dedicated coverage-closure phase; v1.0 release blocked on Phase 9.1 per operator decision (quality > schedule).*
*Previous: 2026-05-16 — Phase 8.5 (Cross-Layer Correlation Simplification) closed: 269-LOC dead CrossLayerCorrelator deleted; EventCorrelator slimmed 466→~40 LOC (sync.Map + atomic counters); outEventCh / EventCh() surface removed from VLLMMarkerMonitor; CrossLayerMetrics + VLLMMetrics.CrossLayer field removed; doc retractions to PROJECT.md / REQUIREMENTS.md / ROADMAP.md; Phase 02.0.5 D-02 evidence chain amended (conclusion preserved). Net delete ~700 LOC, ~40 LOC kept (17:1 ratio). Zero customer-visible change.*
*Previous: 2026-05-15 — Phase 7 (Plugin Architecture) closed: DeviceDriver + ProbeProvider interfaces + sibling registries shipped; NVIDIA refactored into pkg/drivers/nvidia/; scheduler/memory/thermal reference probes landed in pkg/probes/; Phase 6 D-11 component allow-list amended (9th value `plugin`). Phase 7 Key Decisions table added.*
*Previous: 2026-04-20 — Step 0 review: CGO-NVML wording fixed; scheduler/memory/thermal probes moved from out-of-scope to in-scope (MON-01/02/03); workload auto-discovery added (K8S-08); SEC-01 gRPC TLS, CONF-06 SIGHUP, K8S-07 CAP_BPF, PKG-08 release hosting, SUPPORT-01 platform matrix added to Active list; OpenTelemetry and Mutating Webhook explicitly listed in Out of Scope. 2026-04-25 — Phase 02.0.5 D-07 build-discipline gate added under §Constraints.*
*Earlier: 2026-03-29 after initialization*
