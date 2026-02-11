# Tier 1 Common Probe Synchronization Plan

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Architecture Alignment |
| Date | 2026-02-07 |
| Purpose | Synchronize Tier 1 plan with current loxilb-ebpf-agent implementation |

---

## 1. Executive Summary

This document identifies **architectural misalignments** between the Tier 1 Common Probe Implementation Plan and the **current loxilb-ebpf-agent codebase**, and provides concrete recommendations for synchronization before beginning Tier 1 implementation.

### 1.1 Current Implementation Status ✅

**Completed (Production-Ready):**
- ✅ CUDA Runtime API tracing (`cuda_runtime_trace.bpf.c`) - 1288 lines
- ✅ GPU NVML monitoring (`pkg/gpumon/`) - Full device metrics
- ✅ vLLM uprobe instrumentation (`vllm_marker_uprobe.bpf.c`) - Inference pipeline tracking
- ✅ Prometheus exporter with `loxilb_agent_*` namespace - Port 11111
- ✅ Grafana dashboards (8 comprehensive operator guides)
- ✅ Ring buffer architecture (`BPF_MAP_TYPE_RINGBUF`, 8MB default)
- ✅ CO-RE (Compile Once, Run Everywhere) compatibility
- ✅ Production safety mechanisms

**Architecture Patterns Established:**
```
gpu-ebpf/
├── headers/
│   ├── ai_framework_common.bpf.h    ← Common event header (32 bytes)
│   └── gpu_trace_events.h           ← CUDA event structures
├── programs/
│   ├── cuda_runtime_trace.bpf.c     ← CUDA uprobe monitoring
│   ├── vllm_marker_uprobe.bpf.c     ← vLLM inference pipeline
│   └── gpu_device_trace.bpf.c       ← Device-level monitoring
└── common/
    └── common.mk                     ← Build system

pkg/
├── gpumon/
│   ├── prometheus.go                 ← Metrics namespace: "loxilb_agent"
│   ├── monitor.go                    ← Main orchestrator
│   ├── cuda_monitor.go               ← CUDA event processing
│   └── nvml_collector.go             ← NVML integration
└── aimon/
    └── vllm_monitor.go               ← vLLM marker processing
```

---

## 2. Critical Misalignments Identified 🔴

### 2.1 Metrics Namespace Inconsistency

**Issue:** Tier 1 plan proposes `tier1_*` metric names, but current implementation uses `loxilb_agent_*`.

**Current Implementation (pkg/gpumon/prometheus.go:44-47):**
```go
func DefaultPrometheusConfig() *PrometheusConfig {
    return &PrometheusConfig{
        ListenAddr: ":9090",
        MetricPath: "/metrics",
        Namespace:  "loxilb_agent",  // ← Established namespace
    }
}
```

**Current Metrics Examples:**
- `loxilb_agent_gpu_temperature_celsius`
- `loxilb_agent_gpu_memory_used_bytes`
- `loxilb_agent_cuda_active_alloc_bytes`
- `loxilb_agent_requests_total` (vLLM)

**Tier 1 Plan Proposal (MISALIGNED):**
```prometheus
# From TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md
tier1_network_latency_p99_ms
tier1_cpu_throttle_events_total
tier1_memory_oom_kills_total
```

**❌ Problem:** Different namespace breaks metric consistency.

**✅ Recommendation:**
```prometheus
# Use existing namespace for Tier 1 metrics
loxilb_agent_network_latency_p99_ms
loxilb_agent_cpu_throttle_events_total
loxilb_agent_memory_oom_kills_total
loxilb_agent_inference_latency_p99_ms  # Derived from network probes
```

**Rationale:**
1. **Consistency**: All agent metrics under one namespace
2. **Grafana dashboards**: Existing queries use `loxilb_agent_*`
3. **Alerting rules**: Existing Prometheus rules use this prefix
4. **User familiarity**: Operators already know this namespace

---

### 2.2 Folder Structure Misalignment

**Issue:** Tier 1 plan proposes new folder structure that doesn't match current architecture.

**Tier 1 Plan Proposal:**
```
gpu-ebpf/
├── headers/
│   ├── tier1_common.bpf.h         ← NEW (proposed)
│   ├── tier1_network.bpf.h        ← NEW (proposed)
│   ├── tier1_sched.bpf.h          ← NEW (proposed)
│   └── tier1_memory.bpf.h         ← NEW (proposed)
└── programs/
    ├── tier1_network_probe.bpf.c  ← NEW (proposed)
    ├── tier1_sched_probe.bpf.c    ← NEW (proposed)
    └── tier1_memory_probe.bpf.c   ← NEW (proposed)

pkg/
└── tier1mon/                       ← NEW (proposed)
    ├── tier1_monitor.go
    ├── network_monitor.go
    └── metrics.go
```

**Current Architecture:**
```
gpu-ebpf/
├── headers/
│   ├── ai_framework_common.bpf.h  ← EXISTING common header pattern
│   └── gpu_trace_events.h         ← EXISTING event structures
└── programs/
    ├── cuda_runtime_trace.bpf.c   ← EXISTING uprobe pattern
    └── vllm_marker_uprobe.bpf.c   ← EXISTING application-level pattern

pkg/
├── gpumon/                         ← EXISTING GPU monitoring
│   ├── monitor.go                  ← Main orchestrator
│   └── prometheus.go               ← Metrics export
└── aimon/                          ← EXISTING AI framework monitoring
    └── vllm_monitor.go
```

**❌ Problem:** Creates parallel structure instead of extending existing architecture.

**✅ Recommendation: Extend Existing Structure**

```
gpu-ebpf/
├── headers/
│   ├── ai_framework_common.bpf.h  ← KEEP (32-byte common header already defined)
│   ├── gpu_trace_events.h         ← KEEP (CUDA events)
│   ├── common_probe_events.h      ← NEW: Tier 1 network/sched/mem events
│   └── common_probe_maps.h        ← NEW: Shared map definitions
└── programs/
    ├── cuda_runtime_trace.bpf.c   ← KEEP (Phase 1 complete)
    ├── vllm_marker_uprobe.bpf.c   ← KEEP (vLLM monitoring)
    ├── network_kprobe.bpf.c       ← NEW: TCP/UDP kprobes + sockops
    ├── sched_tracepoint.bpf.c     ← NEW: Scheduler tracepoints
    └── mem_tracepoint.bpf.c       ← NEW: Memory/OOM tracepoints

pkg/
├── gpumon/                         ← KEEP (GPU device monitoring)
│   ├── monitor.go
│   ├── prometheus.go               ← Extend with Tier 1 metrics
│   ├── cuda_monitor.go             ← KEEP
│   └── nvml_collector.go           ← KEEP
├── aimon/                          ← KEEP (AI framework monitoring)
│   └── vllm_monitor.go             ← KEEP
└── commonmon/                      ← NEW: Common probe monitoring
    ├── monitor.go                  ← Tier 1 orchestrator
    ├── network_collector.go        ← Network event processing
    ├── sched_collector.go          ← Scheduler event processing
    ├── mem_collector.go            ← Memory event processing
    └── correlator.go               ← PID → Process correlation
```

**Rationale:**
1. **Consistency**: Follows established patterns (gpumon/ for GPU, aimon/ for AI, commonmon/ for system)
2. **Reuse**: Leverage existing `ai_framework_common.bpf.h` (32-byte header pattern)
3. **Integration**: Extend existing `prometheus.go` instead of duplicating
4. **Clarity**: Separate concerns (GPU vs AI vs System-level monitoring)

---

### 2.3 Event Header Structure

**Issue:** Tier 1 plan proposes new `tier1_event_header` but we already have `ai_event_header`.

**Current Implementation (gpu-ebpf/headers/ai_framework_common.bpf.h:77-87):**
```c
/*
 * Common event header for all AI framework events
 * 32 bytes, cache-line friendly
 */
struct ai_event_header {
    __u64 timestamp_ns;     /* Kernel timestamp */
    __u32 pid;              /* Process ID */
    __u32 tid;              /* Thread ID */
    __u8  framework_type;   /* AI_FRAMEWORK_* */
    __u8  event_type;       /* AI_EVENT_* */
    __u8  event_flags;      /* Event-specific flags */
    __u8  reserved;
    __u32 padding;          /* Align to 32 bytes */
} __attribute__((packed));
```

**Tier 1 Plan Proposal (REDUNDANT):**
```c
// From TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md:270-290
struct tier1_event_header {
    __u64 timestamp_ns;      // bpf_ktime_get_ns()
    __u32 pid;
    __u32 tid;
    __u8  event_type;        // enum tier1_event_type
    __u8  cpu_id;
    __u16 flags;
    __u64 correlation_id;    // For request correlation
} __attribute__((packed));
```

**❌ Problem:** Duplicate event header pattern, incompatible with existing events.

**✅ Recommendation: Reuse and Extend**

```c
// gpu-ebpf/headers/common_probe_events.h (NEW FILE)

#include "ai_framework_common.bpf.h"

/* Extend existing framework types for system-level probes */
#define AI_FRAMEWORK_NETWORK_PROBE  10
#define AI_FRAMEWORK_SCHED_PROBE    11
#define AI_FRAMEWORK_MEMORY_PROBE   12
#define AI_FRAMEWORK_THERMAL_PROBE  13

/* Network event types (0x100-0x1FF) */
#define AI_EVENT_TCP_SENDMSG        0x100
#define AI_EVENT_TCP_RECVMSG        0x101
#define AI_EVENT_TCP_RETRANS        0x102
#define AI_EVENT_SOCKOPS_RTT        0x103
#define AI_EVENT_UDP_SENDMSG        0x110
#define AI_EVENT_UDP_RECVMSG        0x111

/* Scheduler event types (0x200-0x2FF) */
#define AI_EVENT_SCHED_SWITCH       0x200
#define AI_EVENT_SCHED_WAKEUP       0x201

/* Memory event types (0x300-0x3FF) */
#define AI_EVENT_OOM_KILL           0x300
#define AI_EVENT_PAGE_FAULT         0x301

/* Thermal event types (0x400-0x4FF) */
#define AI_EVENT_CPU_FREQ_CHANGE    0x400
#define AI_EVENT_THERMAL_TRIP       0x401

/* Network-specific event data (appended after ai_event_header) */
struct network_event_data {
    __u32 saddr;
    __u32 daddr;
    __u16 sport;
    __u16 dport;
    __u32 rtt_us;           /* RTT in microseconds */
    __u64 bytes;            /* Bytes transferred */
    __u32 retrans;          /* Retransmission count */
    __u32 reserved;
} __attribute__((packed));

/* Scheduler event data */
struct sched_event_data {
    __u32 prev_pid;
    __u32 next_pid;
    __u64 runtime_ns;       /* Time on CPU */
    __u64 wait_ns;          /* Runqueue wait time */
} __attribute__((packed));

/* Memory event data */
struct mem_event_data {
    __u32 killed_pid;
    __u64 killed_size;      /* Memory footprint of killed process */
    __u32 oom_score;
    __u32 reserved;
} __attribute__((packed));
```

**Rationale:**
1. **Consistency**: All events use the same 32-byte header
2. **Parsing**: Userspace already knows how to parse `ai_event_header`
3. **Ring buffer**: Can share same ring buffer across all probes
4. **Correlation**: Framework type differentiates probe categories

---

### 2.4 Ring Buffer Configuration

**Issue:** Tier 1 plan proposes 16MB ring buffer, but current implementation uses 8MB.

**Current Implementation (gpu-ebpf/headers/gpu_trace_events.h:24-25):**
```c
/* Ring buffer size configuration */
#define GPU_TRACE_RINGBUF_SIZE (8 * 1024 * 1024)  // 8MB
```

**Tier 1 Plan Proposal:**
```c
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 16 * 1024 * 1024);  // 16MB ring buffer
} tier1_events SEC(".maps");
```

**❌ Problem:** Different buffer sizes complicate tuning and may cause resource contention.

**✅ Recommendation: Configurable Shared Buffer**

```c
// gpu-ebpf/headers/common_probe_maps.h (NEW FILE)

/* Configurable ring buffer size (default: 8MB, max: 32MB) */
#ifndef COMMON_PROBE_RINGBUF_SIZE
#define COMMON_PROBE_RINGBUF_SIZE (8 * 1024 * 1024)
#endif

/* Shared ring buffer for all common probe events */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, COMMON_PROBE_RINGBUF_SIZE);
} common_probe_events SEC(".maps");

/* Per-CPU statistics (lock-free counters) */
struct common_probe_stats {
    __u64 events_total;
    __u64 events_dropped;
    __u64 runtime_ns_total;
    __u64 runtime_ns_max;
    __u64 network_events;
    __u64 sched_events;
    __u64 mem_events;
    __u64 thermal_events;
} __attribute__((packed));

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, struct common_probe_stats);
} common_probe_stats_map SEC(".maps");
```

**Configuration via Makefile:**
```makefile
# gpu-ebpf/Makefile
COMMON_PROBE_RINGBUF_SIZE ?= 8388608  # 8MB default

# Pass to clang
CFLAGS += -DCOMMON_PROBE_RINGBUF_SIZE=$(COMMON_PROBE_RINGBUF_SIZE)
```

**Rationale:**
1. **Consistency**: Matches existing 8MB default
2. **Flexibility**: Operators can tune via environment variable
3. **Resource management**: Single configurable buffer per probe category
4. **Production-tested**: 8MB proven sufficient for CUDA/vLLM monitoring

---

### 2.5 Go Package Naming

**Issue:** Tier 1 plan proposes `tier1mon` package, inconsistent with current naming.

**Current Packages:**
- `pkg/gpumon/` - GPU device monitoring
- `pkg/aimon/` - AI framework monitoring (vLLM)

**Tier 1 Plan Proposal:**
```go
package tier1mon  // ← Inconsistent naming
```

**✅ Recommendation:**
```go
package commonmon  // ← Follows gpumon/aimon pattern

// pkg/commonmon/monitor.go
type CommonMonitor struct {
    config          *CommonMonitorConfig
    networkProbe    *NetworkProbe
    schedProbe      *SchedProbe
    memProbe        *MemProbe
    thermalProbe    *ThermalProbe
    metricsExporter *gpumon.PrometheusExporter  // Reuse existing exporter
}
```

**Rationale:**
1. **Pattern consistency**: `*mon` suffix for monitoring packages
2. **Clarity**: "common" indicates system-level (not tier-specific)
3. **Future-proof**: If we add Tier 2/3, they extend commonmon (not tier1mon → tier2mon)

---

## 3. Synchronized Architecture

### 3.1 Revised Folder Structure

```
loxilb-ebpf-agent/
├── gpu-ebpf/
│   ├── headers/
│   │   ├── ai_framework_common.bpf.h     ← KEEP: 32-byte header pattern
│   │   ├── gpu_trace_events.h            ← KEEP: CUDA event definitions
│   │   ├── common_probe_events.h         ← NEW: Network/sched/mem event types
│   │   └── common_probe_maps.h           ← NEW: Shared maps (ring buffer, stats)
│   │
│   ├── programs/
│   │   ├── cuda_runtime_trace.bpf.c      ← KEEP: CUDA monitoring (complete)
│   │   ├── vllm_marker_uprobe.bpf.c      ← KEEP: vLLM monitoring (complete)
│   │   ├── gpu_device_trace.bpf.c        ← KEEP: Device monitoring (complete)
│   │   ├── network_kprobe.bpf.c          ← NEW: TCP/UDP kprobes + sockops
│   │   ├── sched_tracepoint.bpf.c        ← NEW: Scheduler tracepoints
│   │   ├── mem_tracepoint.bpf.c          ← NEW: Memory/OOM tracepoints
│   │   └── thermal_tracepoint.bpf.c      ← NEW: Thermal/power tracepoints
│   │
│   └── Makefile                           ← UPDATE: Add common probe targets
│
├── pkg/
│   ├── gpumon/                            ← KEEP: GPU device monitoring
│   │   ├── monitor.go
│   │   ├── prometheus.go                  ← EXTEND: Add common probe metrics
│   │   ├── cuda_monitor.go
│   │   └── nvml_collector.go
│   │
│   ├── aimon/                             ← KEEP: AI framework monitoring
│   │   └── vllm_monitor.go
│   │
│   └── commonmon/                         ← NEW: System-level monitoring
│       ├── monitor.go                     ← Main orchestrator
│       ├── network_collector.go           ← Network event processing
│       ├── sched_collector.go             ← Scheduler event processing
│       ├── mem_collector.go               ← Memory event processing
│       ├── thermal_collector.go           ← Thermal event processing
│       ├── correlator.go                  ← PID → inference request correlation
│       └── safety.go                      ← Runtime safety mechanisms
│
├── docs/
│   ├── COMMON_PROBE/
│   │   ├── COMMON_PROBE_REQUIREMENT.md             ← KEEP: Requirements
│   │   ├── TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md  ← UPDATE: Sync with architecture
│   │   ├── TIER1_COMMON_PROBE_DEEPDIVE.md          ← UPDATE: Sync with architecture
│   │   └── TIER1_SYNCHRONIZATION_PLAN.md           ← THIS DOCUMENT
│   │
│   └── AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md       ← KEEP: Existing docs
│
├── monitoring/
│   ├── grafana/dashboards/
│   │   ├── gpu-overview.json                       ← KEEP: Existing dashboards
│   │   ├── cuda-monitoring.json
│   │   ├── vllm-inference.json
│   │   └── network-inference.json                  ← NEW: Network probe dashboard
│   │
│   └── prometheus/
│       └── rules/
│           ├── gpu_alerts.yaml                     ← KEEP: Existing alerts
│           └── common_probe_alerts.yaml            ← NEW: Network/sched/mem alerts
│
└── configs/
    └── agent_config.yaml                           ← UPDATE: Add common probe config
```

---

### 3.2 Synchronized Metrics Naming

**Namespace: `loxilb_agent` (Consistent with current implementation)**

#### 3.2.1 Network Probes

```prometheus
# TCP/UDP Latency
loxilb_agent_network_latency_seconds{protocol="tcp|udp", direction="send|recv"}  # Histogram

# Network Errors
loxilb_agent_network_errors_total{type="retrans|timeout|rst"}                    # Counter

# Active Connections
loxilb_agent_network_connections_active{protocol="tcp|udp"}                      # Gauge

# RTT Distribution
loxilb_agent_network_rtt_microseconds{protocol="tcp"}                            # Histogram
```

#### 3.2.2 Scheduler Probes

```prometheus
# CPU Utilization (derived from scheduler events)
loxilb_agent_cpu_utilization_percent                                             # Gauge

# Runqueue Latency
loxilb_agent_sched_runqueue_latency_seconds                                      # Histogram

# Context Switches
loxilb_agent_sched_context_switches_total                                        # Counter

# CPU Throttling
loxilb_agent_cpu_throttle_events_total                                           # Counter
```

#### 3.2.3 Memory Probes

```prometheus
# System Memory Available
loxilb_agent_memory_available_bytes                                              # Gauge

# OOM Kills
loxilb_agent_memory_oom_kills_total                                              # Counter

# Page Faults (Tier 2)
loxilb_agent_memory_page_faults_total{type="minor|major"}                        # Counter
```

#### 3.2.4 Derived Inference Metrics

**Goal:** Answer "Is my AI inference healthy?" without GPU visibility (Tier 1 constraint)

```prometheus
# Inferred Inference Latency (from network probe correlation)
# Tracks time between request arrival (tcp_recvmsg) and response (tcp_sendmsg)
loxilb_agent_inference_latency_seconds{quantile="0.5|0.95|0.99"}                 # Summary

# Inference Throughput
loxilb_agent_inference_requests_per_second                                       # Gauge

# Inference Errors (derived from TCP errors)
loxilb_agent_inference_errors_total{type="network|timeout"}                      # Counter
```

---

### 3.3 Integration Points

#### 3.3.1 Main Agent Integration

```go
// pkg/gpumon/monitor.go (EXTEND EXISTING FILE)

// Add CommonMonitor to existing GPUMonitor
type GPUMonitor struct {
    // Existing fields
    nvmlCollector   *NVMLCollector
    cudaMonitor     *CUDAMonitor
    vllmMonitor     *aimon.VLLMMonitor
    promExporter    PrometheusExporter
    
    // NEW: Add common probe monitoring
    commonMonitor   *commonmon.CommonMonitor  // System-level probes
}

// Update Start() to initialize common monitor
func (m *GPUMonitor) Start() error {
    // ... existing initialization ...
    
    // Start common probe monitoring if enabled
    if m.config.EnableCommonProbes {
        commonConfig := &commonmon.CommonMonitorConfig{
            EnableNetwork: m.config.EnableNetworkProbes,
            EnableSched:   m.config.EnableSchedProbes,
            EnableMemory:  m.config.EnableMemoryProbes,
            EnableThermal: m.config.EnableThermalProbes,
        }
        
        m.commonMonitor, err = commonmon.NewCommonMonitor(commonConfig)
        if err != nil {
            return fmt.Errorf("failed to create common monitor: %w", err)
        }
        
        if err := m.commonMonitor.Start(); err != nil {
            return fmt.Errorf("failed to start common monitor: %w", err)
        }
    }
    
    // ... rest of initialization ...
}
```

#### 3.3.2 Prometheus Metrics Extension

```go
// pkg/gpumon/prometheus.go (EXTEND EXISTING FILE)

func (e *prometheusExporterImpl) initMetrics() {
    ns := e.config.Namespace  // "loxilb_agent"
    
    // ... existing GPU/CUDA/vLLM metrics ...
    
    // ====== NEW: Common Probe Metrics ======
    
    // Network metrics
    e.networkLatency = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: ns,
            Name:      "network_latency_seconds",
            Help:      "Network operation latency",
            Buckets:   []float64{0.001, 0.002, 0.005, 0.01, 0.02, 0.05, 0.1},
        },
        []string{"protocol", "direction"},
    )
    
    e.networkErrors = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: ns,
            Name:      "network_errors_total",
            Help:      "Total network errors",
        },
        []string{"type"},
    )
    
    e.networkRTT = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: ns,
            Name:      "network_rtt_microseconds",
            Help:      "TCP RTT distribution",
            Buckets:   []float64{100, 200, 500, 1000, 2000, 5000, 10000},
        },
        []string{"protocol"},
    )
    
    // Scheduler metrics
    e.cpuUtilization = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Namespace: ns,
            Name:      "cpu_utilization_percent",
            Help:      "CPU utilization percentage (derived from scheduler)",
        },
    )
    
    e.schedRunqueueLatency = prometheus.NewHistogram(
        prometheus.HistogramOpts{
            Namespace: ns,
            Name:      "sched_runqueue_latency_seconds",
            Help:      "Time processes spend waiting in runqueue",
            Buckets:   prometheus.DefBuckets,
        },
    )
    
    // Memory metrics
    e.memoryAvailable = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Namespace: ns,
            Name:      "memory_available_bytes",
            Help:      "Available system memory",
        },
    )
    
    e.memoryOOMKills = prometheus.NewCounter(
        prometheus.CounterOpts{
            Namespace: ns,
            Name:      "memory_oom_kills_total",
            Help:      "Total OOM kills",
        },
    )
    
    // Derived inference metrics
    e.inferenceLatency = prometheus.NewSummary(
        prometheus.SummaryOpts{
            Namespace:  ns,
            Name:       "inference_latency_seconds",
            Help:       "Inferred inference latency (from network probes)",
            Objectives: map[float64]float64{0.5: 0.05, 0.95: 0.01, 0.99: 0.001},
        },
    )
    
    // Register all new metrics
    prometheus.MustRegister(
        e.networkLatency,
        e.networkErrors,
        e.networkRTT,
        e.cpuUtilization,
        e.schedRunqueueLatency,
        e.memoryAvailable,
        e.memoryOOMKills,
        e.inferenceLatency,
    )
}
```

---

## 4. Implementation Roadmap

### Phase 1: Foundation (Week 1) ✅ READY

**Tasks:**
- [x] Review current architecture (COMPLETE)
- [x] Identify misalignments (THIS DOCUMENT)
- [ ] Update TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md with synchronized architecture
- [ ] Update TIER1_COMMON_PROBE_DEEPDIVE.md with synchronized architecture
- [ ] Create `common_probe_events.h` header
- [ ] Create `common_probe_maps.h` header
- [ ] Update Makefile with common probe build targets
- [ ] Create `pkg/commonmon/` package structure

**Deliverables:**
- Updated documentation with synchronized naming/structure
- Header files ready for eBPF implementation
- Go package skeleton with interfaces

**Estimated Effort:** 1 week (8 hours total)

---

### Phase 2: Network Probes (Week 2-3)

**Tasks:**
- [ ] Implement `network_kprobe.bpf.c` (tcp_sendmsg, tcp_recvmsg, sockops)
- [ ] Implement `pkg/commonmon/network_collector.go`
- [ ] Implement request correlation logic (PID + timestamp)
- [ ] Add network metrics to Prometheus exporter
- [ ] Create network probe dashboard
- [ ] Integration testing with Triton/vLLM workloads

**Deliverables:**
- Working network latency tracking
- RTT histogram
- Network error counters
- Inferred inference latency metric

**Estimated Effort:** 2 weeks (24 hours total)

---

### Phase 3: Scheduler/Memory/Thermal Probes (Week 4-5)

**Tasks:**
- [ ] Implement `sched_tracepoint.bpf.c` (sched_switch, sched_wakeup)
- [ ] Implement `mem_tracepoint.bpf.c` (oom_kill, page faults)
- [ ] Implement `thermal_tracepoint.bpf.c` (cpu_frequency, thermal_zone_trip)
- [ ] Implement corresponding Go collectors
- [ ] Add scheduler/memory/thermal metrics to Prometheus
- [ ] Create system health dashboard
- [ ] Integration testing

**Deliverables:**
- CPU utilization tracking
- Runqueue latency monitoring
- OOM kill detection
- CPU throttling detection

**Estimated Effort:** 2 weeks (24 hours total)

---

### Phase 4: Production Hardening (Week 6)

**Tasks:**
- [ ] Implement safety mechanisms (event rate limiting, auto-detach)
- [ ] Performance benchmarking (< 1% CPU overhead validation)
- [ ] Load testing with high-traffic workloads
- [ ] Documentation updates (operator guides)
- [ ] Alerting rules creation
- [ ] End-to-end validation

**Deliverables:**
- Production-ready common probe monitoring
- Comprehensive testing report
- Operator documentation
- Prometheus alerting rules

**Estimated Effort:** 1 week (12 hours total)

---

## 5. Configuration Changes

### 5.1 Agent Configuration

```yaml
# configs/agent_config.yaml (EXTEND EXISTING)

# Existing GPU monitoring config
gpu:
  enabled: true
  poll_interval: 5s
  devices: ["0", "1"]

# Existing CUDA monitoring config
cuda:
  enabled: true
  min_alloc_size: 0
  ringbuf_size_mb: 8

# Existing vLLM monitoring config
vllm:
  enabled: true
  marker_library: "/opt/vllm/lib/libvllm_markers.so"

# NEW: Common probe configuration
common_probes:
  enabled: true
  
  # Network probes (Tier 1)
  network:
    enabled: true
    tcp_kprobes: true        # tcp_sendmsg/tcp_recvmsg
    udp_kprobes: false       # Optional: UDP workloads
    sockops_rtt: true        # RTT tracking via sockops
    
  # Scheduler probes (Tier 1)
  scheduler:
    enabled: true
    track_runqueue_latency: true
    track_context_switches: false  # Tier 2
    
  # Memory probes (Tier 1)
  memory:
    enabled: true
    track_oom_kills: true
    track_page_faults: false  # Tier 2
    
  # Thermal probes (Tier 1)
  thermal:
    enabled: true
    track_cpu_frequency: true
    track_thermal_trips: true
  
  # Safety limits
  max_events_per_sec: 10000
  auto_detach_on_overrun: true
  ringbuf_size_mb: 8  # Match existing CUDA buffer size
```

### 5.2 Build Configuration

```makefile
# gpu-ebpf/Makefile (EXTEND EXISTING)

# Existing targets
CUDA_PROGS := cuda_runtime_trace.bpf.o
VLLM_PROGS := vllm_marker_uprobe.bpf.o
GPU_PROGS := gpu_device_trace.bpf.o

# NEW: Common probe targets
COMMON_PROGS := network_kprobe.bpf.o \
                sched_tracepoint.bpf.o \
                mem_tracepoint.bpf.o \
                thermal_tracepoint.bpf.o

# Build all programs
all: $(CUDA_PROGS) $(VLLM_PROGS) $(GPU_PROGS) $(COMMON_PROGS)

# Common probe build rules
network_kprobe.bpf.o: programs/network_kprobe.bpf.c headers/common_probe_events.h
	$(CLANG) $(CFLAGS) -c $< -o $@

sched_tracepoint.bpf.o: programs/sched_tracepoint.bpf.c headers/common_probe_events.h
	$(CLANG) $(CFLAGS) -c $< -o $@

mem_tracepoint.bpf.o: programs/mem_tracepoint.bpf.c headers/common_probe_events.h
	$(CLANG) $(CFLAGS) -c $< -o $@

thermal_tracepoint.bpf.o: programs/thermal_tracepoint.bpf.c headers/common_probe_events.h
	$(CLANG) $(CFLAGS) -c $< -o $@
```

---

## 6. Testing Strategy

### 6.1 Unit Tests

```go
// pkg/commonmon/network_collector_test.go

package commonmon

import (
    "testing"
    "github.com/stretchr/testify/assert"
)

func TestNetworkEventParsing(t *testing.T) {
    // Test parsing ai_event_header with network data
    rawEvent := []byte{/* ... */}
    
    event, err := parseNetworkEvent(rawEvent)
    assert.NoError(t, err)
    assert.Equal(t, AI_EVENT_TCP_SENDMSG, event.EventType)
    assert.Greater(t, event.NetworkData.RTT, uint32(0))
}

func TestInferenceLatencyCorrelation(t *testing.T) {
    correlator := NewCorrelator()
    
    // Simulate request arrival
    correlator.OnTCPRecv(12345, 1000000000)  // PID, timestamp
    
    // Simulate response send
    latency, ok := correlator.OnTCPSend(12345, 1000500000)  // +500ms
    
    assert.True(t, ok)
    assert.Equal(t, 500*time.Millisecond, latency)
}
```

### 6.2 Integration Tests

```bash
#!/bin/bash
# tests/integration/common_probes_test.sh

set -e

echo "=== Common Probe Integration Test ==="

# Start agent with common probes enabled
sudo ./loxilb-agent \
    --config configs/agent_config.yaml \
    --enable-common-probes &
AGENT_PID=$!

sleep 3

# Generate network traffic
curl -s http://localhost:8080/v2/models/test/infer > /dev/null

# Check metrics
METRICS=$(curl -s http://localhost:9090/metrics)

# Verify network metrics
echo "$METRICS" | grep -q "loxilb_agent_network_latency_seconds" || {
    echo "FAIL: network latency metric missing"
    exit 1
}

# Verify derived inference metric
echo "$METRICS" | grep -q "loxilb_agent_inference_latency_seconds" || {
    echo "FAIL: inference latency metric missing"
    exit 1
}

echo "PASS: All common probe metrics present"

sudo kill $AGENT_PID
```

---

## 7. Migration Checklist

### Documentation Updates

- [ ] Update `TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md`:
  - [ ] Change `tier1_*` metrics to `loxilb_agent_*`
  - [ ] Update folder structure to match current architecture
  - [ ] Replace `tier1_event_header` with `ai_event_header` extension
  - [ ] Update Go package from `tier1mon` to `commonmon`
  - [ ] Sync ring buffer size to 8MB default

- [ ] Update `TIER1_COMMON_PROBE_DEEPDIVE.md`:
  - [ ] Update event header examples
  - [ ] Update map definitions
  - [ ] Update Go code examples with correct package names

- [ ] Update `COMMON_PROBE_REQUIREMENT.md`:
  - [ ] Add note about metrics namespace (`loxilb_agent`)
  - [ ] Document integration with existing CUDA/vLLM monitoring

### Code Changes

- [ ] Create new headers:
  - [ ] `gpu-ebpf/headers/common_probe_events.h`
  - [ ] `gpu-ebpf/headers/common_probe_maps.h`

- [ ] Create new eBPF programs:
  - [ ] `gpu-ebpf/programs/network_kprobe.bpf.c`
  - [ ] `gpu-ebpf/programs/sched_tracepoint.bpf.c`
  - [ ] `gpu-ebpf/programs/mem_tracepoint.bpf.c`
  - [ ] `gpu-ebpf/programs/thermal_tracepoint.bpf.c`

- [ ] Create Go package:
  - [ ] `pkg/commonmon/monitor.go`
  - [ ] `pkg/commonmon/network_collector.go`
  - [ ] `pkg/commonmon/sched_collector.go`
  - [ ] `pkg/commonmon/mem_collector.go`
  - [ ] `pkg/commonmon/thermal_collector.go`
  - [ ] `pkg/commonmon/correlator.go`
  - [ ] `pkg/commonmon/safety.go`

- [ ] Extend existing files:
  - [ ] `pkg/gpumon/monitor.go` - Add CommonMonitor integration
  - [ ] `pkg/gpumon/prometheus.go` - Add common probe metrics
  - [ ] `gpu-ebpf/Makefile` - Add common probe build targets

- [ ] Configuration:
  - [ ] `configs/agent_config.yaml` - Add common probe config

- [ ] Monitoring:
  - [ ] `monitoring/grafana/dashboards/network-inference.json` - New dashboard
  - [ ] `monitoring/prometheus/rules/common_probe_alerts.yaml` - New alerts

### Testing

- [ ] Unit tests for `pkg/commonmon/`
- [ ] Integration tests with Triton/vLLM
- [ ] Performance benchmarking (< 1% CPU overhead)
- [ ] Dashboard validation

---

## 8. Success Criteria

### Phase 1 (Foundation)
- ✅ Documentation synchronized with current architecture
- ✅ Header files created and compiling
- ✅ Go package structure matches existing patterns
- ✅ Build system updated

### Phase 2 (Network Probes)
- ✅ Network kprobes collecting events
- ✅ RTT histogram populated
- ✅ Inferred inference latency calculated
- ✅ Network dashboard functional

### Phase 3 (System Probes)
- ✅ Scheduler/memory/thermal probes active
- ✅ CPU utilization calculated from scheduler events
- ✅ OOM kills detected
- ✅ CPU throttling tracked

### Phase 4 (Production)
- ✅ < 1% CPU overhead validated
- ✅ Safety mechanisms prevent overruns
- ✅ 24-hour stability test passed
- ✅ Operator documentation complete

---

## 9. Risk Mitigation

| Risk | Impact | Probability | Mitigation |
|------|--------|-------------|------------|
| Kernel compatibility issues | High | Low | Use CO-RE, test on Jetson Xavier/Orin |
| Performance overhead > 1% | High | Medium | Implement safety breaker, use per-CPU maps |
| Event correlation inaccuracy | Medium | Medium | Use robust PID + timestamp correlation |
| Metric namespace confusion | Low | Low | Strict adherence to `loxilb_agent_*` |
| Ring buffer overruns | Medium | Medium | Configurable size, auto-detach on overrun |

---

## 10. Conclusion

This synchronization plan ensures Tier 1 Common Probe implementation:

1. **Maintains architectural consistency** with existing CUDA/GPU/vLLM monitoring
2. **Reuses proven patterns** (event headers, ring buffers, metrics namespace)
3. **Extends gracefully** without disrupting current production monitoring
4. **Follows established conventions** for naming, structure, and configuration
5. **Enables future Tier 2/3 expansion** without requiring refactoring

**Next Steps:**
1. Update `TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md` per this synchronization plan
2. Update `TIER1_COMMON_PROBE_DEEPDIVE.md` with synchronized architecture
3. Create foundation headers and Go packages (Phase 1)
4. Begin network probe implementation (Phase 2)

**Approval Required Before Implementation:**
- [ ] Architecture review by team
- [ ] Metrics naming convention approval
- [ ] Performance budget confirmation (< 1% CPU)
- [ ] Timeline and resource allocation
