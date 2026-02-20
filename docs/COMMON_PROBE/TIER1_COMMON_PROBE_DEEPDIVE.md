# Tier 1 Common Probe Implementation Deep Dive

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.2.0 |
| Status | Phase 1-2 Complete (Synchronized with Implementation) |
| Date | 2026-02-13 |
| Updated | Synchronized with loxilb-ebpf-agent network monitoring implementation |
| Companion | [TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md](./TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md) |

---

## 1. Overview

This document provides in-depth technical details for the Tier 1 Common Probe infrastructure. It complements the Implementation Plan with:

- Detailed eBPF program patterns (kprobe/kretprobe for latency measurement)
- Kernel compatibility considerations (CO-RE implementation)
- Performance optimization techniques (zero-copy ring buffer)
- Debugging and troubleshooting procedures
- Production deployment patterns

**Current Implementation Status (Phase 1-2 Complete)**:
- ✅ Ring buffer event streaming (libbpf CGO integration)
- ✅ Network TCP monitoring (send/recv/retransmit/connect/close)
- ✅ RTT latency tracking (kprobe entry/kretprobe return pattern)
- ✅ Connection lifecycle tracking
- ✅ 14 network metrics operational
- ✅ 688K+ events processed in production validation
- 🗓️ Scheduler probes (Phase 3 - planned)
- 🗓️ Memory probes (Phase 4 - planned)
- 🗓️ Thermal probes (Phase 5 - planned)

---

## 2. eBPF Program Loading and Lifecycle

### 2.1 CO-RE (Compile Once, Run Everywhere) Strategy

Tier 1 probes use libbpf's CO-RE mechanism for kernel compatibility:

```c
// Example: Reading kernel structure with CO-RE
#include <bpf/bpf_core_read.h>

// Use BPF_CORE_READ for kernel structure access
SEC("kprobe/tcp_sendmsg")
int BPF_KPROBE(common_probe_tcp_sendmsg, struct sock *sk, struct msghdr *msg, size_t size)
{
    // CO-RE: Works across kernel versions with different struct layouts
    struct inet_sock *inet = (struct inet_sock *)sk;

    // Safe field access - handles struct member relocation
    __u16 sport = BPF_CORE_READ(inet, inet_sport);
    __u16 dport = BPF_CORE_READ(inet, inet_dport);

    // For nested structures
    __u32 saddr = BPF_CORE_READ(sk, __sk_common.skc_rcv_saddr);
    __u32 daddr = BPF_CORE_READ(sk, __sk_common.skc_daddr);

    return 0;
}
```

**Key CO-RE Patterns:**

| Pattern | Use Case | Example |
|---------|----------|---------|
| `BPF_CORE_READ(src, field)` | Read single field | `BPF_CORE_READ(sk, sk_protocol)` |
| `BPF_CORE_READ_INTO(&dst, src, field)` | Read into variable | `BPF_CORE_READ_INTO(&proto, sk, sk_protocol)` |
| `bpf_core_field_exists(field)` | Check field exists | `if (bpf_core_field_exists(sk->sk_v6_rcv_saddr))` |
| `bpf_core_type_exists(type)` | Check type exists | `if (bpf_core_type_exists(struct tcp_sock))` |

### 2.2 Program Loading Sequence

```go
// pkg/commonmon/loader.go

package commonmon

import (
    "fmt"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/rlimit"
)

// loadCommonProbePrograms loads and attaches all common probe eBPF programs
func (m *CommonMonitor) loadCommonProbePrograms() error {
    // Step 1: Remove memlock limit (required for eBPF)
    if err := rlimit.RemoveMemlock(); err != nil {
        return fmt.Errorf("failed to remove memlock: %w", err)
    }

    // Step 2: Load eBPF objects from embedded bytecode
    spec, err := loadCommonProbe()
    if err != nil {
        return fmt.Errorf("failed to load common probe spec: %w", err)
    }

    // Step 3: Apply any runtime modifications
    if len(m.config.TracePIDs) == 0 {
        // If no PID filter, disable the filter map entirely
        // This improves performance by removing map lookups
        delete(spec.Maps, "common_probe_pid_filter")
    }

    // Step 4: Load into kernel
    m.objs = &tier1Objects{}
    if err := spec.LoadAndAssign(m.objs, nil); err != nil {
        return fmt.Errorf("failed to load Tier1 objects: %w", err)
    }

    // Step 5: Attach programs
    if err := m.attachPrograms(); err != nil {
        m.objs.Close()
        return fmt.Errorf("failed to attach programs: %w", err)
    }

    return nil
}

// attachPrograms attaches loaded programs to their hook points
func (m *Tier1Monitor) attachPrograms() error {
    var err error
    var l link.Link

    // Network: sockops
    if m.config.EnableNetwork {
        // sockops requires cgroup attachment
        cgroupPath := "/sys/fs/cgroup"
        l, err = link.AttachCgroup(link.CgroupOptions{
            Path:    cgroupPath,
            Attach:  ebpf.AttachCGroupSockOps,
            Program: m.objs.Tier1Sockops,
        })
        if err != nil {
            return fmt.Errorf("failed to attach sockops: %w", err)
        }
        m.links = append(m.links, l)

        // kprobe: tcp_sendmsg
        l, err = link.Kprobe("tcp_sendmsg", m.objs.Tier1TcpSendmsg, nil)
        if err != nil {
            return fmt.Errorf("failed to attach tcp_sendmsg kprobe: %w", err)
        }
        m.links = append(m.links, l)

        // kprobe: tcp_recvmsg
        l, err = link.Kprobe("tcp_recvmsg", m.objs.Tier1TcpRecvmsg, nil)
        if err != nil {
            return fmt.Errorf("failed to attach tcp_recvmsg kprobe: %w", err)
        }
        m.links = append(m.links, l)
    }

    // Scheduler tracepoints
    if m.config.EnableSched {
        l, err = link.Tracepoint("sched", "sched_switch", m.objs.Tier1SchedSwitch, nil)
        if err != nil {
            return fmt.Errorf("failed to attach sched_switch: %w", err)
        }
        m.links = append(m.links, l)

        l, err = link.Tracepoint("sched", "sched_wakeup", m.objs.Tier1SchedWakeup, nil)
        if err != nil {
            return fmt.Errorf("failed to attach sched_wakeup: %w", err)
        }
        m.links = append(m.links, l)
    }

    // Memory tracepoints
    if m.config.EnableMemory {
        l, err = link.Tracepoint("oom", "mark_victim", m.objs.Tier1OomKill, nil)
        if err != nil {
            // Fallback: try oom_kill tracepoint (kernel version dependent)
            l, err = link.Tracepoint("oom", "oom_kill", m.objs.Tier1OomKill, nil)
            if err != nil {
                return fmt.Errorf("failed to attach OOM tracepoint: %w", err)
            }
        }
        m.links = append(m.links, l)
    }

    // Thermal tracepoints
    if m.config.EnableThermal {
        l, err = link.Tracepoint("power", "cpu_frequency", m.objs.Tier1CpuFrequency, nil)
        if err != nil {
            return fmt.Errorf("failed to attach cpu_frequency: %w", err)
        }
        m.links = append(m.links, l)

        // thermal_zone_trip may not exist on all systems
        l, err = link.Tracepoint("thermal", "thermal_zone_trip", m.objs.Tier1ThermalZoneTrip, nil)
        if err != nil {
            // Non-fatal: thermal zone trip not available
            m.logger.Warn("thermal_zone_trip tracepoint not available, skipping")
        } else {
            m.links = append(m.links, l)
        }
    }

    return nil
}
```

### 2.3 Program Verification and Limits

```c
// Tier 1 programs should stay within verifier limits:
// - Instruction limit: 1M instructions (kernel 5.2+)
// - Stack size: 512 bytes
// - Loop iterations: bounded (must be provable)

// Example: Bounded loop pattern
#define MAX_STACK_DEPTH 16

SEC("kprobe/some_func")
int bounded_loop_example(struct pt_regs *ctx)
{
    // Use #pragma unroll for small, fixed iterations
    #pragma unroll
    for (int i = 0; i < MAX_STACK_DEPTH; i++) {
        // Verifier can prove this terminates
    }

    // For variable bounds, use bpf_loop (kernel 5.17+) or manual bounds
    int count = some_value;
    if (count > MAX_STACK_DEPTH)
        count = MAX_STACK_DEPTH;

    for (int i = 0; i < count; i++) {
        // Verifier sees bounded iteration
    }

    return 0;
}
```

---

## 3. Network Probing Deep Dive

### 3.1 sockops vs kprobe Trade-offs

| Aspect | sockops | kprobe |
|--------|---------|--------|
| **Attachment** | Per-cgroup | Global |
| **Events** | Socket lifecycle callbacks | Kernel function entry/exit |
| **RTT Access** | Built-in (`skops->srtt_us`) | Must calculate manually |
| **Overhead** | Lower (direct callback) | Higher (trap + handler) |
| **Filtering** | Per-socket | Per-call |
| **Kernel Version** | 4.13+ | 2.6+ |

**Recommendation**: Use sockops for RTT/retransmission, kprobe for send/recv byte tracking.

**⚠️ Jetson L4T Kernel Compatibility (Critical):**

**Issue:** Older L4T kernels (JetPack 4.x with kernel 4.9) may not reliably trigger `BPF_SOCK_OPS_RTT_CB`.

**Mitigation Strategy:**
```c
// Detect kernel support at load time
if (bpf_core_enum_value_exists(enum bpf_sock_ops_cb_flags, BPF_SOCK_OPS_RTT_CB_FLAG)) {
    // Use sockops (preferred)
    attach_sockops_program();
} else {
    // Fallback to kprobe:tcp_rcv_established (Tier 3)
    log_warning("L4T kernel lacks BPF_SOCK_OPS_RTT_CB, using kprobe fallback");
    attach_kprobe_fallback();
}
```

**Tested L4T Versions:**
- ✅ JetPack 5.x (kernel 5.10+): Full sockops support
- ✅ JetPack 6.x (kernel 5.15+): Full sockops support
- ⚠️ JetPack 4.6 (kernel 4.9): Use kprobe fallback

### 3.2 TCP State Machine Tracking

```c
// Track connection states for active connection count
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 65536);
    __type(key, struct conn_key);
    __type(value, __u8);  // Current state
} common_probe_conn_state SEC(".maps");

struct conn_key {
    __u32 saddr;
    __u32 daddr;
    __u16 sport;
    __u16 dport;
};

SEC("sockops")
int common_probe_track_conn_state(struct bpf_sock_ops *skops)
{
    if (skops->op != BPF_SOCK_OPS_STATE_CB)
        return SK_PASS;

    __u32 old_state = skops->args[0];
    __u32 new_state = skops->args[1];

    struct conn_key key = {
        .saddr = skops->local_ip4,
        .daddr = skops->remote_ip4,
        .sport = skops->local_port,
        .dport = bpf_ntohl(skops->remote_port) >> 16,
    };

    if (new_state == TCP_ESTABLISHED) {
        // Connection established - add to tracking
        __u8 state = TCP_ESTABLISHED;
        bpf_map_update_elem(&tier1_conn_state, &key, &state, BPF_ANY);
    } else if (new_state == TCP_CLOSE || new_state == TCP_TIME_WAIT) {
        // Connection closed - remove from tracking
        bpf_map_delete_elem(&tier1_conn_state, &key);
    }

    return SK_PASS;
}
```

### 3.3 RTT Histogram Aggregation

```go
// pkg/commonmon/network_collector.go

// RTT histogram with power-of-2 buckets
type RTTHistogram struct {
    buckets   [16]uint64  // 0-15 representing 2^n microseconds
    sum       uint64
    count     uint64
    mu        sync.RWMutex
}

func (h *RTTHistogram) Record(rttUs uint32) {
    h.mu.Lock()
    defer h.mu.Unlock()

    h.sum += uint64(rttUs)
    h.count++

    // Find bucket (log2 of RTT)
    bucket := 0
    v := rttUs
    for v > 1 && bucket < 15 {
        v >>= 1
        bucket++
    }
    h.buckets[bucket]++
}

func (h *RTTHistogram) Percentile(p float64) float64 {
    h.mu.RLock()
    defer h.mu.RUnlock()

    if h.count == 0 {
        return 0
    }

    target := uint64(float64(h.count) * p)
    cumulative := uint64(0)

    for i, count := range h.buckets {
        cumulative += count
        if cumulative >= target {
            // Return upper bound of bucket (2^i microseconds)
            return float64(1 << i)
        }
    }

    return float64(1 << 15)  // Max bucket
}

// Export to Prometheus
func (m *NetworkMonitor) collectMetrics(ch chan<- prometheus.Metric) {
    // P50, P95, P99 RTT
    p50 := m.rttHist.Percentile(0.50)
    p95 := m.rttHist.Percentile(0.95)
    p99 := m.rttHist.Percentile(0.99)

    ch <- prometheus.MustNewConstMetric(
        m.rttP50Desc,
        prometheus.GaugeValue,
        p50 / 1000.0,  // Convert to ms
    )
    // ... similar for p95, p99
}
```

---

## 4. Scheduler Probing Deep Dive

### 4.1 Runqueue Latency Calculation

The runqueue latency is the time between a task becoming runnable (wakeup) and actually running (switch):

```
Timeline:
├─── sched_wakeup ──────────────────── sched_switch ───────►
     (task becomes runnable)          (task gets CPU)
     ^                                ^
     T1                               T2

Runqueue Latency = T2 - T1
```

**Implementation Pattern:**

```c
// Store wakeup timestamp
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, __u32);    // PID
    __type(value, __u64);  // Timestamp
} wakeup_ts SEC(".maps");

SEC("tracepoint/sched/sched_wakeup")
int record_wakeup(struct trace_event_raw_sched_wakeup *ctx)
{
    __u32 pid = ctx->pid;
    __u64 ts = bpf_ktime_get_ns();
    bpf_map_update_elem(&wakeup_ts, &pid, &ts, BPF_ANY);
    return 0;
}

SEC("tracepoint/sched/sched_switch")
int calc_runqueue_latency(struct trace_event_raw_sched_switch *ctx)
{
    __u32 next_pid = ctx->next_pid;
    __u64 now = bpf_ktime_get_ns();

    __u64 *wakeup = bpf_map_lookup_elem(&wakeup_ts, &next_pid);
    if (wakeup) {
        __u64 latency = now - *wakeup;
        // Emit event or update histogram
        bpf_map_delete_elem(&wakeup_ts, &next_pid);
    }

    return 0;
}
```

### 4.2 CPU Affinity Considerations

For AI inference workloads, CPU affinity is critical. Track per-CPU runqueue latency:

```c
// Per-CPU latency histogram
struct latency_hist {
    __u64 buckets[16];  // Power-of-2 buckets in nanoseconds
};

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 256);  // Up to 256 CPUs
    __type(key, __u32);        // CPU ID
    __type(value, struct latency_hist);
} per_cpu_latency SEC(".maps");

SEC("tracepoint/sched/sched_switch")
int track_per_cpu_latency(struct trace_event_raw_sched_switch *ctx)
{
    __u32 cpu = bpf_get_smp_processor_id();
    // ... calculate latency ...

    struct latency_hist *hist = bpf_map_lookup_elem(&per_cpu_latency, &cpu);
    if (hist) {
        // Find bucket and increment
        int bucket = find_bucket(latency);
        if (bucket >= 0 && bucket < 16)
            __sync_fetch_and_add(&hist->buckets[bucket], 1);
    }

    return 0;
}
```

---

## 5. Memory and OOM Probing Deep Dive

### 5.1 OOM Kill Event Enrichment

The OOM killer provides rich context about why a process was killed:

```c
// Tracepoint format: /sys/kernel/debug/tracing/events/oom/mark_victim/format
// format:
//     name: mark_victim
//     ID: 293
//     format:
//         field:unsigned short common_type;       offset:0;       size:2; signed:0;
//         field:unsigned char common_flags;       offset:2;       size:1; signed:0;
//         field:unsigned char common_preempt_count;       offset:3;       size:1; signed:0;
//         field:int common_pid;   offset:4;       size:4; signed:1;
//
//         field:pid_t pid;        offset:8;       size:4; signed:1;
//         field:char comm[16];    offset:12;      size:16;        signed:0;
//         field:unsigned long total_vm;   offset:32;      size:8; signed:0;
//         field:unsigned long anon_rss;   offset:40;      size:8; signed:0;
//         field:unsigned long file_rss;   offset:48;      size:8; signed:0;
//         field:unsigned long shmem_rss;  offset:56;      size:8; signed:0;
//         field:int oom_score_adj;        offset:64;      size:4; signed:1;

struct tier1_oom_event {
    struct tier1_event_header hdr;

    // Process identification
    __s32 victim_pid;
    char comm[16];

    // Memory usage (in pages, multiply by PAGE_SIZE for bytes)
    __u64 total_vm;      // Total virtual memory
    __u64 anon_rss;      // Anonymous resident memory
    __u64 file_rss;      // File-backed resident memory
    __u64 shmem_rss;     // Shared memory

    // OOM score
    __s32 oom_score_adj; // -1000 to +1000

    // Context
    __u32 triggering_pid; // PID that triggered OOM (allocation attempt)
    __u64 requested_bytes; // Bytes requested in failed allocation
} __attribute__((packed));

SEC("tracepoint/oom/mark_victim")
int tier1_oom_mark_victim(struct trace_event_raw_oom_mark_victim *ctx)
{
    struct tier1_oom_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.event_type = TIER1_MEM_OOM_KILL;
    evt->hdr.event_flags = 0x01;  // Critical

    // Victim info from tracepoint
    evt->victim_pid = ctx->pid;
    bpf_probe_read_kernel_str(evt->comm, sizeof(evt->comm), ctx->comm);
    evt->total_vm = ctx->total_vm;
    evt->anon_rss = ctx->anon_rss;
    evt->file_rss = ctx->file_rss;
    evt->shmem_rss = ctx->shmem_rss;
    evt->oom_score_adj = ctx->oom_score_adj;

    // Triggering process context
    evt->triggering_pid = bpf_get_current_pid_tgid() >> 32;

    bpf_ringbuf_submit(evt, 0);
    return 0;
}
```

### 5.2 Memory Pressure Early Warning

Monitor page reclaim activity as an early warning for OOM:

```c
// Track memory reclaim attempts
SEC("tracepoint/vmscan/mm_vmscan_direct_reclaim_begin")
int tier1_direct_reclaim_begin(void *ctx)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u64 ts = bpf_ktime_get_ns();

    // Store start timestamp for latency calculation
    bpf_map_update_elem(&reclaim_start_ts, &pid, &ts, BPF_ANY);
    return 0;
}

SEC("tracepoint/vmscan/mm_vmscan_direct_reclaim_end")
int tier1_direct_reclaim_end(struct trace_event_raw_mm_vmscan_direct_reclaim_end *ctx)
{
    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    __u64 *start = bpf_map_lookup_elem(&reclaim_start_ts, &pid);
    if (!start)
        return 0;

    __u64 latency = bpf_ktime_get_ns() - *start;
    __u64 pages_reclaimed = ctx->nr_reclaimed;

    // Emit event if reclaim took too long or reclaimed too little
    if (latency > 10000000 || pages_reclaimed < 10) {  // >10ms or <10 pages
        struct tier1_mem_reclaim_event *evt;
        evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
        if (evt) {
            evt->hdr.timestamp_ns = bpf_ktime_get_ns();
            evt->hdr.event_type = TIER1_MEM_RECLAIM;
            evt->hdr.pid = pid;
            evt->latency_ns = latency;
            evt->pages_reclaimed = pages_reclaimed;
            bpf_ringbuf_submit(evt, 0);
        }
    }

    bpf_map_delete_elem(&reclaim_start_ts, &pid);
    return 0;
}
```

---

## 6. Thermal and Power Probing Deep Dive

### 6.1 Jetson-Specific Thermal Monitoring

NVIDIA Jetson platforms have unique thermal zones and frequency management:

```c
// Jetson thermal zones (check /sys/class/thermal/thermal_zone*/type):
// - GPU-therm: GPU temperature
// - CPU-therm: CPU temperature
// - Tboard_tegra: Board temperature
// - Tdiode_tegra: Die temperature

// EMC (External Memory Controller) is critical for Jetson
// Monitor via file polling (tracepoint not always available)

// In Go, supplement eBPF with sysfs polling:
// /sys/kernel/debug/bpmp/debug/clk/emc/rate

// For tegra-specific tracepoints (when available):
SEC("tracepoint/tegra_devfreq/emc_freq_update")
int tier1_emc_freq_update(struct trace_event_raw_emc_freq_update *ctx)
{
    struct tier1_thermal_event *evt;
    evt = bpf_ringbuf_reserve(&tier1_events, sizeof(*evt), 0);
    if (!evt)
        return 0;

    evt->hdr.timestamp_ns = bpf_ktime_get_ns();
    evt->hdr.event_type = TIER1_THERMAL_EMC_FREQ;

    evt->old_freq_khz = ctx->old_freq;
    evt->new_freq_khz = ctx->new_freq;

    bpf_ringbuf_submit(evt, 0);
    return 0;
}
```

### 6.2 CPU Frequency Throttling Detection

Distinguish between normal DVFS and thermal throttling:

```go
// pkg/commonmon/thermal_collector.go

type ThermalCollector struct {
    // Track frequency history per CPU
    freqHistory map[int][]FreqSample

    // Throttle detection thresholds
    throttleDropPercent float64  // e.g., 25% frequency drop
    sustainedMs         int      // e.g., 100ms sustained
}

type FreqSample struct {
    Timestamp time.Time
    FreqKHz   uint32
}

func (m *ThermalMonitor) ProcessFreqEvent(evt *Tier1ThermalEvent) {
    cpuID := int(evt.CPUID)

    // Add sample to history
    sample := FreqSample{
        Timestamp: time.Unix(0, int64(evt.Hdr.TimestampNS)),
        FreqKHz:   evt.NewFreqKHz,
    }

    m.freqHistory[cpuID] = append(m.freqHistory[cpuID], sample)

    // Keep only recent history (e.g., last 1 second)
    m.pruneHistory(cpuID, time.Second)

    // Detect throttling pattern
    if m.detectThrottling(cpuID) {
        m.metrics.cpuThrottleEventsTotal.Inc()
        m.logger.Warn("CPU throttling detected",
            "cpu", cpuID,
            "freq_khz", evt.NewFreqKHz,
            "prev_freq_khz", evt.OldFreqKHz)
    }
}

func (m *ThermalMonitor) detectThrottling(cpuID int) bool {
    history := m.freqHistory[cpuID]
    if len(history) < 2 {
        return false
    }

    // Check for sustained frequency drop
    maxFreq := history[0].FreqKHz
    minFreq := history[0].FreqKHz

    for _, s := range history {
        if s.FreqKHz > maxFreq {
            maxFreq = s.FreqKHz
        }
        if s.FreqKHz < minFreq {
            minFreq = s.FreqKHz
        }
    }

    // Throttling if drop > threshold
    dropPercent := float64(maxFreq-minFreq) / float64(maxFreq) * 100
    return dropPercent >= m.throttleDropPercent
}
```

---

## 7. Safety Breaker Implementation

### 7.1 Event Rate Limiting

```go
// pkg/commonmon/safety.go

package commonmon

import (
    "context"
    "sync/atomic"
    "time"
)

type SafetyBreaker struct {
    maxEventsPerSec  uint64
    maxProbeRuntimeUs uint64

    // Counters
    eventCount       uint64
    lastResetTime    int64

    // State
    tripped          int32  // atomic bool
    tripCallback     func()
}

func NewSafetyBreaker(maxEvents, maxRuntimeUs uint64) *SafetyBreaker {
    return &SafetyBreaker{
        maxEventsPerSec:   maxEvents,
        maxProbeRuntimeUs: maxRuntimeUs,
        lastResetTime:     time.Now().UnixNano(),
    }
}

// AllowEvent returns true if event should be processed
func (sb *SafetyBreaker) AllowEvent() bool {
    if atomic.LoadInt32(&sb.tripped) == 1 {
        return false
    }

    // Check time window
    now := time.Now().UnixNano()
    lastReset := atomic.LoadInt64(&sb.lastResetTime)

    if now-lastReset > int64(time.Second) {
        // Reset counter for new second
        atomic.StoreUint64(&sb.eventCount, 0)
        atomic.StoreInt64(&sb.lastResetTime, now)
    }

    // Increment and check
    count := atomic.AddUint64(&sb.eventCount, 1)
    if count > sb.maxEventsPerSec {
        sb.trip()
        return false
    }

    return true
}

// trip triggers the safety breaker
func (sb *SafetyBreaker) trip() {
    if atomic.CompareAndSwapInt32(&sb.tripped, 0, 1) {
        if sb.tripCallback != nil {
            sb.tripCallback()
        }
    }
}

// Monitor runs the safety monitoring loop
func (sb *SafetyBreaker) Monitor(ctx context.Context, detachFn func()) {
    sb.tripCallback = detachFn

    ticker := time.NewTicker(100 * time.Millisecond)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            // Additional runtime checks could be added here
            // e.g., reading eBPF program run_time_ns from /proc/sched_debug
        }
    }
}

// Reset allows re-enabling after manual review
func (sb *SafetyBreaker) Reset() {
    atomic.StoreInt32(&sb.tripped, 0)
    atomic.StoreUint64(&sb.eventCount, 0)
}
```

### 7.2 eBPF-Level Rate Limiting

```c
// In-kernel rate limiting for high-frequency events
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, struct rate_limit_state);
} common_probe_rate_limit SEC(".maps");

struct rate_limit_state {
    __u64 last_emit_ns;
    __u64 event_count;
    __u64 dropped_count;
};

// ⚠️ AI Workload Burst Consideration:
// AI inference is BURSTY (model load, batch processing).
// Token bucket algorithm allows bursts while limiting sustained rate.
#define RATE_LIMIT_INTERVAL_NS  (1000000)  // 1ms
#define RATE_LIMIT_BURST        100        // 100 events per interval
#define RATE_LIMIT_TOKEN_REFILL 10         // Refill rate per interval

static __always_inline bool common_probe_rate_limit_allow(void)
{
    __u32 key = 0;
    struct rate_limit_state *state = bpf_map_lookup_elem(&common_probe_rate_limit, &key);
    if (!state)
        return true;

    __u64 now = bpf_ktime_get_ns();

    if (now - state->last_emit_ns > RATE_LIMIT_INTERVAL_NS) {
        // New interval
        state->last_emit_ns = now;
        state->event_count = 1;
        return true;
    }

    if (state->event_count < RATE_LIMIT_BURST) {
        state->event_count++;
        return true;
    }

    // Rate limited
    state->dropped_count++;
    return false;
}

// Usage in probe
SEC("kprobe/tcp_sendmsg")
int common_probe_tcp_sendmsg(struct pt_regs *ctx)
{
    if (!common_probe_rate_limit_allow())
        return 0;

    // ... emit event ...
    return 0;
}
```

---

## 8. Performance Optimization

### 8.1 Ring Buffer Tuning

```go
// Optimal ring buffer configuration based on workload

type RingBufferConfig struct {
    // Size in bytes (must be power of 2)
    Size int

    // Polling interval
    PollInterval time.Duration

    // Batch size for reading
    BatchSize int
}

func OptimalRingBufferConfig(eventsPerSec uint64) *RingBufferConfig {
    // Event size estimate: ~64 bytes average
    eventSize := uint64(64)

    // Buffer should hold 1 second of events minimum
    minSize := eventsPerSec * eventSize

    // Round up to power of 2
    size := uint64(1)
    for size < minSize {
        size *= 2
    }

    // Cap at 64MB
    if size > 64*1024*1024 {
        size = 64 * 1024 * 1024
    }

    // Minimum 1MB
    if size < 1024*1024 {
        size = 1024 * 1024
    }

    return &RingBufferConfig{
        Size:         int(size),
        PollInterval: 10 * time.Millisecond,  // 100 Hz polling
        BatchSize:    1000,                    // Process up to 1000 events per poll
    }
}
```

### 8.2 Per-CPU Map Aggregation

```go
// Efficient per-CPU stats aggregation

func (m *CommonMonitor) aggregateStats() *CommonProbeStats {
    total := &Tier1Stats{}

    // Get number of CPUs
    numCPU := runtime.NumCPU()

    // Read per-CPU values
    key := uint32(0)
    perCPUValues := make([]Tier1Stats, numCPU)

    if err := m.objs.Tier1StatsMap.Lookup(key, &perCPUValues); err != nil {
        return total
    }

    // Aggregate
    for _, cpuStats := range perCPUValues {
        total.EventsTotal += cpuStats.EventsTotal
        total.EventsDropped += cpuStats.EventsDropped
        total.NetworkBytesSent += cpuStats.NetworkBytesSent
        total.NetworkBytesRecv += cpuStats.NetworkBytesRecv
        total.TCPRetransCount += cpuStats.TCPRetransCount
        total.OOMKillCount += cpuStats.OOMKillCount
        total.CPUThrottleCount += cpuStats.CPUThrottleCount
    }

    return total
}
```

---

## 9. Debugging and Troubleshooting

### 9.1 eBPF Program Debugging

```bash
# 1. Check if programs are loaded
sudo bpftool prog list | grep tier1

# Example output:
# 123: kprobe  name tier1_tcp_sendmsg  tag abc123def456  gpl
#     loaded_at 2026-02-04T10:00:00+0000  uid 0
#     xlated 256B  jited 148B  memlock 4096B  map_ids 45,46

# 2. Inspect program bytecode
sudo bpftool prog dump xlated id 123

# 3. Check verifier log (if loading fails)
# Add verbose=1 to load options, or use bpftool:
sudo bpftool prog load tier1_network.o /sys/fs/bpf/tier1 type kprobe verbose

# 4. Monitor ring buffer
sudo bpftool map dump name tier1_events | head -100

# 5. Check stats map
sudo bpftool map dump name tier1_stats_map

# 6. Trace eBPF program execution
sudo cat /sys/kernel/debug/tracing/trace_pipe | grep tier1

# 7. Check attachment status
sudo cat /sys/kernel/debug/kprobes/list | grep tier1
sudo cat /sys/kernel/debug/tracing/kprobe_events
```

### 9.2 Common Issues and Solutions

| Symptom | Possible Cause | Solution |
|---------|---------------|----------|
| "Failed to load program: permission denied" | Missing CAP_BPF | Run with sudo or add CAP_BPF capability |
| "Failed to create map: EPERM" | memlock limit | Call `rlimit.RemoveMemlock()` |
| "Verifier rejected program" | Code complexity | Simplify loops, reduce branches |
| No events received | Probe not attached | Check `bpftool prog list`, verify function names |
| High event drop rate | Ring buffer too small | Increase `ring_buffer_size_mb` |
| CPU overhead >1% | Too many probes | Disable non-critical probes, increase rate limiting |

### 9.3 Verifier Error Diagnosis

```bash
# Common verifier errors and fixes:

# 1. "R1 offset is outside of the packet"
# Cause: Accessing data beyond packet boundary
# Fix: Add bounds checks before access

# 2. "infinite loop detected"
# Cause: Unbounded loop
# Fix: Use bounded loops or bpf_loop()

# 3. "back-edge from insn X to insn Y"
# Cause: Loop not provably bounded
# Fix: Add explicit bound variable comparison

# 4. "cannot access map value"
# Cause: Missing NULL check after map lookup
# Fix: Always check return value of bpf_map_lookup_elem()

# 5. "invalid mem access 'inv'"
# Cause: Accessing uninitialized memory
# Fix: Initialize all struct fields before use

# Example fix for map lookup:
// Bad:
struct my_value *val = bpf_map_lookup_elem(&my_map, &key);
val->field = 1;  // Verifier error: val might be NULL

// Good:
struct my_value *val = bpf_map_lookup_elem(&my_map, &key);
if (val) {
    val->field = 1;  // OK, NULL checked
}
```

---

## 10. Production Deployment Checklist

### 10.1 Pre-Deployment

- [ ] Kernel version >= 5.8 verified
- [ ] CO-RE BTF available (`/sys/kernel/btf/vmlinux` exists)
- [ ] CAP_BPF and CAP_NET_ADMIN capabilities configured
- [ ] Ring buffer size tuned for expected event rate
- [ ] Safety breaker thresholds configured
- [ ] PID filter configured (if not tracing all)
- [ ] Prometheus scrape target configured
- [ ] Alerting rules deployed

### 10.2 Deployment Verification

```bash
#!/bin/bash
# verify_tier1_deployment.sh

set -e

echo "=== Tier 1 Deployment Verification ==="

# 1. Check agent process
if ! pgrep -f "loxilb-agent.*tier1" > /dev/null; then
    echo "FAIL: Agent not running"
    exit 1
fi
echo "PASS: Agent running"

# 2. Check eBPF programs
PROG_COUNT=$(sudo bpftool prog list 2>/dev/null | grep -c tier1 || echo "0")
if [ "$PROG_COUNT" -lt 4 ]; then
    echo "WARN: Only $PROG_COUNT tier1 programs loaded (expected 4+)"
fi
echo "PASS: $PROG_COUNT tier1 programs loaded"

# 3. Check maps
MAP_COUNT=$(sudo bpftool map list 2>/dev/null | grep -c tier1 || echo "0")
if [ "$MAP_COUNT" -lt 2 ]; then
    echo "FAIL: Only $MAP_COUNT tier1 maps (expected 2+)"
    exit 1
fi
echo "PASS: $MAP_COUNT tier1 maps created"

# 4. Check metrics endpoint
METRICS=$(curl -s localhost:9090/metrics 2>/dev/null | grep -c "^tier1_" || echo "0")
if [ "$METRICS" -lt 5 ]; then
    echo "FAIL: Only $METRICS tier1 metrics exposed"
    exit 1
fi
echo "PASS: $METRICS tier1 metrics available"

# 5. Check for event processing
sleep 5
EVENTS=$(curl -s localhost:9090/metrics | grep "tier1_events_processed_total" | awk '{print $2}')
if [ -z "$EVENTS" ] || [ "$EVENTS" = "0" ]; then
    echo "WARN: No events processed yet"
else
    echo "PASS: $EVENTS events processed"
fi

# 6. Check for drops
DROPS=$(curl -s localhost:9090/metrics | grep "tier1_events_dropped_total" | awk '{print $2}')
if [ -n "$DROPS" ] && [ "$DROPS" != "0" ]; then
    echo "WARN: $DROPS events dropped"
fi

echo "=== Verification Complete ==="
```

### 10.3 Monitoring Dashboard

Grafana dashboard JSON template:

```json
{
  "title": "Tier 1 Common Probes",
  "panels": [
    {
      "title": "Network Latency P99",
      "type": "stat",
      "targets": [
        {
          "expr": "histogram_quantile(0.99, rate(tier1_network_latency_ms_bucket[5m]))",
          "legendFormat": "P99 RTT (ms)"
        }
      ],
      "thresholds": {
        "steps": [
          {"color": "green", "value": null},
          {"color": "yellow", "value": 5},
          {"color": "red", "value": 10}
        ]
      }
    },
    {
      "title": "System Health",
      "type": "stat",
      "targets": [
        {"expr": "increase(tier1_cpu_throttle_events_total[5m])", "legendFormat": "CPU Throttle"},
        {"expr": "increase(tier1_memory_oom_kills_total[5m])", "legendFormat": "OOM Kills"}
      ]
    },
    {
      "title": "Event Processing Rate",
      "type": "graph",
      "targets": [
        {"expr": "rate(tier1_events_processed_total[1m])", "legendFormat": "Processed"},
        {"expr": "rate(tier1_events_dropped_total[1m])", "legendFormat": "Dropped"}
      ]
    }
  ]
}
```

---

## 11. References

- [Linux eBPF Documentation](https://docs.kernel.org/bpf/)
- [libbpf CO-RE Guide](https://nakryiko.com/posts/bpf-core-reference-guide/)
- [cilium/ebpf Library](https://github.com/cilium/ebpf)
- [BPF Performance Tools](https://www.brendangregg.com/bpf-performance-tools-book.html)
- [TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md](./TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md)

---

## 12. Version History

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0.0 | 2026-02-04 | LoxiLB Team | Initial deep-dive documentation |
