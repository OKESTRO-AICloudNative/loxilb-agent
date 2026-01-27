# GPU Device-Internal Monitoring with bpftime

## Overview

This directory contains eBPF programs for **GPU kernel-internal monitoring** using bpftime. This extends beyond host-side CUDA API monitoring to instrument code running **inside GPU kernels**.

## Two-Level Monitoring Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                     loxilb-ebpf-agent                           │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  Level 1: Host-Side (Existing)                                 │
│  ├─ gpu_mon.c                                                   │
│  ├─ Hooks: CUDA API calls (cudaMalloc, cudaLaunchKernel, ...)  │
│  ├─ Location: CPU (host process)                               │
│  └─ Metrics: Memory allocations, API call counts, latency      │
│                                                                 │
│  Level 2: Device-Side (NEW with bpftime!)                      │
│  ├─ gpu_device_trace.bpf.c                                      │
│  ├─ Hooks: YOUR CUDA kernels (vectorAdd, attention, ...)       │
│  ├─ Location: GPU (inside kernel execution)                    │
│  └─ Metrics: Per-thread timing, warp divergence, workload dist │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

## What Device-Side Monitoring Gives You

### 1. Per-Thread Execution Time
```c
// Thread 0:  10.5μs
// Thread 31: 15.2μs  ← Divergence detected!
// Thread 63: 10.7μs
```
**Use case**: Detect inefficient thread execution, optimize kernels

### 2. Warp Divergence Detection
```
Block 0: 32 threads, 5 divergence events
Block 1: 32 threads, 0 divergence events  ← Well-optimized!
```
**Use case**: Identify control flow issues, optimize branches

### 3. Workload Distribution
```
Thread 0-31:  Each executed 100 iterations
Thread 32-63: Each executed 50 iterations  ← Imbalance!
```
**Use case**: Optimize grid/block dimensions, balance work

### 4. Kernel Performance Breakdown
```
attention_kernel: 85% execution time
matmul_kernel:    12% execution time
embedding_lookup:  3% execution time
```
**Use case**: Identify bottleneck kernels for optimization

## Setup Guide

### Prerequisites

1. **bpftime with CUDA support** (already installed via setup_bpftime.sh)
2. **CUDA Toolkit 12.0+**
3. **Your CUDA application/workload**

### Step 1: Find Your Kernel Names

```bash
# Find kernel names in your application
./scripts/find_cuda_kernels.sh /path/to/your/cuda_app

# Or for Python extensions (PyTorch, vLLM, etc.)
./scripts/find_cuda_kernels.sh $(python -c "import torch; print(torch.__file__.replace('__init__.py', '_C.cpython-*.so'))")
```

Example output:
```
_Z9vectorAddPKfS0_Pf           # vectorAdd kernel
_Z20flash_attention_v2...     # Flash Attention
_Z15paged_attention_v1...     # Paged Attention (vLLM)
```

### Step 2: Add Hooks to gpu_device_trace.bpf.c

Edit `gpu_device_trace.bpf.c` and add your kernel hooks:

```c
// Add at the end of the file

// Hook your vectorAdd kernel
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int trace_vectoradd_entry(void *ctx) {
    return trace_kernel_entry(ctx);
}

SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int trace_vectoradd_exit(void *ctx) {
    return trace_kernel_exit(ctx);
}

// Hook your attention kernel
SEC("kprobe/_Z20flash_attention_v2_...")
int trace_attention_entry(void *ctx) {
    return trace_kernel_entry(ctx);
}

SEC("kretprobe/_Z20flash_attention_v2_...")
int trace_attention_exit(void *ctx) {
    return trace_kernel_exit(ctx);
}

// Add more kernels as needed...
```

### Step 3: Build eBPF Programs

```bash
cd gpu-ebpf/programs

# Build device-side monitoring
clang -target bpf -O2 -g \
    -I../../3rdparty/bpftime/third_party/vmlinux/x86 \
    -I../../3rdparty/bpftime/third_party/libbpf/src \
    -c gpu_device_trace.bpf.c -o gpu_device_trace.o

# Also build host-side (if not already done)
clang -target bpf -O2 -g \
    -I../common \
    -c gpu_mon.c -o gpu_mon.o
```

### Step 4: Load with bpftime

```bash
# Start bpftime daemon (one time)
export BPFTIME_RUN_WITH_KERNEL=false
~/.bpftime/bin/bpftime daemon &

# Start loxilb-ebpf-agent
# It will load BOTH gpu_mon.o and gpu_device_trace.o
./loxilb-ebpf-agent --config=configs/agent-userspace.yaml
```

### Step 5: Run Your CUDA Workload

```bash
# Your application runs normally - no LD_PRELOAD needed!
python train_llm.py

# Or your custom CUDA app
./my_cuda_application

# Kernels are automatically instrumented by bpftime daemon
```

### Step 6: Verify Monitoring

```bash
# Check shared memory maps
ls -la /dev/shm/bpftime-*

# Should see:
# /dev/shm/bpftime-map-kernel_exec_time
# /dev/shm/bpftime-map-thread_exec_count
# /dev/shm/bpftime-map-block_stats
# ... plus host-side maps

# Check metrics
curl http://localhost:8080/metrics | grep gpu_kernel

# Expected metrics:
# gpu_kernel_execution_time_seconds{kernel="vectorAdd"} 0.0015
# gpu_kernel_thread_divergence_count{block="0"} 5
# gpu_kernel_thread_exec_count{thread="31"} 1000
```

## Customization

### Add Your Specific Kernels

For LLM workloads (PyTorch, vLLM, etc.):

```c
// Flash Attention
SEC("kprobe/_Z20flash_attention_v2_fwd_...")
int trace_flash_attn(void *ctx) {
    // Custom logic for attention kernels
    u64 ts = bpf_get_globaltimer();
    // Track attention computation time
    return trace_kernel_entry(ctx);
}

// MatMul kernels
SEC("kprobe/_ZN2at6native15matmul_cuda_...")
int trace_matmul(void *ctx) {
    // Track matrix multiplication
    return trace_kernel_entry(ctx);
}

// Custom metrics per kernel type
SEC("kretprobe/_Z20flash_attention_v2_fwd_...")
int trace_flash_attn_exit(void *ctx) {
    // Collect attention-specific metrics
    // Example: QK^T computation time, softmax time, etc.
    return trace_kernel_exit(ctx);
}
```

### Conditional Monitoring

```c
// Only monitor if execution is slow
SEC("kretprobe/_Z9myKernelP...")
int trace_conditional(void *ctx) {
    u64 duration = calculate_duration();
    
    // Only record if > 10μs (filter fast executions)
    if (duration > 10000) {
        bpf_map_update_elem(&slow_kernels, &key, &duration, BPF_ANY);
    }
    
    return 0;
}
```

### Per-Kernel Custom Stats

```c
struct attention_stats {
    u64 qk_time_ns;
    u64 softmax_time_ns;
    u64 value_time_ns;
    u32 seq_length;
    u32 head_dim;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, u32);
    __type(value, struct attention_stats);
} attention_detailed_stats SEC(".maps");

SEC("kprobe/_Z20flash_attention_...")
int trace_attention_detailed(void *ctx) {
    // Extract kernel parameters
    // (requires understanding kernel ABI)
    
    struct attention_stats stats = {
        .qk_time_ns = 0,  // Will be updated in exit
        .seq_length = extract_seq_len(),
        .head_dim = extract_head_dim(),
    };
    
    bpf_map_update_elem(&attention_detailed_stats, &key, &stats, BPF_ANY);
    return 0;
}
```

## Comparison: Host vs. Device Monitoring

| Aspect | Host-Side (gpu_mon.c) | Device-Side (gpu_device_trace.bpf.c) |
|--------|----------------------|--------------------------------------|
| **Location** | CPU (CUDA API calls) | GPU (inside kernels) |
| **Granularity** | Per-process, per-API-call | Per-thread, per-block, per-warp |
| **Visibility** | API boundary only | Kernel internals |
| **Metrics** | Memory, launches, transfers | Execution time, divergence, distribution |
| **Overhead** | Very low (~300ns per call) | Low (~50ns per thread) |
| **Works with** | Any CUDA app | Apps using bpftime daemon |
| **Use case** | Resource tracking, quotas | Performance optimization |

## Advanced Use Cases

### 1. LLM Inference Optimization

Monitor transformer layers to identify bottlenecks:

```c
// Hook all attention kernels
SEC("kprobe/_Z.*attention.*")
int trace_all_attention(void *ctx) {
    // Track which attention layers are slow
}

// Hook FFN (Feed-Forward Network) kernels
SEC("kprobe/_Z.*feed_forward.*")
int trace_ffn(void *ctx) {
    // Compare attention vs. FFN time
}
```

### 2. Warp Divergence Analysis

Detect and quantify divergence:

```c
SEC("kretprobe/_Z9myKernelP...")
int analyze_divergence(void *ctx) {
    u64 tid_x, block_x;
    bpf_get_thread_idx(&tid_x, NULL, NULL);
    bpf_get_block_idx(&block_x, NULL, NULL);
    
    // Check if thread is last in warp
    if (tid_x % 32 == 31) {
        // Calculate warp divergence
        u64 max_time = get_max_thread_time_in_warp();
        u64 min_time = get_min_thread_time_in_warp();
        u64 divergence = max_time - min_time;
        
        if (divergence > 1000) {  // > 1μs difference
            bpf_map_update_elem(&warp_divergence_map, &block_x, &divergence, BPF_ANY);
        }
    }
    return 0;
}
```

### 3. Memory Access Pattern Analysis

(Requires more advanced GPU helpers - future work)

```c
// Hypothetical: Track memory coalescing
SEC("kprobe/_Z9myKernelP...")
int trace_memory_access(void *ctx) {
    // Would need GPU memory access instrumentation
    // Track: coalesced vs. uncoalesced loads
}
```

## Limitations

1. **Requires CUDA 12.0+**: bpftime GPU attachment uses newer CUDA APIs
2. **PTX injection overhead**: ~50ns per instrumented thread (negligible for most workloads)
3. **Symbol availability**: Kernel names must be in symbol table (not stripped)
4. **No inline kernel visibility**: Cannot see device functions called within kernels
5. **Limited GPU helpers**: Only basic helpers available (timing, thread/block IDs)

## Troubleshooting

### Kernels not being hooked?

```bash
# Check if bpftime daemon is running
ps aux | grep bpftime

# Check if kernel names are correct
./scripts/find_cuda_kernels.sh /path/to/app

# Enable verbose logging
export BPFTIME_LOG_OUTPUT=console
export BPFTIME_LOG_LEVEL=debug
~/.bpftime/bin/bpftime daemon
```

### No data in maps?

```bash
# Verify maps exist
ls -la /dev/shm/bpftime-map-*

# Check map contents
bpftool map dump name kernel_exec_time

# Or from your agent
curl http://localhost:8080/metrics | grep gpu_kernel
```

### High overhead?

```c
// Reduce instrumentation frequency
SEC("kprobe/_Z9myKernelP...")
int trace_sampled(void *ctx) {
    // Only trace 1% of executions
    if (bpf_get_prandom_u32() % 100 != 0)
        return 0;
    
    return trace_kernel_entry(ctx);
}
```

## References

- bpftime GPU support: https://github.com/eunomia-bpf/bpftime/tree/master/example/gpu
- CUDA binary tools: https://docs.nvidia.com/cuda/cuda-binary-utilities/
- GPU performance optimization: https://docs.nvidia.com/cuda/cuda-c-best-practices-guide/

## Next Steps

1. Identify your critical CUDA kernels
2. Add hooks to `gpu_device_trace.bpf.c`
3. Build and load with bpftime
4. Analyze metrics and optimize!
