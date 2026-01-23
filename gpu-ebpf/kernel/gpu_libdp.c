/*
 * gpu_libdp.c: GPU Monitor DP library implementation
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This library provides userspace access to GPU monitoring eBPF maps
 * and handles eBPF program loading/attachment.
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>
#include <unistd.h>
#include <time.h>
#include <pthread.h>
#include <sys/resource.h>

#include <bpf/libbpf.h>
#include <bpf/bpf.h>

#include "gpu_libdp.h"

/* Version string */
#define GPU_DP_VERSION "1.0.0"

/* Default paths */
#define DEFAULT_CUDA_LIB "/usr/local/cuda/lib64/libcudart.so"
#define GPU_DP_LOG_FILE "/var/log/gpudp.log"

/* Internal state */
static struct {
    struct bpf_object *obj;
    struct bpf_link *links[16];  /* uprobe links */
    int num_links;
    int map_fds[GPU_DP_MAP_MAX];
    struct ring_buffer *ringbuf;
    pthread_mutex_t lock;
    int initialized;
    int log_level;
    FILE *log_fp;
    int num_cpus;
} gpu_dp_state = {
    .lock = PTHREAD_MUTEX_INITIALIZER,
    .log_level = 2,  /* warn */
    .log_fp = NULL,
};

/* Logging macros */
#define GPU_LOG(level, fmt, ...) do { \
    if (gpu_dp_state.log_level >= (level)) { \
        FILE *fp = gpu_dp_state.log_fp ? gpu_dp_state.log_fp : stderr; \
        fprintf(fp, "[GPU-DP] " fmt "\n", ##__VA_ARGS__); \
    } \
} while(0)

#define GPU_LOG_ERR(fmt, ...)   GPU_LOG(1, "ERROR: " fmt, ##__VA_ARGS__)
#define GPU_LOG_WARN(fmt, ...)  GPU_LOG(2, "WARN: " fmt, ##__VA_ARGS__)
#define GPU_LOG_INFO(fmt, ...)  GPU_LOG(3, "INFO: " fmt, ##__VA_ARGS__)
#define GPU_LOG_DBG(fmt, ...)   GPU_LOG(4, "DEBUG: " fmt, ##__VA_ARGS__)

/* Forward declarations */
static int attach_uprobe(const char *lib_path, const char *func_name,
                         struct bpf_program *prog, bool retprobe);

/*
 * Get number of possible CPUs
 */
int gpu_dp_num_possible_cpus(void)
{
    if (gpu_dp_state.num_cpus > 0)
        return gpu_dp_state.num_cpus;

    int cpus = libbpf_num_possible_cpus();
    if (cpus < 0) {
        GPU_LOG_ERR("Failed to get CPU count: %d", cpus);
        return 1;
    }
    gpu_dp_state.num_cpus = cpus;
    return cpus;
}

/*
 * Get current timestamp in nanoseconds
 */
uint64_t gpu_dp_get_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/*
 * Get library version
 */
const char *gpu_dp_version(void)
{
    return GPU_DP_VERSION;
}

/*
 * Set log level
 */
void gpu_dp_set_log_level(int level)
{
    gpu_dp_state.log_level = level;
}

/*
 * Set log file
 */
int gpu_dp_set_log_file(const char *path)
{
    if (gpu_dp_state.log_fp && gpu_dp_state.log_fp != stderr) {
        fclose(gpu_dp_state.log_fp);
    }

    if (!path) {
        gpu_dp_state.log_fp = stderr;
        return 0;
    }

    gpu_dp_state.log_fp = fopen(path, "a");
    if (!gpu_dp_state.log_fp) {
        gpu_dp_state.log_fp = stderr;
        return -errno;
    }

    return 0;
}

/*
 * Initialize GPU DP library
 */
int gpu_dp_init(const char *cuda_lib_path)
{
    int err;
    struct rlimit rlim = {RLIM_INFINITY, RLIM_INFINITY};

    pthread_mutex_lock(&gpu_dp_state.lock);

    if (gpu_dp_state.initialized) {
        GPU_LOG_WARN("Already initialized");
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return 0;
    }

    /* Set resource limits for eBPF */
    if (setrlimit(RLIMIT_MEMLOCK, &rlim)) {
        GPU_LOG_ERR("Failed to set RLIMIT_MEMLOCK: %s", strerror(errno));
        /* Continue anyway - might work with newer kernels */
    }

    /* Use default CUDA path if not specified */
    if (!cuda_lib_path)
        cuda_lib_path = DEFAULT_CUDA_LIB;

    /* Initialize CPU count */
    gpu_dp_num_possible_cpus();

    GPU_LOG_INFO("Initializing GPU DP library v%s", GPU_DP_VERSION);
    GPU_LOG_INFO("CUDA library path: %s", cuda_lib_path);
    GPU_LOG_INFO("Number of CPUs: %d", gpu_dp_state.num_cpus);

    /*
     * Note: In a real implementation, we would:
     * 1. Load the BPF object file (gpu_mon.o)
     * 2. Get map file descriptors
     * 3. Attach uprobes to CUDA library
     *
     * For now, we provide a stub implementation that initializes
     * the structure. The actual eBPF loading will be implemented
     * once the build system generates the skeleton.
     */

    /* Initialize map FDs to -1 (invalid) */
    for (int i = 0; i < GPU_DP_MAP_MAX; i++) {
        gpu_dp_state.map_fds[i] = -1;
    }

    gpu_dp_state.initialized = 1;
    GPU_LOG_INFO("GPU DP library initialized (stub mode)");

    pthread_mutex_unlock(&gpu_dp_state.lock);
    return 0;
}

/*
 * Cleanup GPU DP library
 */
void gpu_dp_cleanup(void)
{
    pthread_mutex_lock(&gpu_dp_state.lock);

    if (!gpu_dp_state.initialized) {
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return;
    }

    GPU_LOG_INFO("Cleaning up GPU DP library");

    /* Destroy ring buffer */
    if (gpu_dp_state.ringbuf) {
        ring_buffer__free(gpu_dp_state.ringbuf);
        gpu_dp_state.ringbuf = NULL;
    }

    /* Detach uprobes */
    for (int i = 0; i < gpu_dp_state.num_links; i++) {
        if (gpu_dp_state.links[i]) {
            bpf_link__destroy(gpu_dp_state.links[i]);
            gpu_dp_state.links[i] = NULL;
        }
    }
    gpu_dp_state.num_links = 0;

    /* Close BPF object */
    if (gpu_dp_state.obj) {
        bpf_object__close(gpu_dp_state.obj);
        gpu_dp_state.obj = NULL;
    }

    /* Close log file */
    if (gpu_dp_state.log_fp && gpu_dp_state.log_fp != stderr) {
        fclose(gpu_dp_state.log_fp);
        gpu_dp_state.log_fp = NULL;
    }

    gpu_dp_state.initialized = 0;

    pthread_mutex_unlock(&gpu_dp_state.lock);
}

/*
 * Check if ready
 */
int gpu_dp_is_ready(void)
{
    return gpu_dp_state.initialized;
}

/*
 * Get map file descriptor
 */
int gpu_dp_get_map_fd(enum gpu_dp_map_id map_id)
{
    if (map_id >= GPU_DP_MAP_MAX)
        return -EINVAL;

    return gpu_dp_state.map_fds[map_id];
}

/*
 * Set configuration
 */
int gpu_dp_set_config(struct gpu_dp_config *cfg)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_CONFIG];
    uint32_t key = 0;

    if (fd < 0) {
        GPU_LOG_ERR("Config map not available");
        return -ENOENT;
    }

    return bpf_map_update_elem(fd, &key, cfg, BPF_ANY);
}

/*
 * Get configuration
 */
int gpu_dp_get_config(struct gpu_dp_config *cfg)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_CONFIG];
    uint32_t key = 0;

    if (fd < 0) {
        /* Return default config */
        cfg->enabled = 1;
        cfg->sampling_rate = 1;
        cfg->ringbuf_enabled = 1;
        cfg->debug_level = 0;
        return 0;
    }

    return bpf_map_lookup_elem(fd, &key, cfg);
}

/*
 * Set enabled state
 */
int gpu_dp_set_enabled(int enabled)
{
    struct gpu_dp_config cfg;
    int err = gpu_dp_get_config(&cfg);
    if (err)
        return err;

    cfg.enabled = enabled ? 1 : 0;
    return gpu_dp_set_config(&cfg);
}

/*
 * Set sampling rate
 */
int gpu_dp_set_sampling_rate(uint32_t rate)
{
    struct gpu_dp_config cfg;
    int err = gpu_dp_get_config(&cfg);
    if (err)
        return err;

    cfg.sampling_rate = rate;
    return gpu_dp_set_config(&cfg);
}

/*
 * Get process stats (aggregated across all CPUs)
 */
int gpu_dp_get_proc_stats(uint32_t pid, uint32_t device_id,
                          struct gpu_dp_proc_stats_agg *stats)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS];
    struct gpu_dp_proc_key key = { .pid = pid, .device_id = device_id };
    struct gpu_dp_proc_stats *values = NULL;
    int num_cpus = gpu_dp_num_possible_cpus();
    int err;

    if (fd < 0) {
        GPU_LOG_ERR("Proc stats map not available");
        return -ENOENT;
    }

    /* Allocate space for per-CPU values */
    values = calloc(num_cpus, sizeof(*values));
    if (!values)
        return -ENOMEM;

    /* Lookup per-CPU values */
    err = bpf_map_lookup_elem(fd, &key, values);
    if (err) {
        free(values);
        return err;
    }

    /* Aggregate across CPUs */
    memset(stats, 0, sizeof(*stats));
    stats->key = key;

    for (int i = 0; i < num_cpus; i++) {
        stats->gpu_mem_allocated += values[i].gpu_mem_allocated;
        stats->gpu_mem_freed += values[i].gpu_mem_freed;
        stats->kernel_launches += values[i].kernel_launches;
        stats->memcpy_calls += values[i].memcpy_calls;
        stats->memcpy_bytes += values[i].memcpy_bytes;
        stats->sync_calls += values[i].sync_calls;

        /* Take max/latest for timestamps */
        if (values[i].last_activity_ns > stats->last_activity_ns)
            stats->last_activity_ns = values[i].last_activity_ns;
        if (values[i].first_seen_ns > 0 &&
            (stats->first_seen_ns == 0 || values[i].first_seen_ns < stats->first_seen_ns))
            stats->first_seen_ns = values[i].first_seen_ns;

        /* Active if any CPU shows active */
        if (values[i].active)
            stats->active = 1;
    }

    free(values);
    return 0;
}

/*
 * Iterate over all process stats
 */
int gpu_dp_iter_proc_stats(void (*callback)(struct gpu_dp_proc_stats_agg *stats, void *ctx),
                           void *ctx, int max_entries)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS];
    struct gpu_dp_proc_key key = {0}, next_key;
    struct gpu_dp_proc_stats_agg stats;
    int count = 0;

    if (fd < 0) {
        GPU_LOG_ERR("Proc stats map not available");
        return -ENOENT;
    }

    /* Iterate over all entries */
    while (bpf_map_get_next_key(fd, &key, &next_key) == 0) {
        if (gpu_dp_get_proc_stats(next_key.pid, next_key.device_id, &stats) == 0) {
            callback(&stats, ctx);
            count++;

            if (max_entries > 0 && count >= max_entries)
                break;
        }
        key = next_key;
    }

    return count;
}

/*
 * Delete process stats
 */
int gpu_dp_delete_proc_stats(uint32_t pid, uint32_t device_id)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS];
    struct gpu_dp_proc_key key = { .pid = pid, .device_id = device_id };

    if (fd < 0)
        return -ENOENT;

    return bpf_map_delete_elem(fd, &key);
}

/*
 * Clear all process stats
 */
int gpu_dp_clear_proc_stats(void)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS];
    struct gpu_dp_proc_key key = {0}, next_key;
    int count = 0;

    if (fd < 0)
        return -ENOENT;

    /* Delete all entries */
    while (bpf_map_get_next_key(fd, &key, &next_key) == 0) {
        bpf_map_delete_elem(fd, &next_key);
        count++;
        /* Don't update key - deletion may affect iteration */
    }

    return count;
}

/*
 * Get device stats (aggregated across all CPUs)
 */
int gpu_dp_get_device_stats(uint32_t device_id, struct gpu_dp_device_stats *stats)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_DEVICE_STATS];
    struct gpu_dp_device_stats *values = NULL;
    int num_cpus = gpu_dp_num_possible_cpus();
    int err;

    if (fd < 0) {
        GPU_LOG_ERR("Device stats map not available");
        return -ENOENT;
    }

    values = calloc(num_cpus, sizeof(*values));
    if (!values)
        return -ENOMEM;

    err = bpf_map_lookup_elem(fd, &device_id, values);
    if (err) {
        free(values);
        return err;
    }

    /* Aggregate across CPUs */
    memset(stats, 0, sizeof(*stats));
    for (int i = 0; i < num_cpus; i++) {
        stats->total_allocs += values[i].total_allocs;
        stats->total_frees += values[i].total_frees;
        stats->total_kernel_launches += values[i].total_kernel_launches;
        stats->total_memcpy_bytes += values[i].total_memcpy_bytes;
        stats->active_processes += values[i].active_processes;

        if (values[i].last_update_ns > stats->last_update_ns)
            stats->last_update_ns = values[i].last_update_ns;
    }

    free(values);
    return 0;
}

/*
 * Get all device stats
 */
int gpu_dp_get_all_device_stats(struct gpu_dp_device_stats *stats, int max_devices)
{
    int count = 0;

    for (uint32_t i = 0; i < (uint32_t)max_devices; i++) {
        if (gpu_dp_get_device_stats(i, &stats[i]) == 0)
            count++;
    }

    return count;
}

/*
 * Ring buffer event handler wrapper
 */
static int ringbuf_event_handler(void *ctx, void *data, size_t size)
{
    gpu_event_handler_t handler = (gpu_event_handler_t)((void **)ctx)[0];
    void *user_ctx = ((void **)ctx)[1];

    if (size < sizeof(struct gpu_dp_event))
        return 0;

    handler((struct gpu_dp_event *)data, user_ctx);
    return 0;
}

/*
 * Poll ring buffer for events
 */
int gpu_dp_poll_events(gpu_event_handler_t handler, void *ctx, int timeout_ms)
{
    if (!gpu_dp_state.ringbuf) {
        GPU_LOG_ERR("Ring buffer not initialized");
        return -ENOENT;
    }

    void *handler_ctx[2] = { (void *)handler, ctx };
    return ring_buffer__poll(gpu_dp_state.ringbuf, timeout_ms);
}

/*
 * Get ring buffer FD
 */
int gpu_dp_get_ringbuf_fd(void)
{
    return gpu_dp_state.map_fds[GPU_DP_MAP_EVENTS_RINGBUF];
}

/*
 * Get PID device mapping
 */
int gpu_dp_get_pid_device(uint32_t pid, uint32_t *device_id)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PID_DEVICE];

    if (fd < 0)
        return -ENOENT;

    return bpf_map_lookup_elem(fd, &pid, device_id);
}

/*
 * Set PID device mapping
 */
int gpu_dp_set_pid_device(uint32_t pid, uint32_t device_id)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PID_DEVICE];

    if (fd < 0)
        return -ENOENT;

    return bpf_map_update_elem(fd, &pid, &device_id, BPF_ANY);
}

/*
 * Delete PID device mapping
 */
int gpu_dp_delete_pid_device(uint32_t pid)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PID_DEVICE];

    if (fd < 0)
        return -ENOENT;

    return bpf_map_delete_elem(fd, &pid);
}

/*
 * Attach uprobe helper (placeholder)
 */
static int attach_uprobe(const char *lib_path, const char *func_name,
                         struct bpf_program *prog, bool retprobe)
{
    /* This will be implemented when skeleton is generated */
    GPU_LOG_DBG("Would attach %s to %s:%s",
                retprobe ? "uretprobe" : "uprobe", lib_path, func_name);
    return 0;
}
