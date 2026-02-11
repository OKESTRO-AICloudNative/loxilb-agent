# Advanced State Tracing Design

**Version:** 1.0  
**Date:** January 27, 2026  
**Target Audience:** Architects and senior developers planning future GPU monitoring capabilities

## Table of Contents

1. [Vision](#vision)
2. [Current State vs. Future State](#current-state-vs-future-state)
3. [Advanced Tracing Dimensions](#advanced-tracing-dimensions)
4. [Technical Challenges](#technical-challenges)
5. [Proposed Solutions](#proposed-solutions)
6. [Performance Considerations](#performance-considerations)
7. [Implementation Roadmap](#implementation-roadmap)
8. [Research Areas](#research-areas)

---

## Vision

**Goal:** Transform loxilb-ebpf-agent from a basic GPU monitoring tool into a **comprehensive AI workload observability platform** capable of:

1. **Multi-dimensional correlation** across GPU, CPU, network, and storage
2. **Predictive analytics** for resource exhaustion and performance degradation
3. **Distributed tracing** for multi-node, multi-GPU AI/ML workflows
4. **Fine-grained profiling** at kernel, memory, and communication layers
5. **Real-time anomaly detection** with automated remediation

---

## Current State vs. Future State

### Current State (Phase 0 + Phase 1)

| Dimension | Current Capability | Limitations |
|-----------|-------------------|-------------|
| **GPU Kernels** | Per-process aggregate metrics | No per-kernel breakdown |
| **Memory** | Total allocation/free events | No fragmentation tracking |
| **Multi-GPU** | Single device support | No cross-GPU correlation |
| **Distributed** | None | No multi-node visibility |
| **Application** | Generic CUDA monitoring | No app-specific insights |
| **Prediction** | None | Reactive monitoring only |

### Future State (Phase 2-5+)

| Dimension | Future Capability | Value Proposition |
|-----------|------------------|-------------------|
| **GPU Kernels** | Per-kernel metrics with execution graphs | Identify performance bottlenecks |
| **Memory** | Fragmentation, lifetime analysis, leak detection | Prevent OOM crashes |
| **Multi-GPU** | P2P transfer tracking, NUMA affinity | Optimize multi-GPU utilization |
| **Distributed** | NCCL/RCCL tracing, cross-node correlation | Debug distributed training |
| **Application** | vLLM, PyTorch, TensorFlow-specific insights | Actionable recommendations |
| **Prediction** | ML-based forecasting (30s-5min ahead) | Proactive load balancing |

---

## Advanced Tracing Dimensions

### 1. Execution Graph Tracing

**Problem:** Understanding **dependencies** between GPU operations (kernel → kernel, kernel → memory, kernel → communication).

**Solution:** Build a directed acyclic graph (DAG) of GPU operations.

#### Architecture

```
┌────────────────────────────────────────────────────────────┐
│          GPU Workload (e.g., vLLM Inference)               │
│                                                            │
│  Execution Timeline:                                       │
│  ┌──────┐    ┌──────┐    ┌──────┐    ┌──────┐              │
│  │ K1   │───▶│ K2   │───▶│ K3   │───▶│ K4   │              │
│  │Attn  │    │GEMM  │    │Act   │    │Softmax│             │
│  └──┬───┘    └──┬───┘    └──┬───┘    └──┬───┘              │
│     │           │           │           │                  │
│     └───────────┴───────────┴───────────┘                  │
│          Data Dependencies (via memory)                    │
└────────────────────────────────────────────────────────────┘
                        │
                        │ Trace events with causality
                        ↓
┌────────────────────────────────────────────────────────────┐
│               Execution Graph Builder                      │
│                                                            │
│  Graph Structure:                                          │
│  Node: {kernel_id, start_time, end_time, device_id}        │
│  Edge: {dependency_type: DATA | CONTROL | STREAM}          │
│                                                            │
│  Example DAG:                                              │
│      K1 (Attention)                                        │
│       │                                                    │
│       ├─(DATA)─▶ K2 (GEMM)                                 │
│       │            │                                       │
│       │            └─(DATA)─▶ K3 (Activation)              │
│       │                         │                          │
│       └─(STREAM)─────────────▶ K4 (Softmax)                │
└────────────────────────────────────────────────────────────┘
```

#### Implementation

**BPF Program Extension:**

```c
struct kernel_dependency {
    u32 predecessor_hash;
    u32 successor_hash;
    u64 data_address;     // Shared memory address (if DATA dependency)
    u32 stream_id;        // CUDA stream (if STREAM dependency)
    u8 dependency_type;   // DATA=1, CONTROL=2, STREAM=3
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 16384);
    __type(key, u64);  // Composite: (predecessor_hash << 32) | successor_hash
    __type(value, struct kernel_dependency);
} kernel_dependencies SEC(".maps");

SEC("kretprobe/*")
int krp_gpu__cuda_track_deps()
{
    // On kernel exit, analyze which memory addresses were written
    // On next kernel entry, check if it reads same addresses
    // If match, record dependency edge
    
    u32 kernel_hash = get_current_kernel_hash();
    u64 write_addrs[MAX_WRITES];
    int num_writes = get_kernel_writes(write_addrs);
    
    for (int i = 0; i < num_writes; i++) {
        u64 addr = write_addrs[i];
        
        // Record: "kernel_hash writes to addr"
        struct memory_write_log log = {
            .kernel_hash = kernel_hash,
            .timestamp = bpf_get_globaltimer()
        };
        bpf_map_update_elem(&memory_writes, &addr, &log, BPF_ANY);
    }
    
    return 0;
}

SEC("kprobe/*")
int kp_gpu__cuda_check_deps()
{
    u32 kernel_hash = get_current_kernel_hash();
    u64 read_addrs[MAX_READS];
    int num_reads = get_kernel_reads(read_addrs);
    
    for (int i = 0; i < num_reads; i++) {
        u64 addr = read_addrs[i];
        
        // Check: "was this addr recently written by another kernel?"
        struct memory_write_log *log = bpf_map_lookup_elem(&memory_writes, &addr);
        if (log && (bpf_get_globaltimer() - log->timestamp) < DEPENDENCY_WINDOW_NS) {
            // Found dependency!
            u64 dep_key = ((u64)log->kernel_hash << 32) | kernel_hash;
            struct kernel_dependency dep = {
                .predecessor_hash = log->kernel_hash,
                .successor_hash = kernel_hash,
                .data_address = addr,
                .dependency_type = DEP_TYPE_DATA
            };
            bpf_map_update_elem(&kernel_dependencies, &dep_key, &dep, BPF_ANY);
        }
    }
    
    return 0;
}
```

**Userspace Analysis:**

```go
type ExecutionGraph struct {
    nodes map[uint32]*KernelNode
    edges []*DependencyEdge
}

type KernelNode struct {
    Hash      uint32
    Name      string
    StartTime time.Time
    EndTime   time.Time
    DeviceID  int
}

type DependencyEdge struct {
    From           uint32
    To             uint32
    Type           DependencyType
    DataAddress    uint64
    StreamID       uint32
}

func (g *ExecutionGraph) BuildCriticalPath() []*KernelNode {
    // Find longest path through DAG (critical path)
    // This identifies performance bottleneck kernels
    
    longestPath := make(map[uint32]time.Duration)
    
    // Topological sort
    sorted := g.topologicalSort()
    
    for _, nodeHash := range sorted {
        node := g.nodes[nodeHash]
        maxPredTime := time.Duration(0)
        
        for _, edge := range g.edges {
            if edge.To == nodeHash {
                predTime := longestPath[edge.From] + 
                           g.nodes[edge.From].EndTime.Sub(g.nodes[edge.From].StartTime)
                if predTime > maxPredTime {
                    maxPredTime = predTime
                }
            }
        }
        
        longestPath[nodeHash] = maxPredTime + 
                               node.EndTime.Sub(node.StartTime)
    }
    
    // Return path with maximum duration
    // ...
}
```

### 2. Memory Lifetime and Fragmentation Analysis

**Problem:** GPU memory fragmentation leads to allocation failures even when total free memory is sufficient.

**Solution:** Track allocation patterns and predict fragmentation.

#### Implementation

```go
type MemoryFragmentationAnalyzer struct {
    allocations []MemorySegment
    freeRanges  []MemoryRange
}

type MemorySegment struct {
    Address    uint64
    Size       uint64
    AllocTime  time.Time
    LastAccess time.Time
    PID        uint32
}

func (a *MemoryFragmentationAnalyzer) CalculateFragmentation() FragmentationMetrics {
    // Sort allocations by address
    sort.Slice(a.allocations, func(i, j int) bool {
        return a.allocations[i].Address < a.allocations[j].Address
    })
    
    metrics := FragmentationMetrics{}
    
    // External fragmentation: sum of gaps between allocations
    for i := 1; i < len(a.allocations); i++ {
        prevEnd := a.allocations[i-1].Address + a.allocations[i-1].Size
        gap := a.allocations[i].Address - prevEnd
        if gap > 0 {
            metrics.TotalGapSize += gap
            metrics.NumGaps++
            if gap > metrics.LargestGap {
                metrics.LargestGap = gap
            }
        }
    }
    
    // Fragmentation index: 0 (no fragmentation) to 1 (severe)
    totalRange := a.allocations[len(a.allocations)-1].Address - 
                 a.allocations[0].Address
    metrics.FragmentationIndex = float64(metrics.TotalGapSize) / float64(totalRange)
    
    return metrics
}

func (a *MemoryFragmentationAnalyzer) PredictAllocationFailure(requestedSize uint64) bool {
    // Check if any single free range can satisfy request
    largestFreeBlock := a.freeRanges[0].Size  // Assume sorted
    
    if largestFreeBlock < requestedSize {
        // Allocation will fail despite total free memory being sufficient
        return true
    }
    
    return false
}
```

### 3. Multi-GPU NUMA Affinity Tracking

**Problem:** Non-optimal GPU-to-GPU and GPU-to-CPU communication paths degrade performance.

**Solution:** Track P2P transfer patterns and recommend affinity optimizations.

#### Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                  8x GPU Node (e.g., DGX A100)               │
│                                                             │
│  NUMA Node 0             NUMA Node 1                        │
│  ┌─────────────┐        ┌─────────────┐                     │
│  │ CPU 0-31    │        │ CPU 32-63   │                     │
│  └─────┬───────┘        └─────┬───────┘                     │
│        │  NVLink              │  NVLink                     │
│  ┌─────▼───────┐        ┌─────▼───────┐                     │
│  │ GPU 0, 1    │◀──────▶│ GPU 2, 3    │                     │
│  │ GPU 4, 5    │◀──────▶│ GPU 6, 7    │                     │
│  └─────────────┘        └─────────────┘                     │
│                                                             │
│  Transfer Patterns (monitored):                             │
│  • GPU 0 → GPU 2: High bandwidth (NVLink)                   │
│  • GPU 0 → GPU 7: Low bandwidth (PCIe)                      │
│  • CPU 0 → GPU 4: Optimal (NUMA-local)                      │
│  • CPU 32 → GPU 0: Suboptimal (cross-NUMA)                  │
└─────────────────────────────────────────────────────────────┘
```

#### Implementation

```c
// BPF tracking for GPU-to-GPU transfers
SEC("uprobe:cudaMemcpyPeerAsync")
int probe_memcpy_peer(struct pt_regs *ctx)
{
    void *dst = (void *)PT_REGS_PARM1(ctx);
    int dstDevice = PT_REGS_PARM2(ctx);
    void *src = (void *)PT_REGS_PARM3(ctx);
    int srcDevice = PT_REGS_PARM4(ctx);
    size_t count = PT_REGS_PARM5(ctx);
    
    struct p2p_transfer transfer = {
        .src_device = srcDevice,
        .dst_device = dstDevice,
        .size = count,
        .timestamp = bpf_ktime_get_ns()
    };
    
    u64 key = ((u64)srcDevice << 32) | dstDevice;
    
    // Aggregate transfers by device pair
    struct p2p_stats *stats = bpf_map_lookup_elem(&p2p_transfer_stats, &key);
    if (stats) {
        __sync_fetch_and_add(&stats->total_bytes, count);
        __sync_fetch_and_add(&stats->transfer_count, 1);
    } else {
        struct p2p_stats new_stats = {
            .total_bytes = count,
            .transfer_count = 1
        };
        bpf_map_update_elem(&p2p_transfer_stats, &key, &new_stats, BPF_NOEXIST);
    }
    
    return 0;
}
```

```go
type NUMAAffinityAnalyzer struct {
    topology     *GPUTopology
    transferStats map[DevicePair]*P2PStats
}

func (a *NUMAAffinityAnalyzer) RecommendOptimalPlacement() PlacementRecommendation {
    rec := PlacementRecommendation{}
    
    // Analyze transfer patterns
    for pair, stats := range a.transferStats {
        bandwidth := a.topology.GetBandwidth(pair.Src, pair.Dst)
        
        if stats.TotalBytes > THRESHOLD && bandwidth < OPTIMAL_BANDWIDTH {
            rec.Warnings = append(rec.Warnings, Warning{
                Type: "SuboptimalTopology",
                Message: fmt.Sprintf(
                    "High traffic (%d GB) between GPU %d and GPU %d with low bandwidth (%d GB/s). "+
                    "Consider migrating workload.",
                    stats.TotalBytes / 1e9, pair.Src, pair.Dst, bandwidth,
                ),
            })
        }
    }
    
    return rec
}
```

### 4. Distributed Training Tracing

**Problem:** Multi-node training bottlenecks are hard to diagnose (NCCL hangs, stragglers, network issues).

**Solution:** Trace NCCL collective operations across nodes.

#### Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                      Node 0 (Rank 0-7)                      │
│  ┌──────────────────────────────────────────────────┐       │
│  │  NCCL AllReduce (gradient sync)                  │       │
│  │  Start: T0                                       │       │
│  │  ┌─────┐ ┌─────┐ ┌─────┐ ┌─────┐                 │       │
│  │  │ GPU0│ │ GPU1│ │ GPU2│ │ GPU3│                 │       │
│  │  └──┬──┘ └──┬──┘ └──┬──┘ └──┬──┘                 │       │
│  │     └───────┴───────┴───────┘                    │       │
│  │          Local Reduce                            │       │
│  └───────────────────┬──────────────────────────────┘       │
│                      │                                      │
│                      │ Network (InfiniBand)                 │
└──────────────────────┼──────────────────────────────────────┘
                       │
┌──────────────────────┼──────────────────────────────────────┐
│                      │      Node 1 (Rank 8-15)              │
│  ┌───────────────────▼──────────────────────────────┐       │
│  │  NCCL AllReduce (gradient sync)                  │       │
│  │  Start: T0 + 5ms (STRAGGLER!)                    │       │
│  │  ┌─────┐ ┌─────┐ ┌─────┐ ┌─────┐                 │       │
│  │  │ GPU8│ │ GPU9│ │GPU10│ │GPU11│                 │       │
│  └──────────────────────────────────────────────────┘       │
└─────────────────────────────────────────────────────────────┘

Agent on each node publishes NCCL events to central collector
→ Correlation engine detects straggler (Node 1 delayed by 5ms)
→ Root cause: GPU9 had concurrent kernel launch
```

#### Implementation

```c
// NCCL operation tracking
SEC("uprobe:ncclAllReduce")
int probe_nccl_allreduce_entry(struct pt_regs *ctx)
{
    const void *sendbuff = (void *)PT_REGS_PARM1(ctx);
    void *recvbuff = (void *)PT_REGS_PARM2(ctx);
    size_t count = PT_REGS_PARM3(ctx);
    ncclDataType_t datatype = PT_REGS_PARM4(ctx);
    ncclRedOp_t op = PT_REGS_PARM5(ctx);
    ncclComm_t comm = (ncclComm_t)PT_REGS_PARM6(ctx);
    
    // Extract NCCL rank and communicator ID
    int rank = get_nccl_rank(comm);
    u64 comm_id = get_nccl_comm_id(comm);
    
    struct nccl_collective_event evt = {
        .type = NCCL_ALLREDUCE,
        .rank = rank,
        .comm_id = comm_id,
        .count = count,
        .datatype = datatype,
        .op = op,
        .start_time = bpf_ktime_get_ns()
    };
    
    u64 key = (comm_id << 32) | rank;
    bpf_map_update_elem(&nccl_pending_ops, &key, &evt, BPF_ANY);
    
    return 0;
}

SEC("uretprobe:ncclAllReduce")
int probe_nccl_allreduce_exit(struct pt_regs *ctx)
{
    // Similar to entry, compute duration and publish event
    // ...
}
```

```go
// Multi-node correlation engine
type DistributedTracingCollector struct {
    nodes map[string]*NodeTracer
    mu    sync.RWMutex
}

type CollectiveOperation struct {
    CommID    uint64
    Type      string  // "AllReduce", "AllGather", etc.
    Ranks     []RankTiming
    StartTime time.Time
    EndTime   time.Time
}

type RankTiming struct {
    NodeID    string
    Rank      int
    StartTime time.Time
    EndTime   time.Time
}

func (c *DistributedTracingCollector) AnalyzeStraggler(op *CollectiveOperation) *StragglerReport {
    // Find rank with latest start time or longest duration
    var slowestRank *RankTiming
    avgDuration := time.Duration(0)
    
    for _, rank := range op.Ranks {
        duration := rank.EndTime.Sub(rank.StartTime)
        avgDuration += duration
        
        if slowestRank == nil || duration > slowestRank.EndTime.Sub(slowestRank.StartTime) {
            slowestRank = &rank
        }
    }
    
    avgDuration /= time.Duration(len(op.Ranks))
    slowestDuration := slowestRank.EndTime.Sub(slowestRank.StartTime)
    
    if slowestDuration > avgDuration * 1.5 {
        return &StragglerReport{
            NodeID:      slowestRank.NodeID,
            Rank:        slowestRank.Rank,
            Duration:    slowestDuration,
            AvgDuration: avgDuration,
            Slowdown:    float64(slowestDuration) / float64(avgDuration),
        }
    }
    
    return nil
}
```

### 5. Predictive Analytics

**Problem:** Reactive monitoring detects issues after they occur. Need proactive alerting.

**Solution:** Time-series forecasting using simple linear models or ML.

#### Implementation

```go
type PredictiveEngine struct {
    history *TimeSeriesBuffer
    model   *ForecastModel
}

type TimeSeriesBuffer struct {
    samples []MetricSample
    maxSize int
}

type MetricSample struct {
    Timestamp time.Time
    Value     float64
}

func (p *PredictiveEngine) ForecastMemoryUsage(horizon time.Duration) (float64, error) {
    // Simple linear regression
    // y = mx + b, where y = memory usage, x = time
    
    if len(p.history.samples) < 10 {
        return 0, errors.New("insufficient data")
    }
    
    // Calculate trend
    n := float64(len(p.history.samples))
    sumX := 0.0
    sumY := 0.0
    sumXY := 0.0
    sumXX := 0.0
    
    baseTime := p.history.samples[0].Timestamp
    
    for i, sample := range p.history.samples {
        x := float64(i)
        y := sample.Value
        sumX += x
        sumY += y
        sumXY += x * y
        sumXX += x * x
    }
    
    slope := (n*sumXY - sumX*sumY) / (n*sumXX - sumX*sumX)
    intercept := (sumY - slope*sumX) / n
    
    // Forecast
    futureX := n + (horizon.Seconds() / 5.0)  // Assuming 5s sampling interval
    forecast := slope*futureX + intercept
    
    // Confidence interval (simplified)
    variance := 0.0
    for i, sample := range p.history.samples {
        predicted := slope*float64(i) + intercept
        variance += (sample.Value - predicted) * (sample.Value - predicted)
    }
    stdDev := math.Sqrt(variance / n)
    
    // If forecast exceeds threshold with high confidence, alert
    threshold := 0.9 * MAX_GPU_MEMORY
    if forecast > threshold {
        confidence := 1.0 - (stdDev / forecast)
        if confidence > 0.8 {
            return forecast, fmt.Errorf("OOM predicted in %v (%.1f%% confidence)", 
                                       horizon, confidence*100)
        }
    }
    
    return forecast, nil
}
```

---

## Technical Challenges

### Challenge 1: Overhead at Scale

**Problem:** Advanced tracing (execution graphs, memory tracking) generates massive event volumes.

**Mitigation Strategies:**

1. **Sampling:** Only trace 1-10% of events
2. **Aggregation:** Compute statistics in eBPF, publish summaries
3. **Adaptive tracing:** Increase granularity only when anomalies detected
4. **Ring buffer batching:** Batch 100 events before userspace read

### Challenge 2: Multi-Node Synchronization

**Problem:** Correlating events across nodes with clock skew and network latency.

**Solution:** Use logical clocks (Lamport timestamps) or hardware timestamping (PTP).

```go
type LogicalClock struct {
    counter uint64
    nodeID  string
    mu      sync.Mutex
}

func (c *LogicalClock) Tick() uint64 {
    c.mu.Lock()
    defer c.mu.Unlock()
    c.counter++
    return c.counter
}

func (c *LogicalClock) Update(remote uint64) {
    c.mu.Lock()
    defer c.mu.Unlock()
    if remote > c.counter {
        c.counter = remote
    }
    c.counter++
}
```

### Challenge 3: Kernel Source Unavailability

**Problem:** Many CUDA kernels are in closed-source libraries (cuBLAS, cuDNN).

**Workaround:** Trace at API boundaries (cudaLaunchKernel) rather than kernel internals.

### Challenge 4: bpftime Stability

**Problem:** bpftime is experimental; production deployments should minimize dependency.

**Recommendation:** Use Layer 3 (bpftime) for research only; rely on Layer 1 & 2 for production.

---

## Performance Considerations

### Overhead Budget

| Feature | Target Overhead | Maximum Overhead |
|---------|----------------|------------------|
| **Execution Graphs** | 1% | 5% |
| **Memory Tracking** | 0.5% | 2% |
| **NCCL Tracing** | 2% | 10% |
| **Predictive Analytics** | 0.1% (userspace only) | 1% |

### Scalability Targets

| Dimension | Target | Stretch Goal |
|-----------|--------|--------------|
| **Events/sec per GPU** | 10K | 100K |
| **GPUs per node** | 8 | 16 |
| **Nodes per cluster** | 100 | 1000 |
| **Retention period** | 24 hours | 7 days |

---

## Implementation Roadmap

### Phase 2 (Q2 2026): Enhanced Correlation

- [ ] Execution graph tracking
- [ ] Memory fragmentation analysis
- [ ] Multi-GPU P2P transfer monitoring

### Phase 3 (Q3 2026): Distributed Tracing

- [ ] NCCL collective operation tracing
- [ ] Multi-node event correlation
- [ ] Straggler detection and root cause analysis

### Phase 4 (Q4 2026): Predictive Analytics

- [ ] Time-series forecasting for memory/GPU utilization
- [ ] Anomaly detection (sudden utilization drops, memory leaks)
- [ ] Automated recommendations (scaling, rebalancing)

### Phase 5 (Q1 2027): Production Hardening

- [ ] Reduce overhead to < 1% for all features
- [ ] Support 1000-node clusters
- [ ] Integration with major ML frameworks (vLLM, PyTorch, TensorFlow)

---

## Research Areas

### 1. ML-Based Performance Modeling

**Goal:** Predict GPU kernel execution time based on input size, model architecture, and hardware config.

**Approach:**
- Collect training data: (kernel_name, input_shape, GPU_model) → execution_time
- Train regression model (XGBoost, neural network)
- Use for capacity planning and routing decisions

### 2. Automatic Kernel Optimization

**Goal:** Detect inefficient CUDA kernels and suggest optimizations.

**Metrics:**
- Low SM occupancy (< 50%)
- High memory bandwidth (> 80% peak)
- Frequent global memory accesses

**Recommendations:**
- Increase block size
- Use shared memory
- Enable L2 cache hints

### 3. GPU Virtualization Support

**Goal:** Monitor GPUs in MIG (Multi-Instance GPU) and vGPU environments.

**Challenge:** Limited visibility into virtualized GPUs.

**Solution:** Integrate with NVIDIA vGPU Manager APIs.

---

## Summary

This design document outlines a comprehensive roadmap for extending loxilb-ebpf-agent from basic GPU monitoring to advanced AI workload observability. Key capabilities include:

1. **Execution graph tracing** for understanding kernel dependencies
2. **Memory fragmentation analysis** for preventing OOM failures
3. **Multi-GPU NUMA affinity tracking** for optimizing topology
4. **Distributed training tracing** for debugging multi-node issues
5. **Predictive analytics** for proactive resource management

**Implementation Priority:**
- ✅ **Phase 2** (Enhanced Correlation): High value, medium complexity
- ⚠️ **Phase 3** (Distributed Tracing): High value, high complexity
- ⚠️ **Phase 4** (Predictive Analytics): Medium value, medium complexity
- 🔬 **Phase 5** (Production Hardening): Critical for scale

**Next Steps:**
- Review [CUDA_PROBING_EXTENSION_GUIDE.md](./CUDA_PROBING_EXTENSION_GUIDE.md) for Phase 1-2 implementation
- See [TROUBLESHOOTING_GUIDE.md](./TROUBLESHOOTING_GUIDE.md) for common issues
- Consult [DEVELOPER_EXTENSION_GUIDE.md](./DEVELOPER_EXTENSION_GUIDE.md) for contributing guidelines
