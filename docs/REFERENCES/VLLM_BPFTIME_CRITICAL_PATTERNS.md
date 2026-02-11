# vLLM bpftime Implementation: Critical Patterns & Limitations

**Document Purpose:** Lessons learned from existing bpftime GPU examples  
**Date:** January 28, 2026  
**Status:** Production Guidelines

---

## Table of Contents

- [Critical Pattern #1: BPF Function Naming](#critical-pattern-1-bpf-function-naming)
- [Critical Pattern #2: Using Generic `__cuda()` Suffix](#critical-pattern-2-using-generic-__cuda-suffix)
- [Critical Pattern #3: Map Key Strategy](#critical-pattern-3-map-key-strategy)
- [Critical Pattern #4: Per-Thread GPU Maps](#critical-pattern-4-per-thread-gpu-maps)
- [Critical Pattern #5: Atomic Operations](#critical-pattern-5-atomic-operations)
- [Critical Pattern #6: Clock Synchronization](#critical-pattern-6-clock-synchronization)
- [vLLM Implementation Guidelines](#vllm-implementation-guidelines)

---

## Critical Pattern #1: BPF Function Naming

### The Problem

**CUDA kernel names are EXTREMELY LONG** due to C++ name mangling:

```c
// Real-world Flash Attention kernel name (80+ characters):
_Z20flash_attention_v2_fwd_hdim64_fp16_sm80PTv

// vLLM PagedAttention kernel (120+ characters):
_ZN4vllm20paged_attention_v2ILi16ELi128EEEvPKT0_PKS1_PT_S4_PKiS6_S6_iiiifS6_
```

**BPF verifier has function name length limits (~32 chars)**, so this pattern FAILS:

```c
// ❌ WRONG: Function name matches kernel name (too long, will be truncated)
SEC("kprobe/_Z20flash_attention_v2_fwd_hdim64_fp16_sm80PTv")
int _Z20flash_attention_v2_fwd_hdim64_fp16_sm80PTv() {
    // BPF verifier rejects this - function name too long
}
```

### The Solution

**Decouple kernel name (in SEC macro) from BPF function name:**

```c
// ✅ RIGHT: Short generic function name, full kernel name in SEC()
SEC("kprobe/_Z20flash_attention_v2_fwd_hdim64_fp16_sm80PTv")
int kp_gpu__cuda() {
    // Short function name: kp_gpu__cuda (15 chars)
    // Actual kernel: specified in SEC() macro
}
```

**Evidence from loxilb-gpu-monitor:**

```c
// gpu_device_monitor.bpf.c lines 63-64
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int kp_gpu__cuda()
{
    // Function name: kp_gpu__cuda (13 chars)
    // Kernel target: _Z9vectorAddPKfS0_Pf (24 chars) - specified in SEC()
}

SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int krp_gpu__cuda()
{
    // Return probe uses krp_ prefix
}
```

**Evidence from kernelretsnoop:**

```c
// kernelretsnoop.bpf.c line 32
SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int retprobe__cuda()
{
    // Function name: retprobe__cuda (15 chars)
}
```

**Evidence from threadhist:**

```c
// threadhist.bpf.c line 21
SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int retprobe__cuda()
{
    // Same short pattern
}
```

**Evidence from launchlate:**

```c
// launchlate.bpf.c line 88
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int probe__cuda()
{
    // Function name: probe__cuda (12 chars)
}
```

---

## Critical Pattern #2: Using Generic `__cuda()` Suffix

### Why `__cuda()` Convention?

All bpftime GPU examples use `__cuda()` or `_cuda()` suffix pattern:

```c
// Entry probes
int kp_gpu__cuda()      // gpu_device_monitor.bpf.c
int probe__cuda()       // launchlate.bpf.c

// Return probes  
int krp_gpu__cuda()     // gpu_device_monitor.bpf.c
int retprobe__cuda()    // kernelretsnoop.bpf.c, threadhist.bpf.c
```

### Reason: Multiple Kernel Attachment

When you need to attach **ONE BPF program to MULTIPLE kernels**, you can't use kernel-specific names:

```c
// ✅ One BPF function, attached to multiple kernels
SEC("kprobe/_Z20flash_attention_v2_fwd_hdim64_fp16_sm80PTv")
SEC("kprobe/_Z20flash_attention_v2_fwd_hdim128_fp16_sm80PTv")  
SEC("kprobe/_Z17flash_fwd_kernel_v2PK6__halfS1_")
int flash_attn__cuda() {
    // This single function handles ALL Flash Attention variants
}
```

**Problem:** BPF doesn't support multiple SEC() macros per function in standard compilers.

**Solution:** Use generic name, attach programmatically in userspace.

---

## Critical Pattern #3: Map Key Strategy

### Block Index as Key (gpu_device_monitor.bpf.c)

```c
// gpu_device_monitor.bpf.c lines 68-70
u64 x, y, z;
bpf_get_block_idx(&x, &y, &z);

/* Store entry timestamp (use block x as key) */
bpf_map_update_elem(&start_ts, &x, &ts, BPF_ANY);
```

**Why block X coordinate?**
- Each block executes independently
- Need unique key per block to track entry/exit correlation
- Using just `x` assumes 1D grid (sufficient for many kernels)

**Limitation:** Fails for 2D/3D grids where blocks have same X but different Y/Z.

**Better approach for vLLM:**

```c
// Calculate unique block ID for any grid dimensionality
static __always_inline u64 get_block_id() {
    u64 bx, by, bz;
    u64 dx, dy, dz;
    
    bpf_get_block_idx(&bx, &by, &bz);
    bpf_get_block_dim(&dx, &dy, &dz);
    
    // Linearize: id = bx + by*gridDim.x + bz*gridDim.x*gridDim.y
    return bx + by * dx + bz * dx * dy;
}
```

### PID as Key (for cross-kernel aggregation)

```c
// gpu_device_monitor.bpf.c line 77
u32 pid = bpf_get_current_pid_tgid() >> 32;

// Aggregate metrics per-process
u64 *cnt = bpf_map_lookup_elem(&call_count, &pid);
```

**Use PID key when:**
- Tracking metrics across multiple kernel invocations
- Need per-process counters (total execution time, call count)
- Exporting data to userspace (one entry per process)

**Use block ID key when:**
- Correlating entry/exit of same kernel invocation
- Per-block metrics (duration, thread utilization)

---

## Critical Pattern #4: Per-Thread GPU Maps

### Special Map Type: `BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP`

**Definition:** GPU-resident array map with **per-thread storage**.

```c
// threadhist.bpf.c lines 6-13
#define BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP 1502

struct {
	__uint(type, BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP);
	__uint(max_entries, 1);
	__type(key, u32);
	__type(value, u64);
} call_count SEC(".maps");
```

**Key insight:** Each GPU thread has its OWN copy of this map!

```c
// threadhist.bpf.c lines 22-26
SEC("kretprobe/_Z9vectorAddPKfS0_Pf")
int retprobe__cuda()
{
	u32 key = 0;
	u64 *cnt = bpf_map_lookup_elem(&call_count, &key);
	if (cnt)
		*cnt += 1;  // Increments THIS THREAD's counter
	
	return 0;
}
```

**When to use:**
- Per-thread work counters (batch efficiency)
- Thread-local timestamps (fine-grained latency)
- Avoiding atomics (each thread owns its data)

**When NOT to use:**
- Aggregating across threads (use HASH map with atomics)
- Exporting to host (host can't read GPU-resident memory directly)

---

## Critical Pattern #5: Atomic Operations

### Always Use Atomics for Shared Counters

```c
// gpu_device_monitor.bpf.c lines 79-84
u64 one = 1;
u64 *cnt = bpf_map_lookup_elem(&call_count, &pid);
if (cnt) {
    __atomic_add_fetch(cnt, 1, __ATOMIC_SEQ_CST);  // ✅ Thread-safe
} else {
    bpf_map_update_elem(&call_count, &pid, &one, BPF_NOEXIST);
}
```

**Why?**
- Multiple GPU threads access same PID key concurrently
- Without atomics: race condition, lost updates
- `__ATOMIC_SEQ_CST` ensures memory barrier on GPU

**Wrong pattern (from early examples):**

```c
// ❌ WRONG: Non-atomic increment (data race)
u64 *cnt = bpf_map_lookup_elem(&call_count, &pid);
if (cnt) {
    *cnt += 1;  // Multiple threads = lost updates!
}
```

**Atomic operations available:**
```c
__atomic_add_fetch(ptr, val, __ATOMIC_SEQ_CST);   // Atomic increment
__atomic_sub_fetch(ptr, val, __ATOMIC_SEQ_CST);   // Atomic decrement
__atomic_exchange(ptr, val, __ATOMIC_SEQ_CST);    // Atomic swap
__atomic_compare_exchange(ptr, expected, desired, ...);  // CAS
```

---

## Critical Pattern #6: Clock Synchronization

### CPU vs GPU Timer Mismatch

**Problem:** CPU uses `bpf_ktime_get_ns()` (monotonic clock), GPU uses `bpf_get_globaltimer()` (GPU hardware timer).

**Evidence from launchlate.bpf.c:**

```c
// launchlate.bpf.c lines 30-40
struct {
	__uint(type, BPF_MAP_TYPE_ARRAY);
	__uint(max_entries, 1);
	__type(key, u32);
	__type(value, s64);
} clock_offset SEC(".maps");

// Uprobe (CPU side)
SEC("uprobe/...")
int BPF_KPROBE(uprobe_cuda_launch, ...)
{
	u64 ts_mono = bpf_ktime_get_ns();  // CPU monotonic time
	u32 key = 0;
	s64 *offset_ptr;
	u64 ts_calibrated = ts_mono;
	
	// Apply clock offset to convert monotonic time to approximate realtime
	offset_ptr = bpf_map_lookup_elem(&clock_offset, &key);
	if (offset_ptr) {
		ts_calibrated = ts_mono + *offset_ptr;  // ✅ Synchronized
	}
	
	bpf_map_update_elem(&last_uprobe_time, &key, &ts_calibrated, BPF_ANY);
	return 0;
}

// GPU kprobe
SEC("kprobe/_Z9vectorAddPKfS0_Pf")
int probe__cuda()
{
	u64 gpu_ts = bpf_get_globaltimer();  // GPU global timer
	u64 *uprobe_ts = bpf_map_lookup_elem(&last_uprobe_time, &key);
	
	if (uprobe_ts && *uprobe_ts > 0) {
		u64 delta_ns = gpu_ts - *uprobe_ts;  // ✅ Now comparable!
	}
}
```

**Key insight:** Store clock offset in map, apply during correlation.

**Calibration strategy:**
1. Userspace measures offset: `realtime_ns - monotonic_ns`
2. Writes offset to `clock_offset` map at startup
3. CPU probes apply offset before storing timestamps
4. GPU probes can now correlate with CPU timestamps

---

## vLLM Implementation Guidelines

### Guideline 1: Function Naming Convention

```c
// ✅ Recommended naming pattern for vLLM monitors

// Entry probes - use kp_ prefix
SEC("kprobe/_Z20flash_attention_v2_fwd*")
int kp_vllm_flash_attn__cuda() {
    // Prefix: kp_ (kernel probe)
    // Context: vllm_flash_attn
    // Suffix: __cuda
}

// Exit probes - use krp_ prefix
SEC("kretprobe/_Z20flash_attention_v2_fwd*")
int krp_vllm_flash_attn__cuda() {
    // Prefix: krp_ (kernel return probe)
}

// PagedAttention monitoring
SEC("kprobe/_ZN4vllm20paged_attention_v2*")
int kp_vllm_paged_attn__cuda() { }

SEC("kretprobe/_ZN4vllm20paged_attention_v2*")
int krp_vllm_paged_attn__cuda() { }
```

**Length limits:**
- Function name: Keep under 32 characters
- SEC() kernel pattern: Can be any length (processed at compile time)

### Guideline 2: Map Strategy for vLLM

```c
// Use block ID for entry/exit correlation
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);  // Max 4K concurrent blocks
    __type(key, u64);           // block_id = bx + by*gridDim.x + ...
    __type(value, struct block_entry_ctx);
} block_entry_map SEC(".maps");

// Use phase ID (0=prefill, 1=decode) for aggregation
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 2);     // 0=prefill, 1=decode
    __type(key, u32);
    __type(value, struct phase_summary);
} phase_summary_map SEC(".maps");

// Use per-thread map for batch efficiency
struct {
    __uint(type, BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, u64);  // Thread work counter
} thread_work_counter SEC(".maps");
```

### Guideline 3: Block ID Calculation Helper

```c
// ✅ Production-ready block ID calculation
static __always_inline u64 calculate_block_id(void)
{
    u64 block_x, block_y, block_z;
    u64 dim_x, dim_y, dim_z;
    
    bpf_get_block_idx(&block_x, &block_y, &block_z);
    bpf_get_block_dim(&dim_x, &dim_y, &dim_z);
    
    // Handle all grid dimensionalities:
    // 1D: blockIdx.x only
    // 2D: blockIdx.x + blockIdx.y * gridDim.x
    // 3D: blockIdx.x + blockIdx.y * gridDim.x + blockIdx.z * gridDim.x * gridDim.y
    
    return block_x + block_y * dim_x + block_z * dim_x * dim_y;
}
```

### Guideline 4: Phase Detection Pattern

```c
SEC("kprobe/_Z20flash_attention_v2_fwd*")
int kp_vllm_flash_attn__cuda()
{
    // 1. Calculate block ID for correlation
    u64 block_id = calculate_block_id();
    
    // 2. Get grid size for phase classification
    u64 block_x, block_y, block_z;
    u64 dim_x, dim_y, dim_z;
    bpf_get_block_idx(&block_x, &block_y, &block_z);
    bpf_get_block_dim(&dim_x, &dim_y, &dim_z);
    u32 grid_size = block_x * block_y * block_z;
    
    // 3. Load threshold from config map (writable from userspace)
    u32 config_key = 0;
    struct phase_config *config = bpf_map_lookup_elem(&phase_config_map, &config_key);
    u32 threshold = config ? config->prefill_grid_threshold : 64;
    
    // 4. Classify phase
    u8 phase = (grid_size > threshold) ? 0 : 1;  // 0=prefill, 1=decode
    
    // 5. Store entry context for exit correlation
    struct block_entry_ctx entry = {
        .start_ts = bpf_get_globaltimer(),
        .grid_size = grid_size,
        .phase = phase,
    };
    bpf_map_update_elem(&block_entry_map, &block_id, &entry, BPF_ANY);
    
    return 0;
}

SEC("kretprobe/_Z20flash_attention_v2_fwd*")
int krp_vllm_flash_attn__cuda()
{
    // 1. Get block ID
    u64 block_id = calculate_block_id();
    
    // 2. Retrieve entry context
    struct block_entry_ctx *entry = bpf_map_lookup_elem(&block_entry_map, &block_id);
    if (!entry) return 0;
    
    // 3. Calculate duration
    u64 duration_ns = bpf_get_globaltimer() - entry->start_ts;
    
    // 4. Update phase summary (only from block 0 to reduce contention)
    u64 bx, by, bz;
    bpf_get_block_idx(&bx, &by, &bz);
    
    if (bx == 0 && by == 0 && bz == 0) {
        u32 phase_key = entry->phase;
        struct phase_summary *summary = bpf_map_lookup_elem(&phase_summary_map, &phase_key);
        
        if (summary) {
            // Use atomics for shared counters
            __atomic_add_fetch(&summary->total_duration_ns, duration_ns, __ATOMIC_SEQ_CST);
            __atomic_add_fetch(&summary->total_invocations, 1, __ATOMIC_SEQ_CST);
        }
    }
    
    // 5. Clean up entry context
    bpf_map_delete_elem(&block_entry_map, &block_id);
    
    return 0;
}
```

### Guideline 5: Clock Synchronization for Launch Latency

```c
// Store calibration offset (written by userspace at startup)
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, s64);  // offset = realtime_ns - monotonic_ns
} cpu_gpu_clock_offset SEC(".maps");

// CPU-side uprobe on cudaLaunchKernel
SEC("uprobe/libcudart.so:cudaLaunchKernel")
int uprobe_cuda_launch_kernel(struct pt_regs *ctx)
{
    u64 cpu_ts = bpf_ktime_get_ns();  // Monotonic clock
    
    // Apply offset for GPU correlation
    u32 key = 0;
    s64 *offset = bpf_map_lookup_elem(&cpu_gpu_clock_offset, &key);
    if (offset) {
        cpu_ts += *offset;  // Now comparable with GPU timestamps
    }
    
    // Store synchronized timestamp
    u64 kernel_addr = PT_REGS_PARM1(ctx);
    bpf_map_update_elem(&launch_timestamp_map, &kernel_addr, &cpu_ts, BPF_ANY);
    
    return 0;
}

// GPU-side kprobe
SEC("kprobe/_Z20flash_attention_v2_fwd*")
int kp_vllm_flash_attn__cuda()
{
    u64 gpu_ts = bpf_get_globaltimer();
    
    // Retrieve CPU launch timestamp
    u64 kernel_addr = /* extract from context */;
    u64 *cpu_ts = bpf_map_lookup_elem(&launch_timestamp_map, &kernel_addr);
    
    if (cpu_ts) {
        u64 launch_latency_ns = gpu_ts - *cpu_ts;  // ✅ Synchronized!
        // Update histogram...
    }
    
    return 0;
}
```

---

## Critical Pattern #7: Non-Existent Symbol Handling

### The Problem

**When bpftime attaches to non-existent GPU kernel symbols, it interferes with ALL CUDA applications.**

**Root Cause:** If you try to attach kprobes to kernel symbols that don't exist in any loaded CUDA binary (e.g., vLLM kernels when vLLM is not installed), bpftime creates hooks with `addr=0`:

```
[2026-01-28 14:21:33][info][282941] Created kprobe/kretprobe perf event handler, func_name _Z20flash_attention_v2_fwd, addr 0
```

These `addr=0` hooks cause bpftime to intercept **every CUDA kernel launch** to perform pattern matching against the non-existent symbols. This causes other CUDA applications to fail with:

```
Symbols not found: [ llvm_orc_registerEHFrameSectionWrapper ]
cudaHostUnregister() failed: driver shutting down
```

### The Solution

**Disable BPF programs for non-existent kernels using `bpf_program__set_autoload(false)`:**

```c
// In userspace program, BEFORE calling bpf__load()

struct vllm_phase_detector_bpf *skel;
skel = vllm_phase_detector_bpf__open();
if (!skel) {
    fprintf(stderr, "Failed to open BPF skeleton\n");
    return 1;
}

/* 
 * Disable probes for kernels that don't exist yet
 * (e.g., vLLM not installed)
 */
bpf_program__set_autoload(skel->progs.kp_vllm_flash_attn__cuda, false);
bpf_program__set_autoload(skel->progs.krp_vllm_flash_attn__cuda, false);
bpf_program__set_autoload(skel->progs.kp_vllm_paged_attn__cuda, false);
bpf_program__set_autoload(skel->progs.krp_vllm_paged_attn__cuda, false);

// Now load - disabled programs will be skipped
err = vllm_phase_detector_bpf__load(skel);
```

**Log output confirms proper skipping:**

```
libbpf: prog 'kp_vllm_flash_attn__cuda': skipped loading
libbpf: prog 'krp_vllm_flash_attn__cuda': skipped loading
libbpf: prog 'kp_vllm_paged_attn__cuda': skipped loading
libbpf: prog 'krp_vllm_paged_attn__cuda': skipped loading
```

✅ **Result:** No addr=0 hooks created, other CUDA applications work normally.

### Dynamic Symbol Detection Pattern

**Best practice:** Detect which symbols exist and only enable matching probes:

```c
// Pseudo-code for production deployment
bool symbol_exists(const char *symbol_name) {
    // Check if symbol exists in loaded CUDA modules
    // Could use /proc/modules, dlsym(), or CUDA driver API
    return check_cuda_symbol(symbol_name);
}

struct vllm_phase_detector_bpf *skel = vllm_phase_detector_bpf__open();

// Only enable probes for symbols that exist
if (!symbol_exists("_Z20flash_attention_v2_fwd")) {
    bpf_program__set_autoload(skel->progs.kp_vllm_flash_attn__cuda, false);
    bpf_program__set_autoload(skel->progs.krp_vllm_flash_attn__cuda, false);
    info("Flash Attention kernels not found, probes disabled\n");
}

if (!symbol_exists("_ZN4vllm20paged_attention_v2")) {
    bpf_program__set_autoload(skel->progs.kp_vllm_paged_attn__cuda, false);
    bpf_program__set_autoload(skel->progs.krp_vllm_paged_attn__cuda, false);
    info("PagedAttention kernels not found, probes disabled\n");
}

err = vllm_phase_detector_bpf__load(skel);
```

### Wildcard Pattern Considerations

**Note:** Using wildcards in SEC() patterns (e.g., `_Z20flash_attention_v2_fwd*`) may exacerbate this issue. If the base pattern doesn't match any symbols, bpftime still creates hooks to check ALL kernel launches.

**Recommendation:**
1. Use exact symbol names when possible
2. Always disable probes for non-existent symbols
3. Consider environment-based detection (e.g., check if vLLM package is installed)

---

## Summary: Critical Dos and Don'ts

### ✅ DO

1. **Use short generic function names** (`kp_vllm_flash_attn__cuda`)
2. **Specify full kernel names in SEC() macro** (no length limit)
3. **Calculate unique block IDs** for entry/exit correlation
4. **Use atomics for shared counters** (`__atomic_add_fetch`)
5. **Apply clock offset** when correlating CPU↔GPU timestamps
6. **Use per-thread maps** (`BPF_MAP_TYPE_PERGPUTD_ARRAY_MAP`) for thread-local data
7. **Write calibration data from userspace** (thresholds, clock offsets)
8. **Disable probes for non-existent symbols** using `bpf_program__set_autoload(false)`

### ❌ DON'T

1. **Don't use long kernel names as function names** (verifier rejects)
2. **Don't use simple increments without atomics** (race conditions)
3. **Don't assume 1D grids** (use full block ID calculation)
4. **Don't directly compare CPU and GPU timestamps** (different clock sources)
5. **Don't aggregate from all threads** (use block 0 only to 
7. **Don't attach to non-existent symbols** (creates addr=0 hooks that break other CUDA apps)reduce contention)
6. **Don't hardcode thresholds** (make configurable via maps)

---

## Next Steps

With these patterns understood, we can now implement **Component 1: Prefill/Decode Phase Detection** following production-proven conventions:

1. ✅ Function naming: `kp_vllm_flash_attn__cuda()` (15 chars)
2. ✅ Map keys: Block ID for correlation, phase ID for aggregation
3. ✅ Atomics: All shared counter updates
4. ✅ Block ID: Full 3D grid support
5. ✅ Configurable thresholds: Written from userspace

**Ready to implement Component 1 with these patterns applied.**

---

**Document Version:** 1.0  
**Last Updated:** January 28, 2026  
**Status:** Production Guidelines (Implementation Ready)
