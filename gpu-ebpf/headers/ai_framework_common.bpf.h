/*
 * ai_framework_common.bpf.h: Common eBPF Structures for AI Framework Monitoring
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Shared data structures for eBPF programs monitoring AI inference frameworks.
 * These structures are used in ring buffer events and BPF maps.
 */

#ifndef AI_FRAMEWORK_COMMON_BPF_H
#define AI_FRAMEWORK_COMMON_BPF_H

/*
 * Type definitions for different compilation contexts:
 * 1. BPF programs: vmlinux.h provides types (check __bpf__ or __BPF__)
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
typedef uint64_t __u64;
typedef uint32_t __u32;
typedef uint16_t __u16;
typedef uint8_t  __u8;
typedef int64_t  __s64;
typedef int32_t  __s32;
#endif

/* Framework type identifiers */
#define AI_FRAMEWORK_VLLM           1
#define AI_FRAMEWORK_TFSERVING      2
#define AI_FRAMEWORK_TORCHSERVE     3
#define AI_FRAMEWORK_TRITON         4
#define AI_FRAMEWORK_RAYSERVE       5

/* Event type identifiers (matching ai_marker_type enum in userspace) */
#define AI_EVENT_REQUEST_ARRIVE     1
#define AI_EVENT_REQUEST_COMPLETE   2
#define AI_EVENT_REQUEST_PREEMPT    3
#define AI_EVENT_REQUEST_ERROR      4
#define AI_EVENT_BATCH_START        10
#define AI_EVENT_BATCH_END          11
#define AI_EVENT_SCHEDULE_START     12
#define AI_EVENT_SCHEDULE_END       13
#define AI_EVENT_INFERENCE_START    20
#define AI_EVENT_INFERENCE_END      21
#define AI_EVENT_PREFILL_START      22
#define AI_EVENT_PREFILL_END        23
#define AI_EVENT_DECODE_START       24
#define AI_EVENT_DECODE_END         25
#define AI_EVENT_FORWARD_START      26
#define AI_EVENT_FORWARD_END        27
#define AI_EVENT_ATTENTION_START    28
#define AI_EVENT_ATTENTION_END      29
#define AI_EVENT_KV_CACHE_ALLOC     30
#define AI_EVENT_KV_CACHE_FREE      31
#define AI_EVENT_KV_CACHE_HIT       32
#define AI_EVENT_SAMPLE_START       40
#define AI_EVENT_SAMPLE_END         41
#define AI_EVENT_DRAFT_START        45
#define AI_EVENT_DRAFT_END          46
#define AI_EVENT_HELLO              50

/*
 * Common event header for all AI framework events
 * 24 bytes packed: 8+4+4+1+1+1+1+4
 */
struct ai_event_header {
    __u64 timestamp_ns;     /* Kernel timestamp */
    __u32 pid;              /* Process ID */
    __u32 tid;              /* Thread ID */
    __u8  framework_type;   /* AI_FRAMEWORK_* */
    __u8  event_type;       /* AI_EVENT_* */
    __u8  event_flags;      /* Event-specific flags */
    __u8  reserved;
    __u32 padding;          /* Align to 32 bytes */
} __attribute__((packed));

/*
 * vLLM-specific event data structures
 */

/* Hello world event (verification) */
struct vllm_hello_data {
    __u64 magic_number;
    __u32 sequence;
    __u32 reserved;
} __attribute__((packed));

/* Request lifecycle events */
struct vllm_request_data {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 tokens;           /* prompt_tokens or total_tokens */
    __u32 status;           /* 0 = success, for complete events */
} __attribute__((packed));

/* Schedule events */
struct vllm_schedule_start_data {
    __u32 running_requests;
    __u32 waiting_requests;
} __attribute__((packed));

struct vllm_schedule_end_data {
    __u32 batch_size;
    __u32 scheduled_tokens;
    __u32 prefill_tokens;
    __u32 decode_tokens;
    __u32 preempted_requests;
    __u32 reserved;
} __attribute__((packed));

/* Prefill events */
struct vllm_prefill_data {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 num_tokens;
    __u32 reserved;
    __u64 duration_ns;      /* Only for end events */
} __attribute__((packed));

/* Decode events */
struct vllm_decode_data {
    __u32 batch_size;
    __u32 iteration;
    __u32 tokens_generated; /* Only for end events */
    __u32 reserved;
    __u64 duration_ns;      /* Only for end events */
} __attribute__((packed));

/* Forward pass events */
struct vllm_forward_data {
    __u32 batch_size;
    __u32 num_tokens;
    __u64 duration_ns;      /* Only for end events */
} __attribute__((packed));

/* KV Cache events */
struct vllm_kv_cache_data {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 blocks;           /* allocated, freed, or hit */
    __u32 reserved;
    __u64 bytes;
} __attribute__((packed));

/* Sample events */
struct vllm_sample_data {
    __u32 batch_size;
    __u32 tokens_sampled;   /* Only for end events */
    __u64 duration_ns;      /* Only for end events */
} __attribute__((packed));

/* Attention events */
struct vllm_attention_data {
    __u32 batch_size;
    __u32 seq_len;
    __u64 duration_ns;      /* Only for end events */
} __attribute__((packed));

/* Speculative decoding (draft) events */
struct vllm_draft_data {
    __u32 batch_size;
    __u32 num_draft_tokens; /* For start */
    __u32 accepted_tokens;  /* For end */
    __u32 reserved;
} __attribute__((packed));

/*
 * Event-specific data structures for uprobe program access
 * These structures provide direct field access without union complexity
 */

/* Request arrive event */
struct event_request_arrive {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 prompt_tokens;
    __u32 reserved;
} __attribute__((packed));

/* Request complete event */
struct event_request_complete {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 total_tokens;
    __u32 status;
} __attribute__((packed));

/* Request preempt event */
struct event_request_preempt {
    __u64 request_id_high;
    __u64 request_id_low;
} __attribute__((packed));

/* Schedule start event (v1.1.0: running_requests, waiting_requests) */
struct event_schedule_start {
    __u32 running_requests;
    __u32 waiting_requests;
} __attribute__((packed));

/* Schedule end event (v1.1.0: includes preempted_requests) */
struct event_schedule_end {
    __u32 batch_size;
    __u32 scheduled_tokens;
    __u32 prefill_tokens;
    __u32 decode_tokens;
    __u32 preempted_requests;
    __u32 reserved;
    __u64 duration_ns;
} __attribute__((packed));

/* Prefill start event */
struct event_prefill_start {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 num_tokens;
    __u32 reserved;
} __attribute__((packed));

/* Prefill end event */
struct event_prefill_end {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 num_tokens;
    __u32 reserved;
    __u64 duration_ns;
} __attribute__((packed));

/* Decode start event */
struct event_decode_start {
    __u32 batch_size;
    __u32 iteration;
} __attribute__((packed));

/* Decode end event */
struct event_decode_end {
    __u32 batch_size;
    __u32 tokens_generated;
    __u64 duration_ns;
} __attribute__((packed));

/* Forward start event */
struct event_forward_start {
    __u32 batch_size;
    __u32 num_tokens;
} __attribute__((packed));

/* Forward end event */
struct event_forward_end {
    __u32 batch_size;
    __u32 num_tokens;
    __u64 duration_ns;
} __attribute__((packed));

/* Sample start event */
struct event_sample_start {
    __u32 batch_size;
    __u32 reserved;
} __attribute__((packed));

/* Sample end event */
struct event_sample_end {
    __u32 batch_size;
    __u32 tokens_sampled;
    __u64 duration_ns;
} __attribute__((packed));

/* Attention start event */
struct event_attention_start {
    __u32 batch_size;
    __u32 seq_len;
} __attribute__((packed));

/* Attention end event */
struct event_attention_end {
    __u32 batch_size;
    __u32 seq_len;
    __u64 duration_ns;
} __attribute__((packed));

/* KV cache alloc event */
struct event_kv_cache_alloc {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 blocks;
    __u32 reserved;
    __u64 bytes;
} __attribute__((packed));

/* KV cache free event */
struct event_kv_cache_free {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 blocks;
    __u32 reserved;
    __u64 bytes;
} __attribute__((packed));

/* KV cache hit event */
struct event_kv_cache_hit {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 blocks_hit;
    __u32 reserved;
} __attribute__((packed));

/* Draft start event (speculative decoding) */
struct event_draft_start {
    __u32 batch_size;
    __u32 num_draft_tokens;
} __attribute__((packed));

/* Draft end event (speculative decoding) */
struct event_draft_end {
    __u32 batch_size;
    __u32 accepted_tokens;
} __attribute__((packed));

/* Hello event (verification) */
struct event_hello {
    __u64 magic_number;
    __u32 sequence;
    __u32 reserved;
} __attribute__((packed));

/*
 * Unified AI Framework Event Structure
 *
 * This structure is used in ring buffers for all framework events.
 * The union provides framework-specific data based on framework_type.
 */
struct ai_framework_event {
    struct ai_event_header header;

    union {
        /* Direct access by event type (used by uprobe programs) */
        struct event_request_arrive     request_arrive;
        struct event_request_complete   request_complete;
        struct event_request_preempt    request_preempt;
        struct event_schedule_start     schedule_start;
        struct event_schedule_end       schedule_end;
        struct event_prefill_start      prefill_start;
        struct event_prefill_end        prefill_end;
        struct event_decode_start       decode_start;
        struct event_decode_end         decode_end;
        struct event_forward_start      forward_start;
        struct event_forward_end        forward_end;
        struct event_sample_start       sample_start;
        struct event_sample_end         sample_end;
        struct event_attention_start    attention_start;
        struct event_attention_end      attention_end;
        struct event_kv_cache_alloc     kv_cache_alloc;
        struct event_kv_cache_free      kv_cache_free;
        struct event_kv_cache_hit       kv_cache_hit;
        struct event_draft_start        draft_start;
        struct event_draft_end          draft_end;
        struct event_hello              hello;

        /* vLLM-specific events (legacy names) */
        struct vllm_hello_data          vllm_hello;
        struct vllm_request_data        vllm_request;
        struct vllm_schedule_start_data vllm_schedule_start;
        struct vllm_schedule_end_data   vllm_schedule_end;
        struct vllm_prefill_data        vllm_prefill;
        struct vllm_decode_data         vllm_decode;
        struct vllm_forward_data        vllm_forward;
        struct vllm_kv_cache_data       vllm_kv_cache;
        struct vllm_sample_data         vllm_sample;
        struct vllm_attention_data      vllm_attention;
        struct vllm_draft_data          vllm_draft;

        /* Future: TensorFlow Serving events */
        /* struct tfserving_* tfserving_*; */

        /* Future: TorchServe events */
        /* struct torchserve_* torchserve_*; */

        /* Future: Triton events */
        /* struct triton_* triton_*; */

        /* Raw data for unknown events */
        __u8 raw[64];
    };
} __attribute__((packed));

/* Verify structure sizes at compile time (only on Linux/BPF) */
#ifdef __linux__
_Static_assert(sizeof(struct ai_event_header) == 24,
               "ai_event_header must be 24 bytes");
_Static_assert(sizeof(struct ai_framework_event) <= 128,
               "ai_framework_event should fit in 128 bytes");
#endif

/*
 * Ring buffer configuration
 */
#define AI_FRAMEWORK_RINGBUF_SIZE (1 << 20)  /* 1MB per ring buffer */

/*
 * BPF map key for per-request tracking
 */
struct ai_request_key {
    __u64 request_id_high;
    __u64 request_id_low;
    __u32 pid;
    __u32 reserved;
} __attribute__((packed));

/*
 * BPF map value for request state tracking
 */
struct ai_request_state {
    __u64 arrive_time_ns;
    __u64 prefill_start_ns;
    __u64 prefill_end_ns;
    __u64 decode_start_ns;
    __u32 prompt_tokens;
    __u32 generated_tokens;
    __u32 device_id;
    __u8  framework_type;
    __u8  in_prefill;
    __u8  in_decode;
    __u8  completed;
} __attribute__((packed));

#endif /* AI_FRAMEWORK_COMMON_BPF_H */
