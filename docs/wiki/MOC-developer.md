---
id: MOC-developer
title: Developer — Map of Content
type: moc
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [concept]
sources: []
phase_introduced: 9.5
---

# Developer — Map of Content

The developer's entry point into the wiki. This MOC links every note relevant
to contributors building or extending the agent — architecture concepts,
probe internals, driver internals, API contracts, integration surfaces,
troubleshooting playbooks, and how-tos for adding new probes / drivers /
metrics. Notes are grouped by cluster; within each cluster, follow the
`[[wikilinks]]` to dive into specific topics.

## Notes

### Architecture and concepts

<!-- WAVE-2-INSERT cluster-2 -->
- [[architecture-overview]] — three-layer architecture (kernel eBPF → Go control plane → integrations)
- [[three-data-sources]] — eBPF + NVML + Kubernetes data fusion
- [[ebpf-data-plane]] — the 5 BPF programs and shared headers
- [[go-control-plane]] — GPUMonitor orchestrator and main.go runAgent
- [[cgo-bridge-pattern]] — Go ↔ C bridge in pkg/drivers/nvidia/gpuebpf_linux.go
- [[per-cpu-map-aggregation]] — ebpf.PossibleCPU() pattern for per-CPU map reads (BUG-01)
- [[ringbuf-streaming]] — kernel-to-userspace push model for decoded events
- [[plugin-architecture]] — Phase 7 DeviceDriver + ProbeProvider plugin model
- [[driver-interface]] — DeviceDriver 5 core methods + 3 optional sub-interfaces
- [[probe-provider-interface]] — ProbeProvider 6 methods + Sink + Event
- [[driver-registry]] — RWMutex-guarded driver registry with degrade-and-continue
- [[probe-registry]] — sibling registry for probes (Load/Attach/Start lifecycle)
- [[plugin-lifecycle]] — Initialize / Load / Attach / Start / Stop state machine
- [[degrade-and-continue]] — Phase 7 D-06 failure policy
- [[health-score-algorithm]] — weighted-sum composite GPU routing score
- [[health-score-renormalization]] — Phase 7 D-15 deterministic W'[t]=W[t]/Σ_active
- [[event-correlator-slim]] — Phase 8.5 ~100-LOC vLLM lifecycle counter
- [[metrics-registry]] — central Prometheus registration for vLLM lifecycle and phase metrics
- [[options-config-loading]] — Options schema + CLI > env > YAML > default merge
- [[sighup-reload-allowlist]] — Phase 5 CONF-06 8-key safe-reload allow-list
- [[startup-banner]] — single slog.Info("effective_configuration", ...) emit
- [[graceful-shutdown-errgroup]] — Phase 3 DEP-03 bounded 10s shutdown via errgroup
- [[atomic-pointer-options-snapshot]] — lock-free live config snapshot via atomic.Pointer[Options]
- [[linux-stub-pattern]] — //go:build linux paired with //go:build !linux stub
- [[test-seam-discipline]] — Phase 9.1 canonical seams for hermetic unit tests

### Probes

<!-- WAVE-2-INSERT cluster-3 -->
- [[scheduler-probe]] — Phase 7 MON-01 scheduler ProbeProvider (finish_task_switch kprobe)
- [[scheduler-bpf-hooks]] — SEC handler reference for `pkg/probes/scheduler/scheduler.bpf.c`
- [[memory-probe]] — Phase 7 MON-02 memory probe (oom_kill_process kprobe)
- [[memory-bpf-hooks]] — SEC handler reference for `pkg/probes/memory/memory.bpf.c`
- [[thermal-probe]] — Phase 7 MON-03 thermal probe (thermal_zone_trip kprobe)
- [[thermal-bpf-hooks]] — SEC handler reference for `pkg/probes/thermal/thermal.bpf.c`
- [[network-probe]] — Phase 1 pre-plugin commonmon TCP/socket-ops monitor
- [[network-tcp-hooks]] — 8 TCP kprobes + sockops handler enumeration
- [[cuda-uprobe-monitor]] — CUDA runtime uprobe orchestrator (allocation/copy/sync/launch tracking)
- [[cuda-uprobe-attach-set]] — reference table of the 35 attached CUDA functions
- [[cuda-launch-sync-pairing]] — launch/sync pairing protocol producing `kernel_execution_time_seconds`
- [[cuda-graph-launch-tracking]] — `cudaGraphLaunch` handlers for vLLM warmed-graph replay
- [[vllm-marker-monitor]] — vLLM marker monitor (21 SEC handlers, per-PID uprobe attach)
- [[vllm-marker-attach-set]] — reference table of the 21 vLLM marker functions
- [[vllm-marker-reconnect]] — Phase 9.1 reconnect-logic redesign (factory pattern + ringbufReconnects counter)
- [[vllm-hello-monitor]] — 1-handler verification probe for marker-pipeline preconditions
- [[kernel-symbolizer-lru]] — per-PID func_ptr → demangled-name intrusive LRU
- [[per-pid-topk-lru]] — per-PID K-slot top-K with "full AND new → other" semantics

### Hardware and drivers

<!-- WAVE-2-INSERT cluster-4 -->
- [[hardware/nvidia-driver]] — first DeviceDriver reference impl (NVIDIA) + 3 sub-interfaces
- [[hardware/nvml-interface-injection]] — Phase 9.1-02 test seam on nvmlMonitorImpl
- [[hardware/nvml-graceful-boot]] — Phase 3 DEP-01 D-02 libnvidia-ml.so-absent path
- [[hardware/nvml-throttle-decode]] — 5-row reference table for ClocksThrottleReason* constants
- [[hardware/nvml-ecc-decode]] — ECCStats field semantics + single-NVML-call backing
- [[hardware/nvidia-aux-monitors]] — VLLMCommonMonitors aggregate (vLLM marker/hello + common-probe)
- [[hardware/go-nvml-runtime-dlopen]] — Phase 3 DEP-01 runtime dlopen + build-dep removal
- [[hardware/cuda-lib-discovery]] — 3-tier libcudart.so search path + 7-element CUDALibSearchPaths
- [[hardware/amd-driver-placeholder]] — Phase 7 D-02 doc-only anchor for v2 ROCm DeviceDriver
- [[hardware/intel-driver-placeholder]] — Phase 7 D-02 doc-only anchor for v2 Level-Zero DeviceDriver
- [[howto-add-new-driver]] — 9-step recipe for adding a DeviceDriver plugin
- [[howto-add-new-probe]] — 10-step recipe for adding a ProbeProvider plugin

### APIs and metrics

<!-- WAVE-2-INSERT cluster-5 -->
- [[grpc-getendpointhealth]] — primary gRPC RPC consumed by loxilb
- [[grpc-querycapacity]] — capacity-side gRPC RPC for routing decisions
- [[grpc-tls-mtls]] — Phase 6 SEC-01 opt-in TLS/mTLS
- [[grpc-interceptors]] — UnaryServerInterceptor (panic-recover, peer extraction, errors_total chokepoint)
- [[grpc-request-validation]] — Phase 6 PROD-05 per-handler validators
- [[rest-json-handlers]] — JSON-over-HTTP adapters for /api/health and /api/capacity
- [[rest-api-decode-errors]] — Phase 2 BUG-02 decode-error counter
- [[healthz-endpoint]] — K8s liveness probe (always 200)
- [[readyz-endpoint]] — K8s readiness probe with lame-duck pattern
- [[mcp-server]] — MCP server, 12 tools, Phase 6 PROD-06 idempotent shutdown
- [[mcp-tool-getcurrentmetrics]] — MCP tool: current metrics catalog
- [[mcp-tool-healthcheck]] — MCP tool: per-agent health summary
- [[mcp-tool-getprobeconfig]] — MCP tool: effective probe configuration
- [[mcp-tool-listagents]] — MCP tool: discover + status + compare agents
- [[mcp-tool-querytimeseries]] — MCP tool: range query with bounds (Phase 6 PROD-06)
- [[mcp-tool-analysis]] — MCP tools: latency / GPU util / memory leak
- [[mcp-tool-diagnosis]] — MCP tools: diagnose_issue + correlate_events
- [[mcp-bounds-protection]] — Phase 6 D-17/D-20 time-range validator
- [[prometheus-exporter]] — :9090/metrics single-registration site
- [[cardinality-guards]] — Phase 6 PROD-04 cap-with-counter LRU
- [[metrics-naming-convention]] — loxilb_agent_ namespace + label rules
- [[gpu-device-metrics]] — gpu_* family (NVML, 15 series)
- [[cuda-aggregate-metrics]] — cuda_* per-PID family (11 series, guarded)
- [[kernel-uprobe-metrics]] — Phase 2.1 kernel_* family
- [[agent-self-metrics]] — Phase 6 PROD-03 agent_build_info / uptime / errors_total
- [[plugin-health-gauge]] — Phase 7 D-07 plugin_health gauge (LRU bypass)
- [[vllm-lifecycle-metrics]] — vLLM lifecycle counters
- [[vllm-phase-metrics]] — vLLM per-phase histograms (schedule/prefill/decode/sample)
- [[vllm-ingest-metrics]] — vLLM ringbuf + correlator ingest health
- [[commonmon-network-metrics]] — commonmon TCP/socket-ops series
- [[commonmon-inference-latency-metrics]] — framework-agnostic inference latency
- [[commonmon-scheduler-metrics]] — commonmon sched_* family
- [[commonmon-memory-thermal-metrics]] — commonmon memory_* + thermal_*
- [[probe-events-metrics]] — Phase 7 per-probe events_total triplets
- [[reference/all-metrics-table]] — exhaustive flat metric lookup
- [[reference/all-config-options]] — full Options schema + SIGHUP allow-list
- [[reference/cli-flags-reference]] — 27 cobra CLI flags
- [[reference/supported-platforms-matrix]] — SUPPORT-01 kernel/K8s/NVIDIA/Go/CUDA
- [[reference/go-version-matrix]] — Go ≥1.21 since Phase 3 DEP-05

### Integrations

<!-- WAVE-2-INSERT cluster-6 -->
- [[integrations/loxilb-integration]] — gRPC consumer contract (GetEndpointHealth + QueryCapacity on :50051)
- [[integrations/vllm-integration]] — vLLM as primary AI workload, uprobe-based observation via libvllm_markers.so
- [[integrations/vllm-marker-injection-ld-preload]] — LD_PRELOAD operator wiring (DaemonSet initContainer + hostPath + vLLM env var)
- [[integrations/vllm-marker-library]] — the 21 C marker symbols + 3 init helpers in ai-framework-markers/vllm/
- [[integrations/vllm-distributed-context]] — vllm_distributed_ctx_t propagation for multi-GPU/multi-node attribution
- [[integrations/triton-integration-planned]] — placeholder note for forward-looking Triton integration (status: experimental)
- [[integrations/cuda-runtime-integration]] — libcudart.so uprobe surface for framework-agnostic CUDA observation
- [[integrations/kubernetes-integration]] — overview of K8s deployment surface (DaemonSet, RBAC, ConfigMap, Service)
- [[integrations/kubernetes-daemonset]] — DaemonSet manifest deep-dive (privileges, hostPID, initContainer, capabilities, mounts)
- [[integrations/kubernetes-rbac]] — least-privilege ServiceAccount + ClusterRole + ClusterRoleBinding
- [[integrations/kubernetes-configmap]] — canonical agent config layout with in-cluster default kubeconfig
- [[integrations/prometheus-scrape-integration]] — annotation-based pod discovery + Service-fronted scrape paths
- [[integrations/grafana-dashboards]] — 10 bundled Grafana dashboards at monitoring/grafana/dashboards/
- [[integrations/mcp-integration]] — MCP server on :8888 with 12 tools across stdio + HTTP transports

### Troubleshooting and decisions

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

### How-tos for contributors

<!-- WAVE-2-INSERT cluster-8 -->
_(empty — populated by plan 9.5-08)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
