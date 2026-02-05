/*
 * marker_common.h: Common Infrastructure for AI Framework Markers
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Shared data structures and utilities for all AI framework marker libraries.
 * This provides a framework-agnostic foundation for eBPF-based observability.
 */

#ifndef AI_FRAMEWORK_MARKER_COMMON_H
#define AI_FRAMEWORK_MARKER_COMMON_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/*
 * Framework Identifiers
 * Used in eBPF events to identify the source framework
 */
#define AI_FRAMEWORK_VLLM           1
#define AI_FRAMEWORK_TFSERVING      2
#define AI_FRAMEWORK_TORCHSERVE     3
#define AI_FRAMEWORK_TRITON         4
#define AI_FRAMEWORK_RAYSERVE       5

/*
 * Common Distributed Context Structure
 *
 * Set once per AI framework process during initialization.
 * Provides context for correlating events across distributed inference.
 */
typedef struct {
    uint32_t world_rank;              /* Process rank in distributed setting */
    uint32_t world_size;              /* Total number of processes */
    uint32_t device_id;               /* GPU/accelerator device ID */
    uint32_t tensor_parallel_rank;    /* Tensor parallelism rank */
    uint32_t pipeline_parallel_rank;  /* Pipeline parallelism rank */
    uint32_t data_parallel_rank;      /* Data parallelism rank */
    char cluster_id[64];              /* Cluster identifier string */
    char node_id[64];                 /* Node/hostname identifier */
} ai_framework_ctx_t;

/*
 * Common Marker Types
 *
 * Shared event types applicable to all AI inference frameworks.
 * Framework-specific types should start from AI_MARKER_FRAMEWORK_SPECIFIC.
 */
enum ai_marker_type {
    /* Request lifecycle (1-9) */
    AI_MARKER_REQUEST_ARRIVE = 1,
    AI_MARKER_REQUEST_COMPLETE = 2,
    AI_MARKER_REQUEST_PREEMPT = 3,
    AI_MARKER_REQUEST_ERROR = 4,

    /* Batch/scheduling (10-19) */
    AI_MARKER_BATCH_START = 10,
    AI_MARKER_BATCH_END = 11,
    AI_MARKER_SCHEDULE_START = 12,
    AI_MARKER_SCHEDULE_END = 13,

    /* Inference execution (20-29) */
    AI_MARKER_INFERENCE_START = 20,
    AI_MARKER_INFERENCE_END = 21,
    AI_MARKER_PREFILL_START = 22,
    AI_MARKER_PREFILL_END = 23,
    AI_MARKER_DECODE_START = 24,
    AI_MARKER_DECODE_END = 25,
    AI_MARKER_FORWARD_START = 26,
    AI_MARKER_FORWARD_END = 27,

    /* Cache/memory operations (30-39) */
    AI_MARKER_CACHE_ALLOC = 30,
    AI_MARKER_CACHE_FREE = 31,
    AI_MARKER_CACHE_HIT = 32,
    AI_MARKER_CACHE_MISS = 33,

    /* Sampling/postprocessing (40-49) */
    AI_MARKER_SAMPLE_START = 40,
    AI_MARKER_SAMPLE_END = 41,

    /* Hello/verification (50-59) */
    AI_MARKER_HELLO = 50,

    /* Framework-specific markers start here (100+) */
    AI_MARKER_FRAMEWORK_SPECIFIC = 100,
};

/*
 * Initialize common marker infrastructure
 *
 * Call once at framework startup. This function is implemented
 * by each framework's marker library.
 *
 * Parameters:
 *   ctx - Pointer to distributed context, or NULL for defaults
 */
void ai_framework_markers_init(const ai_framework_ctx_t* ctx);

/*
 * Utility: Get current timestamp in nanoseconds
 *
 * Returns: Current timestamp in nanoseconds since epoch
 */
uint64_t ai_marker_get_timestamp_ns(void);

/*
 * Utility: Get current thread ID
 *
 * Returns: Current thread ID
 */
uint32_t ai_marker_get_thread_id(void);

/*
 * Utility: Get current process ID
 *
 * Returns: Current process ID
 */
uint32_t ai_marker_get_process_id(void);

#ifdef __cplusplus
}
#endif

#endif /* AI_FRAMEWORK_MARKER_COMMON_H */
