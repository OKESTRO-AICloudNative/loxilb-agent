/*
 * vllm_hello_event.h: Hello World Event for vLLM Marker Verification
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Minimal header for hello world end-to-end verification.
 * This tests the pipeline: Python → C library → eBPF uprobe → Go agent
 */

#ifndef __VLLM_HELLO_EVENT_H
#define __VLLM_HELLO_EVENT_H

/*
 * Type definitions for different compilation contexts
 */
#if defined(__BPF__) || defined(__bpf__)
/* BPF context: vmlinux.h provides types */
#elif defined(__KERNEL__)
#include <linux/types.h>
#else
/* Userspace context (Go CGO, C userspace) */
#include <stdint.h>
typedef uint64_t u64;
typedef uint32_t u32;
typedef uint16_t u16;
typedef uint8_t  u8;
#endif

/* Ring buffer size for hello events (256KB - small for testing) */
#define VLLM_HELLO_RINGBUF_SIZE (256 * 1024)

/* Magic number for verification */
#define VLLM_HELLO_MAGIC 0xDEADBEEF

/* Event type identifier */
#define VLLM_EVENT_TYPE_HELLO 900

/*
 * Hello World Event Structure
 *
 * Minimal event for end-to-end pipeline verification.
 * Size: 32 bytes (cache-line aligned subdivision)
 *
 * Fields:
 *   timestamp_ns: Kernel monotonic timestamp (nanoseconds)
 *   event_type:   Always VLLM_EVENT_TYPE_HELLO (900)
 *   pid:          Process ID of the vLLM process
 *   tid:          Thread ID
 *   reserved:     Reserved for alignment
 *   magic:        Magic number passed from Python (0xDEADBEEF)
 *   sequence:     Sequence number for ordering verification
 *   padding:      Padding to 32 bytes
 */
struct vllm_hello_event {
    u64 timestamp_ns;     /* Kernel monotonic timestamp */
    u32 event_type;       /* VLLM_EVENT_TYPE_HELLO */
    u32 pid;              /* Process ID */
    u32 tid;              /* Thread ID */
    u32 reserved;         /* Reserved for alignment */
    u64 magic;            /* Magic number (0xDEADBEEF) */
    u32 sequence;         /* Sequence number */
    u32 padding;          /* Padding to 32 bytes */
} __attribute__((packed));

/* Static assertion for size verification (C11+) */
#if !defined(__BPF__) && !defined(__bpf__)
_Static_assert(sizeof(struct vllm_hello_event) == 32,
               "vllm_hello_event must be 32 bytes");
#endif

#endif /* __VLLM_HELLO_EVENT_H */
