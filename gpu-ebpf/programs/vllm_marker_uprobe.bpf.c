/*
 * vllm_marker_uprobe.bpf.c: vLLM Marker Function Uprobe Tracing
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This eBPF program attaches uprobes to libvllm_markers.so marker functions
 * to capture vLLM inference lifecycle events from CPU-side.
 *
 * Kernel-side uprobe attached to vLLM marker library calls for prefill/decode tracking.
 * This program runs on CPU and captures:
 *   - Schedule start/end with v1.1.0 corrected signatures
 *   - Prefill/decode phase transitions
 *   - Forward pass timing
 *   - KV cache operations
 *   - Sampling events
 *
 * Events are sent to userspace via ring buffer for aggregation and
 * Prometheus metrics export.
 *
 * Reference: docs/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>

/* Include unified event structures */
#include "../headers/ai_framework_common.bpf.h"

/* ============================================================
 * Ring Buffer for Events
 * ============================================================ */

struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 16 * 1024 * 1024);  /* 16MB ring buffer */
} vllm_marker_events SEC(".maps");

/* ============================================================
 * Agent Stats Counters (US-402)
 *
 * key=0: events_submitted  (ringbuf output succeeded)
 * key=1: events_dropped    (ringbuf output failed / ring full)
 * keys 2-3: reserved for future use
 * ============================================================ */

struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __uint(max_entries, 4);
    __type(key, __u32);
    __type(value, __u64);
} agent_stats SEC(".maps");

/* ============================================================
 * Per-CPU Scratch Space for Event Construction
 * ============================================================ */

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, __u32);
    __type(value, struct ai_framework_event);
} vllm_scratch_map SEC(".maps");

/* ============================================================
 * In-Flight Request Tracking
 * Maps request_id_high:low to start timestamp for duration calculation
 * ============================================================ */

struct request_flight_ctx {
    __u64 start_ts;
    __u32 num_tokens;
    __u32 phase;  /* 0=prefill, 1=decode */
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, __u64);  /* request_id_high XOR request_id_low */
    __type(value, struct request_flight_ctx);
} vllm_request_flight_map SEC(".maps");

/* ============================================================
 * Batch-Level In-Flight Tracking
 * For schedule/forward/sample which are batch-level operations
 * 
 * Uses HASH map to support thread-local keys (tid << 32 | operation_type).
 * This prevents race conditions in multi-threaded vLLM scheduler.
 * ============================================================ */

struct batch_flight_ctx {
    __u64 start_ts;
    __u32 batch_size;
    __u32 scheduled_tokens;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);  /* Support many concurrent threads/operations */
    __type(key, __u64);  /* Thread-local key: (tid << 32) | operation_type */
    __type(value, struct batch_flight_ctx);
} vllm_batch_flight_map SEC(".maps");

/* Batch operation types */
#define BATCH_OP_SCHEDULE  0
#define BATCH_OP_FORWARD   1
#define BATCH_OP_SAMPLE    2
#define BATCH_OP_DECODE    3

/* ============================================================
 * Helper Functions
 * ============================================================ */

static __always_inline void *get_scratch_event(void)
{
    __u32 key = 0;
    return bpf_map_lookup_elem(&vllm_scratch_map, &key);
}

/* submit_event wraps bpf_ringbuf_output and tracks submit/drop stats.
 * On success (ret == 0): increments agent_stats[0] (events_submitted).
 * On failure (ret < 0, ring full): increments agent_stats[1] (events_dropped).
 */
static __always_inline void submit_event(struct ai_framework_event *event)
{
    int ret = bpf_ringbuf_output(&vllm_marker_events, event, sizeof(*event), 0);
    if (ret < 0) {
        __u32 key = 1;
        __u64 *count = bpf_map_lookup_elem(&agent_stats, &key);
        if (count)
            __sync_fetch_and_add(count, 1);
    } else {
        __u32 key = 0;
        __u64 *count = bpf_map_lookup_elem(&agent_stats, &key);
        if (count)
            __sync_fetch_and_add(count, 1);
    }
}

static __always_inline void init_event_header(
    struct ai_event_header *hdr,
    __u8 event_type)
{
    hdr->timestamp_ns = bpf_ktime_get_ns();
    hdr->pid = bpf_get_current_pid_tgid() >> 32;
    hdr->tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;
    hdr->framework_type = AI_FRAMEWORK_VLLM;
    hdr->event_type = event_type;
    hdr->event_flags = 0;
    hdr->reserved = 0;
}

static __always_inline __u64 make_request_key(__u64 high, __u64 low)
{
    return high ^ low;  /* Simple XOR for hash key */
}

/* ============================================================
 * Schedule Markers (v1.1.0 updated signatures)
 *
 * vllm_mark_schedule_start(running_requests, waiting_requests)
 * vllm_mark_schedule_end(batch_size, scheduled_tokens, prefill_tokens,
 *                        decode_tokens, preempted_requests)
 * ============================================================ */

SEC("uprobe/vllm_mark_schedule_start")
int uprobe_schedule_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx flight_ctx;
    /* Use thread ID to make key thread-local (prevents race conditions) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_SCHEDULE;

    /* v1.1.0: Parameters are running_requests, waiting_requests */
    __u32 running_requests = PT_REGS_PARM1(ctx);
    __u32 waiting_requests = PT_REGS_PARM2(ctx);

    /* Record start time for duration calculation */
    flight_ctx.start_ts = bpf_ktime_get_ns();
    flight_ctx.batch_size = running_requests;  /* Store for correlation */
    flight_ctx.scheduled_tokens = waiting_requests;
    
    int ret = bpf_map_update_elem(&vllm_batch_flight_map, &key, &flight_ctx, BPF_ANY);
    bpf_printk("schedule_start: tid=%llu key=%llx ret=%d start_ts=%llu\n", 
               tid, key, ret, flight_ctx.start_ts);

    /* Send event */
    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_SCHEDULE_START);

    /* Store in schedule_start specific fields */
    event->schedule_start.running_requests = running_requests;
    event->schedule_start.waiting_requests = waiting_requests;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_schedule_end")
int uprobe_schedule_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx *flight_ctx;
    /* Use thread ID to match schedule_start (thread-local key) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_SCHEDULE;

    /* v1.1.0: Parameters are batch_size, scheduled_tokens, prefill_tokens,
     *         decode_tokens, preempted_requests */
    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 scheduled_tokens = PT_REGS_PARM2(ctx);
    __u32 prefill_tokens = PT_REGS_PARM3(ctx);
    __u32 decode_tokens = PT_REGS_PARM4(ctx);
    __u32 preempted_requests = PT_REGS_PARM5(ctx);

    /* Validate preempted_requests - if suspiciously high, likely garbage from wrong register */
    if (preempted_requests > 10000) {
        bpf_printk("vllm: Invalid preempted_requests=%u (likely uninitialized), zeroing\\n", 
                   preempted_requests);
        preempted_requests = 0;
    }

    /* Get flight context for duration */
    flight_ctx = bpf_map_lookup_elem(&vllm_batch_flight_map, &key);

    bpf_printk("schedule_end: tid=%llu key=%llx found=%d\n", 
               tid, key, flight_ctx ? 1 : 0);

    event = get_scratch_event();
    if (!event) return 0;

    /* Zero out the entire event structure to ensure clean state */
    __builtin_memset(event, 0, sizeof(*event));

    init_event_header(&event->header, AI_EVENT_SCHEDULE_END);

    /* Calculate duration if we have start time */
    __u64 duration_ns = 0;
    if (flight_ctx) {
        duration_ns = bpf_ktime_get_ns() - flight_ctx->start_ts;
        bpf_printk("schedule_end: duration_ns=%llu\n", duration_ns);
    } else {
        bpf_printk("schedule_end: WARNING - no flight_ctx found!\n");
    }

    /* Store in schedule_end specific fields */
    event->schedule_end.batch_size = batch_size;
    event->schedule_end.scheduled_tokens = scheduled_tokens;
    event->schedule_end.prefill_tokens = prefill_tokens;
    event->schedule_end.decode_tokens = decode_tokens;
    event->schedule_end.preempted_requests = preempted_requests;
    event->schedule_end.duration_ns = duration_ns;
    
    bpf_printk("schedule_end: BEFORE ringbuf - duration_ns=%llu struct.duration_ns=%llu\n", 
               duration_ns, event->schedule_end.duration_ns);
    
    /* Debug: check what's at the memory address */
    __u64 *duration_ptr = &event->schedule_end.duration_ns;
    bpf_printk("schedule_end: duration_ptr address offset=%llu value=%llu\n",
               (__u64)duration_ptr - (__u64)event, *duration_ptr);

    submit_event(event);

    /* Clean up flight context */
    bpf_map_delete_elem(&vllm_batch_flight_map, &key);

    return 0;
}

/* ============================================================
 * Prefill Markers
 *
 * vllm_mark_prefill_start(request_id_high, request_id_low, num_tokens)
 * vllm_mark_prefill_end(request_id_high, request_id_low, num_tokens, duration_ns)
 * ============================================================ */

SEC("uprobe/vllm_mark_prefill_start")
int uprobe_prefill_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct request_flight_ctx flight_ctx;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 num_tokens = PT_REGS_PARM3(ctx);

    /* Track in-flight request */
    __u64 req_key = make_request_key(request_id_high, request_id_low);
    flight_ctx.start_ts = bpf_ktime_get_ns();
    flight_ctx.num_tokens = num_tokens;
    flight_ctx.phase = 0;  /* prefill */
    bpf_map_update_elem(&vllm_request_flight_map, &req_key, &flight_ctx, BPF_ANY);

    /* Send event */
    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_PREFILL_START);

    event->prefill_start.request_id_high = request_id_high;
    event->prefill_start.request_id_low = request_id_low;
    event->prefill_start.num_tokens = num_tokens;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_prefill_end")
int uprobe_prefill_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct request_flight_ctx *flight_ctx;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 num_tokens = PT_REGS_PARM3(ctx);
    __u64 reported_duration_ns = PT_REGS_PARM4(ctx);

    /* Get in-flight context for our own duration measurement */
    __u64 req_key = make_request_key(request_id_high, request_id_low);
    flight_ctx = bpf_map_lookup_elem(&vllm_request_flight_map, &req_key);

    __u64 measured_duration_ns = 0;
    if (flight_ctx) {
        measured_duration_ns = bpf_ktime_get_ns() - flight_ctx->start_ts;
    }

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_PREFILL_END);

    event->prefill_end.request_id_high = request_id_high;
    event->prefill_end.request_id_low = request_id_low;
    event->prefill_end.num_tokens = num_tokens;
    /* Use vLLM's reported duration if available, else our measurement */
    event->prefill_end.duration_ns = reported_duration_ns > 0
                                      ? reported_duration_ns
                                      : measured_duration_ns;

    submit_event(event);

    /* Clean up flight context */
    bpf_map_delete_elem(&vllm_request_flight_map, &req_key);

    return 0;
}

/* ============================================================
 * Decode Markers
 *
 * vllm_mark_decode_start(batch_size, iteration)
 * vllm_mark_decode_end(batch_size, tokens_generated, duration_ns)
 * ============================================================ */

SEC("uprobe/vllm_mark_decode_start")
int uprobe_decode_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx flight_ctx;
    /* Use thread ID to make key thread-local (prevents race conditions) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_DECODE;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 iteration = PT_REGS_PARM2(ctx);

    /* Record start time */
    flight_ctx.start_ts = bpf_ktime_get_ns();
    flight_ctx.batch_size = batch_size;
    flight_ctx.scheduled_tokens = iteration;  /* Store iteration number */
    bpf_map_update_elem(&vllm_batch_flight_map, &key, &flight_ctx, BPF_ANY);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_DECODE_START);

    event->decode_start.batch_size = batch_size;
    event->decode_start.iteration = iteration;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_decode_end")
int uprobe_decode_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx *flight_ctx;
    /* Use thread ID to match decode_start (thread-local key) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_DECODE;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 tokens_generated = PT_REGS_PARM2(ctx);
    __u64 reported_duration_ns = PT_REGS_PARM3(ctx);

    flight_ctx = bpf_map_lookup_elem(&vllm_batch_flight_map, &key);

    __u64 measured_duration_ns = 0;
    if (flight_ctx) {
        measured_duration_ns = bpf_ktime_get_ns() - flight_ctx->start_ts;
    }

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_DECODE_END);

    event->decode_end.batch_size = batch_size;
    event->decode_end.tokens_generated = tokens_generated;
    event->decode_end.duration_ns = reported_duration_ns > 0
                                     ? reported_duration_ns
                                     : measured_duration_ns;

    submit_event(event);

    bpf_map_delete_elem(&vllm_batch_flight_map, &key);

    return 0;
}

/* ============================================================
 * Forward Pass Markers
 *
 * vllm_mark_forward_start(batch_size, num_tokens)
 * vllm_mark_forward_end(batch_size, num_tokens, duration_ns)
 * ============================================================ */

SEC("uprobe/vllm_mark_forward_start")
int uprobe_forward_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx flight_ctx;
    /* Use thread ID to make key thread-local (prevents race conditions) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_FORWARD;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 num_tokens = PT_REGS_PARM2(ctx);

    flight_ctx.start_ts = bpf_ktime_get_ns();
    flight_ctx.batch_size = batch_size;
    flight_ctx.scheduled_tokens = num_tokens;
    bpf_map_update_elem(&vllm_batch_flight_map, &key, &flight_ctx, BPF_ANY);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_FORWARD_START);

    event->forward_start.batch_size = batch_size;
    event->forward_start.num_tokens = num_tokens;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_forward_end")
int uprobe_forward_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx *flight_ctx;
    /* Use thread ID to match forward_start (thread-local key) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_FORWARD;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 num_tokens = PT_REGS_PARM2(ctx);
    __u64 reported_duration_ns = PT_REGS_PARM3(ctx);

    flight_ctx = bpf_map_lookup_elem(&vllm_batch_flight_map, &key);

    __u64 measured_duration_ns = 0;
    if (flight_ctx) {
        measured_duration_ns = bpf_ktime_get_ns() - flight_ctx->start_ts;
    }

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_FORWARD_END);

    event->forward_end.batch_size = batch_size;
    event->forward_end.num_tokens = num_tokens;
    event->forward_end.duration_ns = reported_duration_ns > 0
                                      ? reported_duration_ns
                                      : measured_duration_ns;

    submit_event(event);

    bpf_map_delete_elem(&vllm_batch_flight_map, &key);

    return 0;
}

/* ============================================================
 * Sampling Markers
 *
 * vllm_mark_sample_start(batch_size)
 * vllm_mark_sample_end(batch_size, tokens_sampled, duration_ns)
 * ============================================================ */

SEC("uprobe/vllm_mark_sample_start")
int uprobe_sample_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx flight_ctx;
    /* Use thread ID to make key thread-local (prevents race conditions) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_SAMPLE;

    __u32 batch_size = PT_REGS_PARM1(ctx);

    flight_ctx.start_ts = bpf_ktime_get_ns();
    flight_ctx.batch_size = batch_size;
    flight_ctx.scheduled_tokens = 0;
    bpf_map_update_elem(&vllm_batch_flight_map, &key, &flight_ctx, BPF_ANY);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_SAMPLE_START);

    event->sample_start.batch_size = batch_size;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_sample_end")
int uprobe_sample_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;
    struct batch_flight_ctx *flight_ctx;
    /* Use thread ID to match sample_start (thread-local key) */
    __u64 tid = bpf_get_current_pid_tgid();
    __u64 key = (tid << 32) | BATCH_OP_SAMPLE;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 tokens_sampled = PT_REGS_PARM2(ctx);
    __u64 reported_duration_ns = PT_REGS_PARM3(ctx);

    flight_ctx = bpf_map_lookup_elem(&vllm_batch_flight_map, &key);

    __u64 measured_duration_ns = 0;
    if (flight_ctx) {
        measured_duration_ns = bpf_ktime_get_ns() - flight_ctx->start_ts;
    }

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_SAMPLE_END);

    event->sample_end.batch_size = batch_size;
    event->sample_end.tokens_sampled = tokens_sampled;
    event->sample_end.duration_ns = reported_duration_ns > 0
                                     ? reported_duration_ns
                                     : measured_duration_ns;

    submit_event(event);

    bpf_map_delete_elem(&vllm_batch_flight_map, &key);

    return 0;
}

/* ============================================================
 * Request Lifecycle Markers
 *
 * vllm_mark_request_arrive(request_id_high, request_id_low, prompt_tokens)
 * vllm_mark_request_complete(request_id_high, request_id_low, total_tokens, status)
 * vllm_mark_request_preempt(request_id_high, request_id_low)
 * ============================================================ */

SEC("uprobe/vllm_mark_request_arrive")
int uprobe_request_arrive(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 prompt_tokens = PT_REGS_PARM3(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_REQUEST_ARRIVE);

    event->request_arrive.request_id_high = request_id_high;
    event->request_arrive.request_id_low = request_id_low;
    event->request_arrive.prompt_tokens = prompt_tokens;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_request_complete")
int uprobe_request_complete(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 total_tokens = PT_REGS_PARM3(ctx);
    __u32 status = PT_REGS_PARM4(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_REQUEST_COMPLETE);

    event->request_complete.request_id_high = request_id_high;
    event->request_complete.request_id_low = request_id_low;
    event->request_complete.total_tokens = total_tokens;
    event->request_complete.status = status;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_request_preempt")
int uprobe_request_preempt(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_REQUEST_PREEMPT);

    event->request_preempt.request_id_high = request_id_high;
    event->request_preempt.request_id_low = request_id_low;

    submit_event(event);

    return 0;
}

/* ============================================================
 * KV Cache Markers
 *
 * vllm_mark_kv_cache_alloc(request_id_high, request_id_low, blocks_allocated, bytes)
 * vllm_mark_kv_cache_free(request_id_high, request_id_low, blocks_freed, bytes)
 * vllm_mark_kv_cache_hit(request_id_high, request_id_low, blocks_hit)
 * ============================================================ */

SEC("uprobe/vllm_mark_kv_cache_alloc")
int uprobe_kv_cache_alloc(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 blocks_allocated = PT_REGS_PARM3(ctx);
    __u64 bytes = PT_REGS_PARM4(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_KV_CACHE_ALLOC);

    event->kv_cache_alloc.request_id_high = request_id_high;
    event->kv_cache_alloc.request_id_low = request_id_low;
    event->kv_cache_alloc.blocks = blocks_allocated;
    event->kv_cache_alloc.bytes = bytes;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_kv_cache_free")
int uprobe_kv_cache_free(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 blocks_freed = PT_REGS_PARM3(ctx);
    __u64 bytes = PT_REGS_PARM4(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_KV_CACHE_FREE);

    event->kv_cache_free.request_id_high = request_id_high;
    event->kv_cache_free.request_id_low = request_id_low;
    event->kv_cache_free.blocks = blocks_freed;
    event->kv_cache_free.bytes = bytes;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_kv_cache_hit")
int uprobe_kv_cache_hit(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 request_id_high = PT_REGS_PARM1(ctx);
    __u64 request_id_low = PT_REGS_PARM2(ctx);
    __u32 blocks_hit = PT_REGS_PARM3(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_KV_CACHE_HIT);

    event->kv_cache_hit.request_id_high = request_id_high;
    event->kv_cache_hit.request_id_low = request_id_low;
    event->kv_cache_hit.blocks_hit = blocks_hit;

    submit_event(event);

    return 0;
}

/* ============================================================
 * Attention Markers
 *
 * vllm_mark_attention_start(batch_size, seq_len)
 * vllm_mark_attention_end(batch_size, seq_len, duration_ns)
 * ============================================================ */

SEC("uprobe/vllm_mark_attention_start")
int uprobe_attention_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 seq_len = PT_REGS_PARM2(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_ATTENTION_START);

    event->attention_start.batch_size = batch_size;
    event->attention_start.seq_len = seq_len;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_attention_end")
int uprobe_attention_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 seq_len = PT_REGS_PARM2(ctx);
    __u64 duration_ns = PT_REGS_PARM3(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_ATTENTION_END);

    event->attention_end.batch_size = batch_size;
    event->attention_end.seq_len = seq_len;
    event->attention_end.duration_ns = duration_ns;

    submit_event(event);

    return 0;
}

/* ============================================================
 * Speculative Decoding Markers
 *
 * vllm_mark_draft_start(batch_size, num_draft_tokens)
 * vllm_mark_draft_end(batch_size, accepted_tokens)
 * ============================================================ */

SEC("uprobe/vllm_mark_draft_start")
int uprobe_draft_start(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 num_draft_tokens = PT_REGS_PARM2(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_DRAFT_START);

    event->draft_start.batch_size = batch_size;
    event->draft_start.num_draft_tokens = num_draft_tokens;

    submit_event(event);

    return 0;
}

SEC("uprobe/vllm_mark_draft_end")
int uprobe_draft_end(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u32 batch_size = PT_REGS_PARM1(ctx);
    __u32 accepted_tokens = PT_REGS_PARM2(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_DRAFT_END);

    event->draft_end.batch_size = batch_size;
    event->draft_end.accepted_tokens = accepted_tokens;

    submit_event(event);

    return 0;
}

/* ============================================================
 * Hello World Marker (for verification)
 *
 * vllm_mark_hello(magic_number, sequence)
 * ============================================================ */

SEC("uprobe/vllm_mark_hello")
int uprobe_hello(struct pt_regs *ctx)
{
    struct ai_framework_event *event;

    __u64 magic_number = PT_REGS_PARM1(ctx);
    __u32 sequence = PT_REGS_PARM2(ctx);

    event = get_scratch_event();
    if (!event) return 0;

    init_event_header(&event->header, AI_EVENT_HELLO);

    event->hello.magic_number = magic_number;
    event->hello.sequence = sequence;

    submit_event(event);

    return 0;
}

char LICENSE[] SEC("license") = "GPL";
