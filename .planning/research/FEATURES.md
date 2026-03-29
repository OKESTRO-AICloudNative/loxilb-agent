# Feature Landscape: Production Readiness for GPU/eBPF Monitoring Agent

**Domain:** GPU observability agent with eBPF kernel monitoring + NVML integration + LLM inference correlation
**Researched:** 2026-03-29
**Overall Confidence:** HIGH (based on codebase analysis + industry patterns from DCGM, Datadog eBPF, Cilium/Tetragon)

## Table Stakes

Features that production-grade observability agents must have. Missing any of these means the agent is not production-ready.

### Operational Reliability

| Feature | Why Expected | Complexity | Current State | Notes |
|---------|--------------|------------|---------------|-------|
| Graceful shutdown with WaitGroup coordination | Prevents data loss, resource leaks, orphaned eBPF programs on SIGTERM/SIGINT | Med | Partial -- `main.go` uses `time.Sleep(2s)` instead of WaitGroup; sub-components have WaitGroups but top-level does not propagate | P0: The `time.Sleep` in main.go:190 is a race condition. Must replace with proper WaitGroup drain across all goroutines |
| Configuration validation at startup | Invalid config should fail fast with clear error, not panic at runtime | Low | Missing -- config loads without field validation per CONCERNS.md | Validate required fields (GPU IDs, ports, gRPC endpoint) before starting any goroutine |
| Structured logging with levels | Operators need grep-able, parseable logs; debug vs info vs error separation | Low | Partial -- logrus with TextFormatter exists, but no JSON option for log aggregation | Add JSON formatter option for production; TextFormatter fine for dev |
| Health/readiness endpoints | K8s liveness/readiness probes require HTTP health endpoints; operators need agent self-diagnosis | Low | Partial -- MCP server has health tools but no dedicated `/healthz` and `/readyz` HTTP endpoints on the main agent | Standard pattern: `/healthz` (am I alive), `/readyz` (am I collecting data), `/metrics` (already exists) |
| Correct per-CPU map aggregation | Wrong CPU count = wrong metrics = wrong routing decisions | Low | Broken -- hardcoded to 8 CPUs (`pkg/commonmon/collectors.go:98`) | Use `ebpf.PossibleCPU()` from cilium/ebpf (NOT `runtime.NumCPU()` — see PITFALLS.md Pitfall 10). This is the highest-severity bug in the codebase |
| Error propagation (no silent failures) | Silent errors make debugging impossible in production | Low | Broken -- gRPC JSON decode errors silently swallowed (`pkg/gpumon/grpc.go:307,328`) | Log and count all errors; expose error rate as Prometheus metric |
| Network detection without external DNS | Agent must work in air-gapped, private cloud, and edge environments | Low | Broken -- uses `net.Dial("udp", "8.8.8.8:80")` with no fallback | Use interface enumeration as primary, DNS dial as fallback only |
| Configurable K8s service endpoints | Hardcoded K8s endpoints prevent deployment in non-default namespaces | Low | Missing -- `loxilb.kube-system.svc.cluster.local:50051` hardcoded | Move to config file / environment variable |
| Clean dead code removal | Dead code confuses operators, increases attack surface, complicates builds | Med | bpftime code scattered across `pkg/gpumon/` -- never reached production | Complete removal of bpftime, shared memory monitoring, related abstractions |

### Build and Deployment

| Feature | Why Expected | Complexity | Current State | Notes |
|---------|--------------|------------|---------------|-------|
| Reproducible build | Any team member must be able to build from clean checkout | Med | Fragile -- eBPF compilation requires specific clang/LLVM versions, libbpf submodule, unclear Makefile dependency chain | Document exact toolchain versions; consider containerized build |
| Container image with GPU support | Standard deployment unit for K8s GPU nodes | Low | Exists -- Dockerfile and DaemonSet manifests present | Verify image builds cleanly after bpftime removal |
| DaemonSet manifest with resource limits | K8s operators expect resource-bounded agents | Low | Exists in `manifests/` | Verify resource limits are realistic post-cleanup |
| Standalone binary mode | Not all deployments are K8s; bare-metal GPU nodes need standalone agent | Low | Exists -- CLI with cobra/pflag | Verify works without K8s API access |

### Observability of the Agent Itself

| Feature | Why Expected | Complexity | Current State | Notes |
|---------|--------------|------------|---------------|-------|
| Agent self-metrics (uptime, error count, collection latency) | Operators need to monitor the monitor | Low | Partial -- Prometheus endpoint exists but lacks agent-internal metrics | Add: `agent_uptime_seconds`, `agent_errors_total{component}`, `agent_collection_duration_seconds` |
| Version/build info in metrics and logs | Essential for debugging fleet-wide issues | Low | Not verified | Standard pattern: `agent_build_info{version,commit,go_version}` gauge set to 1 |
| Startup banner with config summary | Operators need to verify config is correct at a glance | Low | Partial -- logrus info messages | Log all effective config values (redacting secrets) at startup |

### API Stability

| Feature | Why Expected | Complexity | Current State | Notes |
|---------|--------------|------------|---------------|-------|
| gRPC API backward compatibility | loxilb integration must not break during cleanup | Low | Exists -- proto definitions present | Must be preserved exactly. Test with integration tests |
| Prometheus metric name stability | Changing metric names breaks dashboards and alerts | Low | Exists | Document metric names as API contract; do not rename during cleanup |

## Differentiators

Features that distinguish this agent from generic GPU monitoring (e.g., DCGM Exporter). These already exist in the codebase and should be preserved and cleaned up, not removed.

| Feature | Value Proposition | Complexity | Current State | Notes |
|---------|-------------------|------------|---------------|-------|
| eBPF-based per-process GPU tracking | DCGM only provides device-level metrics; this agent correlates GPU usage to specific processes/pods | High | Exists -- kprobe/uprobe on CUDA functions | Core differentiator. Clean up, don't redesign |
| vLLM inference stage correlation | Links HTTP requests to GPU allocations through vLLM marker monitoring -- no other open-source tool does this | High | Exists -- VLLMMarkerMonitor with uprobe approach | Sound approach, needs implementation cleanup |
| Cross-layer correlation engine | Connects eBPF events + NVML metrics + K8s context into unified view | High | Exists -- EventCorrelator + CrossLayerCorrelator | Reduce abstraction layers while keeping functionality |
| Real-time gRPC health API for load balancing | Sub-second routing decisions based on current GPU state, not historical Prometheus scrapes | Med | Exists -- gRPC service on :50051 | Fix silent error handling; preserve API contract |
| Health score calculation | Composite scoring (GPU util + memory + temperature + throttling + errors) for routing recommendations | Med | Exists -- health scoring algorithm | Clean up, ensure all inputs are actually populated |
| MCP server for AI integration | Enables Claude/LLM-based diagnosis of GPU fleet health | Med | Exists -- MCP server on :8888 | Keep, clean up; unique capability |

## Anti-Features

Features to explicitly NOT build during the cleanup/production-readiness milestone.

| Anti-Feature | Why Avoid | What to Do Instead |
|--------------|-----------|-------------------|
| Multi-vendor GPU support (AMD ROCm, Intel Level-Zero) | Scope creep; adds massive complexity for zero current demand; NVIDIA covers 95%+ of LLM inference deployments | Keep the `GPUDriver` interface clean for future extensibility but only implement NVIDIA |
| New monitoring probes (scheduler, memory, thermal) | Phase 2-5 probes are stubbed out; adding them before core is solid creates more debt | Remove or clearly mark stubs as "not implemented"; do not fill them in |
| CI/CD pipeline | Separate concern; doing it during cleanup mixes infrastructure with code quality | Track as separate milestone |
| Performance optimization | Cannot optimize what you haven't measured on a clean codebase; premature optimization adds complexity | Remove dead code first, then benchmark, then optimize in a future milestone |
| Custom dashboards/alerting rules | Agent provides metrics; dashboards are operator-concern | Ship sample Grafana dashboards (already exist in `monitoring/`) but don't build dashboard management |
| Auto-discovery of GPU workloads | Complex feature that adds failure modes; explicit configuration is more reliable | Keep explicit config for GPU IDs and vLLM endpoints; auto-discovery is a future feature |
| Log shipping/aggregation | Agent should write to stdout/stderr; log collection is infrastructure concern | Use structured JSON logging that standard log collectors (fluentd, vector) can parse |
| Distributed tracing integration | OpenTelemetry trace export adds dependency and complexity; not needed for single-node agent | Expose Prometheus metrics and gRPC API; tracing is for the calling services |
| Web UI / management console | Agent is headless infrastructure; UIs add maintenance burden and attack surface | REST/gRPC APIs for programmatic access; Grafana for visualization |

## Feature Dependencies

```
Correct CPU count fix → Accurate per-CPU map aggregation → Correct health scores → Correct routing decisions
                                                                                          |
Config validation → Clean startup → Health endpoints → K8s readiness probes               |
                                                                                          |
bpftime removal → Simplified codebase → Easier testing → Production confidence            |
                                                                                          |
Structured logging → Error propagation → Agent self-metrics → Operational visibility      |
                                                                                          v
                                                                          gRPC API stability preserved
                                                                          (integration with loxilb works)

Dependency chain for cleanup phases:
1. Dead code removal (bpftime) -- unblocks everything else
2. Bug fixes (CPU count, network detection, silent errors) -- correctness first
3. Config validation + health endpoints -- operational readiness
4. Graceful shutdown coordination -- reliability
5. Logging + self-metrics -- observability
6. Test suite -- confidence for future changes
```

## MVP Recommendation for Production Readiness

**Prioritize (in order):**

1. **bpftime complete removal** -- Unblocks all other cleanup; reduces cognitive load for every subsequent change
2. **Hardcoded CPU count fix** -- Highest-severity correctness bug; wrong metrics = wrong routing decisions
3. **Silent error handling fixes** -- gRPC JSON decode failures, Prometheus client errors must be visible
4. **Network detection fix** -- Agent must work in air-gapped environments
5. **Configuration validation** -- Fail fast on invalid config instead of runtime panics
6. **Health endpoints (`/healthz`, `/readyz`)** -- Required for K8s production deployments
7. **Graceful shutdown with proper WaitGroup propagation** -- Replace `time.Sleep(2s)` with deterministic drain
8. **Configurable K8s endpoints** -- Remove hardcoded service names
9. **Agent self-metrics** -- `agent_build_info`, `agent_errors_total`, `agent_uptime_seconds`
10. **Structured JSON logging option** -- Enable log aggregation in production
11. **Fresh test suite** -- Aligned with cleaned architecture; covers critical paths

**Defer to future milestones:**
- Multi-vendor GPU support: No current demand; keep interface clean
- New monitoring probes: Core must be solid first
- Performance optimization: Benchmark on clean codebase first
- CI/CD pipeline: Infrastructure concern, separate milestone
- Auto-discovery: Explicit config is more reliable for v1

## Sources

- Codebase analysis: `main.go`, `pkg/gpumon/`, `pkg/commonmon/`, `pkg/aimon/`, `pkg/mcp/`
- Known issues: `.planning/codebase/CONCERNS.md` (priority matrix)
- [Datadog eBPF production lessons](https://www.datadoghq.com/blog/engineering/ebpf-workload-protection-lessons/) -- MEDIUM confidence
- [NVIDIA DCGM Exporter](https://docs.nvidia.com/datacenter/dcgm/latest/gpu-telemetry/dcgm-exporter.html) -- HIGH confidence (official NVIDIA docs)
- [GPU monitoring production guide](https://www.spheron.network/blog/gpu-monitoring-for-ml/) -- MEDIUM confidence
- [Go graceful shutdown patterns](https://victoriametrics.com/blog/go-graceful-shutdown/index.html) -- MEDIUM confidence
- [eBPF Kubernetes observability 2026](https://devops.gheware.com/blog/posts/ebpf-kubernetes-observability-2026.html) -- LOW confidence (blog post)
- [Production readiness checklist](https://goreplay.org/blog/production-readiness-checklist-20250808133113/) -- MEDIUM confidence
- [K8s health check patterns](https://oneuptime.com/blog/post/2026-01-30-health-check-design/view) -- MEDIUM confidence
