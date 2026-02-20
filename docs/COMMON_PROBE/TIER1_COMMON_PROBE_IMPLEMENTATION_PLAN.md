# Tier 1 Common Probe Implementation Plan

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.2.0 |
| Status | Phase 1-2 Complete (Network Monitoring Operational) |
| Author | LoxiLB Team |
| Date | 2026-02-13 |
| Updated | Synchronized with current implementation |
| Target | Framework-Agnostic AI Workloads (Jetson/Physical AI) |
| Prerequisites | Linux Kernel 5.8+ (eBPF RINGBUF support) |

---

## 1. Executive Summary

This document provides the production-ready implementation plan for the **Tier 1 Common Probe** infrastructure—a framework-agnostic eBPF monitoring layer that uses **kprobes and tracepoints** (not uprobes) for kernel-level observability of AI inference workloads.

Unlike the vLLM uprobe-based instrumentation that requires application-level marker libraries, Tier 1 probes operate purely at the kernel level, requiring **zero application modifications** while providing root-cause visibility into network, CPU, memory, and thermal events that impact inference latency.

### 1.1 Goals

- **Zero application changes**: Pure kernel-level tracing without library injection
- **<1% CPU overhead**: Tier 1 probes always enabled in production
- **13 Golden Signals**: Answer "Is my AI inference healthy?" + "Which layer?" (GPU visibility in Tier 2)
- **kprobe/tracepoint focus**: Prefer kernel hooks over uprobe for stability
- **Cross-framework compatibility**: Works with vLLM, Triton, TensorFlow Serving, etc.
- **Jetson Edge support**: Optimized for NVIDIA Jetson Xavier/Orin platforms

### 1.2 Scope

| In Scope | Out of Scope |
|----------|--------------|
| Network probes (TCP/UDP/sockops) | Application-level markers (use vLLM plan) |
| CPU scheduler tracepoints | CUDA API uprobes (Tier 2) |
| Memory management events | GPU kernel profiling |
| Thermal/power tracepoints | Model accuracy metrics |
| OOM detection | Framework-specific internals |

### 1.3 Why kprobe/tracepoint Over uprobe?

| Feature | kprobe/tracepoint | uprobe |
|---------|-------------------|--------|
| **Stability** | Kernel ABI relatively stable | Userspace symbols change per version |
| **Deployment** | No library installation needed | Requires libXXX_markers.so |
| **Cross-framework** | Works with any application | Framework-specific |
| **Overhead** | Minimal (kernel-integrated) | FFI boundary crossing |
| **Attach/Detach** | Safe, no process restart | Usually safe |
| **Visibility** | System-wide events | Single process/library |

**Decision**: Tier 1 uses kprobe/tracepoint for infrastructure-level metrics. Tier 2+ can use uprobes for application-specific metrics when needed.

**⚠️ Critical Trade-off: GPU Sync Visibility**

**COMMON_PROBE_REQUIREMENT.md marks `cudaDeviceSynchronize` as Tier 1 (🔴), but Tier 1 implementation excludes it.**

**Why this deviation is correct:**
- **Jetson Fragility:** JetPack 5 (CUDA 11.x) vs JetPack 6 (CUDA 12.x) have different libcudart.so symbol mangling
- **Stability First:** Production agents must survive JetPack upgrades without recompilation
- **Trade-off:** We **lose visibility** into "GPU blocked" states in Tier 1, but **gain system stability**

**Mitigation:**
- Tier 2 implements CUDA uprobes with runtime symbol resolution and graceful degradation
- Tier 1 can infer GPU issues indirectly: high `inference_latency` + low `cpu_utilization` + no `network_errors` = likely GPU bottleneck
- Operators use Tier 1 for health checks, enable Tier 2 for GPU root cause analysis

---

## 2. Architecture Overview

### 2.1 High-Level Integration

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         AI Inference Node (Jetson/GPU Server)               │
│                                                                             │
│  ┌───────────────────┐  ┌──────────────────┐  ┌─────────────────────────┐   │
│  │  Triton Server    │  │  vLLM Process    │  │  TensorFlow Serving     │   │
│  │  (PID: 1234)      │  │  (PID: 5678)     │  │  (PID: 9012)            │   │
│  └─────────┬─────────┘  └────────┬─────────┘  └───────────┬─────────────┘   │
│            │                     │                        │                 │
│            └─────────────────────┼────────────────────────┘                 │
│                                  │                                          │
│                                  ▼ Kernel Syscall Interface                 │
│  ┌───────────────────────────────────────────────────────────────────────┐  │
│  │                     Linux Kernel (eBPF Probes)                        │  │
│  │                                                                       │  │
│  │  ┌─────────────────┐  ┌─────────────────┐  ┌────────────────────┐     │  │
│  │  │ Network Probes  │  │ Scheduler Probes│  │ Memory Probes      │     │  │
│  │  │ • tcp_sendmsg   │  │ • sched_switch  │  │ • oom:oom_kill     │     │  │
│  │  │ • tcp_recvmsg   │  │ • sched_wakeup  │  │ (Tier 1)           │     │  │
│  │  │ • sockops:RTT   │  │                 │  │                    │     │  │
│  │  └────────┬────────┘  └────────┬────────┘  └─────────┬──────────┘     │  │
│  │           │                    │                     │                │  │
│  │  ┌────────┴────────────────────┴─────────────────────┴──────────┐     │  │
│  │  │                 Tier1 Ring Buffer (16MB)                     │     │  │
│  │  │                 BPF_MAP_TYPE_RINGBUF                         │     │  │
│  │  └──────────────────────────┬───────────────────────────────────┘     │  │
│  └─────────────────────────────┼─────────────────────────────────────────┘  │
│                                │ perf_buffer poll                           │
└────────────────────────────────┼────────────────────────────────────────────┘
                                 │
                                 ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                      Go Agent (loxilb-ebpf-agent)                           │
│                                                                             │
│  ┌─────────────────┐  ┌──────────────────┐  ┌─────────────────────────┐     │
│  │ Tier1Monitor    │→ │ MetricsAggregator│→ │ Prometheus Exporter     │     │
│  │ (Ring Buffer    │  │ (PID Correlation)│  │ (:9090/metrics)         │     │
│  │  Consumer)      │  │                  │  │                         │     │
│  └─────────────────┘  └──────────────────┘  │ inference_latency_p99   │     │
│                                             │ network_latency_p99     │     │
│                                             │ cpu_throttle_events     │     │
│                                             │ memory_oom_kills        │     │
│                                             └─────────────────────────┘     │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 2.2 Folder Structure

```
loxilb-ebpf-agent/
├── gpu-ebpf/
│   ├── headers/
│   │   ├── ai_framework_common.bpf.h ← EXISTING: Common event framework
│   │   ├── gpu_trace_events.h        ← EXISTING: CUDA event definitions
│   │   ├── common_probe_events.h     ← IMPLEMENTED: Network/sched/mem event types
│   │   ├── common_probe_maps.h       ← IMPLEMENTED: Shared maps (ring buffer, stats)
│   │   ├── tier1_network.bpf.h       ← IMPLEMENTED: Network probe helpers
│   │   ├── tier1_sched.bpf.h         ← READY: Scheduler probe helpers
│   │   ├── tier1_memory.bpf.h        ← READY: Memory probe helpers
│   │   └── tier1_thermal.bpf.h       ← READY: Thermal probe helpers
│   │
│   ├── programs/
│   │   ├── cuda_runtime_trace.bpf.c  ← EXISTING: CUDA monitoring (complete)
│   │   ├── vllm_marker_uprobe.bpf.c  ← EXISTING: vLLM monitoring (complete)
│   │   ├── network_kprobe.bpf.c      ← IMPLEMENTED: TCP kprobes (Phase 2 ✅)
│   │   ├── network_sockops.bpf.c     ← IMPLEMENTED: Sockops RTT tracking (Phase 2 ✅)
│   │   ├── sched_tracepoint.bpf.c    ← PLANNED: Scheduler tracepoints (Phase 3)
│   │   ├── mem_tracepoint.bpf.c      ← PLANNED: Memory/OOM tracepoints (Phase 4)
│   │   └── thermal_tracepoint.bpf.c  ← PLANNED: Thermal/power tracepoints (Phase 5)
│   │
│   └── Makefile                       ← IMPLEMENTED: Auto-discovery build
│
├── pkg/
│   ├── gpumon/                        ← EXISTING: GPU device monitoring
│   │   ├── monitor.go                ← Main orchestrator
│   │   ├── common_probe_monitor_wrapper.go ← IMPLEMENTED: Integration wrapper
│   │   ├── prometheus.go             ← EXTENDED: Common probe metrics
│   │   ├── cuda_monitor.go
│   │   └── nvml_collector.go
│   │
│   ├── aimon/                         ← EXISTING: AI framework monitoring
│   │   └── vllm_monitor.go
│   │
│   └── commonmon/                     ← IMPLEMENTED: System-level monitoring (Phase 1-2 ✅)
│       ├── monitor.go                ← Main orchestrator with libbpf CGO
│       ├── bpf_reader.go             ← Ring buffer reader
│       ├── collectors.go             ← Network/sched/mem/thermal event processing
│       ├── events.go                 ← Event parsing structures
│       ├── connection_tracker.go     ← TCP connection state tracking
│       ├── metrics.go                ← Prometheus metrics (50+ metrics)
│       ├── safety.go                 ← Runtime safety mechanisms
│       └── *_test.go                 ← Unit tests
```

---

## 3. Tier 1 Golden Signals (13 Metrics)

### 3.1 Metric Summary

These 13 metrics answer: **"Is my AI inference healthy?"** (GPU metrics deferred to Tier 2 for stability)

| # | Category | Metric | Probe Type | Alert Threshold |
|---|----------|--------|------------|-----------------|
| **Latency (1)** |
| 1 | Latency | `loxilb_agent_inference_latency_p99_ms` | Derived | >10ms (Physical AI), >100ms (General) |
| **Errors (2)** |
| 2 | Error | `loxilb_agent_inference_errors_total` | Derived | >0 errors/min |
| 3 | Error | `loxilb_agent_inference_timeout_total` | Derived | >0 timeouts/min |
| **Throughput (1)** |
| 4 | Throughput | `loxilb_agent_inference_requests_per_sec` | Derived | < expected QPS |
| **Saturation (4)** |
| 5 | Saturation | `loxilb_agent_inference_queue_depth` | App-level (optional) | >100 requests |
| 6 | Saturation | `loxilb_agent_cpu_utilization_percent` | `/proc/stat` | >80% sustained |
| 7 | Saturation | `loxilb_agent_gpu_memory_used_percent` | NVML (existing) | >90% |
| 8 | Saturation | `loxilb_agent_memory_available_bytes` | `/proc/meminfo` | <500MB |
| **Network Health (3)** |
| 9 | Network | `loxilb_agent_network_latency_p99_ms` | `sockops:RTT_CB` | p99 >5ms |
| 10 | Network | `loxilb_agent_network_errors_total` | `kprobe:tcp_*` | >0 errors/min |
| 11 | Network | `loxilb_agent_network_connections_active` | `sockops:STATE_CB` | >10000 |
| **System Health (2)** |
| 12 | System | `loxilb_agent_cpu_throttle_events_total` | `tracepoint:power:cpu_frequency` | >0 events/min |
| 13 | System | `loxilb_agent_memory_oom_kills_total` | `tracepoint:oom:oom_kill` | >0 kills |

**⚠️ GPU Metrics Excluded from Tier 1:**
- `gpu_kernel_execution_time_p99_ms` - Requires CUDA uprobes (Tier 2)
- `gpu_malloc_failures_total` - Requires CUDA uprobes (Tier 2)

**Rationale:** CUDA Runtime API uprobes are fragile on Jetson due to JetPack versioning (CUDA 11 vs 12 symbol mangling). Tier 1 focuses on kernel-level stability. GPU visibility added in Tier 2.

### 3.2 Probe-to-Metric Mapping

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ Tier 1 Probes → Metrics Pipeline                                            │
│                                                                             │
│  ┌────────────────────┐                                                     │
│  │ sockops:RTT_CB     │───────────► loxilb_agent_network_latency_p99_ms      │
│  │ (TCP RTT samples)  │                                                     │
│  └────────────────────┘                                                     │
│                                                                             │
│  ┌────────────────────┐                                                     │
│  │ kprobe:tcp_sendmsg │───┐                                                 │
│  │ kprobe:tcp_recvmsg │───┼───────► loxilb_agent_inference_latency_p99_ms   │
│  └────────────────────┘   │         (correlated by PID + timestamp)         │
│                           │                                                 │
│  ┌────────────────────┐   │                                                 │
│  │ kprobe:tcp_retrans │───┼───────► loxilb_agent_network_errors_total       │
│  │ kprobe:tcp_write_e │───┘                                                 │
│  └────────────────────┘                                                     │
│                                                                             │
│  ┌────────────────────┐                                                     │
│  │ tracepoint:        │                                                     │
│  │ sched:sched_switch │───────────► loxilb_agent_sched_runqueue_latency     │
│  │ sched:sched_wakeup │                                                     │
│  └────────────────────┘                                                     │
│                                                                             │
│  ┌────────────────────┐                                                     │
│  │ tracepoint:        │                                                     │
│  │ oom:oom_kill       │───────────► loxilb_agent_memory_oom_kills_total     │
│  └────────────────────┘                                                     │
│                                                                             │
│  ┌────────────────────┐                                                     │
│  │ tracepoint:        │                                                     │
│  │ power:cpu_frequency│───────────► loxilb_agent_cpu_throttle_events_total  │
│  │ thermal:zone_trip  │                                                     │
│  └────────────────────┘                                                     │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 4. eBPF Program Design

### 4.1 Common Event Header

```c
// gpu-ebpf/headers/common_probe_events.h

#ifndef COMMON_PROBE_EVENTS_H
#define COMMON_PROBE_EVENTS_H

#include "ai_framework_common.bpf.h"

// Extend existing framework types for system-level probes
#define AI_FRAMEWORK_NETWORK_PROBE  10
#define AI_FRAMEWORK_SCHED_PROBE    11
#define AI_FRAMEWORK_MEMORY_PROBE   12
#define AI_FRAMEWORK_THERMAL_PROBE  13

// Event types for common probes (using ai_event_header.event_type)
enum common_probe_event_type {
    // Network events (0x10-0x1F)
    TIER1_NET_TCP_RTT           = 0x10,
    TIER1_NET_TCP_SEND          = 0x11,
    TIER1_NET_TCP_RECV          = 0x12,
    TIER1_NET_TCP_RETRANS       = 0x13,
    TIER1_NET_TCP_ERROR         = 0x14,
    TIER1_NET_CONN_STATE        = 0x15,

    // Scheduler events (0x20-0x2F)
    TIER1_SCHED_SWITCH          = 0x20,
    TIER1_SCHED_WAKEUP          = 0x21,

    // Memory events (0x30-0x3F)
    TIER1_MEM_OOM_KILL          = 0x30,
    TIER1_MEM_PAGE_FAULT        = 0x31,

    // Thermal/Power events (0x40-0x4F)
    TIER1_THERMAL_CPU_FREQ      = 0x40,
    TIER1_THERMAL_ZONE_TRIP     = 0x41,
};

// Common event header (32 bytes, cache-line friendly)
struct tier1_event_header {
    __u64 timestamp_ns;      // bpf_ktime_get_ns()
    __u32 pid;               // Process ID
    __u32 tid;               // Thread ID
    __u8  event_type;        // tier1_event_type
    __u8  cpu_id;            // CPU where event occurred
    __u8  reserved[2];
    __u32 event_flags;       // Event-specific flags
    __u64 correlation_id;    // For request correlation
} __attribute__((packed));

// Ring buffer map definition (shared by all common probe programs)
// Defined in common_probe_maps.h
#ifndef COMMON_PROBE_RINGBUF_SIZE
#define COMMON_PROBE_RINGBUF_SIZE (8 * 1024 * 1024)  // 8MB default, configurable
#endif

struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, COMMON_PROBE_RINGBUF_SIZE);
} common_probe_events SEC(".maps");

// Per-CPU statistics map (lock-free counters)
struct tier1_stats {
    __u64 events_total;
    __u64 events_dropped;
    __u64 network_bytes_sent;
    __u64 network_bytes_recv;
    __u64 tcp_retrans_count;
    __u64 oom_kill_count;
    __u64 cpu_throttle_count;
    __u64 reserved[9];  // Pad to 128 bytes
};

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, struct tier1_stats);
} tier1_stats_map SEC(".maps");

// PID filter map (optional: trace only specific processes)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, __u32);    // PID
    __type(value, __u8);   // 1 = trace, 0 = ignore
} common_probe_pid_filter SEC(".maps");

// Helper: Check if PID should be traced
static __always_inline bool common_probe_should_trace_pid(__u32 pid) {
    // If filter map is empty, trace all
    __u8 *enabled = bpf_map_lookup_elem(&common_probe_pid_filter, &pid);
    return enabled == NULL || *enabled != 0;
}

// Helper: Get current stats
static __always_inline struct common_probe_stats *common_probe_get_stats(void) {
    __u32 key = 0;
    return bpf_map_lookup_elem(&common_probe_stats_map, &key);
}

#endif // TIER1_COMMON_BPF_H
```

### 4.2 Network Probe Implementation

```c
// gpu-ebpf/programs/network_kprobe.bpf.c

#include "ai_framework_common.bpf.h"
#include "common_probe_events.h"
#include "common_probe_maps.h"

char LICENSE[] SEC("license") = "GPL";

// ============================================================
// TCP RTT Tracking via sockops (Most Efficient)
// ============================================================

SEC("sockops")
int common_probe_sockops(struct bpf_sock_ops *skops)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    if (!tier1_should_trace_pid(pid))
        return SK_PASS;

    switch (skops->op) {
    case BPF_SOCK_OPS_RTT_CB:
        // RTT measured in microseconds
        {
            struct tier1_net_rtt_event *evt;
            evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
            if (!evt)
                return SK_PASS;

            evt->hdr.timestamp_ns = bpf_ktime_get_ns();
            evt->hdr.pid = pid;
            evt->hdr.tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
            evt->hdr.event_type = TIER1_NET_TCP_RTT;
            evt->hdr.cpu_id = bpf_get_smp_processor_id();

            evt->rtt_us = skops->srtt_us >> 3;  // Smoothed RTT
            evt->rtt_var_us = skops->rtt_min;
            evt->local_port = skops->local_port;
            evt->remote_port = bpf_ntohl(skops->remote_port) >> 16;

            bpf_ringbuf_submit(evt, 0);

            // Update stats
            struct tier1_stats *stats = tier1_get_stats();
            if (stats)
                __sync_fetch_and_add(&stats->events_total, 1);
        }
        break;

    case BPF_SOCK_OPS_RETRANS_CB:
        // Retransmission detected
        {
            struct tier1_net_retrans_event *evt;
            evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
            if (!evt)
                return SK_PASS;

            evt->hdr.timestamp_ns = bpf_ktime_get_ns();
            evt->hdr.pid = pid;
            evt->hdr.event_type = TIER1_NET_TCP_RETRANS;
            evt->retrans_count = skops->total_retrans;

            bpf_ringbuf_submit(evt, 0);

            // Update stats
            struct tier1_stats *stats = tier1_get_stats();
            if (stats)
                __sync_fetch_and_add(&stats->tcp_retrans_count, 1);
        }
        break;

    case BPF_SOCK_OPS_STATE_CB:
        // Connection state change
        {
            struct tier1_net_state_event *evt;
            evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
            if (!evt)
                return SK_PASS;

            evt->hdr.timestamp_ns = bpf_ktime_get_ns();
            evt->hdr.pid = pid;
            evt->hdr.event_type = TIER1_NET_CONN_STATE;
            evt->old_state = skops->args[0];
            evt->new_state = skops->args[1];

            bpf_ringbuf_submit(evt, 0);
        }
        break;
    }

    return SK_PASS;
}

// ============================================================
// TCP Send/Receive kprobes (Latency Correlation)
// ============================================================

SEC("kprobe/tcp_sendmsg")
int BPF_KPROBE(common_probe_tcp_sendmsg, struct sock *sk, struct msghdr *msg, size_t size)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    if (!tier1_should_trace_pid(pid))
        return 0;

    struct tier1_net_io_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = pid;
    evt->hdr.tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    evt->hdr.event_type = TIER1_NET_TCP_SEND;
    evt->hdr.cpu_id = bpf_get_smp_processor_id();

    evt->bytes = size;
    evt->direction = 1;  // Send

    // Extract connection info
    struct inet_sock *inet = (struct inet_sock *)sk;
    evt->local_port = BPF_CORE_READ(inet, inet_sport);
    evt->remote_port = BPF_CORE_READ(inet, inet_dport);

    bpf_ringbuf_submit(evt, 0);

    // Update stats
    struct tier1_stats *stats = tier1_get_stats();
    if (stats)
        __sync_fetch_and_add(&stats->network_bytes_sent, size);

    return 0;
}

SEC("kprobe/tcp_recvmsg")
int BPF_KPROBE(common_probe_tcp_recvmsg, struct sock *sk, struct msghdr *msg,
               size_t len, int flags, int *addr_len)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    if (!tier1_should_trace_pid(pid))
        return 0;

    struct tier1_net_io_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = pid;
    evt->hdr.event_type = TIER1_NET_TCP_RECV;
    evt->bytes = len;
    evt->direction = 0;  // Receive

    bpf_ringbuf_submit(evt, 0);

    // Update stats
    struct tier1_stats *stats = tier1_get_stats();
    if (stats)
        __sync_fetch_and_add(&stats->network_bytes_recv, len);

    return 0;
}

// ============================================================
// TCP Error Tracking (Tier 2 but often needed)
// ============================================================

SEC("kprobe/tcp_retransmit_skb")
int BPF_KPROBE(common_probe_tcp_retransmit, struct sock *sk, struct sk_buff *skb, int segs)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    struct tier1_net_retrans_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = pid;
    evt->hdr.event_type = TIER1_NET_TCP_RETRANS;
    evt->retrans_count = segs;

    bpf_ringbuf_submit(evt, 0);

    struct tier1_stats *stats = tier1_get_stats();
    if (stats)
        __sync_fetch_and_add(&stats->tcp_retrans_count, segs);

    return 0;
}
```

### 4.3 Scheduler Probe Implementation

```c
// gpu-ebpf/programs/sched_tracepoint.bpf.c

#include "ai_framework_common.bpf.h"
#include "common_probe_events.h"
#include "common_probe_maps.h"

char LICENSE[] SEC("license") = "GPL";

// Track process wakeup timestamps for runqueue latency calculation
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, __u32);    // PID
    __type(value, __u64);  // Wakeup timestamp
} common_probe_wakeup_ts SEC(".maps");

// ============================================================
// Scheduler Switch Tracepoint
// ============================================================

SEC("tracepoint/sched/sched_switch")
int common_probe_sched_switch(struct trace_event_raw_sched_switch *ctx)
{
    __u32 prev_pid = ctx->prev_pid;
    __u32 next_pid = ctx->next_pid;
    __u64 ts = bpf_ktime_get_ns();

    // Calculate runqueue latency for next_pid
    __u64 *wakeup_ts = bpf_map_lookup_elem(&tier1_wakeup_ts, &next_pid);
    if (wakeup_ts) {
        __u64 runqueue_latency_ns = ts - *wakeup_ts;

        // Only emit if traced PID and significant latency (>100us)
        if (tier1_should_trace_pid(next_pid) && runqueue_latency_ns > 100000) {
            struct tier1_sched_event *evt;
            evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
            if (evt) {
                evt->hdr.timestamp_ns = ts;
                evt->hdr.pid = next_pid;
                evt->hdr.event_type = TIER1_SCHED_SWITCH;
                evt->hdr.cpu_id = bpf_get_smp_processor_id();

                evt->prev_pid = prev_pid;
                evt->runqueue_latency_ns = runqueue_latency_ns;
                evt->prev_state = ctx->prev_state;

                bpf_ringbuf_submit(evt, 0);
            }
        }

        // Remove from wakeup tracking
        bpf_map_delete_elem(&tier1_wakeup_ts, &next_pid);
    }

    return 0;
}

// ============================================================
// Scheduler Wakeup Tracepoint
// ============================================================

SEC("tracepoint/sched/sched_wakeup")
int common_probe_sched_wakeup(struct trace_event_raw_sched_wakeup *ctx)
{
    __u32 pid = ctx->pid;

    if (!tier1_should_trace_pid(pid))
        return 0;

    __u64 ts = bpf_ktime_get_ns();
    bpf_map_update_elem(&tier1_wakeup_ts, &pid, &ts, BPF_ANY);

    return 0;
}

// Also capture wakeup_new for newly created processes
SEC("tracepoint/sched/sched_wakeup_new")
int common_probe_sched_wakeup_new(struct trace_event_raw_sched_wakeup *ctx)
{
    __u32 pid = ctx->pid;
    __u64 ts = bpf_ktime_get_ns();
    bpf_map_update_elem(&tier1_wakeup_ts, &pid, &ts, BPF_ANY);
    return 0;
}
```

### 4.4 Memory Probe Implementation

```c
// gpu-ebpf/programs/mem_tracepoint.bpf.c

#include "ai_framework_common.bpf.h"
#include "common_probe_events.h"
#include "common_probe_maps.h"

char LICENSE[] SEC("license") = "GPL";

// ============================================================
// OOM Kill Tracepoint (Critical - Always Enabled)
// ============================================================

SEC("tracepoint/oom/oom_kill")
int common_probe_oom_kill(struct trace_event_raw_oom_kill *ctx)
{
    struct mem_oom_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = ctx->pid;
    evt->hdr.event_type = TIER1_MEM_OOM_KILL;
    evt->hdr.cpu_id = bpf_get_smp_processor_id();
    evt->hdr.event_flags = 0x01;  // Critical event

    // Copy process name (up to 16 chars)
    bpf_probe_read_kernel_str(evt->comm, sizeof(evt->comm), ctx->comm);

    evt->oom_score_adj = ctx->oom_score_adj;
    evt->total_vm_kb = ctx->total_vm;
    evt->anon_rss_kb = ctx->anon_rss;
    evt->file_rss_kb = ctx->file_rss;

    bpf_ringbuf_submit(evt, 0);

    // Update stats
    struct tier1_stats *stats = tier1_get_stats();
    if (stats)
        __sync_fetch_and_add(&stats->oom_kill_count, 1);

    return 0;
}

// ============================================================
// Page Fault Tracepoint (Tier 2 - Diagnostics)
// ============================================================

SEC("tracepoint/exceptions/page_fault_user")
int common_probe_page_fault_user(struct trace_event_raw_page_fault_user *ctx)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;

    if (!tier1_should_trace_pid(pid))
        return 0;

    struct tier1_mem_fault_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = pid;
    evt->hdr.event_type = TIER1_MEM_PAGE_FAULT;

    evt->address = ctx->address;
    evt->error_code = ctx->error_code;

    bpf_ringbuf_submit(evt, 0);

    return 0;
}
```

### 4.5 Thermal/Power Probe Implementation

```c
// gpu-ebpf/programs/thermal_tracepoint.bpf.c

#include "ai_framework_common.bpf.h"
#include "common_probe_events.h"
#include "common_probe_maps.h"

char LICENSE[] SEC("license") = "GPL";

// ============================================================
// CPU Frequency Change (Thermal Throttling Detection)
// ============================================================

// Track previous frequency per CPU
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, __u32);  // Previous frequency in kHz
} tier1_prev_freq SEC(".maps");

SEC("tracepoint/power/cpu_frequency")
int common_probe_cpu_frequency(struct trace_event_raw_cpu_frequency *ctx)
{
    __u32 cpu_id = ctx->cpu_id;
    __u32 new_freq = ctx->state;  // Frequency in kHz

    // Get previous frequency
    __u32 key = 0;
    __u32 *prev_freq = bpf_map_lookup_elem(&tier1_prev_freq, &key);
    __u32 old_freq = prev_freq ? *prev_freq : 0;

    // Only emit event if frequency decreased (throttling)
    if (old_freq > 0 && new_freq < old_freq) {
        struct tier1_thermal_event *evt;
        evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
        if (evt) {
            evt->hdr.timestamp_ns = bpf_ktime_get_ns();
            evt->hdr.pid = 0;  // System-level event
            evt->hdr.event_type = TIER1_THERMAL_CPU_FREQ;
            evt->hdr.cpu_id = cpu_id;

            evt->cpu_id = cpu_id;
            evt->old_freq_khz = old_freq;
            evt->new_freq_khz = new_freq;
            evt->throttle_reason = (old_freq - new_freq > old_freq / 4) ? 1 : 0;

            bpf_ringbuf_submit(evt, 0);

            // Update stats
            struct tier1_stats *stats = tier1_get_stats();
            if (stats)
                __sync_fetch_and_add(&stats->cpu_throttle_count, 1);
        }
    }

    // Update previous frequency
    __u32 update_key = 0;
    bpf_map_update_elem(&tier1_prev_freq, &update_key, &new_freq, BPF_ANY);

    return 0;
}

// ============================================================
// Thermal Zone Trip (Temperature Threshold Crossed)
// ============================================================

SEC("tracepoint/thermal/thermal_zone_trip")
int common_probe_thermal_zone_trip(struct trace_event_raw_thermal_zone_trip *ctx)
{
    struct thermal_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.pid = 0;  // System-level event
    evt->hdr.event_type = TIER1_THERMAL_ZONE_TRIP;
    evt->hdr.event_flags = 0x01;  // Critical event

    evt->zone_id = ctx->id;
    evt->temperature = ctx->temp;
    evt->trip_type = ctx->trip;
    evt->trip_temp = ctx->trip_temp;

    bpf_ringbuf_submit(evt, 0);

    return 0;
}
```

---

## 5. Go Monitor Implementation

### 5.1 Main Tier 1 Monitor

```go
// pkg/commonmon/monitor.go

package commonmon

import (
    "context"
    "fmt"
    "sync"
    "time"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/ringbuf"
    "github.com/prometheus/client_golang/prometheus"
)

// CommonMonitorConfig configures the common probe monitor
type CommonMonitorConfig struct {
    // Enable specific probe categories
    EnableNetwork  bool
    EnableSched    bool
    EnableMemory   bool
    EnableThermal  bool

    // PID filtering (empty = trace all)
    TracePIDs []uint32

    // Ring buffer size (default 16MB)
    RingBufferSizeMB int

    // Safety breaker settings
    MaxEventRatePerSec uint64
    MaxProbeRuntimeUs  uint64

    // Metrics namespace
    MetricsNamespace string
}

// DefaultCommonMonitorConfig returns the default configuration
func DefaultCommonMonitorConfig() *CommonMonitorConfig {
    return &CommonMonitorConfig{
        EnableNetwork:      true,
        EnableSched:        true,
        EnableMemory:       true,
        EnableThermal:      true,
        TracePIDs:          nil,  // Trace all
        RingBufferSizeMB:   16,
        MaxEventRatePerSec: 100000,
        MaxProbeRuntimeUs:  50,
        MetricsNamespace:   "tier1",
    }
}

// CommonMonitor manages common probe eBPF programs
type CommonMonitor struct {
    config *CommonMonitorConfig

    // eBPF objects
    objs    *tier1Objects
    links   []link.Link
    reader  *ringbuf.Reader

    // Sub-monitors
    networkMon *NetworkMonitor
    schedMon   *SchedMonitor
    memoryMon  *MemoryMonitor
    thermalMon *ThermalMonitor

    // Metrics
    metrics *Tier1Metrics

    // Control
    ctx    context.Context
    cancel context.CancelFunc
    wg     sync.WaitGroup
    mu     sync.RWMutex

    // Safety
    safetyBreaker *SafetyBreaker
}

// NewCommonMonitor creates a new common probe monitor
func NewCommonMonitor(config *CommonMonitorConfig) (*CommonMonitor, error) {
    if config == nil {
        config = DefaultTier1Config()
    }

    ctx, cancel := context.WithCancel(context.Background())

    m := &Tier1Monitor{
        config:        config,
        ctx:           ctx,
        cancel:        cancel,
        safetyBreaker: NewSafetyBreaker(config.MaxEventRatePerSec, config.MaxProbeRuntimeUs),
    }

    // Initialize metrics
    m.metrics = NewTier1Metrics(config.MetricsNamespace)

    return m, nil
}

// Start loads eBPF programs and starts event processing
func (m *Tier1Monitor) Start() error {
    m.mu.Lock()
    defer m.mu.Unlock()

    // Load eBPF objects
    var err error
    m.objs, err = loadTier1Objects()
    if err != nil {
        return fmt.Errorf("failed to load Tier1 eBPF objects: %w", err)
    }

    // Setup PID filter if specified
    if len(m.config.TracePIDs) > 0 {
        for _, pid := range m.config.TracePIDs {
            enabled := uint8(1)
            if err := m.objs.Tier1PidFilter.Put(pid, enabled); err != nil {
                return fmt.Errorf("failed to add PID %d to filter: %w", pid, err)
            }
        }
    }

    // Attach probes based on configuration
    if m.config.EnableNetwork {
        if err := m.attachNetworkProbes(); err != nil {
            return fmt.Errorf("failed to attach network probes: %w", err)
        }
        m.networkMon = NewNetworkMonitor(m.metrics)
    }

    if m.config.EnableSched {
        if err := m.attachSchedProbes(); err != nil {
            return fmt.Errorf("failed to attach scheduler probes: %w", err)
        }
        m.schedMon = NewSchedMonitor(m.metrics)
    }

    if m.config.EnableMemory {
        if err := m.attachMemoryProbes(); err != nil {
            return fmt.Errorf("failed to attach memory probes: %w", err)
        }
        m.memoryMon = NewMemoryMonitor(m.metrics)
    }

    if m.config.EnableThermal {
        if err := m.attachThermalProbes(); err != nil {
            return fmt.Errorf("failed to attach thermal probes: %w", err)
        }
        m.thermalMon = NewThermalMonitor(m.metrics)
    }

    // Open ring buffer reader
    m.reader, err = ringbuf.NewReader(m.objs.Tier1Events)
    if err != nil {
        m.cleanup()
        return fmt.Errorf("failed to create ring buffer reader: %w", err)
    }

    // Start event processing goroutine
    m.wg.Add(1)
    go m.processEvents()

    // Start safety breaker monitoring
    m.wg.Add(1)
    go m.safetyBreaker.Monitor(m.ctx, m.detachAllProbes)

    return nil
}

// processEvents reads events from the ring buffer and dispatches to sub-monitors
func (m *Tier1Monitor) processEvents() {
    defer m.wg.Done()

    for {
        select {
        case <-m.ctx.Done():
            return
        default:
        }

        record, err := m.reader.Read()
        if err != nil {
            if err == ringbuf.ErrClosed {
                return
            }
            m.metrics.eventsDropped.Inc()
            continue
        }

        // Check safety breaker
        if !m.safetyBreaker.AllowEvent() {
            m.metrics.eventsDropped.Inc()
            continue
        }

        // Parse event header
        if len(record.RawSample) < 32 {
            m.metrics.eventsDropped.Inc()
            continue
        }

        eventType := record.RawSample[16]  // offset of event_type in header

        // Dispatch to appropriate sub-monitor
        switch {
        case eventType >= 0x10 && eventType <= 0x1F:
            if m.networkMon != nil {
                m.networkMon.ProcessEvent(record.RawSample)
            }
        case eventType >= 0x20 && eventType <= 0x2F:
            if m.schedMon != nil {
                m.schedMon.ProcessEvent(record.RawSample)
            }
        case eventType >= 0x30 && eventType <= 0x3F:
            if m.memoryMon != nil {
                m.memoryMon.ProcessEvent(record.RawSample)
            }
        case eventType >= 0x40 && eventType <= 0x4F:
            if m.thermalMon != nil {
                m.thermalMon.ProcessEvent(record.RawSample)
            }
        }

        m.metrics.eventsProcessed.Inc()
    }
}

// Stop gracefully shuts down the monitor
func (m *Tier1Monitor) Stop() error {
    m.cancel()

    // Close ring buffer reader
    if m.reader != nil {
        m.reader.Close()
    }

    // Wait for goroutines
    m.wg.Wait()

    // Cleanup eBPF resources
    m.cleanup()

    return nil
}

// cleanup releases all eBPF resources
func (m *Tier1Monitor) cleanup() {
    m.mu.Lock()
    defer m.mu.Unlock()

    // Detach all links
    for _, l := range m.links {
        l.Close()
    }
    m.links = nil

    // Close eBPF objects
    if m.objs != nil {
        m.objs.Close()
        m.objs = nil
    }
}

// detachAllProbes is called by safety breaker when limits exceeded
func (m *Tier1Monitor) detachAllProbes() {
    m.mu.Lock()
    defer m.mu.Unlock()

    for _, l := range m.links {
        l.Close()
    }
    m.links = nil

    m.metrics.safetyBreakerTriggered.Inc()
}

// Metrics returns the Prometheus metrics registry
func (m *Tier1Monitor) Metrics() []prometheus.Collector {
    return m.metrics.Collectors()
}
```

### 5.2 Prometheus Metrics

```go
// pkg/commonmon/metrics.go
// Note: Metrics are registered in existing pkg/gpumon/prometheus.go
// This file defines collector interfaces for common probe data

package commonmon

import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)

// CommonProbeMetrics holds references to metrics in gpumon.PrometheusExporter
// All metrics use namespace "loxilb_agent" for consistency
type CommonProbeMetrics struct {
    namespace string  // "loxilb_agent"

    // Internal counters
    eventsProcessed          prometheus.Counter
    eventsDropped            prometheus.Counter
    safetyBreakerTriggered   prometheus.Counter

    // ============================================================
    // Tier 1 Golden Signals (15 metrics)
    // ============================================================

    // Network Health (3)
    networkLatencyP99        *prometheus.HistogramVec
    networkErrorsTotal       *prometheus.CounterVec
    networkConnectionsActive prometheus.Gauge

    // System Health (2)
    cpuThrottleEventsTotal   prometheus.Counter
    memoryOOMKillsTotal      prometheus.Counter

    // Saturation (derived from /proc, but tracked here)
    cpuUtilizationPercent    prometheus.Gauge
    systemMemoryAvailableMB  prometheus.Gauge
}

// NewCommonProbeMetrics creates the metrics registry
func NewCommonProbeMetrics(namespace string) *CommonProbeMetrics {
    if namespace == "" {
        namespace = "loxilb_agent"
    }

    m := &Tier1Metrics{
        namespace: namespace,

        // Internal
        eventsProcessed: prometheus.NewCounter(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "events_processed_total",
            Help:      "Total Tier 1 events processed",
        }),
        eventsDropped: prometheus.NewCounter(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "events_dropped_total",
            Help:      "Total Tier 1 events dropped",
        }),
        safetyBreakerTriggered: prometheus.NewCounter(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "safety_breaker_triggered_total",
            Help:      "Times safety breaker triggered probe detachment",
        }),

        // Network Health
        networkLatencyP99: prometheus.NewHistogramVec(prometheus.HistogramOpts{
            Namespace: namespace,
            Name:      "network_latency_ms",
            Help:      "TCP RTT latency in milliseconds",
            Buckets:   []float64{0.1, 0.5, 1, 2, 5, 10, 25, 50, 100, 250, 500, 1000},
        }, []string{"node", "direction"}),

        networkErrorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "network_errors_total",
            Help:      "Total network errors by type",
        }, []string{"node", "error_type"}),

        networkConnectionsActive: prometheus.NewGauge(prometheus.GaugeOpts{
            Namespace: namespace,
            Name:      "network_connections_active",
            Help:      "Number of active TCP connections",
        }),

        // System Health
        cpuThrottleEventsTotal: prometheus.NewCounter(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "cpu_throttle_events_total",
            Help:      "Total CPU thermal throttling events",
        }),

        memoryOOMKillsTotal: prometheus.NewCounter(prometheus.CounterOpts{
            Namespace: namespace,
            Name:      "memory_oom_kills_total",
            Help:      "Total OOM killer invocations",
        }),

        // Saturation
        cpuUtilizationPercent: prometheus.NewGauge(prometheus.GaugeOpts{
            Namespace: namespace,
            Name:      "cpu_utilization_percent",
            Help:      "Current CPU utilization percentage",
        }),

        systemMemoryAvailableMB: prometheus.NewGauge(prometheus.GaugeOpts{
            Namespace: namespace,
            Name:      "system_memory_available_mb",
            Help:      "Available system memory in MB",
        }),
    }

    return m
}

// Collectors returns all metrics for registration
func (m *Tier1Metrics) Collectors() []prometheus.Collector {
    return []prometheus.Collector{
        m.eventsProcessed,
        m.eventsDropped,
        m.safetyBreakerTriggered,
        m.networkLatencyP99,
        m.networkErrorsTotal,
        m.networkConnectionsActive,
        m.cpuThrottleEventsTotal,
        m.memoryOOMKillsTotal,
        m.cpuUtilizationPercent,
        m.systemMemoryAvailableMB,
    }
}
```

---

## 6. Implementation Phases

### Phase 1: Core Infrastructure (Week 1)

| Task | Owner | Status | Est. Effort |
|------|-------|--------|-------------|
| Create `tier1_common.bpf.h` header | Dev | 📋 Planned | 2h |
| Create sub-headers (network, sched, memory, thermal) | Dev | 📋 Planned | 3h |
| Implement ring buffer and stats maps | Dev | 📋 Planned | 2h |
| Create Go monitor skeleton | Dev | 📋 Planned | 3h |
| Create Prometheus metrics definitions | Dev | 📋 Planned | 2h |
| Update build system | Dev | 📋 Planned | 1h |
| Unit tests for event parsing | QA | 📋 Planned | 2h |

### Phase 2: Network Probes (Week 2)

| Task | Owner | Status | Est. Effort |
|------|-------|--------|-------------|
| Implement sockops RTT/retrans probes | Dev | 📋 Planned | 4h |
| Implement tcp_sendmsg/tcp_recvmsg kprobes | Dev | 📋 Planned | 3h |
| Go NetworkMonitor implementation | Dev | 📋 Planned | 3h |
| RTT histogram aggregation | Dev | 📋 Planned | 2h |
| Connection tracking | Dev | 📋 Planned | 2h |
| Integration testing | QA | 📋 Planned | 3h |

### Phase 3: Scheduler/Memory/Thermal Probes (Week 3)

| Task | Owner | Status | Est. Effort |
|------|-------|--------|-------------|
| Implement sched_switch/sched_wakeup tracepoints | Dev | 📋 Planned | 3h |
| Implement oom:oom_kill tracepoint | Dev | 📋 Planned | 2h |
| Implement cpu_frequency tracepoint | Dev | 📋 Planned | 2h |
| Implement thermal_zone_trip tracepoint | Dev | 📋 Planned | 2h |
| Go sub-monitor implementations | Dev | 📋 Planned | 4h |
| Integration testing | QA | 📋 Planned | 3h |

### Phase 4: Safety & Production Hardening (Week 4)

| Task | Owner | Status | Est. Effort |
|------|-------|--------|-------------|
| Implement SafetyBreaker | Dev | 📋 Planned | 3h |
| PID filtering implementation | Dev | 📋 Planned | 2h |
| Auto-detach on overrun | Dev | 📋 Planned | 2h |
| Prometheus alerting rules | Dev | 📋 Planned | 2h |
| Grafana dashboard | Dev | 📋 Planned | 3h |
| Load testing | QA | 📋 Planned | 4h |
| Documentation | Doc | 📋 Planned | 3h |

---

## 7. Configuration

### 7.1 Agent Configuration

```yaml
# configs/agent_config.yaml (EXTEND EXISTING FILE)

# Existing GPU/CUDA/vLLM config...

# NEW: Common probe configuration
common_probes:
  enabled: true

  # Probe categories
  probes:
    network:
      enabled: true
      sockops_rtt: true
      tcp_sendmsg: true
      tcp_recvmsg: true
      tcp_retransmit: false  # Tier 2

    scheduler:
      enabled: true
      sched_switch: true
      sched_wakeup: true
      runqueue_latency_threshold_us: 100  # Only emit if > 100us

    memory:
      enabled: true
      oom_kill: true
      page_fault: false  # Tier 2

    thermal:
      enabled: true
      cpu_frequency: true
      thermal_zone_trip: true

  # PID filtering (empty = trace all)
  trace_pids: []

  # Ring buffer size
  ring_buffer_size_mb: 16

  # Safety breaker
  safety:
    max_event_rate_per_sec: 100000
    max_probe_runtime_us: 50
    auto_detach_on_overrun: true

  # Metrics
  metrics:
    namespace: "tier1"
    subsystem: ""
```

### 7.2 Prometheus Alerting Rules

```yaml
# monitoring/prometheus/rules/common_probe_alerts.yaml

groups:
- name: common_probe_golden_signals
  rules:
  # Network Health
  - alert: Tier1NetworkLatencyHigh
    expr: histogram_quantile(0.99, rate(tier1_network_latency_ms_bucket[5m])) > 5
    for: 2m
    labels:
      severity: warning
    annotations:
      summary: "Network p99 latency {{ $value }}ms > 5ms threshold"
      runbook: "Check TCP retransmissions, NIC errors"

  - alert: Tier1NetworkErrors
    expr: increase(tier1_network_errors_total[5m]) > 0
    for: 1m
    labels:
      severity: warning
    annotations:
      summary: "Network errors detected: {{ $value }} in last 5m"
      runbook: "Check tier1_network_errors_total by error_type"

  # System Health
  - alert: Tier1CPUThrottling
    expr: increase(tier1_cpu_throttle_events_total[5m]) > 0
    for: 1m
    labels:
      severity: warning
    annotations:
      summary: "CPU thermal throttling detected"
      runbook: "Check cooling, reduce load, or check power limits"

  - alert: Tier1OOMKill
    expr: increase(tier1_memory_oom_kills_total[5m]) > 0
    for: 0m
    labels:
      severity: critical
    annotations:
      summary: "OOM killer invoked"
      runbook: "Check memory usage, reduce batch size, add memory"

  # Saturation
  - alert: Tier1CPUHigh
    expr: tier1_cpu_utilization_percent > 80
    for: 5m
    labels:
      severity: warning
    annotations:
      summary: "CPU utilization {{ $value }}% > 80%"

  - alert: Tier1MemoryLow
    expr: tier1_system_memory_available_mb < 500
    for: 2m
    labels:
      severity: warning
    annotations:
      summary: "Available memory {{ $value }}MB < 500MB threshold"

  # Safety Breaker
  - alert: Tier1SafetyBreakerTriggered
    expr: increase(tier1_safety_breaker_triggered_total[5m]) > 0
    for: 0m
    labels:
      severity: critical
    annotations:
      summary: "Tier 1 safety breaker triggered - probes auto-detached"
      runbook: "Investigate high event rate, consider reducing trace scope"
```

---

## 8. Testing Strategy

### 8.1 Unit Tests

```go
// pkg/commonmon/monitor_test.go

package commonmon

import (
    "testing"
    "time"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
)

func TestTier1EventHeaderParsing(t *testing.T) {
    // Simulate raw event data
    rawEvent := make([]byte, 64)

    // Fill header fields
    // timestamp_ns (8 bytes)
    binary.LittleEndian.PutUint64(rawEvent[0:8], uint64(time.Now().UnixNano()))
    // pid (4 bytes)
    binary.LittleEndian.PutUint32(rawEvent[8:12], 1234)
    // tid (4 bytes)
    binary.LittleEndian.PutUint32(rawEvent[12:16], 1234)
    // event_type (1 byte)
    rawEvent[16] = 0x10  // TIER1_NET_TCP_RTT
    // cpu_id (1 byte)
    rawEvent[17] = 3

    header, err := ParseTier1EventHeader(rawEvent)
    require.NoError(t, err)

    assert.Equal(t, uint32(1234), header.PID)
    assert.Equal(t, uint8(0x10), header.EventType)
    assert.Equal(t, uint8(3), header.CPUID)
}

func TestNetworkRTTEventParsing(t *testing.T) {
    rawEvent := make([]byte, 48)

    // Fill RTT-specific fields after header
    // rtt_us (4 bytes at offset 32)
    binary.LittleEndian.PutUint32(rawEvent[32:36], 1500)  // 1.5ms

    evt, err := ParseNetworkRTTEvent(rawEvent)
    require.NoError(t, err)

    assert.Equal(t, uint32(1500), evt.RTTUS)
}

func TestSafetyBreaker(t *testing.T) {
    sb := NewSafetyBreaker(100, 50)  // 100 events/sec, 50us max runtime

    // Should allow events up to limit
    for i := 0; i < 100; i++ {
        assert.True(t, sb.AllowEvent())
    }

    // Should throttle after limit
    // (depends on time window implementation)
}
```

### 8.2 Integration Tests

```bash
#!/bin/bash
# tests/integration/common_probe_test.sh

set -e

echo "=== Common Probe Integration Tests ==="

# 1. Start agent with Tier 1 probes
echo "Starting agent..."
sudo ./loxilb-agent --enable-tier1-probes &
AGENT_PID=$!
sleep 3

# 2. Generate network traffic
echo "Generating network traffic..."
curl -s http://localhost:8080/health > /dev/null
for i in {1..100}; do
    curl -s http://localhost:8080/metrics > /dev/null &
done
wait

# 3. Check metrics
echo "Checking metrics..."
METRICS=$(curl -s http://localhost:9090/metrics)

# Verify network metrics present
echo "$METRICS" | grep -q "loxilb_agent_network_latency" || {
    echo "FAIL: loxilb_agent_network_latency not found"
    exit 1
}

# Verify system metrics present
echo "$METRICS" | grep -q "loxilb_agent_cpu_throttle_events_total" || {
    echo "FAIL: loxilb_agent_cpu_throttle_events_total not found"
    exit 1
}

echo "$METRICS" | grep -q "loxilb_agent_memory_oom_kills_total" || {
    echo "FAIL: loxilb_agent_memory_oom_kills_total not found"
    exit 1
}

# 4. Verify events are being processed
EVENTS_PROCESSED=$(echo "$METRICS" | grep "loxilb_agent_common_probe_events_total" | awk '{print $2}')
if [ "$EVENTS_PROCESSED" -gt 0 ]; then
    echo "PASS: Events being processed ($EVENTS_PROCESSED)"
else
    echo "FAIL: No events processed"
    exit 1
fi

# 5. Cleanup
sudo kill $AGENT_PID

echo "=== All common probe tests passed ==="
```

### 8.3 Load Tests

```go
// tests/load/tier1_load_test.go

package load

import (
    "net"
    "testing"
    "time"
)

func BenchmarkCommonProbeNetworkOverhead(b *testing.B) {
    // Create TCP connections and measure overhead
    listener, err := net.Listen("tcp", "127.0.0.1:0")
    if err != nil {
        b.Fatal(err)
    }
    defer listener.Close()

    go func() {
        for {
            conn, err := listener.Accept()
            if err != nil {
                return
            }
            go func(c net.Conn) {
                buf := make([]byte, 1024)
                for {
                    n, err := c.Read(buf)
                    if err != nil {
                        return
                    }
                    c.Write(buf[:n])
                }
            }(conn)
        }
    }()

    conn, err := net.Dial("tcp", listener.Addr().String())
    if err != nil {
        b.Fatal(err)
    }
    defer conn.Close()

    data := make([]byte, 1024)

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        conn.Write(data)
        conn.Read(data)
    }

    // Report: ns/op should be < 1000 (1us) with probes attached
}
```

---

## 9. Deployment Guide

### 9.1 Prerequisites

```bash
# 1. Verify kernel version (5.8+ required for RINGBUF)
uname -r  # Should be >= 5.8

# 2. Verify eBPF support
ls /sys/kernel/debug/tracing/  # Should exist

# 3. Install dependencies (Ubuntu/Debian)
sudo apt install -y \
    clang \
    llvm \
    libbpf-dev \
    bpftool \
    linux-headers-$(uname -r)

# 4. Build agent with common probe support
make build ENABLE_COMMON_PROBES=1
```

### 9.2 Standalone Deployment

```bash
# Start agent with Tier 1 probes
sudo ./loxilb-agent \
    --enable-tier1-probes \
    --tier1-config=/etc/loxilb-agent/tier1_config.yaml \
    --prometheus-port=9090

# Verify probes are attached
sudo bpftool prog list | grep common_probe
# Example output:
# 123: kprobe  name common_probe_tcp_sendmsg  tag abc123
# 124: sockops name common_probe_sockops      tag def456
# 125: tracepoint name common_probe_oom_kill  tag ghi789
```

### 9.3 Kubernetes DaemonSet

```yaml
# manifests/tier1-daemonset.yaml

apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-common-probe-agent
  namespace: loxilb-system
spec:
  selector:
    matchLabels:
      app: loxilb-agent
      component: common-probe
    matchLabels:
      app: loxilb-tier1-agent
  template:
    metadata:
      labels:
        app: loxilb-tier1-agent
    spec:
      hostNetwork: true
      hostPID: true
      containers:
      - name: agent
        image: loxilb/ebpf-agent:latest
        args:
          - --enable-tier1-probes
          - --prometheus-port=9090
        securityContext:
          privileged: true
          capabilities:
            add:
              - SYS_ADMIN
              - NET_ADMIN
              - BPF
        volumeMounts:
          - name: sys-kernel-debug
            mountPath: /sys/kernel/debug
          - name: proc
            mountPath: /host/proc
            readOnly: true
          - name: config
            mountPath: /etc/loxilb-agent
        ports:
          - name: metrics
            containerPort: 9090
        resources:
          limits:
            cpu: "500m"
            memory: "256Mi"
          requests:
            cpu: "100m"
            memory: "128Mi"
      volumes:
        - name: sys-kernel-debug
          hostPath:
            path: /sys/kernel/debug
        - name: proc
          hostPath:
            path: /proc
        - name: config
          configMap:
            name: tier1-config
      tolerations:
        - operator: Exists  # Run on all nodes including GPU nodes
```

---

## 10. Troubleshooting

### 10.1 Common Issues

| Issue | Cause | Solution |
|-------|-------|----------|
| "Failed to load BPF program" | Kernel version too old | Upgrade to kernel 5.8+ |
| "Permission denied" | Not running as root | Run with `sudo` or CAP_BPF |
| No events received | Probes not attached | Check `bpftool prog list` |
| High event drop rate | Ring buffer full | Increase `ring_buffer_size_mb` |
| Safety breaker triggered | Event rate too high | Reduce trace scope or increase limit |
| Metrics missing | Agent not connected | Check Prometheus scrape config |

### 10.2 Debug Commands

```bash
# Check attached eBPF programs
sudo bpftool prog list | grep common_probe

# Check ring buffer status
sudo bpftool map list | grep common_probe_events

# Dump per-CPU stats
sudo bpftool map dump name common_probe_stats_map

# View raw events (for debugging)
sudo cat /sys/kernel/debug/tracing/trace_pipe

# Check probe attachment points
sudo cat /sys/kernel/debug/tracing/kprobe_events
sudo cat /sys/kernel/debug/tracing/uprobe_events

# Monitor event rate
watch -n1 'curl -s localhost:11111/metrics | grep loxilb_agent_common_probe'
```

---

## 11. References

- [COMMON_PROBE_REQUIREMENT.md](./COMMON_PROBE_REQUIREMENT.md) - Full requirements document
- [VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md](./VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md) - vLLM uprobe reference
- [Linux BPF Documentation](https://docs.kernel.org/bpf/)
- [libbpf Documentation](https://libbpf.readthedocs.io/)
- [Google SRE Golden Signals](https://sre.google/sre-book/monitoring-distributed-systems/)

---

## 12. Appendix: Event Structure Definitions

### A.1 Network Event Structures

```c
// gpu-ebpf/headers/tier1_network.bpf.h

// RTT measurement event
struct tier1_net_rtt_event {
    struct tier1_event_header hdr;
    __u32 rtt_us;           // RTT in microseconds
    __u32 rtt_var_us;       // RTT variance
    __u16 local_port;
    __u16 remote_port;
    __u32 reserved;
} __attribute__((packed));

// TCP I/O event
struct tier1_net_io_event {
    struct tier1_event_header hdr;
    __u64 bytes;
    __u16 local_port;
    __u16 remote_port;
    __u8  direction;        // 0=recv, 1=send
    __u8  reserved[3];
} __attribute__((packed));

// Retransmission event
struct tier1_net_retrans_event {
    struct tier1_event_header hdr;
    __u32 retrans_count;
    __u32 reserved;
} __attribute__((packed));

// Connection state change event
struct tier1_net_state_event {
    struct tier1_event_header hdr;
    __u32 old_state;
    __u32 new_state;
} __attribute__((packed));
```

### A.2 Scheduler Event Structures

```c
// gpu-ebpf/headers/tier1_sched.bpf.h

// Scheduler context switch event
struct tier1_sched_event {
    struct tier1_event_header hdr;
    __u32 prev_pid;
    __u64 runqueue_latency_ns;
    __u32 prev_state;
    __u32 reserved;
} __attribute__((packed));
```

### A.3 Memory Event Structures

```c
// gpu-ebpf/headers/tier1_memory.bpf.h

// OOM kill event
struct tier1_mem_oom_event {
    struct tier1_event_header hdr;
    char  comm[16];
    __s32 oom_score_adj;
    __u64 total_vm_kb;
    __u64 anon_rss_kb;
    __u64 file_rss_kb;
} __attribute__((packed));

// Page fault event
struct tier1_mem_fault_event {
    struct tier1_event_header hdr;
    __u64 address;
    __u32 error_code;
    __u32 reserved;
} __attribute__((packed));
```

### A.4 Thermal Event Structures

```c
// gpu-ebpf/headers/tier1_thermal.bpf.h

// CPU frequency/thermal event
struct tier1_thermal_event {
    struct tier1_event_header hdr;
    __u32 cpu_id;
    __u32 old_freq_khz;
    __u32 new_freq_khz;
    __u32 throttle_reason;
    __u32 zone_id;          // For thermal_zone_trip
    __s32 temperature;      // Temperature in mC
    __u32 trip_type;
    __u32 trip_temp;
} __attribute__((packed));
```

---

## 13. Version History

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0.0 | 2026-02-04 | LoxiLB Team | Initial release - Tier 1 Common Probe Implementation Plan |
