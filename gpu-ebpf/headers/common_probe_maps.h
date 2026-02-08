/*
 * common_probe_maps.h: Tier 1 Common Probe BPF Map Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Shared BPF maps for common probe programs:
 * - Ring buffer for event streaming
 * - Per-CPU statistics for monitoring overhead
 * - PID filter for targeted tracing
 * - Correlation maps for request tracking
 */

#ifndef COMMON_PROBE_MAPS_H
#define COMMON_PROBE_MAPS_H

#include "common_probe_events.h"

#ifdef __BPF__
/* BPF program context - define maps with BTF */

/* ============================================================
 * Ring Buffer Configuration
 * ============================================================ */

/* Default ring buffer size: 8MB (configurable via userspace) */
#ifndef COMMON_PROBE_RINGBUF_SIZE
#define COMMON_PROBE_RINGBUF_SIZE (8 * 1024 * 1024)
#endif

/* Main event ring buffer shared by all common probe programs */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, COMMON_PROBE_RINGBUF_SIZE);
} common_probe_events SEC(".maps");

/* ============================================================
 * Statistics Maps
 * ============================================================ */

/* Per-CPU statistics for lock-free performance monitoring */
struct tier1_stats {
    __u64 events_total;          /* Total events generated */
    __u64 events_dropped;        /* Events dropped (ring buffer full) */
    __u64 events_filtered;       /* Events filtered by PID */
    __u64 bytes_submitted;       /* Total bytes submitted to ring buffer */
    __u64 probe_runtime_ns;      /* Total probe execution time */
    __u64 probe_calls;           /* Number of probe invocations */
    __u64 errors;                /* Error count */
    __u64 reserved[9];           /* Reserved for future use (128 bytes total) */
} __attribute__((packed));

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);      /* Single entry per CPU */
    __type(key, __u32);
    __type(value, struct tier1_stats);
} tier1_stats_map SEC(".maps");

/* ============================================================
 * PID Filter Map
 * ============================================================ */

/* Optional PID filter for targeted tracing
 * Empty map = trace all PIDs
 * Non-empty = trace only PIDs with value=1
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 1024);   /* Max 1024 PIDs to trace */
    __type(key, __u32);          /* PID */
    __type(value, __u8);         /* 1=trace, 0=ignore */
} common_probe_pid_filter SEC(".maps");

/* ============================================================
 * Correlation Maps (for request tracking)
 * ============================================================ */

/* Track network connection start times for latency calculation */
struct conn_info {
    __u64 start_ts_ns;           /* Connection start timestamp */
    __u64 last_activity_ns;      /* Last activity timestamp */
    __u32 bytes_sent;            /* Total bytes sent */
    __u32 bytes_recv;            /* Total bytes received */
    __u16 sport;                 /* Source port */
    __u16 dport;                 /* Dest port */
    __u32 correlation_id;        /* Application correlation ID */
};

/* Tier 1 connection tracking struct (must match definition in tier1_network.bpf.h) */
#ifndef _TIER1_CONN_INFO_DEFINED
#define _TIER1_CONN_INFO_DEFINED
struct tier1_conn_info {
    __u32 saddr;
    __u32 daddr;
    __u16 sport;
    __u16 dport;
    __u64 bytes_sent;
    __u64 bytes_recv;
    __u32 packets_sent;
    __u32 packets_recv;
    __u64 established_ts;
    __u32 last_rtt_us;
    __u32 avg_rtt_us;     /* Exponential moving average */
    __u32 min_rtt_us;     /* Minimum RTT observed */
    __u32 max_rtt_us;     /* Maximum RTT observed */
    __u32 retrans_count;
};
#endif /* _TIER1_CONN_INFO_DEFINED */

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);  /* Track up to 10K connections */
    __type(key, __u64);          /* sock pointer as key */
    __type(value, struct tier1_conn_info);  /* Use full 64-byte struct */
} tier1_conn_tracker SEC(".maps");

/* Track process wakeup timestamps for runqueue latency */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 65536);  /* Track up to 64K processes */
    __type(key, __u32);          /* PID */
    __type(value, __u64);        /* Wakeup timestamp (ns) */
} tier1_wakeup_ts_map SEC(".maps");

/* Track TCP send timestamps for request/response latency */
struct tcp_req_info {
    __u64 send_ts_ns;            /* Send timestamp */
    __u32 seq;                   /* Sequence number */
    __u32 correlation_id;        /* Application correlation ID */
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, __u64);          /* sock pointer + sequence as key */
    __type(value, struct tcp_req_info);
} tier1_tcp_req_tracker SEC(".maps");

/* Track previous CPU frequencies for throttle detection */
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 256);    /* Support up to 256 CPUs */
    __type(key, __u32);          /* CPU ID */
    __type(value, __u32);        /* Previous frequency (kHz) */
} tier1_prev_freq_map SEC(".maps");

/* ============================================================
 * Helper Functions (BPF-side)
 * ============================================================ */

/* Get statistics for current CPU */
static __always_inline struct tier1_stats *tier1_get_stats(void)
{
    __u32 key = 0;
    return bpf_map_lookup_elem(&tier1_stats_map, &key);
}

/* Check if PID should be traced */
static __always_inline bool tier1_should_trace_pid(__u32 pid)
{
    /* Check if filter is enabled by checking map size */
    __u8 *enabled = bpf_map_lookup_elem(&common_probe_pid_filter, &pid);
    
    /* If no filter configured (enabled == NULL), trace all */
    /* If filter exists, trace only if enabled[pid] == 1 */
    return enabled == NULL || *enabled != 0;
}

/* Submit event to ring buffer with statistics tracking */
static __always_inline int tier1_submit_event(void *event, __u32 size)
{
    struct tier1_stats *stats = tier1_get_stats();
    if (!stats) {
        return -1;
    }

    /* Try to reserve space in ring buffer */
    int ret = bpf_ringbuf_output(&common_probe_events, event, size, 0);
    
    if (ret == 0) {
        __sync_fetch_and_add(&stats->events_total, 1);
        __sync_fetch_and_add(&stats->bytes_submitted, size);
    } else {
        __sync_fetch_and_add(&stats->events_dropped, 1);
    }
    
    return ret;
}

/* Record probe execution time */
static __always_inline void tier1_record_probe_call(struct tier1_stats *stats, 
                                                      __u64 start_ns, 
                                                      __u64 end_ns)
{
    if (stats) {
        __sync_fetch_and_add(&stats->probe_calls, 1);
        __sync_fetch_and_add(&stats->probe_runtime_ns, end_ns - start_ns);
    }
}

/* Increment error counter */
static __always_inline void tier1_record_error(void)
{
    struct tier1_stats *stats = tier1_get_stats();
    if (stats) {
        __sync_fetch_and_add(&stats->errors, 1);
    }
}

/* Get or create connection info */
static __always_inline struct conn_info *tier1_get_conn_info(__u64 sock_ptr)
{
    struct conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &sock_ptr);
    if (!info) {
        /* Create new connection entry */
        struct conn_info new_info = {
            .start_ts_ns = bpf_ktime_get_ns(),
            .last_activity_ns = 0,
            .bytes_sent = 0,
            .bytes_recv = 0,
            .sport = 0,
            .dport = 0,
            .correlation_id = 0,
        };
        bpf_map_update_elem(&tier1_conn_tracker, &sock_ptr, &new_info, BPF_ANY);
        info = bpf_map_lookup_elem(&tier1_conn_tracker, &sock_ptr);
    }
    return info;
}

/* Update connection activity */
static __always_inline void tier1_update_conn_activity(__u64 sock_ptr, 
                                                        __u32 bytes_sent,
                                                        __u32 bytes_recv)
{
    struct conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &sock_ptr);
    if (info) {
        info->last_activity_ns = bpf_ktime_get_ns();
        if (bytes_sent > 0) {
            __sync_fetch_and_add(&info->bytes_sent, bytes_sent);
        }
        if (bytes_recv > 0) {
            __sync_fetch_and_add(&info->bytes_recv, bytes_recv);
        }
    }
}

/* Clean up connection info */
static __always_inline void tier1_cleanup_conn(__u64 sock_ptr)
{
    bpf_map_delete_elem(&tier1_conn_tracker, &sock_ptr);
}

/* ============================================================
 * Configuration Defines (tunable via compilation)
 * ============================================================ */

/* Maximum event rate per CPU (events/sec) before dropping */
#ifndef TIER1_MAX_EVENTS_PER_SEC
#define TIER1_MAX_EVENTS_PER_SEC 10000
#endif

/* Maximum probe runtime (nanoseconds) before safety trigger */
#ifndef TIER1_MAX_PROBE_RUNTIME_NS
#define TIER1_MAX_PROBE_RUNTIME_NS 50000  /* 50 microseconds */
#endif

/* Enable/disable specific probe categories at compile time */
#ifndef TIER1_ENABLE_NETWORK
#define TIER1_ENABLE_NETWORK 1
#endif

#ifndef TIER1_ENABLE_SCHED
#define TIER1_ENABLE_SCHED 1
#endif

#ifndef TIER1_ENABLE_MEMORY
#define TIER1_ENABLE_MEMORY 1
#endif

#ifndef TIER1_ENABLE_THERMAL
#define TIER1_ENABLE_THERMAL 1
#endif

#endif /* __BPF__ */

/* ============================================================
 * Userspace Map Access (for Go/C++ monitoring programs)
 * ============================================================ */

#ifndef __BPF__

/* Map names for userspace lookup */
#define TIER1_MAP_EVENTS        "common_probe_events"
#define TIER1_MAP_STATS         "tier1_stats_map"
#define TIER1_MAP_PID_FILTER    "common_probe_pid_filter"
#define TIER1_MAP_CONN_TRACKER  "tier1_conn_tracker"
#define TIER1_MAP_WAKEUP_TS     "tier1_wakeup_ts_map"
#define TIER1_MAP_TCP_REQ       "tier1_tcp_req_tracker"
#define TIER1_MAP_PREV_FREQ     "tier1_prev_freq_map"

/* Statistics structure size for validation */
#define TIER1_STATS_SIZE        128

#endif /* !__BPF__ */

#endif /* COMMON_PROBE_MAPS_H */
