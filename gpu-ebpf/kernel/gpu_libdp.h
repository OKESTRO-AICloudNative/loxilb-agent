/*
 * gpu_libdp.h: GPU Monitor DP library header for Go CGO integration
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 */
#ifndef __GPU_LIBDP_H__
#define __GPU_LIBDP_H__

#include <stdio.h>
#include <stdlib.h>
#include <stddef.h>
#include <stdbool.h>
#include <string.h>
#include <stdint.h>
#include <unistd.h>
#include <errno.h>
#include <sys/types.h>

/* Map IDs for Go-side access */
enum gpu_dp_map_id {
    GPU_DP_MAP_PROC_STATS = 0,
    GPU_DP_MAP_DEVICE_STATS,
    GPU_DP_MAP_EVENTS_RINGBUF,
    GPU_DP_MAP_CONFIG,
    GPU_DP_MAP_PID_DEVICE,
    GPU_DP_MAP_MAX,
};

/* Configuration structure (matches eBPF side) */
struct gpu_dp_config {
    uint32_t enabled;
    uint32_t sampling_rate;
    uint32_t ringbuf_enabled;
    uint32_t debug_level;
    uint32_t aging_threshold_sec;  /* Remove entries inactive for this many seconds (default: 300) */
};

/* Process key structure (matches eBPF side) */
struct gpu_dp_proc_key {
    uint32_t pid;
    uint32_t device_id;
} __attribute__((packed));

/* Process stats structure (matches eBPF side) */
struct gpu_dp_proc_stats {
    uint64_t gpu_mem_allocated;    /* Total GPU memory allocated (bytes) */
    uint64_t gpu_mem_freed;        /* Total GPU memory freed (count) */
    uint64_t kernel_launches;      /* Number of CUDA kernel launches */
    uint64_t memcpy_calls;         /* Number of cudaMemcpy calls */
    uint64_t memcpy_bytes;         /* Total bytes transferred via cudaMemcpy */
    uint64_t sync_calls;           /* Number of synchronization calls */
    uint64_t last_activity_ns;     /* Last activity timestamp (nanoseconds) */
    uint64_t first_seen_ns;        /* First seen timestamp */
    uint64_t exit_timestamp_ns;    /* Process exit timestamp */

    /* Production tracking counters */
    uint64_t kernel_allocs;        /* Kernel-level allocation calls */
    uint64_t kernel_frees;         /* Kernel-level free calls */
    uint64_t pmm_allocs;           /* PMM allocation calls */
    uint64_t cuda_api_calls;       /* Total CUDA API calls */
    uint64_t cuda_malloc_calls;    /* cudaMalloc calls */
    uint64_t cuda_malloc_bytes;    /* cudaMalloc bytes */
    uint64_t cuda_free_calls;      /* cudaFree calls */

    uint32_t active;               /* Process still active */
    uint32_t _pad;                 /* Padding for alignment */
} __attribute__((packed));

/* Device stats structure (matches eBPF side) */
struct gpu_dp_device_stats {
    uint64_t total_allocs;
    uint64_t total_frees;
    uint64_t total_kernel_launches;
    uint64_t total_memcpy_bytes;
    uint64_t active_processes;
    uint64_t last_update_ns;
} __attribute__((packed));

/* Event structure (matches eBPF side) */
struct gpu_dp_event {
    uint64_t timestamp_ns;
    uint32_t pid;
    uint32_t tid;
    uint32_t device_id;
    uint32_t event_type;
    uint64_t size;
    uint64_t ptr;
    uint32_t direction;
    uint32_t _pad;
} __attribute__((packed));

/* Aggregated process stats from all CPUs */
struct gpu_dp_proc_stats_agg {
    struct gpu_dp_proc_key key;
    uint64_t gpu_mem_allocated;
    uint64_t gpu_mem_freed;
    uint64_t kernel_launches;
    uint64_t memcpy_calls;
    uint64_t memcpy_bytes;
    uint64_t sync_calls;
    uint64_t last_activity_ns;
    uint64_t first_seen_ns;
    uint64_t exit_timestamp_ns;
    uint64_t kernel_allocs;
    uint64_t kernel_frees;
    uint64_t pmm_allocs;
    uint64_t cuda_api_calls;
    uint64_t cuda_malloc_calls;
    uint64_t cuda_malloc_bytes;
    uint64_t cuda_free_calls;
    uint32_t active;
};

/* Callback type for ring buffer events */
typedef void (*gpu_event_handler_t)(struct gpu_dp_event *event, void *ctx);

/*
 * Library initialization and cleanup
 */

/* Initialize the GPU DP library - loads eBPF programs and maps */
int gpu_dp_init(const char *cuda_lib_path);

/* Cleanup and unload eBPF programs */
void gpu_dp_cleanup(void);

/* Check if eBPF is loaded and functional */
int gpu_dp_is_ready(void);

/*
 * Configuration functions
 */

/* Set monitoring configuration */
int gpu_dp_set_config(struct gpu_dp_config *cfg);

/* Get current monitoring configuration */
int gpu_dp_get_config(struct gpu_dp_config *cfg);

/* Enable/disable monitoring */
int gpu_dp_set_enabled(int enabled);

/* Set sampling rate (1 = 100%, 100 = 1%) */
int gpu_dp_set_sampling_rate(uint32_t rate);

/*
 * Process statistics functions
 */

/* Get aggregated stats for a specific process on a device */
int gpu_dp_get_proc_stats(uint32_t pid, uint32_t device_id,
                          struct gpu_dp_proc_stats_agg *stats);

/* Iterate over all process stats - returns number of entries, or -1 on error
 * The callback is called for each entry. Set max_entries to 0 for unlimited. */
int gpu_dp_iter_proc_stats(void (*callback)(struct gpu_dp_proc_stats_agg *stats, void *ctx),
                           void *ctx, int max_entries);

/* Delete process stats entry */
int gpu_dp_delete_proc_stats(uint32_t pid, uint32_t device_id);

/* Clear all process stats (for cleanup) */
int gpu_dp_clear_proc_stats(void);

/* Cleanup statistics */
struct gpu_dp_cleanup_stats {
    uint32_t entries_scanned;
    uint32_t entries_removed;
    uint32_t dead_processes;
    uint32_t aged_out;
    uint64_t cleanup_duration_us;
};

/* Remove stale entries based on aging threshold and process liveness */
int gpu_dp_cleanup_stale_entries(struct gpu_dp_cleanup_stats *stats);

/* Check if a specific process is still alive */
int gpu_dp_is_process_alive(uint32_t pid);

/*
 * Device statistics functions
 */

/* Get aggregated stats for a specific device */
int gpu_dp_get_device_stats(uint32_t device_id, struct gpu_dp_device_stats *stats);

/* Get stats for all devices - returns number of devices */
int gpu_dp_get_all_device_stats(struct gpu_dp_device_stats *stats, int max_devices);

/*
 * Ring buffer event functions
 */

/* Poll ring buffer for events - returns number of events processed */
int gpu_dp_poll_events(gpu_event_handler_t handler, void *ctx, int timeout_ms);

/* Get ring buffer file descriptor for epoll integration */
int gpu_dp_get_ringbuf_fd(void);

/*
 * PID to device mapping functions
 */

/* Get device ID for a process */
int gpu_dp_get_pid_device(uint32_t pid, uint32_t *device_id);

/* Set device ID for a process (manual override) */
int gpu_dp_set_pid_device(uint32_t pid, uint32_t device_id);

/* Delete PID to device mapping */
int gpu_dp_delete_pid_device(uint32_t pid);

/*
 * Map file descriptor access (for advanced use cases)
 */

/* Get map file descriptor by ID */
int gpu_dp_get_map_fd(enum gpu_dp_map_id map_id);

/*
 * Utility functions
 */

/* Get number of possible CPUs (for per-CPU map aggregation) */
int gpu_dp_num_possible_cpus(void);

/* Get current timestamp in nanoseconds */
uint64_t gpu_dp_get_ns(void);

/* Get library version string */
const char *gpu_dp_version(void);

/*
 * Debug and logging functions
 */

/* Set log level (0=none, 1=error, 2=warn, 3=info, 4=debug) */
void gpu_dp_set_log_level(int level);

/* Log to file instead of stderr */
int gpu_dp_set_log_file(const char *path);

/*
 * ============================================================================
 * NOTE: GPU Device-Side Monitoring (DEPRECATED IN THIS LIBRARY)
 * ============================================================================
 * 
 * The old gpu_device_* functions are removed. GPU device monitoring is now
 * handled by a separate standalone program instead of direct integration:
 * 
 * NEW ARCHITECTURE:
 *   1. gpu_device_monitor (standalone C program)
 *      - Loads gpu_device_trace.bpf.c via bpftime
 *      - Runs with: LD_PRELOAD=libbpftime-syscall-server.so
 *      - Creates: /dev/shm/bpftime_maps_shm
 * 
 *   2. loxilb-ebpf-agent (this library)
 *      - Reads from /dev/shm/bpftime_maps_shm
 *      - Aggregates CPU-side + GPU-internal metrics
 *      - NO direct bpftime linking needed
 * 
 * See: dev-docs/BPFTIME_ARCHITECTURE.md for complete design
 * See: gpu-ebpf/userspace/ for gpu_device_monitor implementation (Phase 0)
 * ============================================================================
 */

#endif /* __GPU_LIBDP_H__ */
