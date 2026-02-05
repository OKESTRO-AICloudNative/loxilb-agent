/*
 * marker_common.c: Common Infrastructure Implementation
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Shared utility functions for all AI framework marker libraries.
 */

#include "marker_common.h"

#include <time.h>
#include <unistd.h>
#include <sys/syscall.h>
#include <string.h>

/*
 * Thread-local distributed context
 * Each thread can have its own context for multi-threaded workers
 */
static __thread ai_framework_ctx_t g_common_ctx = {0};
static __thread int g_common_initialized = 0;

/*
 * Default implementation of init
 * Framework-specific libraries should override this
 */
void __attribute__((weak))
ai_framework_markers_init(const ai_framework_ctx_t* ctx)
{
    if (ctx != NULL) {
        memcpy(&g_common_ctx, ctx, sizeof(g_common_ctx));
    } else {
        memset(&g_common_ctx, 0, sizeof(g_common_ctx));
    }
    g_common_initialized = 1;
}

/*
 * Get current timestamp in nanoseconds
 */
uint64_t ai_marker_get_timestamp_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

/*
 * Get current thread ID
 */
uint32_t ai_marker_get_thread_id(void)
{
#ifdef SYS_gettid
    return (uint32_t)syscall(SYS_gettid);
#else
    return (uint32_t)getpid();
#endif
}

/*
 * Get current process ID
 */
uint32_t ai_marker_get_process_id(void)
{
    return (uint32_t)getpid();
}
