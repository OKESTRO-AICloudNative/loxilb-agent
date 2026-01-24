#include <cuda_runtime.h>
#include <stdio.h>
#include <unistd.h>

int main() {
    printf("🧪 Minimal CUDA Test for eBPF Monitoring\n");
    printf("PID: %d\n", getpid());

    cudaError_t error;
    void *gpu_ptr;
    size_t size = 64 * 1024 * 1024; // 64MB

    printf("Testing CUDA memory operations...\n");

    for (int i = 0; i < 3; i++) {
        printf("\n--- Iteration %d/3 ---\n", i + 1);

        // This should trigger the eBPF kprobe on cudaMalloc
        printf("Calling cudaMalloc for %zu MB...\n", size / (1024 * 1024));
        error = cudaMalloc(&gpu_ptr, size);

        if (error != cudaSuccess) {
            printf("cudaMalloc failed: %s\n", cudaGetErrorString(error));
            return 1;
        }

        printf("GPU memory allocated at %p\n", gpu_ptr);
        printf("Waiting 3 seconds for eBPF capture...\n");
        sleep(3);

        // This should trigger the eBPF kprobe on cudaFree
        printf("Calling cudaFree...\n");
        error = cudaFree(gpu_ptr);

        if (error != cudaSuccess) {
            printf("cudaFree failed: %s\n", cudaGetErrorString(error));
            return 1;
        }

        printf("GPU memory freed\n");
        sleep(2);
    }

    printf("\n✅ CUDA operations completed!\n");
    printf("Check eBPF maps for process %d:\n", getpid());
    printf("  sudo bpftool map dump id 155\n");

    return 0;
}