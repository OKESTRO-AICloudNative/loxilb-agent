/*
 * simple_gpu_load.cu - Basic GPU load test for loxilb GPU agent validation
 *
 * This program creates configurable GPU load through matrix multiplication
 * to test basic GPU utilization monitoring by the GPU agent.
 */

#include <cuda_runtime.h>
#include <cublas_v2.h>
#include <iostream>
#include <chrono>
#include <thread>
#include <string>
#include <getopt.h>

struct TestConfig {
    int duration_seconds = 30;
    std::string intensity = "medium";  // low, medium, high
    int matrix_size = 1024;
    bool verbose = false;
};

// CUDA kernel for matrix multiplication
__global__ void matmul_kernel(float* A, float* B, float* C, int N) {
    int row = blockIdx.y * blockDim.y + threadIdx.y;
    int col = blockIdx.x * blockDim.x + threadIdx.x;

    if (row < N && col < N) {
        float sum = 0.0f;
        for (int k = 0; k < N; k++) {
            sum += A[row * N + k] * B[k * N + col];
        }
        C[row * N + col] = sum;
    }
}

class GPULoadTester {
private:
    TestConfig config;
    float *d_A, *d_B, *d_C;
    float *h_A, *h_B, *h_C;
    size_t matrix_bytes;

public:
    GPULoadTester(const TestConfig& cfg) : config(cfg) {
        matrix_bytes = config.matrix_size * config.matrix_size * sizeof(float);

        // Allocate host memory
        h_A = (float*)malloc(matrix_bytes);
        h_B = (float*)malloc(matrix_bytes);
        h_C = (float*)malloc(matrix_bytes);

        // Initialize matrices
        for (int i = 0; i < config.matrix_size * config.matrix_size; i++) {
            h_A[i] = static_cast<float>(rand()) / RAND_MAX;
            h_B[i] = static_cast<float>(rand()) / RAND_MAX;
        }

        // Allocate GPU memory
        cudaMalloc(&d_A, matrix_bytes);
        cudaMalloc(&d_B, matrix_bytes);
        cudaMalloc(&d_C, matrix_bytes);

        // Copy to GPU
        cudaMemcpy(d_A, h_A, matrix_bytes, cudaMemcpyHostToDevice);
        cudaMemcpy(d_B, h_B, matrix_bytes, cudaMemcpyHostToDevice);

        if (config.verbose) {
            std::cout << "GPU memory allocated: " << (matrix_bytes * 3) / (1024*1024) << " MB" << std::endl;
        }
    }

    ~GPULoadTester() {
        cudaFree(d_A);
        cudaFree(d_B);
        cudaFree(d_C);
        free(h_A);
        free(h_B);
        free(h_C);
    }

    void run_test() {
        auto start_time = std::chrono::steady_clock::now();
        auto end_time = start_time + std::chrono::seconds(config.duration_seconds);

        // Configure intensity (affects computation frequency and complexity)
        int iterations_per_batch;
        int sleep_ms_between_batches;

        if (config.intensity == "low") {
            iterations_per_batch = 1;
            sleep_ms_between_batches = 100;
        } else if (config.intensity == "high") {
            iterations_per_batch = 10;
            sleep_ms_between_batches = 10;
        } else { // medium
            iterations_per_batch = 5;
            sleep_ms_between_batches = 50;
        }

        dim3 blockSize(16, 16);
        dim3 gridSize((config.matrix_size + blockSize.x - 1) / blockSize.x,
                     (config.matrix_size + blockSize.y - 1) / blockSize.y);

        std::cout << "Starting GPU load test:" << std::endl;
        std::cout << "  Duration: " << config.duration_seconds << " seconds" << std::endl;
        std::cout << "  Intensity: " << config.intensity << std::endl;
        std::cout << "  Matrix size: " << config.matrix_size << "x" << config.matrix_size << std::endl;
        std::cout << "  GPU memory used: " << (matrix_bytes * 3) / (1024*1024) << " MB" << std::endl;
        std::cout << std::endl;

        int batch_count = 0;
        while (std::chrono::steady_clock::now() < end_time) {
            // Execute matrix multiplication iterations
            for (int i = 0; i < iterations_per_batch; i++) {
                matmul_kernel<<<gridSize, blockSize>>>(d_A, d_B, d_C, config.matrix_size);
            }

            // Synchronize to ensure GPU work is submitted
            cudaDeviceSynchronize();

            batch_count++;
            if (config.verbose && (batch_count % 10 == 0)) {
                auto elapsed = std::chrono::duration_cast<std::chrono::seconds>(
                    std::chrono::steady_clock::now() - start_time).count();
                std::cout << "Batch " << batch_count << " completed (elapsed: " << elapsed << "s)" << std::endl;
            }

            // Sleep between batches to control load
            std::this_thread::sleep_for(std::chrono::milliseconds(sleep_ms_between_batches));
        }

        std::cout << "Test completed. Total batches: " << batch_count << std::endl;

        // Verify result (optional)
        cudaMemcpy(h_C, d_C, matrix_bytes, cudaMemcpyDeviceToHost);
        std::cout << "Result verification: C[0][0] = " << h_C[0] << std::endl;
    }
};

void print_usage(const char* program_name) {
    std::cout << "Usage: " << program_name << " [options]" << std::endl;
    std::cout << "Options:" << std::endl;
    std::cout << "  -d, --duration SECONDS    Test duration in seconds (default: 30)" << std::endl;
    std::cout << "  -i, --intensity LEVEL     Intensity level: low, medium, high (default: medium)" << std::endl;
    std::cout << "  -s, --size SIZE           Matrix size (default: 1024)" << std::endl;
    std::cout << "  -v, --verbose             Verbose output" << std::endl;
    std::cout << "  -h, --help                Show this help" << std::endl;
    std::cout << std::endl;
    std::cout << "Example: " << program_name << " --duration 60 --intensity high --verbose" << std::endl;
}

int main(int argc, char* argv[]) {
    TestConfig config;

    static struct option long_options[] = {
        {"duration", required_argument, 0, 'd'},
        {"intensity", required_argument, 0, 'i'},
        {"size", required_argument, 0, 's'},
        {"verbose", no_argument, 0, 'v'},
        {"help", no_argument, 0, 'h'},
        {0, 0, 0, 0}
    };

    int c;
    while ((c = getopt_long(argc, argv, "d:i:s:vh", long_options, nullptr)) != -1) {
        switch (c) {
            case 'd':
                config.duration_seconds = std::atoi(optarg);
                break;
            case 'i':
                config.intensity = optarg;
                break;
            case 's':
                config.matrix_size = std::atoi(optarg);
                break;
            case 'v':
                config.verbose = true;
                break;
            case 'h':
                print_usage(argv[0]);
                return 0;
            default:
                print_usage(argv[0]);
                return 1;
        }
    }

    // Validate intensity
    if (config.intensity != "low" && config.intensity != "medium" && config.intensity != "high") {
        std::cerr << "Error: Invalid intensity level. Use low, medium, or high." << std::endl;
        return 1;
    }

    // Initialize CUDA
    int device_count;
    cudaGetDeviceCount(&device_count);
    if (device_count == 0) {
        std::cerr << "Error: No CUDA devices found." << std::endl;
        return 1;
    }

    cudaDeviceProp prop;
    cudaGetDeviceProperties(&prop, 0);
    std::cout << "Using GPU: " << prop.name << std::endl;
    std::cout << "GPU Memory: " << prop.totalGlobalMem / (1024*1024) << " MB" << std::endl;
    std::cout << std::endl;

    try {
        GPULoadTester tester(config);
        tester.run_test();
    } catch (const std::exception& e) {
        std::cerr << "Error: " << e.what() << std::endl;
        return 1;
    }

    return 0;
}