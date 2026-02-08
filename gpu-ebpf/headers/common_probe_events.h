/*
 * common_probe_events.h: Tier 1 Common Probe Event Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Framework-agnostic system-level event structures for kernel-level observability.
 * Used for network, scheduler, memory, and thermal monitoring via kprobes/tracepoints.
 */

#ifndef COMMON_PROBE_EVENTS_H
#define COMMON_PROBE_EVENTS_H

#include "ai_framework_common.bpf.h"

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
#ifndef __u64
typedef uint64_t __u64;
typedef uint32_t __u32;
typedef uint16_t __u16;
typedef uint8_t  __u8;
typedef int64_t  __s64;
typedef int32_t  __s32;
#endif
#endif

/* ============================================================
 * Framework Type Extension for Common Probes
 * ============================================================ */

/* Extend AI_FRAMEWORK_* for system-level probes */
#define AI_FRAMEWORK_NETWORK_PROBE  10
#define AI_FRAMEWORK_SCHED_PROBE    11
#define AI_FRAMEWORK_MEMORY_PROBE   12
#define AI_FRAMEWORK_THERMAL_PROBE  13

/* ============================================================
 * Event Type Definitions (using ai_event_header.event_type)
 * ============================================================ */

enum common_probe_event_type {
    /* ========================================
     * Network Events (0x10-0x1F)
     * ======================================== */
    TIER1_NET_TCP_SENDMSG       = 0x10,  /* TCP send initiated */
    TIER1_NET_TCP_RECVMSG       = 0x11,  /* TCP receive completed */
    TIER1_NET_TCP_RETRANSMIT    = 0x12,  /* TCP retransmission detected */
    TIER1_NET_TCP_RTT_UPDATE    = 0x13,  /* RTT measurement from sockops */
    TIER1_NET_TCP_STATE_CHANGE  = 0x14,  /* TCP connection state change */
    TIER1_NET_TCP_TIMEOUT       = 0x15,  /* TCP timeout event */
    TIER1_NET_UDP_SENDMSG       = 0x16,  /* UDP send */
    TIER1_NET_UDP_RECVMSG       = 0x17,  /* UDP receive */
    TIER1_NET_CONN_ESTABLISHED  = 0x18,  /* Connection established */
    TIER1_NET_CONN_CLOSED       = 0x19,  /* Connection closed */

    /* ========================================
     * Scheduler Events (0x20-0x2F)
     * ======================================== */
    TIER1_SCHED_SWITCH          = 0x20,  /* Context switch */
    TIER1_SCHED_WAKEUP          = 0x21,  /* Process wakeup */
    TIER1_SCHED_WAKEUP_NEW      = 0x22,  /* New process wakeup */
    TIER1_SCHED_MIGRATE_TASK    = 0x23,  /* Task migrated to another CPU */
    TIER1_SCHED_PROCESS_WAIT    = 0x24,  /* Process waiting for resource */
    TIER1_SCHED_PROCESS_EXIT    = 0x25,  /* Process exit */

    /* ========================================
     * Memory Events (0x30-0x3F)
     * ======================================== */
    TIER1_MEM_OOM_KILL          = 0x30,  /* OOM killer invoked */
    TIER1_MEM_PAGE_FAULT_USER   = 0x31,  /* User-space page fault */
    TIER1_MEM_PAGE_FAULT_KERNEL = 0x32,  /* Kernel page fault */
    TIER1_MEM_ALLOC_FAILURE     = 0x33,  /* Memory allocation failed */
    TIER1_MEM_PRESSURE          = 0x34,  /* Memory pressure event */

    /* ========================================
     * Thermal/Power Events (0x40-0x4F)
     * ======================================== */
    TIER1_THERMAL_CPU_FREQ      = 0x40,  /* CPU frequency change */
    TIER1_THERMAL_ZONE_TRIP     = 0x41,  /* Thermal zone trip point */
    TIER1_THERMAL_CDEV_UPDATE   = 0x42,  /* Cooling device state change */
    TIER1_THERMAL_POWER_LIMIT   = 0x43,  /* Power limit throttle */
};

/* ============================================================
 * Common Event Header (32 bytes, cache-line friendly)
 * ============================================================ */

struct tier1_event_header {
    __u64 timestamp_ns;      /* bpf_ktime_get_ns() */
    __u32 pid;               /* Process ID */
    __u32 tid;               /* Thread ID */
    __u8  framework_type;    /* AI_FRAMEWORK_* (10-13 for common probes) */
    __u8  event_type;        /* common_probe_event_type */
    __u8  event_flags;       /* Event-specific flags */
    __u8  cpu_id;            /* CPU where event occurred */
    __u32 correlation_id;    /* For request correlation (optional) */
    __u64 context_data;      /* Context-specific data */
} __attribute__((packed));

/* Ensure header is 32 bytes */
#if defined(__GNUC__) || defined(__clang__)
_Static_assert(sizeof(struct tier1_event_header) == 32, 
               "tier1_event_header must be 32 bytes");
#endif

/* ============================================================
 * Network Event Structures
 * ============================================================ */

/* TCP RTT measurement event (64 bytes total) */
struct net_rtt_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 saddr;                    /* Source IP (IPv4) */
    __u32 daddr;                    /* Dest IP (IPv4) */
    __u16 sport;                    /* Source port */
    __u16 dport;                    /* Dest port */
    __u32 rtt_us;                   /* RTT in microseconds */
    __u32 rtt_var_us;               /* RTT variance/min RTT */
    __u32 cwnd;                     /* Congestion window */
    __u32 ssthresh;                 /* Slow start threshold */
    __u32 bytes_sent;               /* Total bytes sent */
    __u32 reserved;                 /* Padding */
} __attribute__((packed));

/* TCP send/receive event (64 bytes total) */
struct net_tcp_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 saddr;                    /* Source IP (IPv4) */
    __u32 daddr;                    /* Dest IP (IPv4) */
    __u16 sport;                    /* Source port */
    __u16 dport;                    /* Dest port */
    __u32 bytes;                    /* Bytes sent/received */
    __u32 seq;                      /* Sequence number */
    __u32 ack;                      /* Ack number */
    __u32 flags;                    /* TCP flags */
    __u64 latency_ns;               /* Operation latency */
} __attribute__((packed));

/* TCP retransmission event (56 bytes total) */
struct net_retrans_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 saddr;                    /* Source IP */
    __u32 daddr;                    /* Dest IP */
    __u16 sport;                    /* Source port */
    __u16 dport;                    /* Dest port */
    __u32 seq;                      /* Sequence number */
    __u32 retrans_count;            /* Retransmission count */
    __u32 rto_us;                   /* Retransmit timeout (us) */
    __u32 reserved;                 /* Padding */
} __attribute__((packed));

/* TCP state change event (48 bytes total) */
struct net_state_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 saddr;                    /* Source IP */
    __u32 daddr;                    /* Dest IP */
    __u16 sport;                    /* Source port */
    __u16 dport;                    /* Dest port */
    __u8  old_state;                /* Old TCP state */
    __u8  new_state;                /* New TCP state */
    __u16 reserved;                 /* Padding */
} __attribute__((packed));

/* Connection established event (48 bytes total) */
struct net_conn_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 saddr;                    /* Source IP */
    __u32 daddr;                    /* Dest IP */
    __u16 sport;                    /* Source port */
    __u16 dport;                    /* Dest port */
    __u32 pid;                      /* Process ID */
    __u8  state;                    /* Initial TCP state */
    __u8  reserved[3];              /* Padding */
} __attribute__((packed));

/* ============================================================
 * Scheduler Event Structures
 * ============================================================ */

/* Context switch event (64 bytes total) */
struct sched_switch_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 prev_pid;                 /* Previous PID */
    __u32 next_pid;                 /* Next PID */
    __u64 prev_state;               /* Previous task state */
    __u64 runqueue_latency_ns;      /* Time spent in runqueue */
    char  prev_comm[16];            /* Previous task name */
} __attribute__((packed));

/* Process wakeup event (48 bytes total) */
struct sched_wakeup_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 woken_pid;                /* PID being woken */
    __u32 waker_pid;                /* PID doing the wakeup */
    __u8  target_cpu;               /* Target CPU */
    __u8  prio;                     /* Task priority */
    __u16 reserved;                 /* Padding */
} __attribute__((packed));

/* Task migration event (48 bytes total) */
struct sched_migrate_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 migrated_pid;             /* PID being migrated */
    __u8  orig_cpu;                 /* Original CPU */
    __u8  dest_cpu;                 /* Destination CPU */
    __u16 reserved;                 /* Padding */
    char  comm[8];                  /* Task name (truncated) */
} __attribute__((packed));

/* ============================================================
 * Memory Event Structures
 * ============================================================ */

/* OOM kill event (80 bytes total) */
struct mem_oom_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 killed_pid;               /* PID of killed process */
    __u32 triggered_pid;            /* PID that triggered OOM */
    __u64 total_vm_kb;              /* Total VM of killed process */
    __u64 rss_kb;                   /* RSS of killed process */
    __s16 oom_score_adj;            /* OOM score adjustment */
    __u16 reserved;                 /* Padding */
    char  comm[16];                 /* Killed process name */
    __u64 pages_freed;              /* Pages freed by kill */
} __attribute__((packed));

/* Page fault event (48 bytes total) */
struct mem_pagefault_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u64 address;                  /* Fault address */
    __u32 error_code;               /* Fault error code */
    __u32 flags;                    /* Fault flags */
} __attribute__((packed));

/* Memory allocation failure event (64 bytes total) */
struct mem_alloc_fail_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u64 requested_bytes;          /* Requested allocation size */
    __u64 available_bytes;          /* Available memory */
    __u32 order;                    /* Allocation order */
    __u32 gfp_flags;                /* GFP flags */
    char  comm[16];                 /* Process name */
} __attribute__((packed));

/* ============================================================
 * Thermal/Power Event Structures
 * ============================================================ */

/* CPU frequency change event (48 bytes total) */
struct thermal_cpu_freq_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 cpu_id;                   /* CPU ID */
    __u32 old_freq_khz;             /* Old frequency (kHz) */
    __u32 new_freq_khz;             /* New frequency (kHz) */
    __u8  throttled;                /* 1 if throttled */
    __u8  reserved[3];              /* Padding */
} __attribute__((packed));

/* Thermal zone trip event (64 bytes total) */
struct thermal_zone_trip_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 zone_id;                  /* Thermal zone ID */
    __u32 trip_temp;                /* Trip point temperature (mC) */
    __u32 current_temp;             /* Current temperature (mC) */
    __u8  trip_type;                /* Trip type (active/passive/hot/critical) */
    __u8  reserved[3];              /* Padding */
    char  zone_name[16];            /* Zone name */
} __attribute__((packed));

/* Cooling device update event (48 bytes total) */
struct thermal_cdev_event {
    struct tier1_event_header hdr;  /* 32 bytes */
    __u32 cdev_id;                  /* Cooling device ID */
    __u32 old_state;                /* Old state */
    __u32 new_state;                /* New state */
    __u32 reserved;                 /* Padding */
} __attribute__((packed));

/* ============================================================
 * Event Flags Bitmasks
 * ============================================================ */

/* Network event flags (tier1_event_header.event_flags) */
#define NET_FLAG_IPV6           (1 << 0)  /* IPv6 address */
#define NET_FLAG_ERROR          (1 << 1)  /* Error occurred */
#define NET_FLAG_DROPPED        (1 << 2)  /* Packet dropped */
#define NET_FLAG_CONGESTION     (1 << 3)  /* Congestion detected */
#define NET_FLAG_CORRELATION    (1 << 4)  /* Has correlation ID */

/* Scheduler event flags */
#define SCHED_FLAG_VOLUNTARY    (1 << 0)  /* Voluntary context switch */
#define SCHED_FLAG_PREEMPTED    (1 << 1)  /* Preempted */
#define SCHED_FLAG_INTERRUPTIBLE (1 << 2) /* Interruptible sleep */

/* Memory event flags */
#define MEM_FLAG_KERNEL         (1 << 0)  /* Kernel allocation */
#define MEM_FLAG_DMA            (1 << 1)  /* DMA allocation */
#define MEM_FLAG_ATOMIC         (1 << 2)  /* Atomic allocation */

/* Thermal event flags */
#define THERMAL_FLAG_THROTTLED  (1 << 0)  /* Throttling active */
#define THERMAL_FLAG_CRITICAL   (1 << 1)  /* Critical temperature */

/* ============================================================
 * TCP State Definitions (for net_state_event)
 * ============================================================ */

#ifndef TCP_ESTABLISHED
#define TCP_ESTABLISHED  1
#define TCP_SYN_SENT     2
#define TCP_SYN_RECV     3
#define TCP_FIN_WAIT1    4
#define TCP_FIN_WAIT2    5
#define TCP_TIME_WAIT    6
#define TCP_CLOSE        7
#define TCP_CLOSE_WAIT   8
#define TCP_LAST_ACK     9
#define TCP_LISTEN       10
#define TCP_CLOSING      11
#endif

/* ============================================================
 * Helper Macros
 * ============================================================ */

/* Initialize common header */
#define TIER1_INIT_HEADER(hdr, fw_type, ev_type) \
    do { \
        (hdr)->timestamp_ns = bpf_ktime_get_ns(); \
        __u64 pid_tgid = bpf_get_current_pid_tgid(); \
        (hdr)->pid = pid_tgid >> 32; \
        (hdr)->tid = (__u32)pid_tgid; \
        (hdr)->framework_type = (fw_type); \
        (hdr)->event_type = (ev_type); \
        (hdr)->event_flags = 0; \
        (hdr)->cpu_id = bpf_get_smp_processor_id(); \
        (hdr)->correlation_id = 0; \
        (hdr)->context_data = 0; \
    } while (0)

/* Check if event is network probe */
#define IS_NETWORK_EVENT(evt_type) \
    ((evt_type) >= TIER1_NET_TCP_SENDMSG && (evt_type) <= TIER1_NET_CONN_CLOSED)

/* Check if event is scheduler probe */
#define IS_SCHED_EVENT(evt_type) \
    ((evt_type) >= TIER1_SCHED_SWITCH && (evt_type) <= TIER1_SCHED_PROCESS_EXIT)

/* Check if event is memory probe */
#define IS_MEMORY_EVENT(evt_type) \
    ((evt_type) >= TIER1_MEM_OOM_KILL && (evt_type) <= TIER1_MEM_PRESSURE)

/* Check if event is thermal probe */
#define IS_THERMAL_EVENT(evt_type) \
    ((evt_type) >= TIER1_THERMAL_CPU_FREQ && (evt_type) <= TIER1_THERMAL_POWER_LIMIT)

#endif /* COMMON_PROBE_EVENTS_H */
