/*
 * vllm_markers.h: Lightweight Marker Functions for eBPF Observability
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Public API for vLLM marker functions.
 *
 * These functions are designed to be:
 * 1. Zero-overhead when eBPF probes are not attached (noop functions)
 * 2. Easily hookable via eBPF uprobes
 * 3. Thread-safe and async-signal-safe
 * 4. Suitable for distributed multi-GPU environments
 *
 * Usage:
 *   1. Build libvllm_markers.so
 *   2. Call vllm_markers_init() once at vLLM startup
 *   3. Call marker functions at appropriate points in vLLM code
 *   4. Attach eBPF uprobes to collect events
 *
 * See: docs/VLLM_EBPF_MONITORING_DESIGN.md
 *
 * Version History:
 *   v1.1.0 - Updated schedule_start signature (batch_size -> running_requests)
 *          - Added preempted_requests to schedule_end
 *   v1.0.0 - Initial release with 27 marker functions
 */

#ifndef VLLM_MARKERS_H
#define VLLM_MARKERS_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/*
 * Distributed Context Structure
 *
 * Set once per vLLM process during initialization.
 * Provides context for correlating events across distributed inference.
 */
typedef struct {
    uint32_t tp_rank;       /* Tensor parallel rank (0 to tp_size-1) */
    uint32_t dp_rank;       /* Data parallel rank (0 to dp_size-1) */
    uint32_t pp_rank;       /* Pipeline parallel rank (0 to pp_size-1) */
    uint32_t world_size;    /* Total world size (tp * dp * pp) */
    uint32_t device_id;     /* CUDA device ordinal */
    uint32_t numa_node;     /* NUMA node (optional, 0 if unknown) */
    char cluster_id[64];    /* Cluster identifier string */
    char node_id[64];       /* Node/hostname identifier */
} vllm_distributed_ctx_t;

/*
 * Initialize distributed context
 *
 * Call once at vLLM startup after parallel groups are initialized.
 * This context is stored per-thread (thread-local storage).
 *
 * Parameters:
 *   ctx - Pointer to distributed context, or NULL for defaults
 *
 * Thread Safety: Safe to call from any thread
 */
void vllm_markers_init(const vllm_distributed_ctx_t* ctx);

/*
 * Get library version
 *
 * Returns: Version string (e.g., "1.0.0")
 */
const char* vllm_markers_version(void);

/*
 * Check if library is loaded and functional
 *
 * Returns: 1 if functional, 0 otherwise
 */
int vllm_markers_available(void);

/* ============================================================
 * Hello World Marker (for verification)
 * ============================================================ */

/*
 * Hello world marker for end-to-end pipeline verification
 *
 * Parameters:
 *   magic_number - Magic number for identification (use 0xDEADBEEF)
 *   sequence     - Sequence number for ordering verification
 *
 * Example:
 *   vllm_mark_hello(0xDEADBEEF, 0);
 *   vllm_mark_hello(0xDEADBEEF, 1);
 *   ...
 */
void vllm_mark_hello(uint64_t magic_number, uint32_t sequence);

/* ============================================================
 * Request Lifecycle Markers
 * ============================================================ */

/*
 * Mark request arrival in the engine
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   prompt_tokens   - Number of tokens in the prompt
 */
void vllm_mark_request_arrive(uint64_t request_id_high,
                               uint64_t request_id_low,
                               uint32_t prompt_tokens);

/*
 * Mark request completion
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   total_tokens    - Total tokens generated (including prompt)
 *   status          - Completion status (0 = success)
 */
void vllm_mark_request_complete(uint64_t request_id_high,
                                 uint64_t request_id_low,
                                 uint32_t total_tokens,
                                 uint32_t status);

/*
 * Mark request preemption
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 */
void vllm_mark_request_preempt(uint64_t request_id_high,
                                uint64_t request_id_low);

/* ============================================================
 * Scheduling Phase Markers
 * ============================================================ */

/*
 * Mark start of scheduling phase
 *
 * NOTE (v1.1.0): At schedule start, batch_size is unknown - it's determined
 * by the scheduling logic. We capture pre-scheduling state instead.
 *
 * Parameters:
 *   running_requests  - Number of requests currently in running state
 *   waiting_requests  - Number of requests waiting to be scheduled
 */
void vllm_mark_schedule_start(uint32_t running_requests,
                               uint32_t waiting_requests);

/*
 * Mark end of scheduling phase
 *
 * Parameters:
 *   batch_size          - Scheduled batch size (now known after scheduling)
 *   scheduled_tokens    - Total tokens scheduled
 *   prefill_tokens      - Tokens for prefill requests
 *   decode_tokens       - Tokens for decode requests
 *   preempted_requests  - Number of requests preempted this iteration (v1.1.0)
 */
void vllm_mark_schedule_end(uint32_t batch_size,
                             uint32_t scheduled_tokens,
                             uint32_t prefill_tokens,
                             uint32_t decode_tokens,
                             uint32_t preempted_requests);

/* ============================================================
 * Execution Phase Markers
 * ============================================================ */

/*
 * Mark start of prefill phase for a request
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   num_tokens      - Number of tokens to prefill
 */
void vllm_mark_prefill_start(uint64_t request_id_high,
                              uint64_t request_id_low,
                              uint32_t num_tokens);

/*
 * Mark end of prefill phase for a request
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   num_tokens      - Number of tokens prefilled
 *   duration_ns     - Duration in nanoseconds
 */
void vllm_mark_prefill_end(uint64_t request_id_high,
                            uint64_t request_id_low,
                            uint32_t num_tokens,
                            uint64_t duration_ns);

/*
 * Mark start of decode iteration
 *
 * Parameters:
 *   batch_size - Number of requests in decode batch
 *   iteration  - Decode iteration number
 */
void vllm_mark_decode_start(uint32_t batch_size, uint32_t iteration);

/*
 * Mark end of decode iteration
 *
 * Parameters:
 *   batch_size        - Number of requests in batch
 *   tokens_generated  - Tokens generated this iteration
 *   duration_ns       - Duration in nanoseconds
 */
void vllm_mark_decode_end(uint32_t batch_size,
                          uint32_t tokens_generated,
                          uint64_t duration_ns);

/* ============================================================
 * Model Forward Markers
 * ============================================================ */

/*
 * Mark start of model forward pass
 *
 * Parameters:
 *   batch_size  - Batch size
 *   num_tokens  - Total tokens in forward pass
 */
void vllm_mark_forward_start(uint32_t batch_size, uint32_t num_tokens);

/*
 * Mark end of model forward pass
 *
 * Parameters:
 *   batch_size   - Batch size
 *   num_tokens   - Total tokens processed
 *   duration_ns  - Duration in nanoseconds
 */
void vllm_mark_forward_end(uint32_t batch_size,
                           uint32_t num_tokens,
                           uint64_t duration_ns);

/*
 * Mark start of attention computation
 *
 * Parameters:
 *   batch_size - Batch size
 *   seq_len    - Sequence length
 */
void vllm_mark_attention_start(uint32_t batch_size, uint32_t seq_len);

/*
 * Mark end of attention computation
 *
 * Parameters:
 *   batch_size   - Batch size
 *   seq_len      - Sequence length
 *   duration_ns  - Duration in nanoseconds
 */
void vllm_mark_attention_end(uint32_t batch_size,
                             uint32_t seq_len,
                             uint64_t duration_ns);

/* ============================================================
 * KV Cache Markers
 * ============================================================ */

/*
 * Mark KV cache block allocation
 *
 * Parameters:
 *   request_id_high   - High 64 bits of request UUID
 *   request_id_low    - Low 64 bits of request UUID
 *   blocks_allocated  - Number of blocks allocated
 *   bytes             - Total bytes allocated
 */
void vllm_mark_kv_cache_alloc(uint64_t request_id_high,
                               uint64_t request_id_low,
                               uint32_t blocks_allocated,
                               uint64_t bytes);

/*
 * Mark KV cache block deallocation
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   blocks_freed    - Number of blocks freed
 *   bytes           - Total bytes freed
 */
void vllm_mark_kv_cache_free(uint64_t request_id_high,
                              uint64_t request_id_low,
                              uint32_t blocks_freed,
                              uint64_t bytes);

/*
 * Mark KV cache prefix hit
 *
 * Parameters:
 *   request_id_high - High 64 bits of request UUID
 *   request_id_low  - Low 64 bits of request UUID
 *   blocks_hit      - Number of cached blocks hit
 */
void vllm_mark_kv_cache_hit(uint64_t request_id_high,
                             uint64_t request_id_low,
                             uint32_t blocks_hit);

/* ============================================================
 * Sampling Markers
 * ============================================================ */

/*
 * Mark start of sampling phase
 *
 * Parameters:
 *   batch_size - Number of requests to sample
 */
void vllm_mark_sample_start(uint32_t batch_size);

/*
 * Mark end of sampling phase
 *
 * Parameters:
 *   batch_size      - Number of requests sampled
 *   tokens_sampled  - Total tokens sampled
 *   duration_ns     - Duration in nanoseconds
 */
void vllm_mark_sample_end(uint32_t batch_size,
                          uint32_t tokens_sampled,
                          uint64_t duration_ns);

/* ============================================================
 * Speculative Decoding Markers
 * ============================================================ */

/*
 * Mark start of draft generation
 *
 * Parameters:
 *   batch_size        - Batch size
 *   num_draft_tokens  - Number of draft tokens to generate
 */
void vllm_mark_draft_start(uint32_t batch_size, uint32_t num_draft_tokens);

/*
 * Mark end of draft generation with acceptance info
 *
 * Parameters:
 *   batch_size        - Batch size
 *   accepted_tokens   - Number of tokens accepted by target model
 */
void vllm_mark_draft_end(uint32_t batch_size, uint32_t accepted_tokens);

#ifdef __cplusplus
}
#endif

#endif /* VLLM_MARKERS_H */
