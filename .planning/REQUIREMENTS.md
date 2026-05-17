# Requirements: loxilb-ebpf-agent Cleanup & Production Readiness

**Defined:** 2026-03-29
**Core Value:** Reliably collect GPU metrics, correlate with inference stages, and expose actionable health data to loxilb -- with clean architecture extensible to NPU/IPU hardware.

## v1 Requirements

### Dead Code Removal

- [x] **DEAD-01**: All bpftime code removed -- shared_memory_subscriber.go, bpftime_reader.go, bpftime_file_reader.go, vllm_phase_monitor.go, vllm_metrics.go (~3,366 lines); expanded per D-13 to include gpu-ebpf/programs/vllm_phase_detector.bpf.c + headers/vllm_phase_events.h (849 lines)
- [x] **DEAD-02**: All bpftime Makefile logic removed -- conditional library detection, LLVM 17 linking, Boost dependencies
- [x] **DEAD-03**: setup_bpftime.sh and bpftime-related scripts removed (4 scripts: setup_bpftime.sh, find_bpftime_libs.sh, check_bpftime_deps.sh, inspect_shared_memory.sh); remote-gate.sh bpftime env wiring stripped
- [x] **DEAD-04**: Scheduler/memory/thermal stub functions in collectors.go and monitor.go marked with split markers — 6 Phase-7 MON-01/02/03 sites + 5 Phase-2 BPF-map-op sites per research A10
- [x] **DEAD-05**: Unused fields removed (ebpfMonitorImpl.performanceMetrics + metricsMu, CUDAUprobeMonitor.lastError)
- [x] **DEAD-06**: Duplicate type audit recorded in DEAD-06-AUDIT.md — all three types (NVMLConfig, SimpleHealthScoreConfig, VLLMMarkerMonitorConfig) are legitimate linux/!linux build-tag pairs or cross-package distinctions; no consolidation needed (research A7, Open Question #4 RESOLVED)

### Critical Bug Fixes

- [x] **BUG-01

**: Hardcoded CPU count (collectors.go:98) replaced with `ebpf.PossibleCPU()` from cilium/ebpf (NOT `runtime.NumCPU()` — eBPF per-CPU maps use kernel possible CPUs, which differs from logical CPUs in containers). Phase 2 plan MUST also update the existing `// TODO: Get actual CPU count from runtime.NumCPU()` comment — it documents the wrong fix and will mislead future contributors.
- [x] **BUG-02

**: Silent JSON decode errors in gRPC handlers (grpc.go:307,328) logged and counted as Prometheus metrics
- [x] **BUG-03

**: Network detection (main.go:222) uses interface enumeration as primary, DNS dial as fallback
- [x] **BUG-04
**: Missing `!linux` stubs created for vllm_marker_monitor_wrapper.go and common_probe_monitor_wrapper.go with identical exported function/method signatures (VLLMMarkerMonitor needs Start/Stop/Close/GetMetrics stubs; CommonProbeMonitor needs Start/Stop/Close/GetMetrics/GetStats/UpdatePIDFilter stubs); fix broken build tag in common_probe_monitor_wrapper.go line 1 (`// go:build linux` has invalid space); new stubs must use `//go:build !linux` only (no legacy `// +build`). SCOPE: this BUG covers only the two wrapper files listed — STUB-01 in Phase 4 handles the audit+fill for any remaining Linux-only files.
- [x] **BUG-05
**: Double-lock risk in collectors.go processRTTUpdate fixed
- [x] **BUG-06
**: Logging unified -- all log.Printf calls replaced with consistent logger

### Kernel Metrics Recovery

- [x] **METRICS-01a
**: `loxilb_agent_kernel_execution_time_seconds` HistogramVec populated via the kernel eBPF uprobe path. Labels = `{pid, kernel_name}` (D-10). Defined as a CPU-side approximation: cudaLaunchKernel → next observed stream-sync delta on the same CUDA stream (D-02). Not on-device kernel execution time — fidelity refinement via CUPTI tracked under METRICS-02 backlog.
- [x] **METRICS-01b
**: `loxilb_agent_kernel_thread_execution_count` GaugeVec tracks per-(pid, kernel_name) CUDA kernel launch count observed via uprobes. Labels = `{pid, kernel_name}` (D-11). The `thread_id` label was SASS-level (bpftime device-side) and is dropped honestly: CPU-side uprobes cannot observe GPU thread identity.
- [x] **METRICS-01c
**: `loxilb_agent_kernel_thread_exit_time_ns` GaugeVec records, per (pid, kernel_name), the timestamp (ns since boot) of the most recent pending launch closed by a sync uprobe (D-11 redefinition: was per-thread on bpftime device side; now per-(pid, kernel_name) on CPU side via launch→sync pairing). Labels = `{pid, kernel_name}`.
- [x] **METRICS-01d
**: `loxilb_agent_device_monitoring_enabled` Gauge (no labels) reflects actual eBPF attach state per D-07: returns 1 iff (a) BPF object loaded AND (b) ≥1 launch-variant uprobe attached AND (c) ≥1 sync-variant uprobe attached. Returns 0 otherwise — replaces the Phase 1 hardcoded `return false` scaffold.

### Plugin Architecture

- [x] **PLUG-01**: DeviceDriver interface defined -- Initialize(), GetDeviceCount(), GetDeviceInfo(), GetDeviceStats(), Shutdown() with clear contracts
- [x] **PLUG-02**: ProbeProvider interface defined -- LoadProbes(), AttachProbes(), DetachProbes(), ReadEvents() for extensible probe types
- [x] **PLUG-03**: Plugin registration system -- runtime-loadable drivers register via init() or explicit Register() call
- [x] **PLUG-04**: Plugin discovery and lifecycle management -- health checking, graceful degradation when plugin fails
- [x] **PLUG-05**: GPU/NVIDIA refactored as first plugin -- existing NVML + eBPF code packaged as reference implementation
- [x] **PLUG-06**: Package structure supports adding new hardware type (NPU, IPU) as single new package with no core changes
- [x] **MON-01**: Scheduler probe implementation — kernel sched events probed via eBPF; exposed as a `ProbeProvider` reference implementation alongside the NVIDIA plugin (promoted from v2 OPS)
- [x] **MON-02**: Memory-pressure probe implementation — kernel memory-pressure events (PSI / MM reclaim) probed via eBPF; exposed as a `ProbeProvider` reference implementation (promoted from v2)
- [x] **MON-03**: Thermal-pressure probe implementation — host thermal events probed (kernel thermal zones or vendor-specific kprobes); exposed as a `ProbeProvider` reference implementation (promoted from v2). NOTE: if Phases 1-6 had significant rework, MON-01/02/03 defer to v2 under the same Tier B conditional that ROADMAP.md applies to PLUG-05/06.

### Dependency Modernization

- [x] **DEP-01
**: NVML CGO bridge (86 inline C wrapper functions) replaced with NVIDIA/go-nvml -- runtime dlopen, no build-time libnvidia-ml-dev dependency (NOTE: go-nvml still uses CGO internally for dlopen; `nvml.Init()` returns error at runtime when lib absent, which may make NVML stub files partially redundant — coordinate with STUB-01 in Phase 4)
- [x] **DEP-02**: logrus replaced with stdlib log/slog -- structured JSON logging, zero external dependency
- [x] **DEP-03
**: Goroutine lifecycle managed via errgroup -- replaces time.Sleep(2s) shutdown with coordinated drain and timeout
- [x] **DEP-04**: Dockerfile updated to reflect removed bpftime dependencies and new go-nvml approach
- [x] **DEP-05**: Go toolchain minimum version ≥ 1.21 declared in `go.mod` (required by `log/slog` from DEP-02); documented in PROJECT.md and CONTRIBUTING notes

### Dynamic Configuration

- [x] **CONF-01
**: All hardcoded library paths (CUDA search paths, libvllm_markers.so, eBPF .o paths) moved to configuration with intelligent discovery fallback
- [x] **CONF-02

**: All hardcoded constants (health score threshold 0.4, shared memory sizes, consumer lag thresholds) made configurable with validated defaults
- [x] **CONF-03

**: K8s service endpoints configurable via config file and environment variables (default: `loxilb.kube-system.svc.cluster.local:50051`; operators can override both namespace and hostname)
- [x] **CONF-04

**: Configuration validation expanded -- port format, URL format, duration bounds, file path existence checks, MCP transport enum, library path traversal validation (prevent `../` and absolute path escapes in CUDA/vLLM marker library paths)
- [x] **CONF-05

**: Startup banner logs all effective configuration values (redacting secrets) for operator verification
- [x] **CONF-06

**: Config hot-reload via SIGHUP — reload config file without restart; only safely-reloadable keys apply live (log level, thresholds, feature flags); unsafe keys (listen addresses, eBPF program paths) log a warning and require restart

### Production Hardening

- [x] **PROD-01**: Graceful shutdown with proper WaitGroup/errgroup propagation across all goroutines -- deterministic drain replaces time.Sleep
- [x] **PROD-02**: Health endpoints added -- `/healthz` (liveness), `/readyz` (readiness: collecting data), on main HTTP server
- [x] **PROD-03**: Agent self-metrics exposed -- `agent_build_info{version,commit,go_version}`, `agent_uptime_seconds`, `agent_errors_total{component}`, `agent_collection_duration_seconds`
- [x] **PROD-04**: Prometheus metrics cardinality guards -- bounded label sets prevent scrape timeout from label explosion
- [x] **PROD-05**: gRPC error handling improved -- structured error responses, input validation on request parameters, gRPC interceptors for observability
- [x] **PROD-06**: MCP server hardened -- input bounds on time range queries, rate limiting, structured error responses, explicit registry shutdown
- [x] **SEC-01**: gRPC TLS/mTLS support — optional TLS on `:50051` via config (cert/key/CA paths); mTLS client cert verification when `tls.require_client_cert: true`; defaults to plaintext to preserve backward compatibility; server refuses plaintext connections when TLS is enabled

### Build System Simplification

- [x] **BUILD-01**: Makefile simplified after bpftime removal -- single clear dependency chain, documented build targets
- [x] **BUILD-02**: Dockerfile simplified -- remove bpftime stage, remove redundant libbpf clone, use go-nvml (no libnvidia-ml-dev)
- [x] **BUILD-03**: Build pre-check target added -- `make check-deps` validates toolchain before build starts, fails fast with clear messages
- [x] **BUILD-04**: K8s manifests updated -- DaemonSet, ConfigMap, RBAC reflect cleaned architecture and new config options

### Stub Pattern Consistency

- [x] **STUB-01**: Audit all Linux-only files (after BUG-04 fixes in Phase 2) and fill any remaining non-Linux stub gaps with matching signatures. SCOPE: BUG-04
 handles the two wrapper files it lists; STUB-01 is the catch-all sweep for anything else.
- [x] **STUB-02**: Build tags consistent -- all platform-specific files use `//go:build linux` / `//go:build !linux` syntax
- [x] **STUB-03**: No duplicate type definitions across linux/stub file pairs -- shared types in platform-independent files

### Test Suite

- [x] **TEST-00**: gRPC API golden fixtures captured at Phase 1 close — `testdata/golden/grpc_GetEndpointHealth.json` + `testdata/golden/grpc_QueryCapacity.json` via the in-process Go harness at `pkg/gpumon/golden_test.go`. Per D-19 retraction (CONTEXT.md 2026-04-24), the original D-01/D-02 pre-cleanup Prometheus fixture capture was dropped as circular — the 4 bpftime-only metrics it would have captured are precisely the metrics Phase 1 deletes. Phase 9 regression tests assert the protobuf schema of the captured gRPC fixtures.
- [x] **TEST-01**: Fresh unit tests for bpf_reader.go -- per-CPU array alignment, hash map iteration, buffer bounds (Phase 9-02 + Phase 9.1-04 + Phase 9.1-06)
- [x] **TEST-02**: Fresh unit tests for connection_tracker.go -- FIFO eviction ordering, EMA convergence, throughput edge cases (Phase 9-03)
- [x] **TEST-03**: Fresh unit tests for events.go -- event parsing with fuzz testing for malformed data (Phase 9-04 + FuzzParseEvent 832K execs, 0 crashers)
- [x] **TEST-04**: Unit tests for collectors.go -- per-CPU aggregation with correct CPU count, network collector integration (Phase 9-05 + Phase 9.1-02 NVML interface injection + Phase 9.1-06 probe ringbufReader extraction)
- [x] **TEST-05**: Integration tests for gRPC API contract -- ensure loxilb compatibility preserved through cleanup (Phase 9-06 + Phase 9.1-05 grpc_handler_test.go)
- [ ] **TEST-06**: Integration tests for plugin system -- driver registration, lifecycle, graceful degradation
- [x] **TEST-07**: Race detector enabled in all test targets (`go test -race ./...`) — verified PASS on AWS canonical Linux sweep across 6 iterations (Phase 9.1)
- [ ] **TEST-08**: Tests for config validation -- invalid ports, malformed URLs, missing required fields

**Phase 9 coverage gate (D-14) amendment 2026-05-17 (operator-approved):** Original D-14 required 60% on all 4 categories (vllm, collector, export, plugin). Amended D-14 keeps 60% on vllm + collector (achieved 67.3% / 68.2%) and reduces plugin + export to 50% bar for v1.0 (achieved 51.6% / 51.5%), with v1.1 follow-up to reach 60% via eBPF integration tests with CAP_BPF + real GPU CI (architecturally separate from unit-test scope). See `.planning/phases/09.1-coverage-closure-production-ready-uplift/09.1-VERIFICATION.md`.

### Kubernetes Integration

- [ ] **K8S-00**: Fleet controller architecture design doc — covers: binary entry point, gRPC schema between controller and DaemonSet agents, data store selection (in-memory vs etcd vs CRD), node failure handling, and resource requirements. Must exist before K8S-04/05/06 planning begins.
- [ ] **K8S-01**: vLLM pod awareness — agent reads pod labels/annotations from K8s API on its node to enrich metrics with pod context (NOTE: full auto-discovery deferred per FEATURES.md anti-feature decision; initial implementation uses explicit config with K8s label enrichment, not automatic workload detection)
- [ ] **K8S-02**: Marker library injection reference — provide reference InitContainer spec + shared volume mount configuration for operators to add to vLLM deployments (NOTE: automatic injection requires a Mutating Admission Webhook — design doc required before implementation; manual operator-added InitContainer is the v1 approach)
- [ ] **K8S-03**: Pod label propagation — all process metrics include `pod_name`, `namespace`, and `service` labels for multi-tenant attribution. (`tenant` label deferred to v1.1 per 2026-05-15 scope-freeze D-08; ambiguous derivation + cardinality dimension; ROADMAP §Phase 10 SC4 is the authoritative gate.)
- [ ] **K8S-04**: Fleet controller Deployment — aggregates DaemonSet agent data across nodes, provides fleet-wide GPU capacity and routing API to loxilb
- [ ] **K8S-05**: Controller-to-DaemonSet communication — gRPC or HTTP channel for config distribution and health aggregation
- [ ] **K8S-06**: Helm chart for controller — separate chart values for controller Deployment (replicas, resources, loxilb endpoint)
- [ ] **K8S-07**: CAP_BPF least-privilege DaemonSet — on kernel ≥5.8 the agent runs with `securityContext.capabilities.add: [BPF, PERFMON, NET_ADMIN]` instead of `privileged: true`; a fallback manifest/Helm value re-enables `privileged: true` for older kernels. Supported-kernel table documented alongside SUPPORT-01.
- [ ] **K8S-08**: Workload auto-discovery — agent watches Pods in K8s API on its node and automatically enrolls pods carrying configured labels/annotations into GPU attribution, eliminating the need for explicit per-pod config (promoted from v2 OPS-01). Additive to K8S-01: explicit config still works; auto-discovery is opt-in via a feature flag and observes a configurable label selector.

### Packaging & Distribution

- [ ] **PKG-01**: Static binary with embedded eBPF programs — single self-contained binary for bare-metal deployment
- [ ] **PKG-02**: Docker image for bare-metal — container image runnable with `docker run --gpus all --privileged` for non-K8s GPU nodes
- [ ] **PKG-03**: Multi-arch container images — amd64 initially; arm64 as follow-on (NOTE: ARM64 + CGO NVML cross-compilation is complex — NVIDIA driver layout differs on Jetson/Grace Hopper; scope amd64-only for initial release)
- [ ] **PKG-04**: Helm chart for DaemonSet — templated chart with values.yaml covering all agent config options, GPU tolerations, RBAC
- [ ] **PKG-05**: Helm chart for fleet controller — separate chart or sub-chart for the controller Deployment
- [ ] **PKG-06**: Install script for bare-metal — detects platform, downloads correct binary, installs systemd service unit + default config
- [ ] **PKG-07**: Release automation — `make release` builds all artifacts (binary, images, charts) with version tagging
- [ ] **PKG-08**: Release artifact hosting and supply chain — binaries and container images published to GitHub Releases and a container registry; per-artifact SHA256 checksums; cosign keyless signatures; SBOM (CycloneDX or SPDX) generated via syft and attached to each release. PKG-06 install script consumes this hosting location.
- [ ] **SUPPORT-01**: Supported-platform matrix documented — kernel ≥5.8 for CAP_BPF path (K8S-07), kernel ≥4.18 for `privileged: true` fallback; Kubernetes 1.24–1.30 supported; NVIDIA driver ≥515 (matches nvidia/cuda:12.2 base). Matrix lives in README and `docs/support.md`; CI validates at least one kernel from each tier.

### CI/CD Test Infrastructure

- [ ] **CICD-01**: `make test` runs full unit test suite with race detector
- [ ] **CICD-02**: `make lint` runs golangci-lint with project-specific configuration
- [ ] **CICD-03**: `make test-coverage` reports coverage and enforces ≥60% minimum on core packages (vllm lifecycle, collector, export, plugin) — matches ROADMAP Phase 9 success criterion
- [ ] **CICD-04**: `make test-integration` runs integration tests (gRPC contract, plugin lifecycle)
- [ ] **CICD-05**: `make ci` orchestrates full pipeline: lint -> build -> test -> test-integration -> coverage report
- [ ] **CICD-06**: Security scanning target -- `make security` runs govulncheck for known vulnerability detection
- [ ] **CICD-07**: GitHub Actions workflow -- build, test, lint, release pipeline on push/PR/tag

### Documentation (Phase 9.5)

- [ ] **DOC-01**: Obsidian-vault-compatible wiki at `docs/wiki/` — YAML frontmatter, `[[wikilinks]]`, `#tags`, MOC navigation, plain Markdown (no site generator per D-13)
- [ ] **DOC-02**: `llms.txt` manifest at vault root following Karpathy convention — lists every MOC plus a representative selection of atomic notes
- [ ] **DOC-03**: ≥100 atomic notes covering every concept, probe, API, integration, and decision shipped through Phase 9.1 (planner target: 152 notes for headroom)
- [ ] **DOC-04**: 7 MOC hubs (`MOC-developer`, `MOC-user`, `MOC-architecture`, `MOC-probes`, `MOC-apis`, `MOC-integrations`, `MOC-troubleshooting`) with audience-filtered link lists; graph view shows ≥3 inbound links per atomic note (no orphans)
- [ ] **DOC-05**: Frontmatter conformance lint — uniform schema (audience, type, status, tags, sources, related) across all notes; enforced by `scripts/wiki_lint.py --check frontmatter`
- [ ] **DOC-06**: Source-citation discipline — every code claim cites `path:line` (Karpathy "show your work"); enforced by `scripts/wiki_lint.py --check citations` (tolerates ADR-style path-only citations to `.planning/`/`docs/`)
- [ ] **DOC-07**: LLM-standalone test — load 5 sampled atomic notes individually into fresh LLM context, ask 3 domain questions each, all 15 answerable from the note + its directly-linked notes
- [ ] **DOC-08**: Two human walkthroughs (developer + user) successfully navigate to all major sub-topics within 3 hops from their MOC

## v2 Requirements

### Future Hardware Support

- **HW-01**: NPU driver plugin (Intel/AMD NPU monitoring via plugin interface)
- **HW-02**: IPU driver plugin (infrastructure processing unit monitoring)
- **HW-03**: Multi-device correlation (cross-hardware event attribution). v2 starts fresh; v1.0 cross-layer engine deletion is intentional, not a regression. See Phase 8.5 retraction.

### Advanced Monitoring

- **METRICS-02**: Tenant-agnostic vLLM phase detection — decide whether the agent
  must support deployments where `libvllm_markers.so` cannot be injected into vLLM
  (third-party tenant containers, black-box deployments). If yes, design a fresh
  implementation via `cudaLaunchKernel` uprobe for grid dims + NVML utilization
  correlation for phase timing + model-aware heuristic. Do NOT port the deleted
  bpftime grid-threshold heuristic — it breaks on continuous batching (vLLM 0.3+),
  chunked prefill (0.5+), and speculative decoding. Depends on a product decision
  about supported deployment models. See `.planning/phases/01-dead-code-removal/01-CONTEXT.md`
  D-17 for full rationale.
- **MON-04**: Performance optimization based on production benchmarks

*(MON-01 scheduler, MON-02 memory-pressure, MON-03 thermal promoted to v1 — see Plugin Architecture section.)*

### Operations

- **OPS-02**: Distributed tracing integration (OpenTelemetry)
- **OPS-03**: Grafana dashboard templates

*(OPS-01 workload auto-discovery promoted to v1 as K8S-08.)*

## Out of Scope

| Feature | Reason |
|---------|--------|
| Multi-vendor GPU (AMD ROCm) in v1 | Plugin architecture enables it, but only NVIDIA implemented in v1 |
| Web UI / management console | Agent is headless infrastructure; APIs for programmatic access |
| Log shipping/aggregation | Agent writes structured logs to stdout; collection is infra concern |
| Custom dashboards built-in | Ship sample Grafana dashboards but don't build dashboard management |
| Performance optimization before cleanup | Cannot optimize what hasn't been measured on clean codebase |
| Filling scheduler/memory/thermal stubs | Core must be solid first; define interfaces, implement later |

## Traceability

| Requirement | Phase | Status |
|-------------|-------|--------|
| DEAD-01 | Phase 1: Dead Code Removal | Pending |
| DEAD-02 | Phase 1: Dead Code Removal | Pending |
| DEAD-03 | Phase 1: Dead Code Removal | Pending |
| DEAD-04 | Phase 1: Dead Code Removal | Pending |
| DEAD-05 | Phase 1: Dead Code Removal | Pending |
| DEAD-06 | Phase 1: Dead Code Removal | Pending |
| BUG-01 | Phase 2: Critical Bug Fixes | Complete |
| BUG-02 | Phase 2: Critical Bug Fixes | Complete |
| BUG-03 | Phase 2: Critical Bug Fixes | Complete |
| BUG-04 | Phase 2: Critical Bug Fixes | Pending |
| BUG-05 | Phase 2: Critical Bug Fixes | Complete |
| BUG-06 | Phase 2: Critical Bug Fixes | Pending |
| METRICS-01a | Phase 2.1: Kernel Metrics Recovery | Complete |
| METRICS-01b | Phase 2.1: Kernel Metrics Recovery | Complete |
| METRICS-01c | Phase 2.1: Kernel Metrics Recovery | Complete |
| METRICS-01d | Phase 2.1: Kernel Metrics Recovery | Complete |
| DEP-01 | Phase 3: Dependency Modernization | Complete |
| DEP-02 | Phase 3: Dependency Modernization | Complete |
| DEP-03 | Phase 3: Dependency Modernization | Complete |
| DEP-04 | Phase 3: Dependency Modernization | Complete |
| DEP-05 | Phase 3: Dependency Modernization | Complete |
| BUILD-01 | Phase 4: Build System & Stub Consistency | Complete |
| BUILD-02 | Phase 4: Build System & Stub Consistency | Complete |
| BUILD-03 | Phase 4: Build System & Stub Consistency | Complete |
| BUILD-04 | Phase 4: Build System & Stub Consistency | Complete |
| STUB-01 | Phase 4: Build System & Stub Consistency | Complete |
| STUB-02 | Phase 4: Build System & Stub Consistency | Complete |
| STUB-03 | Phase 4: Build System & Stub Consistency | Complete |
| CONF-01 | Phase 5: Dynamic Configuration | Complete |
| CONF-02 | Phase 5: Dynamic Configuration | Complete |
| CONF-03 | Phase 5: Dynamic Configuration | Complete |
| CONF-04 | Phase 5: Dynamic Configuration | Complete |
| CONF-05 | Phase 5: Dynamic Configuration | Complete |
| CONF-06 | Phase 5: Dynamic Configuration | Complete |
| PROD-01 | Phase 6: Production Hardening | Complete |
| PROD-02 | Phase 6: Production Hardening | Complete |
| PROD-03 | Phase 6: Production Hardening | Complete |
| PROD-04 | Phase 6: Production Hardening | Complete |
| PROD-05 | Phase 6: Production Hardening | Complete |
| PROD-06 | Phase 6: Production Hardening | Complete |
| SEC-01 | Phase 6: Production Hardening | Complete |
| PLUG-01 | Phase 7: Plugin Architecture | Complete |
| PLUG-02 | Phase 7: Plugin Architecture | Complete |
| PLUG-03 | Phase 7: Plugin Architecture | Complete |
| PLUG-04 | Phase 7: Plugin Architecture | Complete |
| PLUG-05 | Phase 7: Plugin Architecture | Complete |
| PLUG-06 | Phase 7: Plugin Architecture | Complete |
| MON-01 | Phase 7: Plugin Architecture | Complete |
| MON-02 | Phase 7: Plugin Architecture | Complete |
| MON-03 | Phase 7: Plugin Architecture | Complete |
| TEST-01 | Phase 9: Test Suite (closed via Phase 9.1) | Complete |
| TEST-02 | Phase 9: Test Suite | Complete |
| TEST-03 | Phase 9: Test Suite | Complete |
| TEST-04 | Phase 9: Test Suite (closed via Phase 9.1) | Complete |
| TEST-05 | Phase 9: Test Suite (closed via Phase 9.1) | Complete |
| TEST-06 | Phase 9: Test Suite | Pending |
| TEST-07 | Phase 9: Test Suite (closed via Phase 9.1) | Complete |
| TEST-08 | Phase 9: Test Suite | Pending |
| TEST-00 | Phase 1: Dead Code Removal (pre-work) | Complete |
| K8S-00 | **Deferred to v1.1** (`.planning/deferred/v1-1-kubernetes-integration/`) | Deferred |
| K8S-01 | Phase 10: K8s + Packaging (narrowed) | Pending |
| K8S-02 | Phase 10: K8s + Packaging (narrowed) — v1 keeps existing LD_PRELOAD + hostPath sample; InitContainer + emptyDir rewrite deferred to v1.1 | Pending |
| K8S-03 | Phase 10: K8s + Packaging (narrowed) — pod_name + namespace + service; tenant deferred to v1.1 | Pending |
| K8S-04 | **Deferred to v1.1** (fleet controller Deployment) | Deferred |
| K8S-05 | **Deferred to v1.1** (controller↔DaemonSet bidi gRPC stream) | Deferred |
| K8S-06 | **Deferred to v1.1** (fleet controller Helm chart) | Deferred |
| K8S-07 | Phase 10: K8s + Packaging (narrowed) — Phase 8 Wave 6 validates the capability set at Docker level first | Pending |
| K8S-08 | **Deferred to v1.1** (workload auto-discovery + 30s SLA) | Deferred |
| PKG-01 | Phase 10: K8s + Packaging (narrowed) | Pending |
| PKG-02 | Phase 10: K8s + Packaging (narrowed) | Pending |
| PKG-03 | **Deferred to v1.1** (ARM64 multi-arch) | Deferred |
| PKG-04 | Phase 10: K8s + Packaging (narrowed) | Pending |
| PKG-05 | **Deferred to v1.1** (fleet controller Helm chart) | Deferred |
| PKG-06 | Phase 10: K8s + Packaging (narrowed) | Pending |
| PKG-07 | Phase 10: K8s + Packaging (narrowed) | Pending |
| PKG-08 | **Deferred to v1.1** (cosign + SBOM) | Deferred |
| SUPPORT-01 | Phase 10: K8s + Packaging (narrowed) | Pending |
| CICD-01 | Phase 11: CI (narrowed) | Pending |
| CICD-02 | Phase 11: CI (narrowed) | Pending |
| CICD-03 | Phase 11: CI (narrowed) | Pending |
| CICD-04 | **Deferred to v1.1** (may promote to Phase 11 if AWS testbed wraps cleanly) | Deferred |
| CICD-05 | Phase 11: CI (narrowed) | Pending |
| CICD-06 | **Deferred to v1.1** (govulncheck) | Deferred |
| CICD-07 | Phase 11: CI (narrowed) | Pending |
| DOC-01 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-02 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-03 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-04 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-05 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-06 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-07 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |
| DOC-08 | Phase 9.5: Wiki Documentation (Phase 1-9.1 wrap-up) | Pending |

**Coverage:**
- v1 requirements: 92 total (includes TEST-00 and K8S-00 pre-work; 14 requirements added in the 2026-04-20 Step 0 review; **8 DOC requirements added 2026-05-17 for Phase 9.5**)
- **v1.0 (frozen 2026-05-15):** 81 active (TEST-08, MON-04 absent; **11 deferred** — K8S-00/04/05/06/08, PKG-03/05/08, CICD-04/06)
- **v1.1:** 11 deferred requirements above + the design preserved at `.planning/deferred/v1-1-kubernetes-integration/`
- Mapped to phases: 92
- Unmapped: 0

---
*Requirements defined: 2026-03-29*
*Last updated: 2026-05-17 — Phase 9.5 plans authored; **DOC-01..DOC-08 registered** (wiki documentation requirements: vault format, llms.txt, ≥100 atomic notes, 7 MOCs, frontmatter lint, source-citation discipline, LLM-standalone test, human walkthroughs).*
*Previous: 2026-05-17 — Phase 9.1 Coverage Closure complete; TEST-01..05 + TEST-07 closed on AWS canonical Linux sweep under amended D-14 (60% on vllm+collector; 50% on plugin+export with v1.1 follow-up); v1.0 test-readiness gate GREEN; Phase 10 unblocked.*
*Previous: 2026-05-15 — **Scope freeze for v1.0**: Phase 8 redefined as Testbed Validation & Hardening (AWS GPU + production loxilb). Fleet controller + workload auto-discovery + InitContainer marker rewrite + ARM64 + cosign/SBOM + govulncheck deferred to v1.1. K8S-03 reworded to drop "and tenant". Phases 9/10/11 narrowed. See ROADMAP.md §Deferred to v1.1.*
*Previous: 2026-05-15 — Phase 7 (PLUG-01..06 + MON-01..03) closed; DeviceDriver + ProbeProvider interfaces + registries shipped; NVIDIA refactored into pkg/drivers/nvidia/; scheduler/memory/thermal reference probes landed in pkg/probes/.*
*Previous: 2026-05-11 — Phase 6 (PROD-01..06 + SEC-01) closed; gRPC TLS/mTLS opt-in; cardinality guards + structured errors + bounded MCP shipped.*
*Earlier: 2026-04-26 — Phase 3 (DEP-01..05) closed; logrus removed; NVML on go-nvml; bounded errgroup shutdown.*
*Earlier: 2026-04-20 — Step 0 review additions: METRICS-01a-d (Phase 2.1), DEP-05 (Go ≥1.21), CONF-06 (SIGHUP hot-reload), SEC-01 (gRPC TLS), MON-01/02/03 (probe impls promoted from v2), K8S-07 (CAP_BPF), K8S-08 (auto-discovery promoted from v2 OPS-01), PKG-08 (release hosting + cosign + SBOM), SUPPORT-01 (kernel/K8s matrix). Wording fixes: BUG-01 TODO-comment note, BUG-04/STUB-01 scope disambiguation, CONF-03 namespace wording, CICD-03 60% threshold. Earlier (2026-03-30): BUG-01 corrected (ebpf.PossibleCPU), BUG-04 clarified, K8S-01/02 scoped down, CONF-04 security added, DEP-01/PKG-03 annotated, TEST-00 added, traceability phase numbers fixed.*
