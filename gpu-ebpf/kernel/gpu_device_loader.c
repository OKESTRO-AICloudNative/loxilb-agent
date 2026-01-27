/*
 * gpu_device_loader.c: Userspace loader for GPU device-side eBPF programs
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * This module integrates bpftime to load and attach eBPF programs
 * to GPU kernels for device-side instrumentation.
 *
 * Phase 1 MVP: Basic attachment to CUDA kernels with configurable targets
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>
#include <unistd.h>
#include <bpf/libbpf.h>
#include <bpf/bpf.h>

#include "gpu_libdp.h"

/* Logging macros for GPU device monitoring */
#define GPU_LOG_INFO(fmt, ...) fprintf(stderr, "[GPU-DEVICE-INFO] " fmt "\n", ##__VA_ARGS__)
#define GPU_LOG_WARN(fmt, ...) fprintf(stderr, "[GPU-DEVICE-WARN] " fmt "\n", ##__VA_ARGS__)
#define GPU_LOG_ERR(fmt, ...)  fprintf(stderr, "[GPU-DEVICE-ERROR] " fmt "\n", ##__VA_ARGS__)

/* bpftime integration (will be linked when ENABLE_GPU_DEVICE=1) */
#ifdef ENABLE_GPU_DEVICE

/* 
 * Phase 2: Real bpftime CUDA Integration
 * 
 * These functions are implemented in bpftime_cuda_wrapper.cpp (C++)
 * which wraps the bpftime CUDA attachment API for C callers.
 * 
 * See: gpu-ebpf/kernel/bpftime_cuda_wrapper.cpp
 */

/* Forward declarations for C++ wrapper functions */
extern int bpftime_cuda_init_real(void);
extern void bpftime_cuda_cleanup_real(void);
extern int bpftime_cuda_attach_kprobe_real(const char *kernel_name, int prog_fd, void **link_out);
extern int bpftime_cuda_attach_kretprobe_real(const char *kernel_name, int prog_fd, void **link_out);
extern void bpftime_cuda_detach_real(void *link);

/* C wrappers that call the C++ implementation */
static int bpftime_cuda_init(void) {
    return bpftime_cuda_init_real();
}

static void bpftime_cuda_cleanup(void) {
    bpftime_cuda_cleanup_real();
}

static int bpftime_cuda_attach_kprobe(const char *kernel_name, int prog_fd, void **link_out) {
    return bpftime_cuda_attach_kprobe_real(kernel_name, prog_fd, link_out);
}

static int bpftime_cuda_attach_kretprobe(const char *kernel_name, int prog_fd, void **link_out) {
    return bpftime_cuda_attach_kretprobe_real(kernel_name, prog_fd, link_out);
}

static void bpftime_cuda_detach(void *link) {
    bpftime_cuda_detach_real(link);
}

/* GPU device attachment configuration */
struct gpu_device_config {
    const char *kernel_name;    /* CUDA kernel to attach (mangled name) */
    int attach_entry;           /* Attach kprobe (entry) */
    int attach_exit;            /* Attach kretprobe (exit) */
    void *entry_link;           /* Entry probe link handle */
    void *exit_link;            /* Exit probe link handle */
};

/* Global state for GPU device monitoring */
static struct {
    struct bpf_object *device_obj;  /* GPU device eBPF object */
    struct bpf_program *entry_prog; /* Kernel entry probe */
    struct bpf_program *exit_prog;  /* Kernel exit probe */
    int num_targets;                /* Number of target kernels */
    struct gpu_device_config *targets;  /* Target kernel configurations */
    int enabled;                    /* Device monitoring enabled */
} gpu_device_state = {0};

/*
 * Initialize GPU device monitoring subsystem
 * Must be called after host-side BPF programs are loaded
 * 
 * Phase 1 MVP: ctx parameter is unused (reserved for Phase 2 bpftime integration)
 */
int gpu_device_init(struct gpu_bpf_ctx *ctx)
{
    int ret;

    /* Phase 1 MVP: Context not required for stub implementation */
    (void)ctx;  /* Suppress unused parameter warning */

    GPU_LOG_INFO("Initializing GPU device monitoring (Phase 1 MVP)");

    /* Initialize bpftime CUDA attachment */
    ret = bpftime_cuda_init();
    if (ret < 0) {
        GPU_LOG_WARN("bpftime CUDA init failed: %d (GPU device monitoring disabled)", ret);
        return -ENOTSUP;
    }

    gpu_device_state.enabled = 1;
    GPU_LOG_INFO("✅ GPU device monitoring initialized");

    return 0;
}

/*
 * Load GPU device-side eBPF programs
 * These programs will run INSIDE GPU kernels
 */
int gpu_device_load_programs(const char *obj_path)
{
    struct bpf_object *obj;
    int ret;

    if (!gpu_device_state.enabled) {
        GPU_LOG_INFO("GPU device monitoring disabled, skipping program load");
        return 0;
    }

    GPU_LOG_INFO("Loading GPU device eBPF programs from %s", obj_path);

    /* Open and load device-side BPF object */
    obj = bpf_object__open(obj_path);
    if (!obj) {
        GPU_LOG_ERR("Failed to open GPU device BPF object: %s", strerror(errno));
        return -errno;
    }

    ret = bpf_object__load(obj);
    if (ret < 0) {
        GPU_LOG_ERR("Failed to load GPU device BPF object: %d", ret);
        bpf_object__close(obj);
        return ret;
    }

    /* Find GPU kernel entry/exit probe programs */
    gpu_device_state.entry_prog = bpf_object__find_program_by_name(obj, "gpu_trace_kernel_entry");
    if (!gpu_device_state.entry_prog) {
        GPU_LOG_WARN("GPU kernel entry probe not found in object");
    }

    gpu_device_state.exit_prog = bpf_object__find_program_by_name(obj, "gpu_trace_kernel_exit");
    if (!gpu_device_state.exit_prog) {
        GPU_LOG_WARN("GPU kernel exit probe not found in object");
    }

    gpu_device_state.device_obj = obj;

    GPU_LOG_INFO("✅ GPU device eBPF programs loaded");
    return 0;
}

/*
 * Attach GPU device probes to target CUDA kernel
 * 
 * @param kernel_name: CUDA kernel function name (mangled C++ name)
 *                     Example: "_Z9vectorAddPKfS0_Pf" for vectorAdd(float*, float*, float*)
 * @param attach_entry: 1 to attach entry probe (kprobe)
 * @param attach_exit: 1 to attach exit probe (kretprobe)
 * 
 * Returns: 0 on success, negative on error
 */
int gpu_device_attach_kernel(const char *kernel_name, int attach_entry, int attach_exit)
{
    struct gpu_device_config *config;
    int ret;

    if (!gpu_device_state.enabled) {
        GPU_LOG_INFO("GPU device monitoring disabled, skipping attachment");
        return 0;
    }

    if (!kernel_name) {
        GPU_LOG_ERR("Invalid kernel name for attachment");
        return -EINVAL;
    }

    GPU_LOG_INFO("Attaching GPU probes to kernel: %s (entry=%d, exit=%d)",
                 kernel_name, attach_entry, attach_exit);

    /* Allocate configuration for this target */
    gpu_device_state.num_targets++;
    gpu_device_state.targets = realloc(gpu_device_state.targets,
                                       gpu_device_state.num_targets * sizeof(*config));
    if (!gpu_device_state.targets) {
        GPU_LOG_ERR("Failed to allocate target config");
        return -ENOMEM;
    }

    config = &gpu_device_state.targets[gpu_device_state.num_targets - 1];
    memset(config, 0, sizeof(*config));
    config->kernel_name = strdup(kernel_name);
    config->attach_entry = attach_entry;
    config->attach_exit = attach_exit;

    /* Attach entry probe (kprobe) if requested */
    if (attach_entry && gpu_device_state.entry_prog) {
        int entry_fd = bpf_program__fd(gpu_device_state.entry_prog);
        ret = bpftime_cuda_attach_kprobe(kernel_name, entry_fd, &config->entry_link);
        if (ret < 0) {
            GPU_LOG_WARN("Failed to attach GPU entry probe to %s: %d", kernel_name, ret);
        } else {
            GPU_LOG_INFO("✅ GPU entry probe attached to %s", kernel_name);
        }
    }

    /* Attach exit probe (kretprobe) if requested */
    if (attach_exit && gpu_device_state.exit_prog) {
        int exit_fd = bpf_program__fd(gpu_device_state.exit_prog);
        ret = bpftime_cuda_attach_kretprobe(kernel_name, exit_fd, &config->exit_link);
        if (ret < 0) {
            GPU_LOG_WARN("Failed to attach GPU exit probe to %s: %d", kernel_name, ret);
        } else {
            GPU_LOG_INFO("✅ GPU exit probe attached to %s", kernel_name);
        }
    }

    return 0;
}

/*
 * Detach all GPU device probes and cleanup
 */
void gpu_device_cleanup(void)
{
    int i;

    if (!gpu_device_state.enabled)
        return;

    GPU_LOG_INFO("Cleaning up GPU device monitoring");

    /* Detach all target kernels */
    for (i = 0; i < gpu_device_state.num_targets; i++) {
        struct gpu_device_config *config = &gpu_device_state.targets[i];

        if (config->entry_link) {
            bpftime_cuda_detach(config->entry_link);
            config->entry_link = NULL;
        }

        if (config->exit_link) {
            bpftime_cuda_detach(config->exit_link);
            config->exit_link = NULL;
        }

        free((void *)config->kernel_name);
    }

    free(gpu_device_state.targets);
    gpu_device_state.targets = NULL;
    gpu_device_state.num_targets = 0;

    /* Close device BPF object */
    if (gpu_device_state.device_obj) {
        bpf_object__close(gpu_device_state.device_obj);
        gpu_device_state.device_obj = NULL;
    }

    /* Cleanup bpftime */
    bpftime_cuda_cleanup();

    gpu_device_state.enabled = 0;
    GPU_LOG_INFO("✅ GPU device monitoring cleaned up");
}

/*
 * Get file descriptor for GPU device events ringbuffer
 * Used by Go agent to read per-thread exit events
 */
int gpu_device_get_events_fd(void)
{
    struct bpf_map *map;

    if (!gpu_device_state.device_obj)
        return -1;

    map = bpf_object__find_map_by_name(gpu_device_state.device_obj, "gpu_events");
    if (!map)
        return -1;

    return bpf_map__fd(map);
}

/*
 * Phase 1 MVP Auto-Attach Helper
 * Automatically attach to common CUDA kernels by scanning loaded libraries
 * 
 * For MVP, we use a hardcoded list of common kernel name patterns.
 * Phase 2 will add dynamic kernel discovery via CUDA runtime API.
 */
int gpu_device_auto_attach(void)
{
    /* Phase 1: Hardcoded list of common kernels to monitor
     * Users can customize this list via configuration file
     */
    const char *common_kernels[] = {
        "_Z9vectorAddPKfS0_Pf",         /* vectorAdd(float*, float*, float*) */
        "_Z11matrixMultPKfS0_Pf",       /* matrixMult(...) */
        "_Z6reduceIfEPT_PKfS2_",        /* reduce<float>(...) */
        "_Z13matmul_kernelPfS_S_i",     /* matmul_kernel(float*, float*, float*, int) - simple_gpu_load.cu */
        NULL
    };

    int i;
    int attached_count = 0;

    GPU_LOG_INFO("Auto-attaching GPU probes to common kernels");

    for (i = 0; common_kernels[i]; i++) {
        /* Attach both entry and exit probes for comprehensive monitoring */
        if (gpu_device_attach_kernel(common_kernels[i], 1, 1) == 0) {
            attached_count++;
        }
    }

    GPU_LOG_INFO("Auto-attached GPU probes to %d kernels", attached_count);
    return attached_count;
}

#else /* !ENABLE_GPU_DEVICE */

/* Stub implementations when GPU device monitoring is disabled */

int gpu_device_init(struct gpu_bpf_ctx *ctx)
{
    GPU_LOG_INFO("GPU device monitoring not compiled (ENABLE_GPU_DEVICE=0)");
    return 0;
}

int gpu_device_load_programs(const char *obj_path)
{
    return 0;
}

int gpu_device_attach_kernel(const char *kernel_name, int attach_entry, int attach_exit)
{
    return 0;
}

void gpu_device_cleanup(void)
{
}

int gpu_device_get_events_fd(void)
{
    return -1;
}

int gpu_device_auto_attach(void)
{
    return 0;
}

#endif /* ENABLE_GPU_DEVICE */

/*
 * Public API summary for gpu_device_loader:
 * 
 * 1. gpu_device_init() - Initialize bpftime and GPU monitoring
 * 2. gpu_device_load_programs() - Load device-side eBPF programs
 * 3. gpu_device_attach_kernel() - Attach probes to specific kernel
 * 4. gpu_device_auto_attach() - Auto-attach to common kernels
 * 5. gpu_device_get_events_fd() - Get ringbuffer FD for event polling
 * 6. gpu_device_cleanup() - Cleanup and detach all probes
 * 
 * Usage example:
 *   gpu_device_init(&ctx);
 *   gpu_device_load_programs("gpu_device_trace.o");
 *   gpu_device_auto_attach();
 *   
 *   // Poll events from gpu_device_get_events_fd()
 *   
 *   gpu_device_cleanup();
 */
