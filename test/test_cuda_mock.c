#include <stdio.h>
#include <unistd.h>
#include <stdlib.h>

// Mock CUDA functions for local testing
typedef enum {
    cudaSuccess = 0,
    cudaErrorInvalidValue = 1
} cudaError_t;

const char* cudaGetErrorString(cudaError_t error) {
    switch (error) {
        case cudaSuccess: return "no error";
        case cudaErrorInvalidValue: return "invalid argument";
        default: return "unknown error";
    }
}

cudaError_t cudaMalloc(void **devPtr, size_t size) {
    printf("  [MOCK] cudaMalloc called: size=%zu bytes\n", size);
    *devPtr = (void*)0xDEADBEEF;  // Mock GPU pointer
    return cudaSuccess;
}

cudaError_t cudaFree(void *devPtr) {
    printf("  [MOCK] cudaFree called: ptr=%p\n", devPtr);
    return cudaSuccess;
}

int main() {
    printf("🧪 CUDA Test for eBPF Monitoring (Mock Mode)\n");
    printf("PID: %d\n", getpid());
    printf("NOTE: This is a mock version for systems without CUDA\n\n");

    cudaError_t error;
    void *gpu_ptr;
    size_t size = 64 * 1024 * 1024; // 64MB

    printf("Testing CUDA memory operations...\n");

    for (int i = 0; i < 3; i++) {
        printf("\n--- Iteration %d/3 ---\n", i + 1);

        // This would trigger the eBPF kprobe on cudaMalloc (if real)
        printf("Calling cudaMalloc for %zu MB...\n", size / (1024 * 1024));
        error = cudaMalloc(&gpu_ptr, size);

        if (error != cudaSuccess) {
            printf("cudaMalloc failed: %s\n", cudaGetErrorString(error));
            return 1;
        }

        printf("GPU memory allocated at %p\n", gpu_ptr);
        printf("Waiting 1 second for eBPF capture...\n");
        sleep(1);

        // This would trigger the eBPF kprobe on cudaFree (if real)
        printf("Calling cudaFree...\n");
        error = cudaFree(gpu_ptr);

        if (error != cudaSuccess) {
            printf("cudaFree failed: %s\n", cudaGetErrorString(error));
            return 1;
        }

        printf("GPU memory freed\n");
        sleep(1);
    }

    printf("\n✅ CUDA operations completed!\n");
    printf("On a real GPU system with eBPF, check maps for process %d:\n", getpid());
    printf("  sudo bpftool map dump id <map_id>\n");

    return 0;
}