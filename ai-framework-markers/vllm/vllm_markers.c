/*
 * vllm_markers.c: Lightweight Marker Functions Implementation
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Implementation of noop marker functions for eBPF uprobe attachment.
 *
 * Design Principles:
 * 1. Functions do NOTHING - they exist only for uprobe attachment
 * 2. noinline attribute prevents compiler from inlining
 * 3. used attribute prevents dead code elimination
 * 4. Memory barrier prevents reordering optimizations
 * 5. Parameters are explicitly cast to void to prevent unused warnings
 *
 * Overhead: ~5 nanoseconds per call when no eBPF probe attached
 */

#include "vllm_markers.h"
#include <string.h>

#define VLLM_MARKERS_VERSION "1.1.0"

/*
 * Thread-local distributed context
 * Stored per-thread for multi-threaded vLLM workers
 */
static __thread vllm_distributed_ctx_t g_ctx = {0};
static __thread int g_initialized = 0;

/*
 * Marker Implementation Macro
 *
 * Creates a noop function with:
 * - noinline: Prevents inlining so uprobe has a target address
 * - used: Prevents link-time dead code elimination
 * - Memory barrier: Prevents compiler from optimizing away the function
 */
#define DEFINE_MARKER_0(name) \
    void __attribute__((noinline, used)) vllm_mark_##name(void) { \
        __asm__ __volatile__("" ::: "memory"); \
    }

#define DEFINE_MARKER_1(name, t1) \
    void __attribute__((noinline, used)) vllm_mark_##name(t1 a1) { \
        (void)a1; \
        __asm__ __volatile__("" ::: "memory"); \
    }

#define DEFINE_MARKER_2(name, t1, t2) \
    void __attribute__((noinline, used)) vllm_mark_##name(t1 a1, t2 a2) { \
        (void)a1; (void)a2; \
        __asm__ __volatile__("" ::: "memory"); \
    }

#define DEFINE_MARKER_3(name, t1, t2, t3) \
    void __attribute__((noinline, used)) vllm_mark_##name(t1 a1, t2 a2, t3 a3) { \
        (void)a1; (void)a2; (void)a3; \
        __asm__ __volatile__("" ::: "memory"); \
    }

#define DEFINE_MARKER_4(name, t1, t2, t3, t4) \
    void __attribute__((noinline, used)) vllm_mark_##name(t1 a1, t2 a2, t3 a3, t4 a4) { \
        (void)a1; (void)a2; (void)a3; (void)a4; \
        __asm__ __volatile__("" ::: "memory"); \
    }

#define DEFINE_MARKER_5(name, t1, t2, t3, t4, t5) \
    void __attribute__((noinline, used)) vllm_mark_##name(t1 a1, t2 a2, t3 a3, t4 a4, t5 a5) { \
        (void)a1; (void)a2; (void)a3; (void)a4; (void)a5; \
        __asm__ __volatile__("" ::: "memory"); \
    }

/* ============================================================
 * Initialization and Utility Functions
 * ============================================================ */

void vllm_markers_init(const vllm_distributed_ctx_t* ctx)
{
    if (ctx != NULL) {
        memcpy(&g_ctx, ctx, sizeof(g_ctx));
    } else {
        /* Default initialization */
        memset(&g_ctx, 0, sizeof(g_ctx));
    }
    g_initialized = 1;
}

const char* vllm_markers_version(void)
{
    return VLLM_MARKERS_VERSION;
}

int vllm_markers_available(void)
{
    return 1;  /* Library is loaded and functional */
}

/* ============================================================
 * Hello World Marker
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_hello(uint64_t magic_number, uint32_t sequence)
{
    (void)magic_number;
    (void)sequence;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Request Lifecycle Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_request_arrive(uint64_t request_id_high,
                          uint64_t request_id_low,
                          uint32_t prompt_tokens)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)prompt_tokens;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_request_complete(uint64_t request_id_high,
                            uint64_t request_id_low,
                            uint32_t total_tokens,
                            uint32_t status)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)total_tokens;
    (void)status;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_request_preempt(uint64_t request_id_high,
                           uint64_t request_id_low)
{
    (void)request_id_high;
    (void)request_id_low;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Scheduling Phase Markers (v1.1.0 updated signatures)
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_schedule_start(uint32_t running_requests,
                          uint32_t waiting_requests)
{
    (void)running_requests;
    (void)waiting_requests;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_schedule_end(uint32_t batch_size,
                        uint32_t scheduled_tokens,
                        uint32_t prefill_tokens,
                        uint32_t decode_tokens,
                        uint32_t preempted_requests)
{
    (void)batch_size;
    (void)scheduled_tokens;
    (void)prefill_tokens;
    (void)decode_tokens;
    (void)preempted_requests;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Execution Phase Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_prefill_start(uint64_t request_id_high,
                         uint64_t request_id_low,
                         uint32_t num_tokens)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)num_tokens;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_prefill_end(uint64_t request_id_high,
                       uint64_t request_id_low,
                       uint32_t num_tokens,
                       uint64_t duration_ns)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)num_tokens;
    (void)duration_ns;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_decode_start(uint32_t batch_size, uint32_t iteration)
{
    (void)batch_size;
    (void)iteration;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_decode_end(uint32_t batch_size,
                      uint32_t tokens_generated,
                      uint64_t duration_ns)
{
    (void)batch_size;
    (void)tokens_generated;
    (void)duration_ns;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Model Forward Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_forward_start(uint32_t batch_size, uint32_t num_tokens)
{
    (void)batch_size;
    (void)num_tokens;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_forward_end(uint32_t batch_size,
                       uint32_t num_tokens,
                       uint64_t duration_ns)
{
    (void)batch_size;
    (void)num_tokens;
    (void)duration_ns;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_attention_start(uint32_t batch_size, uint32_t seq_len)
{
    (void)batch_size;
    (void)seq_len;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_attention_end(uint32_t batch_size,
                         uint32_t seq_len,
                         uint64_t duration_ns)
{
    (void)batch_size;
    (void)seq_len;
    (void)duration_ns;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * KV Cache Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_kv_cache_alloc(uint64_t request_id_high,
                          uint64_t request_id_low,
                          uint32_t blocks_allocated,
                          uint64_t bytes)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)blocks_allocated;
    (void)bytes;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_kv_cache_free(uint64_t request_id_high,
                         uint64_t request_id_low,
                         uint32_t blocks_freed,
                         uint64_t bytes)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)blocks_freed;
    (void)bytes;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_kv_cache_hit(uint64_t request_id_high,
                        uint64_t request_id_low,
                        uint32_t blocks_hit)
{
    (void)request_id_high;
    (void)request_id_low;
    (void)blocks_hit;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Sampling Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_sample_start(uint32_t batch_size)
{
    (void)batch_size;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_sample_end(uint32_t batch_size,
                      uint32_t tokens_sampled,
                      uint64_t duration_ns)
{
    (void)batch_size;
    (void)tokens_sampled;
    (void)duration_ns;
    __asm__ __volatile__("" ::: "memory");
}

/* ============================================================
 * Speculative Decoding Markers
 * ============================================================ */

void __attribute__((noinline, used))
vllm_mark_draft_start(uint32_t batch_size, uint32_t num_draft_tokens)
{
    (void)batch_size;
    (void)num_draft_tokens;
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
vllm_mark_draft_end(uint32_t batch_size, uint32_t accepted_tokens)
{
    (void)batch_size;
    (void)accepted_tokens;
    __asm__ __volatile__("" ::: "memory");
}
