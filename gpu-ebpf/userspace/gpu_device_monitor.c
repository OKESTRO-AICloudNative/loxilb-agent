// SPDX-License-Identifier: (LGPL-2.1 OR BSD-2-Clause)
/*
 * gpu_device_monitor.c: Standalone bpftime server for GPU device monitoring
 * Copyright (c) 2024-2025 LoxiLB Authors
 * 
 * Based on: 3rdparty/bpftime/example/gpu/cuda-counter/cuda_probe.c
 * 
 * Usage:
 *   LD_PRELOAD=~/.bpftime/lib/libbpftime-syscall-server.so \
 *     ./gpu_device_monitor
 * 
 * This program:
 * 1. Loads gpu_device_trace.bpf.c via bpftime
 * 2. Creates /dev/shm/bpftime_maps_shm (shared memory)
 * 3. Prints GPU kernel statistics every second
 * 4. Keeps running until Ctrl-C
 * 
 * The loxilb-ebpf-agent reads from the shared memory maps.
 */

#include <signal.h>
#include <stdio.h>
#include <time.h>
#include <stdint.h>
#include <sys/resource.h>
#include <bpf/libbpf.h>
#include <bpf/bpf.h>
#include <unistd.h>
#include <stdlib.h>
#include <errno.h>
#include <string.h>
#include <inttypes.h>

/* Include generated skeleton header */
#include "./.output/gpu_device_trace.skel.h"

#define warn(...) fprintf(stderr, "[WARN] " __VA_ARGS__)
#define info(...) fprintf(stdout, "[INFO] " __VA_ARGS__)

static volatile bool exiting = false;

static int libbpf_print_fn(enum libbpf_print_level level, const char *format,
			   va_list args)
{
	if (level == LIBBPF_DEBUG)
		return 0;  /* Skip debug messages */
	return vfprintf(stderr, format, args);
}

static void sig_handler(int sig)
{
	exiting = true;
	info("Received signal %d, exiting...\n", sig);
}

/*
 * Print GPU kernel statistics from eBPF maps
 * This reads the same maps that loxilb-ebpf-agent will read
 */
static int print_gpu_stats(struct gpu_device_trace_bpf *skel)
{
	time_t t;
	struct tm *tm;
	char ts[32];
	uint32_t key = 0, *prev_key = NULL;
	uint64_t value;
	int err = 0;
	int fd;

	time(&t);
	tm = localtime(&t);
	strftime(ts, sizeof(ts), "%Y-%m-%d %H:%M:%S", tm);

	printf("\n=== %s ===\n", ts);

	/* Read kernel execution time map */
	fd = bpf_map__fd(skel->maps.kernel_exec_time);
	if (fd < 0) {
		warn("Failed to get kernel_exec_time map FD\n");
		return -1;
	}

	printf("GPU Kernel Execution Stats:\n");
	printf("%-10s  %-20s\n", "PID", "Total Time (ns)");
	printf("----------------------------------------\n");

	prev_key = NULL;
	while (1) {
		err = bpf_map_get_next_key(fd, prev_key, &key);
		if (err) {
			if (errno == ENOENT) {
				err = 0;
				break;
			}
			warn("bpf_map_get_next_key failed: %s\n", strerror(errno));
			return err;
		}

		err = bpf_map_lookup_elem(fd, &key, &value);
		if (err) {
			warn("bpf_map_lookup_elem failed: %s\n", strerror(errno));
			return err;
		}

		printf("%-10" PRIu32 "  %-20" PRIu64 "\n", key, value);
		prev_key = &key;
	}

	/* Read kernel call count map */
	fd = bpf_map__fd(skel->maps.call_count);
	if (fd < 0) {
		warn("Failed to get call_count map FD\n");
		return -1;
	}

	printf("\nGPU Kernel Call Counts:\n");
	printf("%-10s  %-20s\n", "PID", "Calls");
	printf("----------------------------------------\n");

	prev_key = NULL;
	while (1) {
		err = bpf_map_get_next_key(fd, prev_key, &key);
		if (err) {
			if (errno == ENOENT) {
				err = 0;
				break;
			}
			warn("bpf_map_get_next_key failed: %s\n", strerror(errno));
			return err;
		}

		err = bpf_map_lookup_elem(fd, &key, &value);
		if (err) {
			warn("bpf_map_lookup_elem failed: %s\n", strerror(errno));
			return err;
		}

		printf("%-10" PRIu32 "  %-20" PRIu64 "\n", key, value);
		prev_key = &key;
	}

	fflush(stdout);
	return err;
}

int main(int argc, char **argv)
{
	struct gpu_device_trace_bpf *skel;
	int err;

	info("GPU Device Monitor starting...\n");
	info("Phase 0: CUDA counter adaptation\n");
	info("Press Ctrl-C to exit\n\n");

	/* Set up libbpf errors and debug info callback */
	libbpf_set_print(libbpf_print_fn);

	/* Cleaner handling of Ctrl-C */
	signal(SIGINT, sig_handler);
	signal(SIGTERM, sig_handler);

	/* Load and verify BPF application */
	info("Opening eBPF skeleton...\n");
	skel = gpu_device_trace_bpf__open();
	if (!skel) {
		warn("Failed to open eBPF skeleton: errno=%d (%s)\n", errno, strerror(errno));
		return 1;
	}
	info("✅ Skeleton opened successfully\n");

	info("Loading eBPF programs...\n");
	fflush(stdout);
	err = gpu_device_trace_bpf__load(skel);
	if (err) {
		warn("Failed to load eBPF skeleton: err=%d errno=%d (%s)\n", err, errno, strerror(errno));
		goto cleanup;
	}
	info("✅ Programs loaded successfully\n");

	/* Attach BPF programs to GPU kernels */
	info("Attaching eBPF probes to GPU kernels...\n");
	fflush(stdout);
	err = gpu_device_trace_bpf__attach(skel);
	if (err) {
		warn("Failed to attach eBPF skeleton: %d\n", err);
		goto cleanup;
	}

	info("✅ GPU device monitor ready!\n");
	info("✅ Shared memory: /dev/shm/bpftime_maps_shm\n");
	info("✅ Waiting for CUDA applications...\n\n");

	/* Main loop: print stats every second */
	while (!exiting) {
		sleep(1);
		err = print_gpu_stats(skel);
		if (err) {
			warn("Failed to print stats: %d\n", err);
		}
	}

cleanup:
	info("\nCleaning up...\n");
	gpu_device_trace_bpf__destroy(skel);
	info("GPU device monitor stopped\n");

	return err < 0 ? -err : 0;
}
