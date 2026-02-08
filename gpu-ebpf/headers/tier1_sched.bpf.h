/*
 * tier1_sched.bpf.h: Scheduler Probe Helpers and Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Helper functions for scheduler tracepoint monitoring.
 * Provides utilities for context switch tracking, runqueue latency, and CPU utilization.
 */

#ifndef TIER1_SCHED_BPF_H
#define TIER1_SCHED_BPF_H

#include "common_probe_events.h"
#include "common_probe_maps.h"

#ifdef __BPF__

/* ============================================================
 * Task State Definitions (from Linux kernel)
 * ============================================================ */

#ifndef TASK_RUNNING
#define TASK_RUNNING            0x0000
#define TASK_INTERRUPTIBLE      0x0001
#define TASK_UNINTERRUPTIBLE    0x0002
#define __TASK_STOPPED          0x0004
#define __TASK_TRACED           0x0008
#define EXIT_DEAD               0x0010
#define EXIT_ZOMBIE             0x0020
#define TASK_DEAD               0x0040
#define TASK_WAKEKILL           0x0100
#define TASK_WAKING             0x0200
#define TASK_PARKED             0x0400
#define TASK_NOLOAD             0x0800
#endif

/* ============================================================
 * Scheduler Helper Functions
 * ============================================================ */

/* Get wakeup timestamp for a PID */
static __always_inline __u64 sched_get_wakeup_ts(__u32 pid)
{
    __u64 *ts = bpf_map_lookup_elem(&tier1_wakeup_ts_map, &pid);
    return ts ? *ts : 0;
}

/* Record wakeup timestamp */
static __always_inline void sched_record_wakeup(__u32 pid, __u64 timestamp_ns)
{
    bpf_map_update_elem(&tier1_wakeup_ts_map, &pid, &timestamp_ns, BPF_ANY);
}

/* Clear wakeup timestamp (after process runs) */
static __always_inline void sched_clear_wakeup(__u32 pid)
{
    bpf_map_delete_elem(&tier1_wakeup_ts_map, &pid);
}

/* Calculate runqueue latency */
static __always_inline __u64 sched_calc_runqueue_latency(__u32 pid, __u64 current_ts)
{
    __u64 wakeup_ts = sched_get_wakeup_ts(pid);
    if (wakeup_ts == 0 || wakeup_ts > current_ts) {
        return 0;
    }
    return current_ts - wakeup_ts;
}

/* Check if task state indicates sleep */
static __always_inline bool sched_is_sleeping(__u64 state)
{
    return (state & (TASK_INTERRUPTIBLE | TASK_UNINTERRUPTIBLE)) != 0;
}

/* Check if context switch was voluntary */
static __always_inline bool sched_is_voluntary_switch(__u64 prev_state)
{
    /* Voluntary if task was not running (sleeping or blocked) */
    return prev_state != TASK_RUNNING;
}

/* Check if task is high priority (lower nice value = higher priority) */
static __always_inline bool sched_is_high_priority(__u8 prio)
{
    /* Priority range: 0-139
     * 0-99: Real-time (highest)
     * 100-139: Normal (SCHED_NORMAL)
     * Lower number = higher priority
     */
    return prio < 100;  /* Real-time priority */
}

/* ============================================================
 * Process Information Helpers
 * ============================================================ */

/* Get current task's command name */
static __always_inline void sched_get_task_comm(char *comm, size_t size)
{
    bpf_get_current_comm(comm, size);
}

/* Get PID of current task */
static __always_inline __u32 sched_get_current_pid(void)
{
    return bpf_get_current_pid_tgid() >> 32;
}

/* Get TID of current task */
static __always_inline __u32 sched_get_current_tid(void)
{
    return (__u32)bpf_get_current_pid_tgid();
}

/* ============================================================
 * Context Switch Event Helpers
 * ============================================================ */

/* Initialize scheduler switch event */
static __always_inline void sched_init_switch_event(struct sched_switch_event *evt,
                                                      __u32 prev_pid,
                                                      __u32 next_pid,
                                                      __u64 prev_state)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_SCHED_PROBE, TIER1_SCHED_SWITCH);
    
    /* Fill switch-specific fields */
    evt->prev_pid = prev_pid;
    evt->next_pid = next_pid;
    evt->prev_state = prev_state;
    
    /* Calculate runqueue latency for next process */
    __u64 current_ts = evt->hdr.timestamp_ns;
    evt->runqueue_latency_ns = sched_calc_runqueue_latency(next_pid, current_ts);
    
    /* Initialize comm field */
    __builtin_memset(evt->prev_comm, 0, sizeof(evt->prev_comm));
    
    /* Set event flags based on switch type */
    if (sched_is_voluntary_switch(prev_state)) {
        evt->hdr.event_flags |= SCHED_FLAG_VOLUNTARY;
    } else {
        evt->hdr.event_flags |= SCHED_FLAG_PREEMPTED;
    }
    
    if (prev_state & TASK_INTERRUPTIBLE) {
        evt->hdr.event_flags |= SCHED_FLAG_INTERRUPTIBLE;
    }
}

/* Initialize wakeup event */
static __always_inline void sched_init_wakeup_event(struct sched_wakeup_event *evt,
                                                      __u32 woken_pid,
                                                      __u32 waker_pid,
                                                      __u8 target_cpu,
                                                      __u8 prio)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_SCHED_PROBE, TIER1_SCHED_WAKEUP);
    
    /* Fill wakeup-specific fields */
    evt->woken_pid = woken_pid;
    evt->waker_pid = waker_pid;
    evt->target_cpu = target_cpu;
    evt->prio = prio;
    evt->reserved = 0;
}

/* Initialize migration event */
static __always_inline void sched_init_migrate_event(struct sched_migrate_event *evt,
                                                       __u32 migrated_pid,
                                                       __u8 orig_cpu,
                                                       __u8 dest_cpu)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_SCHED_PROBE, TIER1_SCHED_MIGRATE_TASK);
    
    /* Fill migration-specific fields */
    evt->migrated_pid = migrated_pid;
    evt->orig_cpu = orig_cpu;
    evt->dest_cpu = dest_cpu;
    evt->reserved = 0;
    
    /* Initialize comm field */
    __builtin_memset(evt->comm, 0, sizeof(evt->comm));
}

/* ============================================================
 * Filtering Helpers
 * ============================================================ */

/* Check if process should be traced based on scheduling criteria */
static __always_inline bool sched_should_trace_process(__u32 pid)
{
    /* Skip kernel threads (PID 0) */
    if (pid == 0) {
        return false;
    }
    
    /* Skip idle processes (usually PIDs 0-9) */
    if (pid < 10) {
        return false;
    }
    
    /* Use common PID filter */
    return tier1_should_trace_pid(pid);
}

/* Check if we should trace this context switch (reduce noise) */
static __always_inline bool sched_should_trace_switch(__u32 prev_pid,
                                                        __u32 next_pid,
                                                        __u64 prev_state)
{
    /* Don't trace if both processes are idle/kernel */
    if (!sched_should_trace_process(prev_pid) && 
        !sched_should_trace_process(next_pid)) {
        return false;
    }
    
    return true;
}

/* Check if we should trace this wakeup event */
static __always_inline bool sched_should_trace_wakeup(__u32 woken_pid)
{
    return sched_should_trace_process(woken_pid);
}

/* ============================================================
 * CPU Affinity and Load Helpers
 * ============================================================ */

/* Get current CPU ID */
static __always_inline __u8 sched_get_current_cpu(void)
{
    return bpf_get_smp_processor_id();
}

/* Check if CPU migration occurred */
static __always_inline bool sched_is_migration(__u8 prev_cpu, __u8 current_cpu)
{
    return prev_cpu != current_cpu;
}

/* ============================================================
 * Latency Thresholds
 * ============================================================ */

/* Runqueue latency threshold for reporting (nanoseconds) */
#define SCHED_RUNQUEUE_LATENCY_THRESHOLD_NS (10 * 1000 * 1000)  /* 10ms */

/* Check if runqueue latency is significant */
static __always_inline bool sched_is_significant_latency(__u64 latency_ns)
{
    return latency_ns > SCHED_RUNQUEUE_LATENCY_THRESHOLD_NS;
}

/* ============================================================
 * Task State String Helpers (for debugging)
 * ============================================================ */

/* Get human-readable task state (userspace only) */
#ifndef __BPF__
static inline const char *sched_state_to_string(__u64 state)
{
    switch (state) {
        case TASK_RUNNING:          return "RUNNING";
        case TASK_INTERRUPTIBLE:    return "INTERRUPTIBLE";
        case TASK_UNINTERRUPTIBLE:  return "UNINTERRUPTIBLE";
        case __TASK_STOPPED:        return "STOPPED";
        case __TASK_TRACED:         return "TRACED";
        case EXIT_DEAD:             return "EXIT_DEAD";
        case EXIT_ZOMBIE:           return "ZOMBIE";
        case TASK_DEAD:             return "DEAD";
        case TASK_WAKING:           return "WAKING";
        case TASK_PARKED:           return "PARKED";
        default:                    return "UNKNOWN";
    }
}
#endif

/* ============================================================
 * Statistics and Aggregation Helpers
 * ============================================================ */

/* Record scheduler event in statistics */
static __always_inline void sched_record_event(__u8 event_type)
{
    struct tier1_stats *stats = tier1_get_stats();
    if (stats) {
        __sync_fetch_and_add(&stats->events_total, 1);
    }
}

/* Record high latency event */
static __always_inline void sched_record_high_latency(__u32 pid, __u64 latency_ns)
{
    /* Could maintain per-PID latency histograms here if needed */
    /* For now, just rely on events being sent to userspace */
}

/* ============================================================
 * Sampling Configuration
 * ============================================================ */

/* Sample rate for context switches (1 in N) */
#define SCHED_SWITCH_SAMPLE_RATE 10

/* Check if this context switch should be sampled */
static __always_inline bool sched_should_sample_switch(__u32 next_pid)
{
    /* Sample based on PID to maintain consistency per-process */
    return (next_pid % SCHED_SWITCH_SAMPLE_RATE) == 0;
}

/* Always sample wakeups (less frequent than switches) */
static __always_inline bool sched_should_sample_wakeup(__u32 woken_pid)
{
    return true;
}

/* ============================================================
 * Context Correlation Helpers
 * ============================================================ */

/* Generate correlation ID based on task context */
static __always_inline __u32 sched_generate_correlation_id(__u32 pid, __u64 timestamp_ns)
{
    /* Simple hash combining PID and timestamp */
    return (__u32)((pid * 31) + (timestamp_ns & 0xFFFFFFFF));
}

#endif /* __BPF__ */

/* ============================================================
 * Constants for Userspace
 * ============================================================ */

/* Maximum runqueue latency to report (seconds) */
#define SCHED_MAX_RUNQUEUE_LATENCY_SEC 60

/* Expected context switches per second (varies by workload) */
#define SCHED_EXPECTED_SWITCHES_PER_SEC 10000

/* High priority threshold */
#define SCHED_HIGH_PRIORITY_THRESHOLD 100

#endif /* TIER1_SCHED_BPF_H */
