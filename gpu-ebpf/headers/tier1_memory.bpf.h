/*
 * tier1_memory.bpf.h: Memory Probe Helpers and Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Helper functions for memory tracepoint monitoring.
 * Provides utilities for OOM detection, page fault tracking, and memory pressure events.
 */

#ifndef TIER1_MEMORY_BPF_H
#define TIER1_MEMORY_BPF_H

#include "common_probe_events.h"
#include "common_probe_maps.h"

#ifdef __BPF__

/* ============================================================
 * Memory Constants and Thresholds
 * ============================================================ */

/* Page size (typically 4KB) */
#ifndef PAGE_SIZE
#define PAGE_SIZE 4096
#endif

/* Memory pressure thresholds */
#define MEM_LOW_THRESHOLD_KB    (512 * 1024)   /* 512 MB */
#define MEM_CRITICAL_THRESHOLD_KB (128 * 1024) /* 128 MB */

/* Page fault error codes (from Linux kernel) */
#define PF_PROT     (1 << 0)  /* Protection fault */
#define PF_WRITE    (1 << 1)  /* Write access */
#define PF_USER     (1 << 2)  /* User-space access */
#define PF_INSTR    (1 << 4)  /* Instruction fetch */

/* GFP (Get Free Pages) flags - common ones */
#ifndef __GFP_NOWARN
#define __GFP_NOWARN    0x200
#define __GFP_RETRY_MAYFAIL 0x1000
#define __GFP_NORETRY   0x2000
#define __GFP_ATOMIC    0x80000
#define __GFP_KERNEL    0x0d0
#define __GFP_USER      0x0c0
#endif

/* ============================================================
 * OOM Event Helpers
 * ============================================================ */

/* Initialize OOM kill event */
static __always_inline void mem_init_oom_event(struct mem_oom_event *evt,
                                                __u32 killed_pid,
                                                __u32 triggered_pid,
                                                const char *comm)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_MEMORY_PROBE, TIER1_MEM_OOM_KILL);
    
    /* Fill OOM-specific fields */
    evt->killed_pid = killed_pid;
    evt->triggered_pid = triggered_pid;
    evt->total_vm_kb = 0;
    evt->rss_kb = 0;
    evt->oom_score_adj = 0;
    evt->reserved = 0;
    evt->pages_freed = 0;
    
    /* Copy process name */
    if (comm) {
        bpf_probe_read_kernel_str(evt->comm, sizeof(evt->comm), comm);
    } else {
        __builtin_memset(evt->comm, 0, sizeof(evt->comm));
    }
}

/* Calculate memory usage in KB from pages */
static __always_inline __u64 mem_pages_to_kb(__u64 pages)
{
    return (pages * PAGE_SIZE) / 1024;
}

/* Calculate memory usage in MB from KB */
static __always_inline __u64 mem_kb_to_mb(__u64 kb)
{
    return kb / 1024;
}

/* ============================================================
 * Page Fault Event Helpers
 * ============================================================ */

/* Initialize page fault event */
static __always_inline void mem_init_pagefault_event(struct mem_pagefault_event *evt,
                                                       __u64 address,
                                                       __u32 error_code)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_MEMORY_PROBE, TIER1_MEM_PAGE_FAULT_USER);
    
    /* Fill page fault-specific fields */
    evt->address = address;
    evt->error_code = error_code;
    evt->flags = 0;
    
    /* Decode error code into flags */
    if (error_code & PF_WRITE) {
        evt->flags |= PF_WRITE;
    }
    if (error_code & PF_USER) {
        evt->flags |= PF_USER;
    }
    if (error_code & PF_INSTR) {
        evt->flags |= PF_INSTR;
    }
}

/* Check if page fault is a write fault */
static __always_inline bool mem_is_write_fault(__u32 error_code)
{
    return (error_code & PF_WRITE) != 0;
}

/* Check if page fault is from user-space */
static __always_inline bool mem_is_user_fault(__u32 error_code)
{
    return (error_code & PF_USER) != 0;
}

/* Check if page fault is an instruction fetch */
static __always_inline bool mem_is_instruction_fault(__u32 error_code)
{
    return (error_code & PF_INSTR) != 0;
}

/* ============================================================
 * Memory Allocation Failure Event Helpers
 * ============================================================ */

/* Initialize allocation failure event */
static __always_inline void mem_init_alloc_fail_event(struct mem_alloc_fail_event *evt,
                                                        __u64 requested_bytes,
                                                        __u32 order,
                                                        __u32 gfp_flags)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_MEMORY_PROBE, TIER1_MEM_ALLOC_FAILURE);
    
    /* Fill allocation failure fields */
    evt->requested_bytes = requested_bytes;
    evt->available_bytes = 0;  /* Would need to read from meminfo */
    evt->order = order;
    evt->gfp_flags = gfp_flags;
    
    /* Get process name */
    bpf_get_current_comm(evt->comm, sizeof(evt->comm));
    
    /* Set flags based on allocation type */
    if (gfp_flags & __GFP_KERNEL) {
        evt->hdr.event_flags |= MEM_FLAG_KERNEL;
    }
    if (gfp_flags & __GFP_ATOMIC) {
        evt->hdr.event_flags |= MEM_FLAG_ATOMIC;
    }
}

/* Calculate size from allocation order */
static __always_inline __u64 mem_order_to_bytes(__u32 order)
{
    /* order 0 = 1 page (4KB)
     * order 1 = 2 pages (8KB)
     * order N = 2^N pages
     */
    return PAGE_SIZE << order;
}

/* Check if allocation is atomic */
static __always_inline bool mem_is_atomic_alloc(__u32 gfp_flags)
{
    return (gfp_flags & __GFP_ATOMIC) != 0;
}

/* Check if allocation is from kernel context */
static __always_inline bool mem_is_kernel_alloc(__u32 gfp_flags)
{
    return (gfp_flags & __GFP_KERNEL) != 0;
}

/* ============================================================
 * Memory Pressure Detection
 * ============================================================ */

/* Check if system is under memory pressure (simplified) */
static __always_inline bool mem_is_under_pressure(__u64 available_kb)
{
    return available_kb < MEM_LOW_THRESHOLD_KB;
}

/* Check if system is in critical memory state */
static __always_inline bool mem_is_critical(__u64 available_kb)
{
    return available_kb < MEM_CRITICAL_THRESHOLD_KB;
}

/* ============================================================
 * OOM Score Helpers
 * ============================================================ */

/* Get OOM score adjustment value meaning */
static __always_inline const char *mem_oom_score_description(__s16 oom_score_adj)
{
    if (oom_score_adj == -1000) {
        return "OOM_DISABLE";  /* Never kill */
    } else if (oom_score_adj < 0) {
        return "LOWER_PRIORITY";  /* Less likely to be killed */
    } else if (oom_score_adj > 0) {
        return "HIGHER_PRIORITY";  /* More likely to be killed */
    } else {
        return "DEFAULT";
    }
}

/* Check if process is OOM-immune */
static __always_inline bool mem_is_oom_immune(__s16 oom_score_adj)
{
    return oom_score_adj == -1000;
}

/* ============================================================
 * Process Memory Information
 * ============================================================ */

/* Get current process PID */
static __always_inline __u32 mem_get_current_pid(void)
{
    return bpf_get_current_pid_tgid() >> 32;
}

/* Get current process name */
static __always_inline void mem_get_current_comm(char *comm, size_t size)
{
    bpf_get_current_comm(comm, size);
}

/* ============================================================
 * Filtering Helpers
 * ============================================================ */

/* Check if process should be traced for memory events */
static __always_inline bool mem_should_trace_process(__u32 pid)
{
    /* Skip kernel threads */
    if (pid == 0) {
        return false;
    }
    
    /* Use common PID filter */
    return tier1_should_trace_pid(pid);
}

/* Check if page fault should be traced */
static __always_inline bool mem_should_trace_pagefault(__u64 address, __u32 error_code)
{
    /* Skip kernel-space page faults (addresses >= kernel space start) */
    /* On x86_64, kernel space typically starts at 0xffff800000000000 */
    /* For simplicity, trace only user-space faults */
    return mem_is_user_fault(error_code);
}

/* Check if allocation failure should be reported */
static __always_inline bool mem_should_report_alloc_fail(__u32 gfp_flags)
{
    /* Don't report failures with __GFP_NOWARN */
    if (gfp_flags & __GFP_NOWARN) {
        return false;
    }
    
    /* Report all other failures */
    return true;
}

/* ============================================================
 * Memory Statistics Helpers
 * ============================================================ */

/* Record memory event in statistics */
static __always_inline void mem_record_event(__u8 event_type)
{
    struct tier1_stats *stats = tier1_get_stats();
    if (stats) {
        __sync_fetch_and_add(&stats->events_total, 1);
    }
}

/* Record OOM kill event */
static __always_inline void mem_record_oom_kill(__u32 killed_pid, __u64 pages_freed)
{
    /* OOM kills are critical - always record */
    mem_record_event(TIER1_MEM_OOM_KILL);
}

/* ============================================================
 * Address Space Helpers
 * ============================================================ */

/* Check if address is in user-space */
static __always_inline bool mem_is_userspace_addr(__u64 address)
{
    /* User-space addresses are typically < 0x00007fffffffffff on x86_64 */
    /* This is a simplified check */
    return address < 0x0000800000000000ULL;
}

/* Check if address is in kernel-space */
static __always_inline bool mem_is_kernelspace_addr(__u64 address)
{
    return !mem_is_userspace_addr(address);
}

/* Check if address is likely a stack address (heuristic) */
static __always_inline bool mem_is_likely_stack(__u64 address)
{
    /* Stack typically in high user-space addresses */
    return address > 0x00007fff00000000ULL && address < 0x0000800000000000ULL;
}

/* Check if address is likely a heap address (heuristic) */
static __always_inline bool mem_is_likely_heap(__u64 address)
{
    /* Heap typically in middle user-space addresses */
    return address > 0x0000000000400000ULL && address < 0x00007f0000000000ULL;
}

/* ============================================================
 * Sampling Configuration
 * ============================================================ */

/* Sample rate for page faults (high frequency events) */
#define MEM_PAGEFAULT_SAMPLE_RATE 1000

/* Check if page fault should be sampled */
static __always_inline bool mem_should_sample_pagefault(__u32 pid)
{
    /* Sample based on PID to maintain consistency per-process */
    return (pid % MEM_PAGEFAULT_SAMPLE_RATE) == 0;
}

/* Always report OOM kills (critical events) */
static __always_inline bool mem_should_sample_oom_kill(void)
{
    return true;
}

/* Always report allocation failures (important for debugging) */
static __always_inline bool mem_should_sample_alloc_fail(void)
{
    return true;
}

/* ============================================================
 * Event Correlation
 * ============================================================ */

/* Generate correlation ID for memory event */
static __always_inline __u32 mem_generate_correlation_id(__u32 pid, __u64 address)
{
    /* Simple hash combining PID and address */
    return (__u32)((pid * 31) + (address & 0xFFFFFFFF));
}

#endif /* __BPF__ */

/* ============================================================
 * Constants for Userspace
 * ============================================================ */

/* OOM score adjustment range */
#define MEM_OOM_SCORE_MIN -1000
#define MEM_OOM_SCORE_MAX 1000

/* Memory threshold descriptions */
#define MEM_THRESHOLD_LOW_MB    512
#define MEM_THRESHOLD_CRITICAL_MB 128

/* Expected page fault rate (varies by workload) */
#define MEM_EXPECTED_PAGEFAULTS_PER_SEC 10000

/* Memory event categories for alerting */
typedef enum {
    MEM_EVENT_CATEGORY_INFO,      /* Informational */
    MEM_EVENT_CATEGORY_WARNING,   /* Warning - memory pressure */
    MEM_EVENT_CATEGORY_CRITICAL,  /* Critical - OOM or severe issues */
} mem_event_category_t;

#endif /* TIER1_MEMORY_BPF_H */
