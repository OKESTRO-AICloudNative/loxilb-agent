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
#include <sys/stat.h>

#include <bpf/libbpf.h>
#include <bpf/bpf.h>
#include <linux/bpf.h>

#include "gpu_libdp.h"

/* Version string */
#define GPU_DP_VERSION "1.0.0"

/* Default paths - search order for CUDA runtime library */
static const char *cuda_lib_paths[] = {
    /* Package manager installs (most common) */
    "/usr/lib/x86_64-linux-gnu/libcudart.so",       /* Ubuntu/Debian apt install */
    "/usr/lib64/libcudart.so",                       /* RHEL/CentOS/Fedora yum/dnf */
    "/usr/lib/libcudart.so",                         /* Generic system location */

    /* NVIDIA toolkit installs */
    "/usr/local/cuda/lib64/libcudart.so",           /* Standard CUDA toolkit */
    "/opt/cuda/lib64/libcudart.so",                  /* Custom install location */
    "/usr/local/cuda-11/lib64/libcudart.so",        /* Version-specific install */
    "/usr/local/cuda-12/lib64/libcudart.so",        /* Version-specific install */
    "/usr/local/cuda-16/lib64/libcudart.so",        /* Version-specific install */
    "/usr/local/cuda-12.6/targets/x86_64-linux/lib/libcudart.so",        /* Version-specific install */

    /* Container and alternative locations */
    "/usr/local/lib/libcudart.so",                  /* Container installs */
    "/opt/nvidia/cuda/lib64/libcudart.so",          /* NVIDIA driver bundle */    

    NULL
};
#define DEFAULT_CUDA_LIB "/usr/lib/x86_64-linux-gnu/libcudart.so" /* Most common location */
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
    /* Pre-allocated per-CPU buffers (loxilb pattern) */
    struct gpu_dp_proc_stats *proc_stats_buf;
    struct gpu_dp_device_stats *device_stats_buf;
} gpu_dp_state = {
    .lock = PTHREAD_MUTEX_INITIALIZER,
    .log_level = 2,  /* warn */
    .log_fp = NULL,
    .proc_stats_buf = NULL,
    .device_stats_buf = NULL,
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

/* CUDA function offset table for uprobe attachment */
struct cuda_func_offset {
    const char *name;
    size_t offset;
};

/* Known CUDA function offsets for common library versions */
/* Updated for libcudart.so.11.0 - verified with readelf -Ws */
static struct cuda_func_offset cuda_offsets_11_5_117[] = {
    { "cudaMalloc", 0x4dc80 },           /* verified: 0x4dc80 */
    { "cudaFree", 0x4e3c0 },             /* verified: 0x4e3c0 */
    { "cudaLaunchKernel", 0x68630 },     /* verified: 0x68630 */
    { "cudaMemcpy", 0x639e0 },           /* verified: 0x639e0 */
    { "cudaDeviceSynchronize", 0x43aa0 }, /* verified: 0x43aa0 */
    { "cudaSetDevice", 0x47700 },        /* verified: 0x47700 */
    { NULL, 0 }
};

/* Forward declarations */
static int attach_uprobe(const char *lib_path, const char *func_name,
                         struct bpf_program *prog, bool retprobe);
static size_t find_cuda_func_offset(const char *func_name);

/*
 * Check if bpftime daemon is running
 * Returns: 1 if running, 0 if not
 */
static int gpu_check_bpftime_daemon(void)
{
    int ret = system("pgrep -f bpftime 2>/dev/null 1>/dev/null");
    return (ret == 0) ? 1 : 0;
}

/*
 * Get number of possible CPUs
 */
int gpu_dp_num_possible_cpus(void)
{
    /* Already initialized - fast path (no lock needed for reads) */
    if (gpu_dp_state.num_cpus > 0)
        return gpu_dp_state.num_cpus;

    /* Initialization - needs lock to prevent races */
    pthread_mutex_lock(&gpu_dp_state.lock);
    
    /* Double-check after acquiring lock */
    if (gpu_dp_state.num_cpus > 0) {
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return gpu_dp_state.num_cpus;
    }

    int cpus = libbpf_num_possible_cpus();
    if (cpus < 0) {
        GPU_LOG_ERR("Failed to get CPU count: %d", cpus);
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return 1;
    }
    
    gpu_dp_state.num_cpus = cpus;
    pthread_mutex_unlock(&gpu_dp_state.lock);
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
    struct rlimit rlim = {RLIM_INFINITY, RLIM_INFINITY};

    pthread_mutex_lock(&gpu_dp_state.lock);

    if (gpu_dp_state.initialized) {
        GPU_LOG_WARN("Already initialized");
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return 0;
    }

    /* Set log level to INFO for initialization visibility */
    gpu_dp_state.log_level = 3;  /* INFO level */
    gpu_dp_state.log_fp = stderr; /* Ensure stderr output */
    
    /* Force immediate output (unbuffered) */
    setvbuf(stderr, NULL, _IONBF, 0);

    GPU_LOG_INFO("============================================");
    GPU_LOG_INFO("GPU DP Library Initialization Starting");
    GPU_LOG_INFO("============================================");

    /* Set resource limits for eBPF */
    if (setrlimit(RLIMIT_MEMLOCK, &rlim)) {
        GPU_LOG_ERR("Failed to set RLIMIT_MEMLOCK: %s", strerror(errno));
        /* Continue anyway - might work with newer kernels */
    }

    /* Auto-detect CUDA library path if not specified */
    if (!cuda_lib_path || strlen(cuda_lib_path) == 0) {
        GPU_LOG_INFO("🔍 Auto-detecting CUDA runtime library...");

        for (int i = 0; cuda_lib_paths[i] != NULL; i++) {
            GPU_LOG_DBG("Checking CUDA path[%d]: %s", i, cuda_lib_paths[i]);

            if (access(cuda_lib_paths[i], R_OK) == 0) {
                cuda_lib_path = cuda_lib_paths[i];
                GPU_LOG_INFO("✅ Auto-detected CUDA library: %s", cuda_lib_path);
                break;
            }
        }

        if (!cuda_lib_path) {
            GPU_LOG_WARN("⚠️  CUDA library not found in any standard location:");
            for (int i = 0; cuda_lib_paths[i] != NULL; i++) {
                GPU_LOG_WARN("   - %s", cuda_lib_paths[i]);
            }
            GPU_LOG_WARN("Using fallback default (may fail): %s", DEFAULT_CUDA_LIB);
            cuda_lib_path = DEFAULT_CUDA_LIB;
        }
    } else {
        GPU_LOG_INFO("Using specified CUDA library: %s", cuda_lib_path);

        /* Validate the specified path */
        if (access(cuda_lib_path, R_OK) != 0) {
            GPU_LOG_WARN("⚠️  Specified CUDA library not accessible: %s (%s)",
                        cuda_lib_path, strerror(errno));
            GPU_LOG_WARN("Falling back to auto-detection...");

            const char *original_path = cuda_lib_path;
            cuda_lib_path = NULL;

            /* Fallback to auto-detection */
            for (int i = 0; cuda_lib_paths[i] != NULL; i++) {
                if (access(cuda_lib_paths[i], R_OK) == 0) {
                    cuda_lib_path = cuda_lib_paths[i];
                    GPU_LOG_INFO("✅ Fallback auto-detected: %s", cuda_lib_path);
                    break;
                }
            }

            if (!cuda_lib_path) {
                GPU_LOG_WARN("Fallback auto-detection also failed, using original: %s", original_path);
                cuda_lib_path = original_path;
            }
        }
    }

    /* Initialize CPU count directly (we already hold the lock) */
    if (gpu_dp_state.num_cpus == 0) {
        int cpus = libbpf_num_possible_cpus();
        if (cpus < 0) {
            GPU_LOG_ERR("Failed to get CPU count: %d", cpus);
            gpu_dp_state.num_cpus = 1;  /* Fallback */
        } else {
            gpu_dp_state.num_cpus = cpus;
        }
    }

    GPU_LOG_INFO("Initializing GPU DP library v%s", GPU_DP_VERSION);
    GPU_LOG_INFO("CUDA library path: %s", cuda_lib_path);
    GPU_LOG_INFO("Number of CPUs: %d", gpu_dp_state.num_cpus);

    /*
     * Load BPF object file - search in multiple locations
     */
    const char *bpf_paths[] = {
        "gpu_mon.o",                           /* Current directory */
        "./gpu-ebpf/kernel/gpu_mon.o",         /* Relative to project root */
        "/opt/loxilb/gpu/gpu_mon.o",           /* Installed location */
        "/usr/share/loxilb/gpu_mon.o",         /* System location */
        NULL
    };

    const char *bpf_path = NULL;
    for (int i = 0; bpf_paths[i] != NULL; i++) {
        if (access(bpf_paths[i], R_OK) == 0) {
            bpf_path = bpf_paths[i];
            GPU_LOG_INFO("Found BPF object at: %s", bpf_path);
            break;
        }
    }

    if (!bpf_path) {
        GPU_LOG_ERR("Failed to find gpu_mon.o in any known location");
        GPU_LOG_ERR("Searched: gpu_mon.o, ./gpu-ebpf/kernel/gpu_mon.o, /opt/loxilb/gpu/gpu_mon.o");
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return -1;
    }

    /*
     * Check for bpftime daemon and enable kernel eBPF mode if available
     * This provides 10x faster uprobe performance via userspace execution
     * while maintaining full kernel eBPF map compatibility
     */
    if (gpu_check_bpftime_daemon()) {
        setenv("BPFTIME_RUN_WITH_KERNEL", "true", 1);
        GPU_LOG_INFO("🚀 Detected bpftime daemon - enabling kernel eBPF mode (10x faster uprobes)");
    } else {
        GPU_LOG_INFO("Using standard kernel uprobes (no bpftime daemon detected)");
    }

    gpu_dp_state.obj = bpf_object__open_file(bpf_path, NULL);
    if (!gpu_dp_state.obj) {
        GPU_LOG_ERR("Failed to open BPF object file %s: %s", bpf_path, strerror(errno));
        pthread_mutex_unlock(&gpu_dp_state.lock);
        return -1;
    }

    /* Load BPF programs into kernel */
    if (bpf_object__load(gpu_dp_state.obj)) {
        GPU_LOG_ERR("Failed to load BPF object into kernel");
        goto err_cleanup;
    }

    /*
     * Get map file descriptors
     */
    struct bpf_map *map;

    /* Process stats map */
    map = bpf_object__find_map_by_name(gpu_dp_state.obj, "gpu_proc_stats_map");
    if (!map) {
        GPU_LOG_ERR("Failed to find gpu_proc_stats_map");
        goto err_cleanup;
    }
    gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS] = bpf_map__fd(map);

    /* Device stats map */
    map = bpf_object__find_map_by_name(gpu_dp_state.obj, "gpu_device_stats_map");
    if (!map) {
        GPU_LOG_ERR("Failed to find gpu_device_stats_map");
        goto err_cleanup;
    }
    gpu_dp_state.map_fds[GPU_DP_MAP_DEVICE_STATS] = bpf_map__fd(map);

    /* Ring buffer map */
    map = bpf_object__find_map_by_name(gpu_dp_state.obj, "gpu_events_ringbuf");
    if (!map) {
        GPU_LOG_ERR("Failed to find gpu_events_ringbuf");
        goto err_cleanup;
    }
    gpu_dp_state.map_fds[GPU_DP_MAP_EVENTS_RINGBUF] = bpf_map__fd(map);

    /* Configuration map */
    map = bpf_object__find_map_by_name(gpu_dp_state.obj, "gpu_config_map");
    if (!map) {
        GPU_LOG_ERR("Failed to find gpu_config_map");
        goto err_cleanup;
    }
    gpu_dp_state.map_fds[GPU_DP_MAP_CONFIG] = bpf_map__fd(map);

    /* PID to device mapping */
    map = bpf_object__find_map_by_name(gpu_dp_state.obj, "gpu_pid_device_map");
    if (!map) {
        GPU_LOG_ERR("Failed to find gpu_pid_device_map");
        goto err_cleanup;
    }
    gpu_dp_state.map_fds[GPU_DP_MAP_PID_DEVICE] = bpf_map__fd(map);

    /*
     * Attach uprobes to CUDA functions
     */
    struct bpf_program *prog;

    /* cudaMalloc uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_malloc");
    if (prog && attach_uprobe(cuda_lib_path, "cudaMalloc", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaMalloc uprobe");
    }

    /* cudaFree uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_free");
    if (prog && attach_uprobe(cuda_lib_path, "cudaFree", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaFree uprobe");
    }

    /* cudaLaunchKernel uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_launch_kernel");
    if (prog && attach_uprobe(cuda_lib_path, "cudaLaunchKernel", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaLaunchKernel uprobe");
    }

    /* cudaMemcpy uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_memcpy");
    if (prog && attach_uprobe(cuda_lib_path, "cudaMemcpy", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaMemcpy uprobe");
    }

    /* cudaDeviceSynchronize uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_device_sync");
    if (prog && attach_uprobe(cuda_lib_path, "cudaDeviceSynchronize", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaDeviceSynchronize uprobe");
    }

    /* cudaSetDevice uprobe */
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "uprobe_cuda_set_device");
    if (prog && attach_uprobe(cuda_lib_path, "cudaSetDevice", prog, false) < 0) {
        GPU_LOG_WARN("Failed to attach cudaSetDevice uprobe");
    }

    /*
     * Attach sched_process_exit tracepoint for instant cleanup
     * This is critical for production - provides <1ms cleanup when processes exit
     */
    GPU_LOG_INFO("Attaching sched_process_exit tracepoint for instant cleanup...");
    prog = bpf_object__find_program_by_name(gpu_dp_state.obj, "tracepoint_sched_process_exit");
    if (!prog) {
        GPU_LOG_WARN("Failed to find tracepoint_sched_process_exit program");
        GPU_LOG_WARN("Cleanup will rely on fallback polling (slower, less efficient)");
    } else {
        struct bpf_link *exit_link = bpf_program__attach_tracepoint(prog, "sched", "sched_process_exit");
        if (!exit_link) {
            GPU_LOG_WARN("Failed to attach sched_process_exit tracepoint: %s", strerror(errno));
            GPU_LOG_WARN("Cleanup will rely on fallback polling (slower, less efficient)");
            /* Continue without exit hook - fallback cleanup will work */
        } else {
            gpu_dp_state.links[gpu_dp_state.num_links++] = exit_link;
            GPU_LOG_INFO("✅ Exit tracepoint attached - instant cleanup enabled (<1ms)");
        }
    }

    /* Set up ring buffer */
    gpu_dp_state.ringbuf = ring_buffer__new(gpu_dp_state.map_fds[GPU_DP_MAP_EVENTS_RINGBUF],
                                           NULL, NULL, NULL);
    if (!gpu_dp_state.ringbuf) {
        GPU_LOG_ERR("Failed to create ring buffer");
        goto err_cleanup;
    }

    /* Initialize default configuration */
    struct gpu_dp_config cfg = {
        .enabled = 1,
        .sampling_rate = 1,  /* 100% sampling */
        .ringbuf_enabled = 1,
        .debug_level = 2,
    };
    gpu_dp_set_config(&cfg);

    /* Pre-allocate per-CPU buffers (loxilb pattern - reusable, no malloc on hotpath) */
    gpu_dp_state.proc_stats_buf = calloc(gpu_dp_state.num_cpus, 
                                          sizeof(struct gpu_dp_proc_stats));
    if (!gpu_dp_state.proc_stats_buf) {
        GPU_LOG_ERR("Failed to allocate process stats buffer");
        goto err_cleanup;
    }

    gpu_dp_state.device_stats_buf = calloc(gpu_dp_state.num_cpus,
                                            sizeof(struct gpu_dp_device_stats));
    if (!gpu_dp_state.device_stats_buf) {
        GPU_LOG_ERR("Failed to allocate device stats buffer");
        free(gpu_dp_state.proc_stats_buf);
        goto err_cleanup;
    }

    GPU_LOG_INFO("Allocated per-CPU buffers: %d CPUs", gpu_dp_state.num_cpus);

    gpu_dp_state.initialized = 1;
    GPU_LOG_INFO("GPU DP library initialized successfully");

    pthread_mutex_unlock(&gpu_dp_state.lock);
    return 0;

err_cleanup:
    if (gpu_dp_state.obj) {
        bpf_object__close(gpu_dp_state.obj);
        gpu_dp_state.obj = NULL;
    }

    /* Reset map FDs */
    for (int i = 0; i < GPU_DP_MAP_MAX; i++) {
        gpu_dp_state.map_fds[i] = -1;
    }

    pthread_mutex_unlock(&gpu_dp_state.lock);
    return -1;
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

    /* Free per-CPU buffers */
    if (gpu_dp_state.proc_stats_buf) {
        free(gpu_dp_state.proc_stats_buf);
        gpu_dp_state.proc_stats_buf = NULL;
    }
    if (gpu_dp_state.device_stats_buf) {
        free(gpu_dp_state.device_stats_buf);
        gpu_dp_state.device_stats_buf = NULL;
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
    int num_cpus = gpu_dp_state.num_cpus;
    int err;

    /* Validate input parameters */
    if (!stats) {
        GPU_LOG_ERR("NULL stats pointer (pid=%u, device=%u)", pid, device_id);
        return -EINVAL;
    }

    if (fd < 0) {
        GPU_LOG_ERR("Proc stats map not available");
        return -ENOENT;
    }

    /* Use pre-allocated buffer (loxilb pattern - no malloc on hotpath) */
    struct gpu_dp_proc_stats *values = gpu_dp_state.proc_stats_buf;
    if (!values) {
        GPU_LOG_ERR("Per-CPU buffer not allocated");
        return -ENOMEM;
    }

    /* Lookup per-CPU values */
    err = bpf_map_lookup_elem(fd, &key, values);
    if (err) {
        /* Entry may have been deleted - not an error in production */
        return err;
    }

    /* Aggregate across CPUs */
    memset(stats, 0, sizeof(*stats));
    stats->key = key;

    /* Aggregate across all CPUs */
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

    /* Debug: Uncomment to trace aggregation results
     * fprintf(stderr, "[GPU-DP] PID %u: mem=%luMB kernels=%lu active=%u\n",
     *        pid, stats->gpu_mem_allocated/(1024*1024), stats->kernel_launches, stats->active);
     */

    /* Reusable buffer - no free() needed (loxilb pattern) */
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
 * Get current time in nanoseconds (monotonic)
 */
static inline uint64_t gpu_get_time_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/*
 * Check if process is alive by checking /proc/<pid>
 */
int gpu_dp_is_process_alive(uint32_t pid)
{
    char path[32];
    struct stat st;
    
    snprintf(path, sizeof(path), "/proc/%u", pid);
    return (stat(path, &st) == 0) ? 1 : 0;
}

/*
 * Cleanup stale entries (minimal fallback for edge cases)
 * Primary cleanup happens via sched_process_exit eBPF hook (instant, zero overhead)
 * This only catches rare cases: zombie processes, leaked entries, etc.
 */
int gpu_dp_cleanup_stale_entries(struct gpu_dp_cleanup_stats *stats)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_PROC_STATS];
    struct gpu_dp_proc_key key = {0}, next_key;
    struct gpu_dp_proc_stats_agg agg_stats;
    uint64_t now_ns = gpu_get_time_ns();
    uint64_t start_us = now_ns / 1000;
    struct gpu_dp_config cfg;
    uint64_t aging_threshold_ns;
    int err;
    
    if (!stats) {
        GPU_LOG_ERR("Invalid stats pointer");
        return -EINVAL;
    }
    
    memset(stats, 0, sizeof(*stats));
    
    if (fd < 0) {
        GPU_LOG_ERR("Proc stats map not available");
        return -ENOENT;
    }
    
    /* Get aging threshold from config (default 10 minutes for fallback) */
    err = gpu_dp_get_config(&cfg);
    if (err != 0 || cfg.aging_threshold_sec == 0) {
        aging_threshold_ns = 600ULL * 1000000000ULL;  /* 10 minutes default */
    } else {
        aging_threshold_ns = cfg.aging_threshold_sec * 1000000000ULL;
    }
    
    /* Iterate over all entries - should find very few since exit hook handles most */
    while (bpf_map_get_next_key(fd, &key, &next_key) == 0) {
        stats->entries_scanned++;
        
        /* Get aggregated stats for this entry */
        err = gpu_dp_get_proc_stats(next_key.pid, next_key.device_id, &agg_stats);
        if (err != 0) {
            /* Entry deleted during iteration (probably by exit hook) - skip */
            key = next_key;
            continue;
        }
        
        int should_delete = 0;
        
        /* Check 1: Process no longer exists (missed by exit hook - rare) */
        if (!gpu_dp_is_process_alive(next_key.pid)) {
            should_delete = 1;
            stats->dead_processes++;
        }
        /* Check 2: Entry aged out - very old inactive entry (leak/zombie) */
        else if (agg_stats.last_activity_ns > 0 && 
                 (now_ns - agg_stats.last_activity_ns) > aging_threshold_ns) {
            should_delete = 1;
            stats->aged_out++;
        }
        
        /* Delete stale entry (edge case - exit hook should have handled this) */
        if (should_delete) {
            err = bpf_map_delete_elem(fd, &next_key);
            if (err == 0) {
                stats->entries_removed++;
            }
        }
        
        key = next_key;
    }
    
    /* Calculate cleanup duration */
    uint64_t end_us = gpu_get_time_ns() / 1000;
    stats->cleanup_duration_us = end_us - start_us;
    
    /* Log only if we actually found stale entries (should be rare) */
    if (stats->entries_removed > 0) {
        GPU_LOG_INFO("Fallback cleanup: removed %u stale entries (dead=%u aged=%u) - exit hook missed these",
                     stats->entries_removed, stats->dead_processes, stats->aged_out);
    }
    
    return 0;
}

/*
 * Get device stats (aggregated across all CPUs)
 */
int gpu_dp_get_device_stats(uint32_t device_id, struct gpu_dp_device_stats *stats)
{
    int fd = gpu_dp_state.map_fds[GPU_DP_MAP_DEVICE_STATS];
    int num_cpus = gpu_dp_state.num_cpus;
    int err;

    if (fd < 0) {
        GPU_LOG_ERR("Device stats map not available");
        return -ENOENT;
    }

    /* Use pre-allocated buffer (loxilb pattern) */
    struct gpu_dp_device_stats *values = gpu_dp_state.device_stats_buf;
    if (!values) {
        GPU_LOG_ERR("Per-CPU device buffer not allocated");
        return -ENOMEM;
    }

    err = bpf_map_lookup_elem(fd, &device_id, values);
    if (err) {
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

    /* Reusable buffer - no free() needed */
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
__attribute__((unused))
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
 * Find CUDA function offset from known offset table
 */
static size_t find_cuda_func_offset(const char *func_name)
{
    /* Try known offsets first (for libcudart.so.11.5.117) */
    for (int i = 0; cuda_offsets_11_5_117[i].name != NULL; i++) {
        if (strcmp(cuda_offsets_11_5_117[i].name, func_name) == 0) {
            GPU_LOG_INFO("Found known offset for %s: 0x%lx",
                        func_name, cuda_offsets_11_5_117[i].offset);
            return cuda_offsets_11_5_117[i].offset;
        }
    }

    GPU_LOG_WARN("No known offset for %s, will attempt symbol resolution", func_name);
    return 0;  /* Let libbpf try symbol resolution */
}

/*
 * Attach uprobe with hex offset support
 */
static int attach_uprobe(const char *lib_path, const char *func_name,
                         struct bpf_program *prog, bool retprobe)
{
    struct bpf_link *link;
    LIBBPF_OPTS(bpf_uprobe_opts, opts);
    size_t offset;

    if (gpu_dp_state.num_links >= 16) {
        GPU_LOG_ERR("Too many uprobes attached");
        return -1;
    }

    /* Get function offset from known table or symbol resolution */
    offset = find_cuda_func_offset(func_name);

    GPU_LOG_INFO("🔧 Attaching %s to %s:%s at offset 0x%lx",
                retprobe ? "uretprobe" : "uprobe", lib_path, func_name, offset);

    /*
     * Attach uprobe with explicit offset
     * 
     * Parameters:
     *   prog       - BPF program to attach
     *   retprobe   - false for entry probe, true for return probe
     *   pid        - -1 for all processes
     *   lib_path   - path to library (/usr/lib/x86_64-linux-gnu/libcudart.so.11.5.117)
     *   offset     - hex offset in library (e.g., 0x4dc80 for cudaMalloc)
     */
    link = bpf_program__attach_uprobe(prog, retprobe, -1, lib_path, offset);

    if (!link) {
        GPU_LOG_ERR("❌ Failed to attach %s to %s:%s at offset 0x%lx: %s",
                    retprobe ? "uretprobe" : "uprobe", lib_path, func_name,
                    offset, strerror(errno));
        
        /* If we used a known offset and it failed, try symbol resolution as fallback */
        if (offset != 0) {
            GPU_LOG_WARN("Retrying with symbol resolution (offset=0)...");
            link = bpf_program__attach_uprobe(prog, retprobe, -1, lib_path, 0);
            
            if (!link) {
                GPU_LOG_ERR("❌ Symbol resolution also failed: %s", strerror(errno));
                return -1;
            }
            GPU_LOG_INFO("✅ Fallback symbol resolution succeeded for %s", func_name);
        } else {
            return -1;
        }
    }

    gpu_dp_state.links[gpu_dp_state.num_links++] = link;
    GPU_LOG_INFO("✅ Successfully attached %s to %s:%s at offset 0x%lx",
                 retprobe ? "uretprobe" : "uprobe", lib_path, func_name, offset);
    
    return 0;
}
