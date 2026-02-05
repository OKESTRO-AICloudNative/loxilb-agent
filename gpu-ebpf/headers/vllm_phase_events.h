/*
 * vllm_phase_events.h: vLLM Phase Detection Event Structures
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Shared structures between BPF programs and userspace for
 * vLLM prefill/decode phase detection via bpftime.
 *
 * Reference: docs/VLLM_BPFTIME_IMPLEMENTATION.md
 */

#ifndef __VLLM_PHASE_EVENTS_H
#define __VLLM_PHASE_EVENTS_H

/*
 * Type definitions for different compilation contexts:
 * 1. BPF programs: vmlinux.h provides types
 * 2. Kernel modules: linux/types.h provides types
 * 3. Userspace: stdint.h provides types
 */
#if defined(__BPF__) || defined(__bpf__)
/* BPF context: vmlinux.h already included, types defined */
#elif defined(__KERNEL__)
#include <linux/types.h>
#else
/* Userspace context */
#include <stdint.h>
typedef uint64_t u64;
typedef uint32_t u32;
typedef int32_t  s32;
typedef uint16_t u16;
typedef uint8_t  u8;
#endif

/* ============================================================
 * Phase Type Constants
 * ============================================================ */
#define VLLM_PHASE_PREFILL  0
#define VLLM_PHASE_DECODE   1
#define VLLM_PHASE_COUNT    2

/* ============================================================
 * Default Configuration Values
 * ============================================================ */
#define VLLM_DEFAULT_GRID_THRESHOLD     64      /* Grid size > this = prefill */
#define VLLM_DEFAULT_MIN_DURATION_NS    10000   /* 10us minimum to record */
#define VLLM_DEFAULT_CALIBRATION_SAMPLES 100

/* ============================================================
 * Map Size Constants
 * ============================================================ */
#define VLLM_MAX_CONCURRENT_BLOCKS  4096    /* Max blocks tracked simultaneously */
#define VLLM_MAX_TRACKED_KERNELS    32      /* Max different kernel types */

/* ============================================================
 * Duration Histogram Bucket Boundaries (microseconds)
 * ============================================================ */
#define VLLM_HIST_BUCKET_0_US       1000    /* 0-1ms */
#define VLLM_HIST_BUCKET_1_US       10000   /* 1-10ms */
#define VLLM_HIST_BUCKET_2_US       100000  /* 10-100ms */
/* Bucket 3: >100ms */

/* ============================================================
 * Phase Configuration Structure
 * Written from userspace, read by BPF program
 * ============================================================ */
struct vllm_phase_config {
    u32 prefill_grid_threshold;   /* Grid size > this = prefill (default: 64) */
    u32 min_duration_ns;          /* Min duration to record (filter noise) */
    u32 calibration_samples;      /* Number of samples for auto-calibration */
    u32 enabled;                  /* 1 = tracing enabled, 0 = disabled */

    /* Kernel-specific thresholds (for multi-model support) */
    u32 flash_attn_threshold;     /* Override for Flash Attention kernels */
    u32 paged_attn_threshold;     /* Override for PagedAttention kernels */
    u32 reserved[2];              /* Future expansion */
};

/* ============================================================
 * Block Entry Context Structure
 * Stored at kernel entry, retrieved at exit for duration calc
 * Key: linearized block ID (bx + by*gridDim.x + bz*gridDim.x*gridDim.y)
 * ============================================================ */
struct vllm_block_entry_ctx {
    u64 start_ts;       /* GPU global timer at entry (ns) */
    u32 grid_size;      /* Total blocks in grid */
    u32 kernel_type;    /* Kernel classification (for future use) */
    u8  phase;          /* Detected phase: 0=prefill, 1=decode */
    u8  reserved[7];
};

/* ============================================================
 * Phase Summary Structure
 * Aggregated metrics per phase (prefill/decode)
 * Array map with 2 entries: [0]=prefill, [1]=decode
 * ============================================================ */
struct vllm_phase_summary {
    /* Counters and timing */
    u64 total_duration_ns;    /* Sum of all invocation durations */
    u64 total_invocations;    /* Total invocation count */
    u64 last_timestamp_ns;    /* Most recent invocation timestamp */

    /* Grid size statistics */
    u32 avg_grid_size;        /* Running average grid size */
    u32 max_grid_size;        /* Maximum observed grid size */
    u32 min_grid_size;        /* Minimum observed grid size */
    u32 reserved1;

    /* Duration histogram buckets (in microseconds boundaries)
     * Bucket 0: 0 - 1ms     (fast decodes)
     * Bucket 1: 1 - 10ms    (typical decodes, small prefills)
     * Bucket 2: 10 - 100ms  (typical prefills)
     * Bucket 3: > 100ms     (long prefills, batched operations)
     */
    u64 hist_0_1ms;           /* Count: duration < 1ms */
    u64 hist_1_10ms;          /* Count: 1ms <= duration < 10ms */
    u64 hist_10_100ms;        /* Count: 10ms <= duration < 100ms */
    u64 hist_100ms_plus;      /* Count: duration >= 100ms */

    /* Extended statistics */
    u64 min_duration_ns;      /* Minimum observed duration */
    u64 max_duration_ns;      /* Maximum observed duration */
    u64 sum_squared_ns;       /* For variance calculation (optional) */
    u64 reserved2;
};

/* ============================================================
 * Kernel Type Classification
 * For distinguishing different vLLM kernel types
 * ============================================================ */
enum vllm_kernel_type {
    VLLM_KERNEL_UNKNOWN      = 0,
    VLLM_KERNEL_FLASH_ATTN   = 1,   /* Flash Attention V2 */
    VLLM_KERNEL_PAGED_ATTN   = 2,   /* PagedAttention */
    VLLM_KERNEL_MATMUL       = 3,   /* Matrix multiply (GEMM) */
    VLLM_KERNEL_ROPE         = 4,   /* Rotary Position Embedding */
    VLLM_KERNEL_LAYERNORM    = 5,   /* Layer normalization */
    VLLM_KERNEL_SOFTMAX      = 6,   /* Softmax */
    VLLM_KERNEL_OTHER        = 255,
};

/* ============================================================
 * Per-Kernel Statistics (Future: Component 2+)
 * Track metrics per kernel type
 * ============================================================ */
struct vllm_kernel_stats {
    u32 kernel_type;          /* enum vllm_kernel_type */
    u32 reserved;
    u64 total_invocations;
    u64 total_duration_ns;
    u64 prefill_invocations;
    u64 decode_invocations;
};

/* ============================================================
 * Phase Transition Event (for ring buffer, future use)
 * Emitted when phase changes (prefill→decode or decode→prefill)
 * ============================================================ */
struct vllm_phase_event {
    u64 timestamp_ns;         /* When transition occurred */
    u32 from_phase;           /* Previous phase */
    u32 to_phase;             /* New phase */
    u32 trigger_grid_size;    /* Grid size that triggered detection */
    u32 pid;                  /* Process ID */
    u64 prefill_duration_ns;  /* If transitioning from prefill */
    u64 decode_count;         /* Decode iterations if transitioning from decode */
};

/* ============================================================
 * Calibration Data Structure
 * For adaptive threshold learning
 * ============================================================ */
struct vllm_calibration_data {
    u32 sample_count;         /* Samples collected */
    u32 reserved;
    u64 grid_sizes[100];      /* Recent grid size samples (circular buffer) */
    u32 next_idx;             /* Next write index */
    u32 calibrated;           /* 1 if calibration complete */
    u32 detected_prefill_min; /* Minimum grid size classified as prefill */
    u32 detected_decode_max;  /* Maximum grid size classified as decode */
    u32 computed_threshold;   /* Auto-computed threshold */
    u32 reserved2;
};

/* ============================================================
 * Map Pin Paths (BPF filesystem)
 * Standard paths for pinning maps
 * ============================================================ */
#define VLLM_PIN_PATH_PREFIX      "/sys/fs/bpf/vllm"
#define VLLM_PIN_PHASE_CONFIG     "/sys/fs/bpf/vllm_phase_config"
#define VLLM_PIN_PHASE_SUMMARY    "/sys/fs/bpf/vllm_phase_summary"
#define VLLM_PIN_BLOCK_ENTRY      "/sys/fs/bpf/vllm_block_entry"
#define VLLM_PIN_CALIBRATION      "/sys/fs/bpf/vllm_calibration"

/* ============================================================
 * Helper Macros
 * ============================================================ */

/* Calculate linearized block ID from 3D coordinates */
#define VLLM_BLOCK_ID(bx, by, bz, dx, dy) \
    ((bx) + (by) * (dx) + (bz) * (dx) * (dy))

/* Classify phase based on grid size */
#define VLLM_CLASSIFY_PHASE(grid_size, threshold) \
    ((grid_size) > (threshold) ? VLLM_PHASE_PREFILL : VLLM_PHASE_DECODE)

/* Duration to histogram bucket index */
#define VLLM_DURATION_TO_BUCKET(duration_us) \
    ((duration_us) < 1000 ? 0 : \
     (duration_us) < 10000 ? 1 : \
     (duration_us) < 100000 ? 2 : 3)

#endif /* __VLLM_PHASE_EVENTS_H */
