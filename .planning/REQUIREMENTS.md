# Requirements: loxilb-ebpf-agent Cleanup & Production Readiness

**Defined:** 2026-03-29
**Core Value:** Reliably collect GPU metrics, correlate with inference stages, and expose actionable health data to loxilb -- with clean architecture extensible to NPU/IPU hardware.

## v1 Requirements

### Dead Code Removal

- [ ] **DEAD-01**: All bpftime code removed -- shared_memory_subscriber.go, bpftime_reader.go, bpftime_file_reader.go, vllm_phase_monitor.go (~3,264 lines)
- [ ] **DEAD-02**: All bpftime Makefile logic removed -- conditional library detection, LLVM 17 linking, Boost dependencies
- [ ] **DEAD-03**: setup_bpftime.sh and bpftime-related scripts removed
- [ ] **DEAD-04**: Scheduler/memory/thermal stub functions in collectors.go and monitor.go either removed or clearly marked as unimplemented interfaces
- [ ] **DEAD-05**: Unused fields removed (ebpfMonitorImpl.performanceMetrics, CUDAUprobeMonitor.lastError)
- [ ] **DEAD-06**: Duplicate type definitions consolidated (NVMLConfig, SimpleHealthScoreConfig, VLLMMarkerMonitorConfig defined once each)

### Critical Bug Fixes

- [ ] **BUG-01**: Hardcoded CPU count (collectors.go:98) replaced with `ebpf.PossibleCPU()` from cilium/ebpf (NOT `runtime.NumCPU()` — eBPF per-CPU maps use kernel possible CPUs, which differs from logical CPUs in containers)
- [ ] **BUG-02**: Silent JSON decode errors in gRPC handlers (grpc.go:307,328) logged and counted as Prometheus metrics
- [ ] **BUG-03**: Network detection (main.go:222) uses interface enumeration as primary, DNS dial as fallback
- [ ] **BUG-04**: Missing `!linux` stubs created for vllm_marker_monitor_wrapper.go and common_probe_monitor_wrapper.go with identical exported function/method signatures (VLLMMarkerMonitor needs Start/Stop/Close/GetMetrics stubs; CommonProbeMonitor needs Start/Stop/Close/GetMetrics/GetStats/UpdatePIDFilter stubs); fix broken build tag in common_probe_monitor_wrapper.go line 1 (`// go:build linux` has invalid space); new stubs must use `//go:build !linux` only (no legacy `// +build`)
- [ ] **BUG-05**: Double-lock risk in collectors.go processRTTUpdate fixed
- [ ] **BUG-06**: Logging unified -- all log.Printf calls replaced with consistent logger

### Plugin Architecture

- [ ] **PLUG-01**: DeviceDriver interface defined -- Initialize(), GetDeviceCount(), GetDeviceInfo(), GetDeviceStats(), Shutdown() with clear contracts
- [ ] **PLUG-02**: ProbeProvider interface defined -- LoadProbes(), AttachProbes(), DetachProbes(), ReadEvents() for extensible probe types
- [ ] **PLUG-03**: Plugin registration system -- runtime-loadable drivers register via init() or explicit Register() call
- [ ] **PLUG-04**: Plugin discovery and lifecycle management -- health checking, graceful degradation when plugin fails
- [ ] **PLUG-05**: GPU/NVIDIA refactored as first plugin -- existing NVML + eBPF code packaged as reference implementation
- [ ] **PLUG-06**: Package structure supports adding new hardware type (NPU, IPU) as single new package with no core changes

### Dependency Modernization

- [ ] **DEP-01**: NVML CGO bridge (86 inline C wrapper functions) replaced with NVIDIA/go-nvml -- runtime dlopen, no build-time libnvidia-ml-dev dependency (NOTE: go-nvml still uses CGO internally for dlopen; `nvml.Init()` returns error at runtime when lib absent, which may make NVML stub files partially redundant — coordinate with STUB-01 in Phase 4)
- [ ] **DEP-02**: logrus replaced with stdlib log/slog -- structured JSON logging, zero external dependency
- [ ] **DEP-03**: Goroutine lifecycle managed via errgroup -- replaces time.Sleep(2s) shutdown with coordinated drain and timeout
- [ ] **DEP-04**: Dockerfile updated to reflect removed bpftime dependencies and new go-nvml approach

### Dynamic Configuration

- [ ] **CONF-01**: All hardcoded library paths (CUDA search paths, libvllm_markers.so, eBPF .o paths) moved to configuration with intelligent discovery fallback
- [ ] **CONF-02**: All hardcoded constants (health score threshold 0.4, shared memory sizes, consumer lag thresholds) made configurable with validated defaults
- [ ] **CONF-03**: K8s service endpoints (loxilb.kube-system.svc.cluster.local:50051) configurable via config file and environment variables
- [ ] **CONF-04**: Configuration validation expanded -- port format, URL format, duration bounds, file path existence checks, MCP transport enum, library path traversal validation (prevent `../` and absolute path escapes in CUDA/vLLM marker library paths)
- [ ] **CONF-05**: Startup banner logs all effective configuration values (redacting secrets) for operator verification

### Production Hardening

- [ ] **PROD-01**: Graceful shutdown with proper WaitGroup/errgroup propagation across all goroutines -- deterministic drain replaces time.Sleep
- [ ] **PROD-02**: Health endpoints added -- `/healthz` (liveness), `/readyz` (readiness: collecting data), on main HTTP server
- [ ] **PROD-03**: Agent self-metrics exposed -- `agent_build_info{version,commit,go_version}`, `agent_uptime_seconds`, `agent_errors_total{component}`, `agent_collection_duration_seconds`
- [ ] **PROD-04**: Prometheus metrics cardinality guards -- bounded label sets prevent scrape timeout from label explosion
- [ ] **PROD-05**: gRPC error handling improved -- structured error responses, input validation on request parameters, gRPC interceptors for observability
- [ ] **PROD-06**: MCP server hardened -- input bounds on time range queries, rate limiting, structured error responses, explicit registry shutdown

### Build System Simplification

- [ ] **BUILD-01**: Makefile simplified after bpftime removal -- single clear dependency chain, documented build targets
- [ ] **BUILD-02**: Dockerfile simplified -- remove bpftime stage, remove redundant libbpf clone, use go-nvml (no libnvidia-ml-dev)
- [ ] **BUILD-03**: Build pre-check target added -- `make check-deps` validates toolchain before build starts, fails fast with clear messages
- [ ] **BUILD-04**: K8s manifests updated -- DaemonSet, ConfigMap, RBAC reflect cleaned architecture and new config options

### Stub Pattern Consistency

- [ ] **STUB-01**: All Linux-only files have corresponding non-Linux stubs with matching signatures
- [ ] **STUB-02**: Build tags consistent -- all platform-specific files use `//go:build linux` / `//go:build !linux` syntax
- [ ] **STUB-03**: No duplicate type definitions across linux/stub file pairs -- shared types in platform-independent files

### Test Suite

- [ ] **TEST-00**: Pre-refactoring golden fixtures captured — gRPC API responses, Prometheus metric names, and JSON wire format recorded as test fixtures BEFORE any cleanup begins (per PITFALLS.md Pitfall 6)
- [ ] **TEST-01**: Fresh unit tests for bpf_reader.go -- per-CPU array alignment, hash map iteration, buffer bounds
- [ ] **TEST-02**: Fresh unit tests for connection_tracker.go -- FIFO eviction ordering, EMA convergence, throughput edge cases
- [ ] **TEST-03**: Fresh unit tests for events.go -- event parsing with fuzz testing for malformed data
- [ ] **TEST-04**: Unit tests for collectors.go -- per-CPU aggregation with correct CPU count, network collector integration
- [ ] **TEST-05**: Integration tests for gRPC API contract -- ensure loxilb compatibility preserved through cleanup
- [ ] **TEST-06**: Integration tests for plugin system -- driver registration, lifecycle, graceful degradation
- [ ] **TEST-07**: Race detector enabled in all test targets (`go test -race ./...`)
- [ ] **TEST-08**: Tests for config validation -- invalid ports, malformed URLs, missing required fields

### Kubernetes Integration

- [ ] **K8S-00**: Fleet controller architecture design doc — covers: binary entry point, gRPC schema between controller and DaemonSet agents, data store selection (in-memory vs etcd vs CRD), node failure handling, and resource requirements. Must exist before K8S-04/05/06 planning begins.
- [ ] **K8S-01**: vLLM pod awareness — agent reads pod labels/annotations from K8s API on its node to enrich metrics with pod context (NOTE: full auto-discovery deferred per FEATURES.md anti-feature decision; initial implementation uses explicit config with K8s label enrichment, not automatic workload detection)
- [ ] **K8S-02**: Marker library injection reference — provide reference InitContainer spec + shared volume mount configuration for operators to add to vLLM deployments (NOTE: automatic injection requires a Mutating Admission Webhook — design doc required before implementation; manual operator-added InitContainer is the v1 approach)
- [ ] **K8S-03**: Pod label propagation — all metrics include pod name, namespace, service, and tenant labels for multi-tenant attribution
- [ ] **K8S-04**: Fleet controller Deployment — aggregates DaemonSet agent data across nodes, provides fleet-wide GPU capacity and routing API to loxilb
- [ ] **K8S-05**: Controller-to-DaemonSet communication — gRPC or HTTP channel for config distribution and health aggregation
- [ ] **K8S-06**: Helm chart for controller — separate chart values for controller Deployment (replicas, resources, loxilb endpoint)

### Packaging & Distribution

- [ ] **PKG-01**: Static binary with embedded eBPF programs — single self-contained binary for bare-metal deployment
- [ ] **PKG-02**: Docker image for bare-metal — container image runnable with `docker run --gpus all --privileged` for non-K8s GPU nodes
- [ ] **PKG-03**: Multi-arch container images — amd64 initially; arm64 as follow-on (NOTE: ARM64 + CGO NVML cross-compilation is complex — NVIDIA driver layout differs on Jetson/Grace Hopper; scope amd64-only for initial release)
- [ ] **PKG-04**: Helm chart for DaemonSet — templated chart with values.yaml covering all agent config options, GPU tolerations, RBAC
- [ ] **PKG-05**: Helm chart for fleet controller — separate chart or sub-chart for the controller Deployment
- [ ] **PKG-06**: Install script for bare-metal — detects platform, downloads correct binary, installs systemd service unit + default config
- [ ] **PKG-07**: Release automation — `make release` builds all artifacts (binary, images, charts) with version tagging

### CI/CD Test Infrastructure

- [ ] **CICD-01**: `make test` runs full unit test suite with race detector
- [ ] **CICD-02**: `make lint` runs golangci-lint with project-specific configuration
- [ ] **CICD-03**: `make test-coverage` reports coverage with minimum threshold enforcement
- [ ] **CICD-04**: `make test-integration` runs integration tests (gRPC contract, plugin lifecycle)
- [ ] **CICD-05**: `make ci` orchestrates full pipeline: lint -> build -> test -> test-integration -> coverage report
- [ ] **CICD-06**: Security scanning target -- `make security` runs govulncheck for known vulnerability detection
- [ ] **CICD-07**: GitHub Actions workflow -- build, test, lint, release pipeline on push/PR/tag

## v2 Requirements

### Future Hardware Support

- **HW-01**: NPU driver plugin (Intel/AMD NPU monitoring via plugin interface)
- **HW-02**: IPU driver plugin (infrastructure processing unit monitoring)
- **HW-03**: Multi-device correlation (cross-hardware event attribution)

### Advanced Monitoring

- **MON-01**: Scheduler probe implementation (Phase 2 stub -> real)
- **MON-02**: Memory pressure probe implementation (Phase 4 stub -> real)
- **MON-03**: Thermal monitoring probe implementation (Phase 5 stub -> real)
- **MON-04**: Performance optimization based on production benchmarks

### Operations

- **OPS-01**: Auto-discovery of GPU/NPU/IPU workloads (replace explicit config)
- **OPS-02**: Distributed tracing integration (OpenTelemetry)
- **OPS-03**: Grafana dashboard templates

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
| BUG-01 | Phase 2: Critical Bug Fixes | Pending |
| BUG-02 | Phase 2: Critical Bug Fixes | Pending |
| BUG-03 | Phase 2: Critical Bug Fixes | Pending |
| BUG-04 | Phase 2: Critical Bug Fixes | Pending |
| BUG-05 | Phase 2: Critical Bug Fixes | Pending |
| BUG-06 | Phase 2: Critical Bug Fixes | Pending |
| DEP-01 | Phase 3: Dependency Modernization | Pending |
| DEP-02 | Phase 3: Dependency Modernization | Pending |
| DEP-03 | Phase 3: Dependency Modernization | Pending |
| DEP-04 | Phase 3: Dependency Modernization | Pending |
| BUILD-01 | Phase 4: Build System & Stub Consistency | Pending |
| BUILD-02 | Phase 4: Build System & Stub Consistency | Pending |
| BUILD-03 | Phase 4: Build System & Stub Consistency | Pending |
| BUILD-04 | Phase 4: Build System & Stub Consistency | Pending |
| STUB-01 | Phase 4: Build System & Stub Consistency | Pending |
| STUB-02 | Phase 4: Build System & Stub Consistency | Pending |
| STUB-03 | Phase 4: Build System & Stub Consistency | Pending |
| CONF-01 | Phase 5: Dynamic Configuration | Pending |
| CONF-02 | Phase 5: Dynamic Configuration | Pending |
| CONF-03 | Phase 5: Dynamic Configuration | Pending |
| CONF-04 | Phase 5: Dynamic Configuration | Pending |
| CONF-05 | Phase 5: Dynamic Configuration | Pending |
| PROD-01 | Phase 6: Production Hardening | Pending |
| PROD-02 | Phase 6: Production Hardening | Pending |
| PROD-03 | Phase 6: Production Hardening | Pending |
| PROD-04 | Phase 6: Production Hardening | Pending |
| PROD-05 | Phase 6: Production Hardening | Pending |
| PROD-06 | Phase 6: Production Hardening | Pending |
| PLUG-01 | Phase 7: Plugin Architecture | Pending |
| PLUG-02 | Phase 7: Plugin Architecture | Pending |
| PLUG-03 | Phase 7: Plugin Architecture | Pending |
| PLUG-04 | Phase 7: Plugin Architecture | Pending |
| PLUG-05 | Phase 7: Plugin Architecture | Pending |
| PLUG-06 | Phase 7: Plugin Architecture | Pending |
| TEST-01 | Phase 9: Test Suite | Pending |
| TEST-02 | Phase 9: Test Suite | Pending |
| TEST-03 | Phase 9: Test Suite | Pending |
| TEST-04 | Phase 9: Test Suite | Pending |
| TEST-05 | Phase 9: Test Suite | Pending |
| TEST-06 | Phase 9: Test Suite | Pending |
| TEST-07 | Phase 9: Test Suite | Pending |
| TEST-08 | Phase 9: Test Suite | Pending |
| TEST-00 | Phase 1: Dead Code Removal (pre-work) | Pending |
| K8S-00 | Phase 8: Kubernetes Integration (pre-work) | Pending |
| K8S-01 | Phase 8: Kubernetes Integration | Pending |
| K8S-02 | Phase 8: Kubernetes Integration | Pending |
| K8S-03 | Phase 8: Kubernetes Integration | Pending |
| K8S-04 | Phase 8: Kubernetes Integration | Pending |
| K8S-05 | Phase 8: Kubernetes Integration | Pending |
| K8S-06 | Phase 8: Kubernetes Integration | Pending |
| PKG-01 | Phase 10: Packaging & Distribution | Pending |
| PKG-02 | Phase 10: Packaging & Distribution | Pending |
| PKG-03 | Phase 10: Packaging & Distribution | Pending |
| PKG-04 | Phase 10: Packaging & Distribution | Pending |
| PKG-05 | Phase 10: Packaging & Distribution | Pending |
| PKG-06 | Phase 10: Packaging & Distribution | Pending |
| PKG-07 | Phase 10: Packaging & Distribution | Pending |
| CICD-01 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-02 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-03 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-04 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-05 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-06 | Phase 11: CI/CD Infrastructure | Pending |
| CICD-07 | Phase 11: CI/CD Infrastructure | Pending |

**Coverage:**
- v1 requirements: 64 total (TEST-00, K8S-00 added as pre-work)
- Mapped to phases: 64
- Unmapped: 0

---
*Requirements defined: 2026-03-29*
*Last updated: 2026-03-30 — peer review fixes: BUG-01 corrected (ebpf.PossibleCPU), BUG-04 clarified, K8S-01/02 scoped down, CONF-04 security added, DEP-01/PKG-03 annotated, TEST-00 added, traceability phase numbers fixed (was 12-phase, now matches 11-phase roadmap)*
