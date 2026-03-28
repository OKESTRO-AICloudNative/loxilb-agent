# Project Research Summary

**Project:** loxilb-ebpf-agent Cleanup & Production Readiness
**Domain:** Go + eBPF GPU monitoring agent for LLM inference load balancing
**Researched:** 2026-03-29
**Confidence:** HIGH

## Executive Summary

This is a production-hardening milestone for an existing eBPF + Go agent that monitors GPU nodes and feeds real-time health data to the loxilb load balancer. The agent already runs and provides genuine capabilities not found in generic GPU monitors (DCGM, node-exporter): per-process GPU correlation via eBPF kprobes/uprobes, vLLM inference stage tracking, and a sub-second gRPC health API for routing decisions. The research consensus is clear — this milestone is about correctness, structural cleanliness, and operational reliability, not new features.

The recommended approach is a strict 6-phase cleanup ordered by build dependency: (1) remove dead bpftime code completely, (2) fix critical correctness bugs, (3) modernize the build and tech stack, (4) refactor the package structure toward a clean pipeline architecture, (5) harden operational reliability, and (6) rewrite the test suite. The key stack changes are replacing raw CGO NVML bindings with NVIDIA/go-nvml, migrating from logrus to log/slog, adding errgroup for lifecycle management, and unifying all eBPF program loading under bpf2go. These changes eliminate the two largest sources of build fragility: the bpftime CGO pipeline and the hand-written NVML C wrappers.

The dominant risk is incomplete bpftime removal — the dead subsystem has 36+ tentacles in core files beyond the 3 dedicated files. Removing files without auditing every reference leaves silent runtime failures. The second critical risk is the hardcoded CPU count bug (`collectors.go:98` hardcodes 8 CPUs): wrong per-CPU map aggregation produces wrong metrics, which produces wrong routing decisions — corrupting the entire value chain. These two issues must be resolved before any architectural refactoring begins.

## Key Findings

### Recommended Stack

The agent is already on a sound stack (Go 1.24, cilium/ebpf v0.20.0, grpc v1.78.0, Prometheus client v1.23.2) and most of it should not change. The refactoring targets three areas of technical debt: the bpftime-entangled CGO eBPF build pipeline, raw CGO NVML bindings that require compile-time headers, and the logrus logging library which is in maintenance mode.

The highest-leverage change is replacing the `libgpudp.a` CGO static library link with bpf2go code generation for all eBPF programs. The project already uses bpf2go for CUDA uprobes — extending it to vLLM monitors and common probes eliminates the 100+ line bpftime Makefile section and the libbpf submodule dependency. The second change — replacing raw NVML CGO with NVIDIA/go-nvml — eliminates the build-time `libnvidia-ml-dev` header dependency by using runtime `dlopen`, enabling builds on systems without NVML headers installed.

**Core technologies:**
- Go 1.24 + cilium/ebpf v0.20.0: keep as-is, both current and working
- bpf2go (extend to all eBPF programs): eliminates libgpudp.a CGO build, simplifies Makefile from 256 to ~50 lines
- NVIDIA/go-nvml v0.13.0-1: replace raw CGO NVML, runtime dlopen, no compile-time headers required
- log/slog (stdlib): replace logrus, 5x faster, zero external dependency, Go ecosystem standard
- errgroup (golang.org/x/sync): replace bare context cancellation with proper goroutine lifecycle management
- mark3labs/mcp-go v0.46.0: bump from v0.43.2, implements MCP spec 2025-11-25

**Remove:**
- libgpudp.a / CGO eBPF bridge: replaced by bpf2go
- Raw CGO NVML wrappers: replaced by go-nvml
- bpftime code (bpftime_reader.go, shared_memory_subscriber.go): dead code, never production
- sirupsen/logrus: replaced by log/slog

### Expected Features

The research distinguishes sharply between production-readiness gaps (things that must be fixed), differentiators (things that must be preserved), and anti-features (things that must not be added during this milestone).

**Must have (table stakes for production readiness):**
- Hardcoded CPU count fix using `ebpf.PossibleCPU()` — P0 correctness bug, wrong metrics = wrong routing
- Graceful shutdown with WaitGroup drain — replace `time.Sleep(2s)` in main.go:190
- Config validation at startup — fail fast on invalid fields, not runtime panics
- `/healthz` and `/readyz` HTTP endpoints — required for K8s DaemonSet liveness/readiness probes
- Silent error handling fixes — gRPC JSON decode errors swallowed in grpc.go:307,328
- Network detection without external DNS — replace `net.Dial("udp", "8.8.8.8:80")` with interface enumeration
- Configurable K8s service endpoints — remove hardcoded `loxilb.kube-system.svc.cluster.local:50051`
- Agent self-metrics — `agent_build_info`, `agent_errors_total`, `agent_uptime_seconds`
- Structured JSON logging option — enable log aggregation in production
- Complete bpftime removal — dead code removal to simplify all subsequent work

**Should have (differentiators to preserve and clean up):**
- eBPF per-process GPU tracking via kprobes/uprobes — core differentiator vs DCGM
- vLLM inference stage correlation — unique capability, no other open-source tool does this
- Cross-layer correlation engine (eBPF + NVML + K8s context)
- gRPC health API on :50051 — sub-second routing decisions for loxilb
- Health score calculation — composite scoring for routing recommendations
- MCP server on :8888 — AI-assisted GPU fleet diagnosis

**Defer (anti-features for this milestone):**
- Multi-vendor GPU support (AMD ROCm, Intel Level-Zero) — no current demand
- New monitoring probes (scheduler, memory, thermal) — Phase 2-5 stubs
- Performance optimization — benchmark on clean codebase first
- CI/CD pipeline — separate infrastructure milestone
- Auto-discovery of GPU workloads — explicit config is more reliable for v1
- Distributed tracing / OpenTelemetry — adds complexity without proportional value

### Architecture Approach

The current architecture has a sound 4-layer design (kernel eBPF, Go data plane, service integration, orchestration) but suffers from three structural problems: bpftime dead code interleaved with production code, a flat `pkg/gpumon/` package with 20+ mixed-concern files, and inconsistent stub patterns where constructor signatures differ between linux and !linux builds. The target architecture is a pipeline model with clear package boundaries, moving from a flat monolith toward `internal/ebpf/`, `internal/nvml/`, `internal/vllm/`, `internal/correlator/`, `internal/export/`, and `internal/config/`.

**Major components:**
1. `internal/ebpf/` — eBPF program loading via bpf2go, ring buffer readers, per-process GPU event push via typed Go channels
2. `internal/nvml/` — NVIDIA device metric polling via go-nvml, health score calculation, device-level pull pattern
3. `internal/vllm/` — uprobe-based vLLM marker monitoring, inference phase detection, per-request event push
4. `internal/correlator/` — receives from 3 typed channels, correlates by RequestID+PID, TTL-based cleanup, owns the cross-layer event aggregation
5. `internal/export/` — Prometheus registry (:9090), gRPC service (:50051), MCP server (:8888) — all read-only, pull-based
6. `internal/config/` — unified config struct, startup validation, all config types live here (not in stub files)
7. `cmd/agent/main.go` — lightweight orchestrator using errgroup, manages startup order and graceful shutdown
8. `pkg/types/` — shared data structures (GPUMetrics, HealthScore, ProcessMetrics), imported by all internal packages

**Key pattern:** Events always flow kernel → eBPF reader → typed buffered channel → correlator → export. NVML is polling (not event-driven). The correlator is the only writer to cross-layer metrics.

### Critical Pitfalls

1. **Incomplete bpftime tentacle removal** — The 3 dedicated bpftime files account for ~2,026 lines, but `gpuebpf_linux.go` alone has 36 references to SharedMemory/bpftime logic. Compiles succeed with stale references (they are often in string comparisons), causing silent runtime failures. Prevention: run `grep -rn "bpftime\|SharedMemory\|shared_memory\|bpftime-shm\|hybrid\|ENABLE_GPU_DEVICE"` to catalog every hit before deleting any file, then remove in order: Makefile first, core file references second, dedicated files last.

2. **Using runtime.NumCPU() for eBPF per-CPU maps** — `runtime.NumCPU()` returns logical CPUs including hyperthreads; eBPF per-CPU maps use `possible_cpus` from `/sys/devices/system/cpu/possible`. These numbers differ on containerized systems with CPU limits. Use `ebpf.PossibleCPU()` from cilium/ebpf, not `runtime.NumCPU()`.

3. **CGO bridge signature mismatch after cleanup** — Go's build cache does not always detect changes to `.a` libraries or C headers, causing stale object files to be linked with mismatched struct layouts. Result: data corruption (GPU temperature reading 4 billion degrees) or segfaults. Prevention: always `make clean && make build` after any C header change; add struct size assertions using `unsafe.Sizeof`.

4. **eBPF resource leak during shutdown refactoring** — cilium/ebpf closes map file descriptors when all Go references are garbage collected. If the eBPF Collection is closed before goroutines reading its maps have exited, maps vanish mid-read causing panics. Shutdown order must be: cancel context → wait for all reader goroutines → close eBPF Collection → close NVML. Add rapid start/stop stress test (100 iterations) to detect ordering bugs.

5. **gRPC API contract regression** — The project JSON-serializes internal types directly via JSONHandler in grpc.go. Any struct field rename changes the wire format and silently breaks loxilb integration. Prevention: capture golden test fixtures of current API responses BEFORE any refactoring begins. Mark `HealthScore`, `GPUMetrics`, `ProcessMetrics` with "do not change JSON tags without migration" comments.

## Implications for Roadmap

Based on research, the dependency graph is clear: each phase unblocks the next, and shortcuts cause cascading problems.

### Phase 1: Dead Code Removal (bpftime)
**Rationale:** bpftime contamination is present in 6+ core files beyond the 3 dedicated files. Every subsequent change must be made on a clean codebase. This phase has no functional dependencies — nothing depends on bpftime being present.
**Delivers:** Simplified codebase with single code path (kernel uprobe only), Makefile reduced from 256 lines to ~150 lines (removing bpftime library discovery), elimination of CGO complexity from bpftime static library linkage.
**Addresses:** bpftime removal (FEATURES.md P1), dead code elimination (FEATURES.md operational reliability)
**Avoids:** Incomplete tentacle removal (PITFALL 1) — requires full grep audit before any file deletion. Build tag breakage (PITFALL 3) — test both GOOS=linux and GOOS=darwin after every change.

### Phase 2: Critical Bug Fixes
**Rationale:** Correctness must precede architecture. The hardcoded CPU count produces wrong metrics which produce wrong routing decisions — this is a P0 correctness issue affecting the entire value chain. Fix bugs before restructuring code so the bugs don't get embedded deeper.
**Delivers:** Correct per-CPU map aggregation, fixed silent error handling in gRPC, fixed network detection for air-gapped environments, configurable K8s endpoints.
**Addresses:** Hardcoded CPU count (FEATURES.md P0), silent error swallowing (grpc.go:307,328), network detection (net.Dial DNS fallback)
**Avoids:** CPU count mismatch (PITFALL 10) — use `ebpf.PossibleCPU()` not `runtime.NumCPU()`. Silent network degradation (PITFALL 11).

### Phase 3: Build System and Stack Modernization
**Rationale:** Modernizing the build and dependencies (go-nvml, slog, errgroup) makes the architecture refactor in Phase 4 cleaner. Build changes are less risky when the codebase is already correct (Phase 2 complete). Unifying eBPF loading under bpf2go is the biggest simplification and removes the remaining CGO complexity (except NVML).
**Delivers:** Unified bpf2go build for all eBPF programs, NVIDIA/go-nvml replacing raw CGO NVML, logrus replaced with log/slog, errgroup added for lifecycle management, mcp-go bumped to v0.46.0.
**Uses:** bpf2go (cilium/ebpf), NVIDIA/go-nvml v0.13.0-1, log/slog (stdlib), golang.org/x/sync (errgroup)
**Avoids:** CGO cache staleness (PITFALL 2) — always `go build -a` after C changes, add struct size assertions. Makefile simplification breaking eBPF build chain (PITFALL 5) — remove bpftime sections only, leave eBPF sub-build intact until separately evaluated.

### Phase 4: Package Structure Refactoring
**Rationale:** The flat 20+ file `pkg/gpumon/` package must be split into purpose-specific internal packages. This must happen AFTER Phase 1 (clean codebase), Phase 2 (correct bugs in place), and Phase 3 (types stable after stack changes). This is the largest structural change and should be done in a single commit to avoid a broken intermediate state.
**Delivers:** `internal/ebpf/`, `internal/nvml/`, `internal/vllm/`, `internal/correlator/`, `internal/export/`, `internal/config/`, `pkg/types/`. Normalized build-tag stubs (identical constructor signatures). Mock implementations moved from `types.go` to `_test.go` files.
**Implements:** Pipeline architecture with typed buffered channels, interface-at-boundary pattern, single shared types package
**Avoids:** God Monitor Struct anti-pattern (ARCHITECTURE.md), config types scattered in stub files (ARCHITECTURE.md anti-pattern 4). gRPC API regression (PITFALL 6) — golden test fixtures must exist before this phase.

### Phase 5: Operational Hardening
**Rationale:** With clean structure in place, operational features (health endpoints, config validation, graceful shutdown, self-metrics) can be added without touching the now-stable internals.
**Delivers:** `/healthz` and `/readyz` HTTP endpoints, startup config validation with clear error messages, proper WaitGroup-based graceful shutdown replacing `time.Sleep(2s)`, `agent_build_info` / `agent_errors_total` / `agent_uptime_seconds` metrics, structured JSON logging option.
**Addresses:** All table-stakes production readiness features from FEATURES.md
**Avoids:** eBPF resource leak during shutdown (PITFALL 4) — enforce shutdown order: cancel context → drain reader goroutines → close eBPF Collection → close NVML.

### Phase 6: Test Suite
**Rationale:** Rewrite tests AFTER the architecture is stable. Writing tests against the old architecture creates tests coupled to code being removed. The new test suite should cover behavioral scenarios extracted from the old tests.
**Delivers:** Test suite aligned with cleaned architecture. Coverage of: per-CPU aggregation correctness, graceful shutdown (rapid start/stop stress test), API contract tests (golden fixtures), goroutine leak detection with goleak, gRPC regression tests.
**Addresses:** Test suite from scratch (PROJECT.md decision), goleak integration, testing/synctest for time-dependent tests
**Avoids:** Losing implicit behavioral coverage (PITFALL 7) — extract scenario list from old tests before deletion. Cross-layer correlator over-simplification (PITFALL 8) — load test to detect memory growth from broken cleanup paths.

### Phase Ordering Rationale

- Phase 1 before all others: bpftime contamination makes every other change harder and creates false impressions of complexity
- Phase 2 before architecture: correctness bugs must be fixed on the existing structure to avoid embedding them deeper
- Phase 3 before Phase 4: stack changes (types stabilized, logging changed) must complete before the big package restructure to avoid doing structural work twice
- Phase 4 as a single commit: package restructuring creates a build-broken intermediate state; it must be atomic
- Phase 5 after Phase 4: operational features touch the now-stable internal package surfaces
- Phase 6 last: tests must be written against final architecture, not against code being restructured

### Research Flags

Phases likely needing deeper research during planning:
- **Phase 3 (bpf2go migration):** Migrating vLLM monitor and common probe eBPF programs from CGO static library to bpf2go requires verifying each program's CO-RE compatibility and map type support. Needs per-program validation.
- **Phase 4 (correlator simplification):** The dual correlator structure (EventCorrelator + CrossLayerCorrelator) needs mapping before simplification. Hot path vs. cold path separation must be preserved. Document data flow first.

Phases with standard patterns (can skip deep research):
- **Phase 1 (bpftime removal):** Standard dead code removal — grep audit + delete. Well-understood.
- **Phase 2 (bug fixes):** Specific, isolated bugs with known fixes. No research needed.
- **Phase 5 (operational hardening):** K8s health endpoints, Prometheus self-metrics, and graceful shutdown are well-documented Go patterns.
- **Phase 6 (test suite):** Standard Go testing patterns with testify + goleak + testing/synctest.

## Confidence Assessment

| Area | Confidence | Notes |
|------|------------|-------|
| Stack | HIGH | Based on direct codebase inspection of go.mod + official release verification for all recommended libraries |
| Features | HIGH | Based on codebase analysis of actual bugs + production observability agent industry patterns (DCGM, Datadog eBPF, netobserv) |
| Architecture | HIGH | Based on direct codebase analysis + verified patterns from cilium/ebpf, netobserv-ebpf-agent, Falco |
| Pitfalls | HIGH | Based on direct codebase grep results (36 bpftime references confirmed, CGO bridge files identified, hardcoded values confirmed in CONCERNS.md) |

**Overall confidence:** HIGH

### Gaps to Address

- **libbpf submodule removal:** Whether the `gpu-ebpf/libbpf/` submodule and `gpu-ebpf/common/common.mk` can be removed after full bpf2go migration is marked MEDIUM confidence. Needs per-program bpf2go compatibility verification during Phase 3 planning.
- **Correlator dual-engine necessity:** Whether `EventCorrelator` and `CrossLayerCorrelator` serve distinct purposes or are redundant is unclear from research alone. Requires reading both implementations during Phase 4 planning.
- **mcp-go v0.46.0 API compatibility:** The bump from v0.43.2 to v0.46.0 is 3 minor versions. The MCP protocol is moving fast. Needs a brief API diff review before implementation to confirm no breaking changes to existing MCP tool definitions.

## Sources

### Primary (HIGH confidence)
- Codebase analysis: `pkg/gpumon/gpuebpf_linux.go`, `Makefile`, `pkg/commonmon/collectors.go`, `pkg/gpumon/grpc.go` — direct inspection
- `.planning/codebase/CONCERNS.md` — priority matrix of known issues
- `.planning/PROJECT.md` — scope constraints and key decisions
- [cilium/ebpf GitHub](https://github.com/cilium/ebpf) — v0.20.0 confirmed, bpf2go patterns
- [NVIDIA/go-nvml GitHub](https://github.com/NVIDIA/go-nvml) — v0.13.0-1, dlopen approach, Apache-2.0
- [cilium/ebpf Object Lifecycle Documentation](https://ebpf-go.dev/concepts/object-lifecycle/) — resource cleanup requirements
- [Go 1.24 release notes](https://go.dev/doc/go1.24) — tool directives, testing/synctest
- [Go slog blog post](https://go.dev/blog/slog) — official recommendation for structured logging
- [netobserv-ebpf-agent architecture](https://github.com/netobserv/netobserv-ebpf-agent/blob/main/docs/architecture.md) — ETL pipeline pattern
- [NVIDIA DCGM Exporter](https://docs.nvidia.com/datacenter/cloud-native/gpu-telemetry/dcgm-exporter.html) — official NVIDIA GPU telemetry reference

### Secondary (MEDIUM confidence)
- [mark3labs/mcp-go releases](https://github.com/mark3labs/mcp-go/releases) — v0.46.0 latest, MCP spec 2025-11-25
- [Datadog: Hardening eBPF for Runtime Security](https://www.datadoghq.com/blog/engineering/ebpf-workload-protection-lessons/) — CGO and kernel struct pitfalls
- [Addressing CGO Pains](https://gaultier.github.io/blog/addressing_cgo_pains_one_at_a_time.html) — CGO build cache staleness
- [Go graceful shutdown patterns](https://victoriametrics.com/blog/go-graceful-shutdown/index.html)
- [Go project structure clean architecture](https://dasroot.net/posts/2026/01/go-project-structure-clean-architecture/) — internal/ vs pkg/ patterns

### Tertiary (LOW confidence)
- [eBPF Kubernetes observability 2026](https://devops.gheware.com/blog/posts/ebpf-kubernetes-observability-2026.html) — general eBPF observability trends
- [eBPF observability architecture](https://calmops.com/architecture/ebpf-observability-architecture-next-generation-monitoring/) — general patterns

---
*Research completed: 2026-03-29*
*Ready for roadmap: yes*
