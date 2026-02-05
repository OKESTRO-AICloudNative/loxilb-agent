/*
 * vllm_phase_detector.bpf.c: vLLM Prefill/Decode Phase Detection
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This eBPF program runs on GPU via bpftime to classify vLLM inference
 * phases (prefill vs decode) based on grid size heuristics.
 *
 * Phase Detection Logic:
 *   - Prefill: Large grid (>threshold blocks) - processes full prompt in parallel
 *   - Decode: Small grid (<=threshold) - generates single token sequentially
 *
 * Reference: docs/VLLM_BPFTIME_IMPLEMENTATION.md
 *            docs/VLLM_BPFTIME_CRITICAL_PATTERNS.md
 *
 * Critical Patterns Applied:
 *   1. Short function names (kp_/krp_ prefix + __cuda suffix)
 *   2. Full 3D block ID calculation for any grid dimensionality
 *   3. Atomic operations for all shared counter updates
 *   4. Block 0 aggregation to reduce contention
 *   5. Configurable thresholds via userspace-writable map
 */

#define BPF_NO_GLOBAL_DATA
#include <vmlinux.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

/* Include shared structures */
#include "../headers/vllm_phase_events.h"

/* ============================================================
 * bpftime GPU-specific helpers
 * Provided by bpftime runtime when executing on GPU
 * ============================================================ */
static const void (*ebpf_puts)(const char *) = (void *)501;
static const u64 (*bpf_get_globaltimer)(void) = (void *)502;
static const u64 (*bpf_get_block_idx)(u64 *x, u64 *y, u64 *z) = (void *)503;
static const u64 (*bpf_get_block_dim)(u64 *x, u64 *y, u64 *z) = (void *)504;
static const u64 (*bpf_get_thread_idx)(u64 *x, u64 *y, u64 *z) = (void *)505;

/* ============================================================
 * BPF Maps
 * ============================================================ */

/*
 * Configuration map (writable from userspace)
 * Single entry containing phase detection parameters
 */
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, struct vllm_phase_config);
} vllm_phase_config_map SEC(".maps");

/*
 * Block entry context map
 * Stores entry timestamps for duration calculation
 * Key: linearized block ID
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, VLLM_MAX_CONCURRENT_BLOCKS);
    __type(key, u64);
    __type(value, struct vllm_block_entry_ctx);
} vllm_block_entry_map SEC(".maps");

/*
 * Phase summary map
 * Aggregated metrics per phase
 * Key: phase (0=prefill, 1=decode)
 */
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, VLLM_PHASE_COUNT);
    __type(key, u32);
    __type(value, struct vllm_phase_summary);
} vllm_phase_summary_map SEC(".maps");

/*
 * Calibration data map (optional, for auto-threshold)
 * Single entry for threshold learning
 */
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, struct vllm_calibration_data);
} vllm_calibration_map SEC(".maps");

/* ============================================================
 * Helper Functions
 * ============================================================ */

/*
 * Calculate unique block ID for any grid dimensionality
 *
 * CRITICAL PATTERN: Always use full 3D calculation
 * Evidence: gpu_device_monitor.bpf.c only used block_x (fails on 2D/3D)
 * Production fix: Full linearization for any grid shape
 *
 * Formula: id = bx + by * gridDim.x + bz * gridDim.x * gridDim.y
 */
static __always_inline u64 calculate_block_id(void)
{
    u64 block_x, block_y, block_z;
    u64 dim_x, dim_y, dim_z;

    bpf_get_block_idx(&block_x, &block_y, &block_z);
    bpf_get_block_dim(&dim_x, &dim_y, &dim_z);

    /* Handle edge case: dim might be 0 for unused dimensions */
    if (dim_x == 0) dim_x = 1;
    if (dim_y == 0) dim_y = 1;

    return block_x + block_y * dim_x + block_z * dim_x * dim_y;
}

/*
 * Calculate total grid size (number of blocks)
 */
static __always_inline u32 calculate_grid_size(void)
{
    u64 dim_x, dim_y, dim_z;

    bpf_get_block_dim(&dim_x, &dim_y, &dim_z);

    /* Handle edge cases */
    if (dim_x == 0) dim_x = 1;
    if (dim_y == 0) dim_y = 1;
    if (dim_z == 0) dim_z = 1;

    return (u32)(dim_x * dim_y * dim_z);
}

/*
 * Load configuration with defaults
 */
static __always_inline void load_config(struct vllm_phase_config *out_config)
{
    u32 key = 0;
    struct vllm_phase_config *cfg;

    cfg = bpf_map_lookup_elem(&vllm_phase_config_map, &key);
    if (cfg && cfg->enabled) {
        *out_config = *cfg;
    } else {
        /* Use defaults */
        out_config->prefill_grid_threshold = VLLM_DEFAULT_GRID_THRESHOLD;
        out_config->min_duration_ns = VLLM_DEFAULT_MIN_DURATION_NS;
        out_config->calibration_samples = VLLM_DEFAULT_CALIBRATION_SAMPLES;
        out_config->enabled = 1;
        out_config->flash_attn_threshold = 0;  /* Use default */
        out_config->paged_attn_threshold = 0;  /* Use default */
    }
}

/*
 * Classify phase based on grid size
 * Returns: VLLM_PHASE_PREFILL (0) or VLLM_PHASE_DECODE (1)
 */
static __always_inline u8 classify_phase(u32 grid_size, u32 threshold)
{
    return (grid_size > threshold) ? VLLM_PHASE_PREFILL : VLLM_PHASE_DECODE;
}

/*
 * Update duration histogram bucket
 *
 * CRITICAL PATTERN: Use atomics for concurrent updates
 * Multiple GPU threads may update simultaneously
 */
static __always_inline void update_histogram(
    struct vllm_phase_summary *summary,
    u64 duration_ns)
{
    u64 duration_us = duration_ns / 1000;

    if (duration_us < VLLM_HIST_BUCKET_0_US) {
        __atomic_add_fetch(&summary->hist_0_1ms, 1, __ATOMIC_SEQ_CST);
    } else if (duration_us < VLLM_HIST_BUCKET_1_US) {
        __atomic_add_fetch(&summary->hist_1_10ms, 1, __ATOMIC_SEQ_CST);
    } else if (duration_us < VLLM_HIST_BUCKET_2_US) {
        __atomic_add_fetch(&summary->hist_10_100ms, 1, __ATOMIC_SEQ_CST);
    } else {
        __atomic_add_fetch(&summary->hist_100ms_plus, 1, __ATOMIC_SEQ_CST);
    }
}

/*
 * Check if current thread is block leader (0,0,0)
 * Used to reduce contention on shared updates
 */
static __always_inline int is_block_leader(void)
{
    u64 bx, by, bz;
    bpf_get_block_idx(&bx, &by, &bz);
    return (bx == 0 && by == 0 && bz == 0);
}

/* ============================================================
 * Flash Attention V2 Probes
 *
 * CRITICAL NAMING PATTERN:
 * - Function name MUST be short (<32 chars) due to BPF verifier limits
 * - Use kp_ prefix for entry probes, krp_ for return probes
 * - Use __cuda suffix (bpftime convention)
 * - Full kernel name in SEC() macro (no length limit)
 *
 * Target kernels (examples, actual names vary by vLLM/PyTorch version):
 *   _Z20flash_attention_v2_fwd*
 *   _Z17flash_fwd_kernel_v2*
 * ============================================================ */

/*
 * Flash Attention entry probe
 * Records entry timestamp and classifies phase based on grid size
 */
SEC("kprobe/_Z20flash_attention_v2_fwd*")
int kp_vllm_flash_attn__cuda(void *ctx)
{
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx entry_ctx;
    u64 block_id;
    u32 grid_size;
    u32 threshold;

    /* Load configuration */
    load_config(&config);
    if (!config.enabled) {
        return 0;
    }

    /* Calculate block ID and grid size */
    block_id = calculate_block_id();
    grid_size = calculate_grid_size();

    /* Determine threshold (kernel-specific or default) */
    threshold = config.flash_attn_threshold > 0
                ? config.flash_attn_threshold
                : config.prefill_grid_threshold;

    /* Classify phase */
    u8 phase = classify_phase(grid_size, threshold);

    /* Store entry context */
    entry_ctx.start_ts = bpf_get_globaltimer();
    entry_ctx.grid_size = grid_size;
    entry_ctx.kernel_type = VLLM_KERNEL_FLASH_ATTN;
    entry_ctx.phase = phase;

    bpf_map_update_elem(&vllm_block_entry_map, &block_id, &entry_ctx, BPF_ANY);

    return 0;
}

/*
 * Flash Attention return probe
 * Calculates duration and updates phase summary
 *
 * CRITICAL PATTERN: Only block (0,0,0) updates aggregated metrics
 * This reduces atomic contention across thousands of GPU threads
 */
SEC("kretprobe/_Z20flash_attention_v2_fwd*")
int krp_vllm_flash_attn__cuda(void *ctx)
{
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx *entry_ctx;
    struct vllm_phase_summary *summary;
    u64 block_id;
    u64 end_ts;
    u64 duration_ns;

    /* Load configuration */
    load_config(&config);

    /* Get block ID and retrieve entry context */
    block_id = calculate_block_id();
    entry_ctx = bpf_map_lookup_elem(&vllm_block_entry_map, &block_id);
    if (!entry_ctx) {
        return 0;  /* Entry probe didn't fire (shouldn't happen) */
    }

    /* Calculate duration */
    end_ts = bpf_get_globaltimer();
    duration_ns = end_ts - entry_ctx->start_ts;

    /* Filter out very short executions (noise) */
    if (duration_ns < config.min_duration_ns) {
        bpf_map_delete_elem(&vllm_block_entry_map, &block_id);
        return 0;
    }

    /*
     * CRITICAL PATTERN: Only block leader (0,0,0) updates summary
     * This reduces atomic contention significantly
     */
    if (is_block_leader()) {
        u32 phase_key = entry_ctx->phase;
        summary = bpf_map_lookup_elem(&vllm_phase_summary_map, &phase_key);

        if (summary) {
            /* Update counters with atomics */
            __atomic_add_fetch(&summary->total_duration_ns, duration_ns, __ATOMIC_SEQ_CST);
            __atomic_add_fetch(&summary->total_invocations, 1, __ATOMIC_SEQ_CST);

            /* Update timestamp (non-atomic, last-write-wins is acceptable) */
            summary->last_timestamp_ns = end_ts;

            /* Update grid size statistics */
            u32 grid_size = entry_ctx->grid_size;

            /* Max grid size (atomic compare-exchange would be better, but use simple check) */
            if (grid_size > summary->max_grid_size) {
                summary->max_grid_size = grid_size;
            }

            /* Min grid size */
            if (summary->min_grid_size == 0 || grid_size < summary->min_grid_size) {
                summary->min_grid_size = grid_size;
            }

            /* Running average (approximate) */
            u64 total = summary->total_invocations;
            if (total > 0) {
                summary->avg_grid_size =
                    (summary->avg_grid_size * (total - 1) + grid_size) / total;
            }

            /* Min/max duration tracking */
            if (summary->min_duration_ns == 0 || duration_ns < summary->min_duration_ns) {
                summary->min_duration_ns = duration_ns;
            }
            if (duration_ns > summary->max_duration_ns) {
                summary->max_duration_ns = duration_ns;
            }

            /* Update histogram */
            update_histogram(summary, duration_ns);
        } else {
            /* First invocation - initialize summary */
            struct vllm_phase_summary new_summary = {
                .total_duration_ns = duration_ns,
                .total_invocations = 1,
                .last_timestamp_ns = end_ts,
                .avg_grid_size = entry_ctx->grid_size,
                .max_grid_size = entry_ctx->grid_size,
                .min_grid_size = entry_ctx->grid_size,
                .min_duration_ns = duration_ns,
                .max_duration_ns = duration_ns,
            };

            /* Initialize appropriate histogram bucket */
            u64 duration_us = duration_ns / 1000;
            if (duration_us < VLLM_HIST_BUCKET_0_US) {
                new_summary.hist_0_1ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_1_US) {
                new_summary.hist_1_10ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_2_US) {
                new_summary.hist_10_100ms = 1;
            } else {
                new_summary.hist_100ms_plus = 1;
            }

            bpf_map_update_elem(&vllm_phase_summary_map, &phase_key, &new_summary, BPF_ANY);
        }
    }

    /* Clean up entry context */
    bpf_map_delete_elem(&vllm_block_entry_map, &block_id);

    return 0;
}

/* ============================================================
 * PagedAttention Probes
 *
 * vLLM's PagedAttention kernel for KV cache management
 * Kernel name pattern: _ZN4vllm20paged_attention_v2*
 * ============================================================ */

SEC("kprobe/_ZN4vllm20paged_attention_v2*")
int kp_vllm_paged_attn__cuda(void *ctx)
{
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx entry_ctx;
    u64 block_id;
    u32 grid_size;
    u32 threshold;

    load_config(&config);
    if (!config.enabled) {
        return 0;
    }

    block_id = calculate_block_id();
    grid_size = calculate_grid_size();

    /* Use PagedAttention-specific threshold if configured */
    threshold = config.paged_attn_threshold > 0
                ? config.paged_attn_threshold
                : config.prefill_grid_threshold;

    u8 phase = classify_phase(grid_size, threshold);

    entry_ctx.start_ts = bpf_get_globaltimer();
    entry_ctx.grid_size = grid_size;
    entry_ctx.kernel_type = VLLM_KERNEL_PAGED_ATTN;
    entry_ctx.phase = phase;

    bpf_map_update_elem(&vllm_block_entry_map, &block_id, &entry_ctx, BPF_ANY);

    return 0;
}

SEC("kretprobe/_ZN4vllm20paged_attention_v2*")
int krp_vllm_paged_attn__cuda(void *ctx)
{
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx *entry_ctx;
    struct vllm_phase_summary *summary;
    u64 block_id;
    u64 end_ts;
    u64 duration_ns;

    load_config(&config);

    block_id = calculate_block_id();
    entry_ctx = bpf_map_lookup_elem(&vllm_block_entry_map, &block_id);
    if (!entry_ctx) {
        return 0;
    }

    end_ts = bpf_get_globaltimer();
    duration_ns = end_ts - entry_ctx->start_ts;

    if (duration_ns < config.min_duration_ns) {
        bpf_map_delete_elem(&vllm_block_entry_map, &block_id);
        return 0;
    }

    /* Only block leader updates summary */
    if (is_block_leader()) {
        u32 phase_key = entry_ctx->phase;
        summary = bpf_map_lookup_elem(&vllm_phase_summary_map, &phase_key);

        if (summary) {
            __atomic_add_fetch(&summary->total_duration_ns, duration_ns, __ATOMIC_SEQ_CST);
            __atomic_add_fetch(&summary->total_invocations, 1, __ATOMIC_SEQ_CST);
            summary->last_timestamp_ns = end_ts;

            u32 grid_size = entry_ctx->grid_size;
            if (grid_size > summary->max_grid_size) {
                summary->max_grid_size = grid_size;
            }
            if (summary->min_grid_size == 0 || grid_size < summary->min_grid_size) {
                summary->min_grid_size = grid_size;
            }

            u64 total = summary->total_invocations;
            if (total > 0) {
                summary->avg_grid_size =
                    (summary->avg_grid_size * (total - 1) + grid_size) / total;
            }

            if (summary->min_duration_ns == 0 || duration_ns < summary->min_duration_ns) {
                summary->min_duration_ns = duration_ns;
            }
            if (duration_ns > summary->max_duration_ns) {
                summary->max_duration_ns = duration_ns;
            }

            update_histogram(summary, duration_ns);
        } else {
            struct vllm_phase_summary new_summary = {
                .total_duration_ns = duration_ns,
                .total_invocations = 1,
                .last_timestamp_ns = end_ts,
                .avg_grid_size = entry_ctx->grid_size,
                .max_grid_size = entry_ctx->grid_size,
                .min_grid_size = entry_ctx->grid_size,
                .min_duration_ns = duration_ns,
                .max_duration_ns = duration_ns,
            };

            u64 duration_us = duration_ns / 1000;
            if (duration_us < VLLM_HIST_BUCKET_0_US) {
                new_summary.hist_0_1ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_1_US) {
                new_summary.hist_1_10ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_2_US) {
                new_summary.hist_10_100ms = 1;
            } else {
                new_summary.hist_100ms_plus = 1;
            }

            bpf_map_update_elem(&vllm_phase_summary_map, &phase_key, &new_summary, BPF_ANY);
        }
    }

    bpf_map_delete_elem(&vllm_block_entry_map, &block_id);

    return 0;
}

/* ============================================================
 * Alternative Flash Attention kernel names
 * Different vLLM/PyTorch versions may use different symbol names
 * ============================================================ */

/* Older Flash Attention naming convention */
SEC("kprobe/_Z17flash_fwd_kernel_v2*")
int kp_vllm_flash_v2__cuda(void *ctx)
{
    /* Reuse the same logic as primary Flash Attention probe */
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx entry_ctx;
    u64 block_id;
    u32 grid_size;
    u32 threshold;

    load_config(&config);
    if (!config.enabled) {
        return 0;
    }

    block_id = calculate_block_id();
    grid_size = calculate_grid_size();
    threshold = config.flash_attn_threshold > 0
                ? config.flash_attn_threshold
                : config.prefill_grid_threshold;

    entry_ctx.start_ts = bpf_get_globaltimer();
    entry_ctx.grid_size = grid_size;
    entry_ctx.kernel_type = VLLM_KERNEL_FLASH_ATTN;
    entry_ctx.phase = classify_phase(grid_size, threshold);

    bpf_map_update_elem(&vllm_block_entry_map, &block_id, &entry_ctx, BPF_ANY);

    return 0;
}

SEC("kretprobe/_Z17flash_fwd_kernel_v2*")
int krp_vllm_flash_v2__cuda(void *ctx)
{
    /* Same logic as primary Flash Attention return probe */
    struct vllm_phase_config config;
    struct vllm_block_entry_ctx *entry_ctx;
    struct vllm_phase_summary *summary;
    u64 block_id;
    u64 end_ts;
    u64 duration_ns;

    load_config(&config);

    block_id = calculate_block_id();
    entry_ctx = bpf_map_lookup_elem(&vllm_block_entry_map, &block_id);
    if (!entry_ctx) {
        return 0;
    }

    end_ts = bpf_get_globaltimer();
    duration_ns = end_ts - entry_ctx->start_ts;

    if (duration_ns < config.min_duration_ns) {
        bpf_map_delete_elem(&vllm_block_entry_map, &block_id);
        return 0;
    }

    if (is_block_leader()) {
        u32 phase_key = entry_ctx->phase;
        summary = bpf_map_lookup_elem(&vllm_phase_summary_map, &phase_key);

        if (summary) {
            __atomic_add_fetch(&summary->total_duration_ns, duration_ns, __ATOMIC_SEQ_CST);
            __atomic_add_fetch(&summary->total_invocations, 1, __ATOMIC_SEQ_CST);
            summary->last_timestamp_ns = end_ts;

            u32 grid_size = entry_ctx->grid_size;
            if (grid_size > summary->max_grid_size) {
                summary->max_grid_size = grid_size;
            }
            if (summary->min_grid_size == 0 || grid_size < summary->min_grid_size) {
                summary->min_grid_size = grid_size;
            }

            u64 total = summary->total_invocations;
            if (total > 0) {
                summary->avg_grid_size =
                    (summary->avg_grid_size * (total - 1) + grid_size) / total;
            }

            if (summary->min_duration_ns == 0 || duration_ns < summary->min_duration_ns) {
                summary->min_duration_ns = duration_ns;
            }
            if (duration_ns > summary->max_duration_ns) {
                summary->max_duration_ns = duration_ns;
            }

            update_histogram(summary, duration_ns);
        } else {
            struct vllm_phase_summary new_summary = {
                .total_duration_ns = duration_ns,
                .total_invocations = 1,
                .last_timestamp_ns = end_ts,
                .avg_grid_size = entry_ctx->grid_size,
                .max_grid_size = entry_ctx->grid_size,
                .min_grid_size = entry_ctx->grid_size,
                .min_duration_ns = duration_ns,
                .max_duration_ns = duration_ns,
            };

            u64 duration_us = duration_ns / 1000;
            if (duration_us < VLLM_HIST_BUCKET_0_US) {
                new_summary.hist_0_1ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_1_US) {
                new_summary.hist_1_10ms = 1;
            } else if (duration_us < VLLM_HIST_BUCKET_2_US) {
                new_summary.hist_10_100ms = 1;
            } else {
                new_summary.hist_100ms_plus = 1;
            }

            bpf_map_update_elem(&vllm_phase_summary_map, &phase_key, &new_summary, BPF_ANY);
        }
    }

    bpf_map_delete_elem(&vllm_block_entry_map, &block_id);

    return 0;
}

char LICENSE[] SEC("license") = "GPL";
