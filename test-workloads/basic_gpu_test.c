/*
 * basic_gpu_test.c - Simple CPU-based test for systems without CUDA
 *
 * This program provides basic testing capabilities for the GPU agent
 * even on systems without NVIDIA GPUs or CUDA toolkit.
 */

#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
#include <string.h>
#include <time.h>
#include <sys/types.h>
#include <signal.h>

struct BasicTestConfig {
    int duration_seconds;
    int process_count;
    int verbose;
};

void simulate_gpu_process(int process_id, int duration) {
    printf("Process %d: Simulating GPU workload for %d seconds...\n", process_id, duration);

    time_t start_time = time(NULL);
    time_t end_time = start_time + duration;

    // Simulate some CPU work to appear as an active process
    while (time(NULL) < end_time) {
        // Light CPU work
        volatile int sum = 0;
        for (int i = 0; i < 1000000; i++) {
            sum += i % 100;
        }

        // Sleep to avoid consuming too much CPU
        usleep(100000);  // 100ms
    }

    printf("Process %d: Completed simulation\n", process_id);
}

void print_usage(const char* program_name) {
    printf("Usage: %s [options]\n", program_name);
    printf("Options:\n");
    printf("  -d, --duration SECONDS    Test duration in seconds (default: 30)\n");
    printf("  -p, --processes COUNT     Number of simulated processes (default: 2)\n");
    printf("  -v, --verbose             Verbose output\n");
    printf("  -h, --help                Show this help\n");
    printf("\n");
    printf("This test simulates multiple processes that might use GPU resources\n");
    printf("to test the GPU agent's process tracking capabilities.\n");
}

int main(int argc, char* argv[]) {
    struct BasicTestConfig config = {
        .duration_seconds = 30,
        .process_count = 2,
        .verbose = 0
    };

    // Simple argument parsing
    for (int i = 1; i < argc; i++) {
        if (strcmp(argv[i], "-d") == 0 || strcmp(argv[i], "--duration") == 0) {
            if (i + 1 < argc) {
                config.duration_seconds = atoi(argv[++i]);
            }
        } else if (strcmp(argv[i], "-p") == 0 || strcmp(argv[i], "--processes") == 0) {
            if (i + 1 < argc) {
                config.process_count = atoi(argv[++i]);
            }
        } else if (strcmp(argv[i], "-v") == 0 || strcmp(argv[i], "--verbose") == 0) {
            config.verbose = 1;
        } else if (strcmp(argv[i], "-h") == 0 || strcmp(argv[i], "--help") == 0) {
            print_usage(argv[0]);
            return 0;
        }
    }

    printf("=== Basic GPU Agent Test (No CUDA Required) ===\n");
    printf("Duration: %d seconds\n", config.duration_seconds);
    printf("Simulated processes: %d\n", config.process_count);
    printf("PID: %d\n", getpid());
    printf("\n");

    if (config.process_count == 1) {
        // Single process mode
        simulate_gpu_process(0, config.duration_seconds);
    } else {
        // Multi-process mode
        pid_t child_pids[config.process_count];

        for (int i = 0; i < config.process_count; i++) {
            pid_t pid = fork();
            if (pid == 0) {
                // Child process
                simulate_gpu_process(i, config.duration_seconds);
                exit(0);
            } else if (pid > 0) {
                // Parent process
                child_pids[i] = pid;
                printf("Started process %d with PID %d\n", i, pid);
            } else {
                perror("fork failed");
                return 1;
            }

            // Small delay between process starts
            usleep(500000);  // 500ms
        }

        // Wait for all child processes
        for (int i = 0; i < config.process_count; i++) {
            int status;
            waitpid(child_pids[i], &status, 0);
            if (config.verbose) {
                printf("Process %d (PID %d) completed\n", i, child_pids[i]);
            }
        }
    }

    printf("\nBasic test completed. Check GPU agent metrics for process tracking.\n");
    printf("Monitoring commands:\n");
    printf("  curl -s http://localhost:9090/metrics | grep gpu_process\n");
    printf("  sudo bpftool map dump name gpu_proc_stats_map\n");

    return 0;
}