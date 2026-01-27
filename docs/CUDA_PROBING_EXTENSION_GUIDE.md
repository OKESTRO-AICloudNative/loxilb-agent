# CUDA Probing Extension Guide

**Version:** 1.0  
**Date:** January 27, 2026  
**Target Audience:** Developers extending CUDA monitoring to support advanced state tracing

## Table of Contents

1. [Introduction](#introduction)
2. [Phase 1: Dynamic Kernel Discovery](#phase-1-dynamic-kernel-discovery)
3. [Phase 2: vLLM Hybrid Instrumentation](#phase-2-vllm-hybrid-instrumentation)
4. [Phase 3: Advanced Memory Tracking](#phase-3-advanced-memory-tracking)
5. [Phase 4: Multi-GPU Coordination](#phase-4-multi-gpu-coordination)
6. [Phase 5: NCCL Collective Monitoring](#phase-5-nccl-collective-monitoring)
7. [Implementation Patterns](#implementation-patterns)
8. [Testing Strategies](#testing-strategies)

---

## Introduction

This guide provides a roadmap for extending the basic GPU monitoring capabilities (Phase 0) to support comprehensive CUDA workload state tracing. The extensions are designed to be **incrementally adoptable**, allowing teams to implement features based on their specific requirements.

### Current State (Phase 0)

✅ **Implemented:**
- Single CUDA kernel monitoring (`vectorAdd`)
- Per-PID execution time and call count
- Shared memory event bus
- Basic Layer 1 (eBPF) + Layer 2 (NVML) integration

❌ **Missing:**
- Dynamic kernel discovery (monitors only hardcoded kernel)
- Per-kernel metrics (all kernels aggregated by PID)
- Memory allocation tracking
- Multi-GPU support
- vLLM/application-level correlation

### Extension Phases Overview

| Phase | Goal | Complexity | Production Ready |
|-------|------|------------|------------------|
| **Phase 1** | Dynamic kernel discovery | Medium | ✅ Recommended |
| **Phase 2** | vLLM hybrid instrumentation | High | ⚠️ Conditional |
| **Phase 3** | Advanced memory tracking | Medium | ✅ Recommended |
| **Phase 4** | Multi-GPU coordination | Low | ✅ Recommended |
| **Phase 5** | NCCL collective monitoring | High | ⚠️ Research |

---

## Phase 1: Dynamic Kernel Discovery

### Goal

Enable automatic discovery and attachment to **all CUDA kernels** in arbitrary GPU workloads (vLLM, PyTorch, TensorFlow, etc.), eliminating the hardcoded `_Z9vectorAddPKfS0_Pf` limitation.

### Problem Statement

**Current Limitation:**
```c
// Only monitors this specific kernel
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int kp_gpu__cuda() { ... }
```

**Real-World Challenge:**
- vLLM has ~100 unique CUDA kernels
- PyTorch has ~500 kernels
- Kernel names are C++ mangled (e.g., `_ZN2at6native29vectorized_elementwise_kernelILi128E...`)
- Applications dynamically load kernels at runtime

### Architecture

```
┌────────────────────────────────────────────────────────────┐
│         CUDA Application (vLLM, PyTorch, etc.)             │
│                                                             │
│  Kernel Discovery Phase:                                   │
│  1. Application loads .cubin files                         │
│  2. CUDA runtime registers kernels                         │
│  3. bpftime/agent enumerates registered kernels            │
│  4. Attach probes dynamically                              │
│                                                             │
│  ┌──────────────────────────────────────────────────┐      │
│  │  Kernel Registry (in CUDA driver)                │      │
│  │  • flash_fwd_kernel_v2                           │      │
│  │  • cutlass_tensorop_sm80_...                     │      │
│  │  • vectorized_elementwise_kernel<128>...         │      │
│  │  • reduce_kernel_half_float                      │      │
│  └──────────────────────────────────────────────────┘      │
└───────────────────────────┬────────────────────────────────┘
                            │
                            │ Probe attachment
                            ↓
┌────────────────────────────────────────────────────────────┐
│         bpftime Runtime + BPF Program                      │
│                                                             │
│  ┌──────────────────────────────────────────────────┐      │
│  │  Wildcard Attachment: SEC("kprobe/*")            │      │
│  │                                                   │      │
│  │  For each discovered kernel:                     │      │
│  │  • Attach kprobe at entry                        │      │
│  │  • Attach kretprobe at exit                      │      │
│  │  • Create per-kernel tracking structures         │      │
│  └──────────────────────────────────────────────────┘      │
└────────────────────────────────────────────────────────────┘
```

### Implementation Approach A: bpftime Wildcard Extension

**Recommended for Layer 3 (bpftime) monitoring**

#### Step 1: Extend bpftime with Kernel Discovery

**File:** `3rdparty/bpftime/runtime/src/nv_attach_impl.cpp`

```cpp
class GPUKernelRegistry {
public:
    struct KernelInfo {
        std::string mangled_name;
        std::string demangled_name;
        void* function_ptr;
        uint32_t hash;
    };

    // Discover all loaded CUDA kernels
    static std::vector<KernelInfo> discoverAllKernels() {
        std::vector<KernelInfo> kernels;
        
        // Method 1: Enumerate via CUDA Driver API
        int deviceCount;
        cuDeviceGetCount(&deviceCount);
        
        for (int dev = 0; dev < deviceCount; dev++) {
            CUdevice device;
            CUcontext context;
            cuDeviceGet(&device, dev);
            cuCtxCreate(&context, 0, device);
            
            // Enumerate all modules loaded in this context
            // (Requires CUDA Driver API internal access)
            enumerateModuleKernels(context, kernels);
            
            cuCtxDestroy(context);
        }
        
        // Method 2: Hook cuModuleLoadData/cuModuleLoad
        // Register callback to capture kernel loads
        
        return kernels;
    }

private:
    static void enumerateModuleKernels(CUcontext ctx, 
                                       std::vector<KernelInfo>& out) {
        // Iterate through loaded modules
        // For each module, use cuModuleEnumerateFunctions()
        // (This is a proposed CUDA API - may need driver hacks)
        
        CUmodule module;
        CUfunction function;
        
        // Pseudo-code (actual implementation depends on CUDA version)
        int numFunctions;
        cuModuleGetFunctionCount(module, &numFunctions);
        
        for (int i = 0; i < numFunctions; i++) {
            cuModuleGetFunction(&function, module, i);
            
            const char* name;
            cuFuncGetName(&name, function);
            
            KernelInfo info;
            info.mangled_name = name;
            info.demangled_name = demangleCUDAName(name);
            info.function_ptr = (void*)function;
            info.hash = fnv1a_hash(name);
            
            out.push_back(info);
        }
    }
};
```

#### Step 2: BPF Program with Wildcard Support

**File:** `gpu_device_monitor_v2.bpf.c`

```c
/* Enhanced map structures for per-kernel tracking */

// Composite key for per-kernel metrics
struct kernel_id {
    u32 name_hash;  // FNV-1a hash of kernel name
    u32 pid;
};

struct kernel_stats {
    u64 total_exec_time_ns;
    u64 call_count;
    u64 last_timestamp;
    u32 device_id;
    u32 grid_x, grid_y, grid_z;
    u32 block_x, block_y, block_z;
};

// Map: Per-kernel entry timestamps
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 8192);  // Support concurrent kernel instances
    __type(key, struct kernel_id);
    __type(value, u64);  // Timestamp
} start_ts_v2 SEC(".maps");

// Map: Per-kernel statistics
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);  // Support many unique kernels
    __type(key, struct kernel_id);
    __type(value, struct kernel_stats);
} kernel_stats_map SEC(".maps");

// Map: Kernel name lookup (hash → string)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);
    __type(key, u32);  // name_hash
    __type(value, char[128]);  // kernel name (demangled if possible)
} kernel_names SEC(".maps");

/* New bpftime helper: Get current kernel name */
static const int (*bpf_get_kernel_name)(char *buf, u32 size) = (void *)506;

/* Universal kernel entry hook */
SEC("kprobe/*")
int kp_gpu__cuda_any()
{
    char kernel_name[128] = {0};
    
    // Get kernel name from bpftime runtime
    if (bpf_get_kernel_name(kernel_name, sizeof(kernel_name)) != 0) {
        // Fallback: use "unknown"
        __builtin_memcpy(kernel_name, "unknown", 8);
    }
    
    u32 name_hash = fnv1a_hash(kernel_name);
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    struct kernel_id kid = {
        .name_hash = name_hash,
        .pid = pid
    };
    
    // Store kernel name (only on first encounter)
    char *existing = bpf_map_lookup_elem(&kernel_names, &name_hash);
    if (!existing) {
        bpf_map_update_elem(&kernel_names, &name_hash, kernel_name, BPF_NOEXIST);
    }
    
    // Record entry timestamp
    u64 ts = bpf_get_globaltimer();
    bpf_map_update_elem(&start_ts_v2, &kid, &ts, BPF_ANY);
    
    // Increment call count
    struct kernel_stats *stats = bpf_map_lookup_elem(&kernel_stats_map, &kid);
    if (stats) {
        __atomic_add_fetch(&stats->call_count, 1, __ATOMIC_SEQ_CST);
    } else {
        struct kernel_stats new_stats = {
            .call_count = 1,
            .total_exec_time_ns = 0,
            .last_timestamp = ts
        };
        bpf_map_update_elem(&kernel_stats_map, &kid, &new_stats, BPF_NOEXIST);
    }
    
    bpf_printk("Kernel entry: %s (hash=%u)\n", kernel_name, name_hash);
    return 0;
}

/* Universal kernel exit hook */
SEC("kretprobe/*")
int krp_gpu__cuda_any()
{
    char kernel_name[128] = {0};
    bpf_get_kernel_name(kernel_name, sizeof(kernel_name));
    
    u32 name_hash = fnv1a_hash(kernel_name);
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    struct kernel_id kid = {
        .name_hash = name_hash,
        .pid = pid
    };
    
    u64 *tsp = bpf_map_lookup_elem(&start_ts_v2, &kid);
    if (!tsp) {
        return 0;  // No matching entry
    }
    
    u64 delta = bpf_get_globaltimer() - *tsp;
    bpf_map_delete_elem(&start_ts_v2, &kid);
    
    // Update kernel statistics
    struct kernel_stats *stats = bpf_map_lookup_elem(&kernel_stats_map, &kid);
    if (stats) {
        __atomic_add_fetch(&stats->total_exec_time_ns, delta, __ATOMIC_SEQ_CST);
        stats->last_timestamp = bpf_get_globaltimer();
    }
    
    bpf_printk("Kernel exit: %s duration=%lluns\n", kernel_name, delta);
    return 0;
}

/* FNV-1a hash implementation */
static __always_inline u32 fnv1a_hash(const char *str)
{
    u32 hash = 2166136261u;  // FNV offset basis
    for (int i = 0; i < 128 && str[i] != '\0'; i++) {
        hash ^= (u32)str[i];
        hash *= 16777619u;  // FNV prime
    }
    return hash;
}
```

#### Step 3: Userspace Monitor Updates

**File:** `gpu_device_monitor_v2.c`

```c
static int print_per_kernel_stats(struct gpu_device_monitor_bpf *obj)
{
    printf("\n=== Per-Kernel Execution Statistics ===\n");
    printf("%-40s  %-10s  %-10s  %-15s  %-15s\n",
           "Kernel Name", "PID", "Calls", "Total Time(ms)", "Avg Time(μs)");
    printf("-------------------------------------------------------------------------------------\n");
    
    int stats_fd = bpf_map__fd(obj->maps.kernel_stats_map);
    int names_fd = bpf_map__fd(obj->maps.kernel_names);
    
    struct kernel_id kid;
    struct kernel_stats stats;
    struct kernel_id *prev_key = NULL;
    
    while (bpf_map_get_next_key(stats_fd, prev_key, &kid) == 0) {
        if (bpf_map_lookup_elem(stats_fd, &kid, &stats) == 0) {
            // Lookup kernel name
            char kernel_name[128] = "unknown";
            bpf_map_lookup_elem(names_fd, &kid.name_hash, kernel_name);
            
            double total_ms = (double)stats.total_exec_time_ns / 1e6;
            double avg_us = (double)stats.total_exec_time_ns / stats.call_count / 1e3;
            
            printf("%-40s  %-10u  %-10lu  %-15.3f  %-15.3f\n",
                   kernel_name, kid.pid, stats.call_count, total_ms, avg_us);
            
            // Publish to shared memory
            publish_per_kernel_event(kid.pid, kernel_name, 
                                    stats.total_exec_time_ns, stats.call_count);
        }
        
        prev_key = &kid;
    }
    
    return 0;
}
```

### Implementation Approach B: Pre-Discovery Script

**Recommended for Layer 1 (host-side eBPF) monitoring**

This approach doesn't require bpftime modifications, making it more portable.

#### Step 1: Kernel Discovery Tool

**File:** `scripts/discover_cuda_kernels.sh`

```bash
#!/bin/bash
# Discover CUDA kernels from running processes or binaries

set -e

CUDA_BINARY="$1"
OUTPUT_FILE="${2:-discovered_kernels.txt}"

if [ -z "$CUDA_BINARY" ]; then
    echo "Usage: $0 <cuda_binary> [output_file]"
    exit 1
fi

echo "Discovering CUDA kernels from: $CUDA_BINARY"

# Method 1: Use cuobjdump (from CUDA toolkit)
if command -v cuobjdump &> /dev/null; then
    echo "Using cuobjdump..."
    cuobjdump -symbols "$CUDA_BINARY" | \
        grep " T " | \
        grep -v "__" | \
        awk '{print $NF}' | \
        sort -u > "$OUTPUT_FILE"
fi

# Method 2: Use nvdisasm for PTX analysis
if command -v nvdisasm &> /dev/null; then
    echo "Using nvdisasm..."
    nvdisasm "$CUDA_BINARY" | \
        grep ".visible .entry" | \
        awk '{print $3}' | \
        sort -u >> "$OUTPUT_FILE"
fi

# Method 3: Dynamic profiling (requires application run)
if command -v nsys &> /dev/null; then
    echo "Running application with Nsight Systems..."
    nsys profile --stats=true -o /tmp/nsys_report "$CUDA_BINARY"
    nsys stats /tmp/nsys_report.nsys-rep | \
        grep "Kernel" | \
        awk '{print $1}' | \
        sort -u >> "$OUTPUT_FILE"
fi

# Deduplicate
sort -u -o "$OUTPUT_FILE" "$OUTPUT_FILE"

echo "Discovered $(wc -l < $OUTPUT_FILE) unique CUDA kernels"
echo "Output: $OUTPUT_FILE"
```

#### Step 2: Generate BPF Program Dynamically

**File:** `scripts/generate_bpf_probes.py`

```python
#!/usr/bin/env python3
"""
Generate BPF program with probes for discovered CUDA kernels.
"""

import sys
import hashlib

BPF_TEMPLATE = """
// Auto-generated BPF program for CUDA kernel monitoring
// Generated from: {kernel_list_file}

#include <vmlinux.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

struct kernel_stats {{
    u64 total_exec_time_ns;
    u64 call_count;
}};

struct {{
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 8192);
    __type(key, u32);  // kernel hash
    __type(value, u64);  // timestamp
}} start_ts SEC(".maps");

struct {{
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key, u32);  // kernel hash
    __type(value, struct kernel_stats);
}} kernel_stats SEC(".maps");

{probe_definitions}

char LICENSE[] SEC("license") = "GPL";
"""

PROBE_ENTRY_TEMPLATE = """
SEC("kprobe/{kernel_name}")
int kp_{kernel_hash}()
{{
    u32 hash = {kernel_hash}U;
    u64 ts = bpf_ktime_get_ns();
    bpf_map_update_elem(&start_ts, &hash, &ts, BPF_ANY);
    
    struct kernel_stats *stats = bpf_map_lookup_elem(&kernel_stats, &hash);
    if (stats) {{
        __sync_fetch_and_add(&stats->call_count, 1);
    }} else {{
        struct kernel_stats new_stats = {{ .call_count = 1 }};
        bpf_map_update_elem(&kernel_stats, &hash, &new_stats, BPF_NOEXIST);
    }}
    
    return 0;
}}
"""

PROBE_EXIT_TEMPLATE = """
SEC("kretprobe/{kernel_name}")
int krp_{kernel_hash}()
{{
    u32 hash = {kernel_hash}U;
    u64 *tsp = bpf_map_lookup_elem(&start_ts, &hash);
    if (!tsp) return 0;
    
    u64 delta = bpf_ktime_get_ns() - *tsp;
    bpf_map_delete_elem(&start_ts, &hash);
    
    struct kernel_stats *stats = bpf_map_lookup_elem(&kernel_stats, &hash);
    if (stats) {{
        __sync_fetch_and_add(&stats->total_exec_time_ns, delta);
    }}
    
    return 0;
}}
"""

def hash_kernel_name(name: str) -> int:
    """Generate 32-bit hash of kernel name."""
    return int(hashlib.sha256(name.encode()).hexdigest()[:8], 16)

def generate_bpf_program(kernel_list_file: str, output_file: str):
    """Generate BPF program with probes for all kernels."""
    
    with open(kernel_list_file, 'r') as f:
        kernels = [line.strip() for line in f if line.strip()]
    
    probe_defs = []
    for kernel in kernels:
        khash = hash_kernel_name(kernel)
        
        # Entry probe
        probe_defs.append(PROBE_ENTRY_TEMPLATE.format(
            kernel_name=kernel,
            kernel_hash=khash
        ))
        
        # Exit probe
        probe_defs.append(PROBE_EXIT_TEMPLATE.format(
            kernel_name=kernel,
            kernel_hash=khash
        ))
    
    bpf_code = BPF_TEMPLATE.format(
        kernel_list_file=kernel_list_file,
        probe_definitions='\n'.join(probe_defs)
    )
    
    with open(output_file, 'w') as f:
        f.write(bpf_code)
    
    print(f"Generated BPF program with {len(kernels)} kernels → {output_file}")

if __name__ == '__main__':
    if len(sys.argv) != 3:
        print(f"Usage: {sys.argv[0]} <kernel_list> <output_bpf>")
        sys.exit(1)
    
    generate_bpf_program(sys.argv[1], sys.argv[2])
```

#### Step 3: Workflow Integration

**File:** `scripts/dynamic_monitor_workflow.sh`

```bash
#!/bin/bash
# Complete workflow: discover → generate → compile → run

CUDA_APP="$1"
WORKDIR="/tmp/cuda_monitor_$$"

mkdir -p "$WORKDIR"
cd "$WORKDIR"

echo "[1/4] Discovering CUDA kernels..."
../scripts/discover_cuda_kernels.sh "$CUDA_APP" kernels.txt

echo "[2/4] Generating BPF program..."
../scripts/generate_bpf_probes.py kernels.txt gpu_monitor_gen.bpf.c

echo "[3/4] Compiling BPF program..."
clang -O2 -g -target bpf \
    -I../../gpu-ebpf/headers \
    -D__TARGET_ARCH_x86_64 \
    -c gpu_monitor_gen.bpf.c -o gpu_monitor_gen.bpf.o

echo "[4/4] Running monitor..."
bpftool prog load gpu_monitor_gen.bpf.o /sys/fs/bpf/gpu_monitor
bpftool prog attach gpu_monitor_gen.bpf.o

echo "✅ Monitor active for $(wc -l < kernels.txt) CUDA kernels"
```

### Testing Phase 1

#### Test Case 1: vLLM Kernel Discovery

```bash
# Discover all vLLM CUDA kernels
cd vllm
python setup.py build_ext --inplace

# Extract kernels from built extension
find . -name "*.so" -exec sh -c '
    for lib; do
        echo "Analyzing: $lib"
        nm -D "$lib" | grep " T _Z" | cut -d" " -f3
    done
' sh {} +

# Expected output (sample):
# _ZN2at6native29vectorized_elementwise_kernelILi128E...
# _Z17flash_fwd_kernel_v2...
# _ZN7cutlass6KernelINS_4gemm...
```

#### Test Case 2: Per-Kernel Metrics

```bash
# Run monitor with dynamic discovery
./gpu_device_monitor_v2

# Expected output:
=== Per-Kernel Execution Statistics ===
Kernel Name                              PID        Calls      Total Time(ms)  Avg Time(μs)
-------------------------------------------------------------------------------------
flash_fwd_kernel_v2                     12345      245        124.5           508.2
cutlass_tensorop_sm80_sgemm             12345      512        458.7           895.3
vectorized_elementwise_kernel<128>      12345      1024       83.2            81.3
reduce_kernel_half_float                12345      128        21.4            167.2
```

---

## Phase 2: vLLM Hybrid Instrumentation

### Goal

Correlate **high-level vLLM events** (request processing, batch formation, KV cache operations) with **low-level GPU activity** (kernel execution, memory allocation).

### Architecture

See [dev-docs/VLLM_HYBRID_INSTRUMENTATION_DETAILS.md](../dev-docs/VLLM_HYBRID_INSTRUMENTATION_DETAILS.md) for full specification.

**Quick Summary:**

```
┌─────────────────────────────────────────────────────────────┐
│                    vLLM Process                              │
│                                                              │
│  Python Layer:                                               │
│  ┌─────────────────────────────────────────────────┐        │
│  │  Lightweight Instrumentation (opt-in)           │        │
│  │  • Write request events to shared memory        │        │
│  │  • Minimal overhead (~0.1% CPU)                 │        │
│  └─────────────┬───────────────────────────────────┘        │
│                │ Shared Memory (/tmp/vllm_events_XXX)       │
│                ↓                                             │
│  Native Layer:                                               │
│  ┌─────────────────────────────────────────────────┐        │
│  │  CUDA Runtime (monitored by eBPF)               │        │
│  │  • cudaMalloc()   ← Layer 1 uprobe              │        │
│  │  • cudaLaunchKernel() ← Layer 1 uprobe          │        │
│  └─────────────┬───────────────────────────────────┘        │
└────────────────┴─────────────────────────────────────────────┘
                 │
                 ↓
    ┌─────────────────────────────────┐
    │  loxilb-ebpf-agent              │
    │  • Correlation Engine           │
    │    - Match by PID               │
    │    - Match by timestamp         │
    │    - Match by memory address    │
    │  • Unified vLLM Metrics         │
    └─────────────────────────────────┘
```

### Implementation Steps

1. **Add Python instrumentation to vLLM** (opt-in via env var)
2. **Extend agent to read vLLM shared memory**
3. **Implement correlation engine** (match events by PID + timestamp)
4. **Expose vLLM-specific metrics** (request latency, batch size, KV cache hit rate)

See Phase 2 section in VLLM_HYBRID_INSTRUMENTATION_DETAILS.md for code samples.

---

## Phase 3: Advanced Memory Tracking

### Goal

Track GPU memory lifecycle: allocations, frees, fragmentation, and correlate with kernel execution.

### Implementation

#### BPF Program: Memory Tracking

**File:** `gpu_memory_tracker.bpf.c`

```c
struct memory_alloc {
    u64 address;
    u64 size;
    u64 timestamp;
    u32 pid;
    u32 device_id;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 16384);
    __type(key, u64);  // Address
    __type(value, struct memory_alloc);
} active_allocations SEC(".maps");

SEC("uprobe:cudaMalloc")
int probe_cudaMalloc(struct pt_regs *ctx)
{
    void **devPtr = (void **)PT_REGS_PARM1(ctx);
    size_t size = PT_REGS_PARM2(ctx);
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    // Store pending allocation (will update on return with actual address)
    struct memory_alloc alloc = {
        .address = 0,  // Unknown until return
        .size = size,
        .timestamp = bpf_ktime_get_ns(),
        .pid = pid,
        .device_id = 0  // TODO: get from CUDA context
    };
    
    // Use PID as temporary key
    bpf_map_update_elem(&active_allocations, &pid, &alloc, BPF_ANY);
    
    return 0;
}

SEC("uretprobe:cudaMalloc")
int retprobe_cudaMalloc(struct pt_regs *ctx)
{
    u32 pid = bpf_get_current_pid_tgid() >> 32;
    
    // Retrieve pending allocation
    struct memory_alloc *alloc = bpf_map_lookup_elem(&active_allocations, &pid);
    if (!alloc) return 0;
    
    // Read returned device pointer
    void **devPtr = (void **)PT_REGS_PARM1(ctx);
    u64 address;
    bpf_probe_read_user(&address, sizeof(address), devPtr);
    
    alloc->address = address;
    
    // Move from temporary PID key to address key
    bpf_map_update_elem(&active_allocations, &address, alloc, BPF_ANY);
    bpf_map_delete_elem(&active_allocations, &pid);
    
    // Publish allocation event
    publish_memory_event(GPU_EVENT_MEMORY_ALLOC, address, alloc->size);
    
    return 0;
}

SEC("uprobe:cudaFree")
int probe_cudaFree(struct pt_regs *ctx)
{
    void *devPtr = (void *)PT_REGS_PARM1(ctx);
    u64 address = (u64)devPtr;
    
    struct memory_alloc *alloc = bpf_map_lookup_elem(&active_allocations, &address);
    if (alloc) {
        publish_memory_event(GPU_EVENT_MEMORY_FREE, address, alloc->size);
        bpf_map_delete_elem(&active_allocations, &address);
    }
    
    return 0;
}
```

#### Userspace: Memory Analysis

```go
// pkg/gpumon/memory_analyzer.go

type MemoryAnalyzer struct {
    allocations map[uint64]*MemoryAllocation
    mu          sync.RWMutex
}

type MemoryAllocation struct {
    Address    uint64
    Size       uint64
    PID        uint32
    DeviceID   int
    Timestamp  time.Time
    Freed      bool
}

func (m *MemoryAnalyzer) ProcessEvent(evt *GPUEvent) {
    m.mu.Lock()
    defer m.mu.Unlock()
    
    switch evt.EventType {
    case EventMemoryAlloc:
        m.allocations[evt.Address] = &MemoryAllocation{
            Address:   evt.Address,
            Size:      evt.Size,
            PID:       evt.PID,
            DeviceID:  evt.DeviceID,
            Timestamp: evt.Timestamp,
        }
    
    case EventMemoryFree:
        if alloc, ok := m.allocations[evt.Address]; ok {
            alloc.Freed = true
            lifetime := time.Since(alloc.Timestamp)
            
            // Update metrics
            memoryLifetimeHistogram.Observe(lifetime.Seconds())
            
            delete(m.allocations, evt.Address)
        }
    }
}

func (m *MemoryAnalyzer) DetectFragmentation() float64 {
    m.mu.RLock()
    defer m.mu.RUnlock()
    
    // Sort allocations by address
    addrs := make([]uint64, 0, len(m.allocations))
    for addr := range m.allocations {
        addrs = append(addrs, addr)
    }
    sort.Slice(addrs, func(i, j int) bool { return addrs[i] < addrs[j] })
    
    // Calculate fragmentation: sum of gaps / total range
    var gaps uint64
    for i := 1; i < len(addrs); i++ {
        gap := addrs[i] - (addrs[i-1] + m.allocations[addrs[i-1]].Size)
        if gap > 0 {
            gaps += gap
        }
    }
    
    if len(addrs) < 2 {
        return 0.0
    }
    
    totalRange := addrs[len(addrs)-1] - addrs[0]
    return float64(gaps) / float64(totalRange)
}
```

---

## Phase 4: Multi-GPU Coordination

### Goal

Track GPU device IDs for all operations and correlate across multiple GPUs.

### Implementation

#### BPF Helper Extension

```c
// New bpftime helper (ID 507)
static const u32 (*bpf_get_cuda_device_id)(void) = (void *)507;

SEC("kprobe/*")
int kp_gpu__cuda_any()
{
    u32 device_id = bpf_get_cuda_device_id();
    // Use device_id in all event structures
    evt.device_id = device_id;
}
```

#### Userspace: Multi-GPU Aggregation

```go
type MultiGPUMonitor struct {
    devices map[int]*DeviceMetrics
}

type DeviceMetrics struct {
    DeviceID       int
    Processes      map[uint32]*ProcessMetrics
    TotalMemUsed   uint64
    TotalKernelTime time.Duration
}

func (m *MultiGPUMonitor) AggregateByDevice() {
    for _, dev := range m.devices {
        // Aggregate per-device statistics
        prometheus.GaugeVec().WithLabelValues(
            "device_id", strconv.Itoa(dev.DeviceID),
        ).Set(float64(dev.TotalMemUsed))
    }
}
```

---

## Phase 5: NCCL Collective Monitoring

### Goal

Monitor NCCL collective operations (AllReduce, AllGather, etc.) for distributed training.

### Implementation

```c
SEC("uprobe:ncclAllReduce")
int probe_nccl_allreduce(struct pt_regs *ctx)
{
    const void *sendbuff = (void *)PT_REGS_PARM1(ctx);
    void *recvbuff = (void *)PT_REGS_PARM2(ctx);
    size_t count = PT_REGS_PARM3(ctx);
    // ... additional NCCL parameters
    
    // Track collective operation
    publish_nccl_event(NCCL_ALLREDUCE, count);
}
```

---

## Implementation Patterns

### Pattern 1: Incremental Rollout

1. Start with Phase 1 (dynamic discovery)
2. Validate in staging environment
3. Add Phase 3 (memory tracking) once stable
4. Consider Phase 2 (vLLM) only if application-level correlation is critical

### Pattern 2: Feature Flags

```yaml
# config.yaml
ebpf:
  features:
    dynamic_kernel_discovery: true
    memory_tracking: true
    vllm_instrumentation: false  # Opt-in
    nccl_monitoring: false         # Research only
```

---

## Testing Strategies

### Unit Tests

```bash
# Test kernel discovery
./scripts/discover_cuda_kernels.sh ./vec_add
# Verify: output contains "vectorAdd" or mangled name

# Test BPF generation
./scripts/generate_bpf_probes.py kernels.txt output.bpf.c
clang -O2 -g -target bpf -c output.bpf.c
# Verify: no compilation errors
```

### Integration Tests

```bash
# Test with real vLLM workload
cd vllm
VLLM_OBSERVABILITY=1 python -m vllm.entrypoints.openai.api_server &

# Start agent
./gpu-agent --dev-mode

# Send test request
curl http://localhost:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "llama-7b", "prompt": "Hello", "max_tokens": 10}'

# Verify: agent logs show per-kernel metrics
```

---

## Summary

This guide provides a phased approach to extending GPU monitoring from basic kernel tracking (Phase 0) to comprehensive CUDA workload state tracing (Phases 1-5). Each phase builds incrementally, allowing teams to adopt features based on their specific requirements.

**Recommended Priority:**
1. ✅ **Phase 1:** Dynamic kernel discovery (high value, medium complexity)
2. ✅ **Phase 3:** Memory tracking (high value, medium complexity)
3. ✅ **Phase 4:** Multi-GPU support (high value, low complexity)
4. ⚠️ **Phase 2:** vLLM instrumentation (conditional, high complexity)
5. ⚠️ **Phase 5:** NCCL monitoring (research, high complexity)

**Next Steps:**
- Review [GPU_MONITOR_DEEP_DIVE.md](./GPU_MONITOR_DEEP_DIVE.md) for Layer 3 internals
- See [ADVANCED_STATE_TRACING_DESIGN.md](./ADVANCED_STATE_TRACING_DESIGN.md) for future enhancements
- Consult [DEVELOPER_EXTENSION_GUIDE.md](./DEVELOPER_EXTENSION_GUIDE.md) for implementation details
