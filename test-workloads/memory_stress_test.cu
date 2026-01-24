/*
 * memory_stress_test.cu - GPU memory stress test for loxilb GPU agent validation
 *
 * This program tests various GPU memory allocation/deallocation patterns
 * to validate the GPU agent's memory tracking capabilities.
 */

#include <cuda_runtime.h>
#include <iostream>
#include <vector>
#include <chrono>
#include <thread>
#include <random>
#include <getopt.h>

struct MemoryTestConfig {
    size_t alloc_size_mb = 512;
    std::string pattern = "sequential";  // sequential, random, burst
    int duration_seconds = 60;
    bool verbose = false;
    int max_allocations = 10;
};

class GPUMemoryStressTester {
private:
    MemoryTestConfig config;
    std::vector<void*> allocated_ptrs;
    std::mt19937 rng;

public:
    GPUMemoryStressTester(const MemoryTestConfig& cfg) : config(cfg), rng(std::random_device{}()) {}

    ~GPUMemoryStressTester() {
        cleanup_all_allocations();
    }

    void cleanup_all_allocations() {
        for (void* ptr : allocated_ptrs) {
            if (ptr) {
                cudaFree(ptr);
            }
        }
        allocated_ptrs.clear();
    }

    size_t get_free_memory() {
        size_t free_mem, total_mem;
        cudaMemGetInfo(&free_mem, &total_mem);
        return free_mem;
    }

    size_t get_used_memory() {
        size_t free_mem, total_mem;
        cudaMemGetInfo(&free_mem, &total_mem);
        return total_mem - free_mem;
    }

    bool allocate_memory_chunk(size_t size_bytes) {
        void* ptr;
        cudaError_t result = cudaMalloc(&ptr, size_bytes);
        if (result == cudaSuccess) {
            allocated_ptrs.push_back(ptr);

            // Initialize memory with pattern to ensure actual allocation
            cudaMemset(ptr, 0xAA, size_bytes);

            if (config.verbose) {
                std::cout << "Allocated " << size_bytes / (1024*1024) << " MB. "
                         << "Total allocations: " << allocated_ptrs.size()
                         << ", Used memory: " << get_used_memory() / (1024*1024) << " MB" << std::endl;
            }
            return true;
        } else {
            if (config.verbose) {
                std::cout << "Allocation failed: " << cudaGetErrorString(result) << std::endl;
            }
            return false;
        }
    }

    void free_random_allocation() {
        if (allocated_ptrs.empty()) return;

        std::uniform_int_distribution<size_t> dist(0, allocated_ptrs.size() - 1);
        size_t index = dist(rng);

        cudaFree(allocated_ptrs[index]);
        allocated_ptrs.erase(allocated_ptrs.begin() + index);

        if (config.verbose) {
            std::cout << "Freed allocation. Remaining allocations: " << allocated_ptrs.size()
                     << ", Used memory: " << get_used_memory() / (1024*1024) << " MB" << std::endl;
        }
    }

    void run_sequential_pattern() {
        std::cout << "Running sequential allocation/deallocation pattern..." << std::endl;

        auto start_time = std::chrono::steady_clock::now();
        auto end_time = start_time + std::chrono::seconds(config.duration_seconds);

        size_t chunk_size = config.alloc_size_mb * 1024 * 1024;
        int cycle = 0;

        while (std::chrono::steady_clock::now() < end_time) {
            // Allocation phase
            std::cout << "Cycle " << cycle << ": Allocating memory..." << std::endl;

            for (int i = 0; i < config.max_allocations &&
                 std::chrono::steady_clock::now() < end_time; i++) {
                if (!allocate_memory_chunk(chunk_size)) {
                    std::cout << "Allocation limit reached after " << i << " allocations" << std::endl;
                    break;
                }
                std::this_thread::sleep_for(std::chrono::milliseconds(500));
            }

            std::this_thread::sleep_for(std::chrono::seconds(2));

            // Deallocation phase
            std::cout << "Cycle " << cycle << ": Freeing memory..." << std::endl;
            cleanup_all_allocations();

            std::this_thread::sleep_for(std::chrono::seconds(1));
            cycle++;
        }
    }

    void run_random_pattern() {
        std::cout << "Running random allocation/deallocation pattern..." << std::endl;

        auto start_time = std::chrono::steady_clock::now();
        auto end_time = start_time + std::chrono::seconds(config.duration_seconds);

        size_t base_chunk_size = config.alloc_size_mb * 1024 * 1024;
        std::uniform_int_distribution<int> action_dist(0, 1);  // 0=allocate, 1=free
        std::uniform_real_distribution<float> size_mult_dist(0.1f, 2.0f);

        while (std::chrono::steady_clock::now() < end_time) {
            int action = action_dist(rng);

            if (action == 0 && allocated_ptrs.size() < config.max_allocations) {
                // Allocate with random size
                float size_multiplier = size_mult_dist(rng);
                size_t chunk_size = static_cast<size_t>(base_chunk_size * size_multiplier);
                allocate_memory_chunk(chunk_size);
            } else if (action == 1 && !allocated_ptrs.empty()) {
                // Free random allocation
                free_random_allocation();
            }

            std::this_thread::sleep_for(std::chrono::milliseconds(200));
        }
    }

    void run_burst_pattern() {
        std::cout << "Running burst allocation pattern..." << std::endl;

        auto start_time = std::chrono::steady_clock::now();
        auto end_time = start_time + std::chrono::seconds(config.duration_seconds);

        size_t chunk_size = config.alloc_size_mb * 1024 * 1024;
        int burst_cycle = 0;

        while (std::chrono::steady_clock::now() < end_time) {
            std::cout << "Burst " << burst_cycle << ": Rapid allocation phase..." << std::endl;

            // Burst allocation phase (rapid allocations)
            for (int i = 0; i < config.max_allocations &&
                 std::chrono::steady_clock::now() < end_time; i++) {
                if (!allocate_memory_chunk(chunk_size)) {
                    break;
                }
                std::this_thread::sleep_for(std::chrono::milliseconds(50));  // Fast allocations
            }

            // Hold phase
            std::cout << "Burst " << burst_cycle << ": Holding allocations..." << std::endl;
            std::this_thread::sleep_for(std::chrono::seconds(5));

            // Rapid deallocation phase
            std::cout << "Burst " << burst_cycle << ": Rapid deallocation..." << std::endl;
            cleanup_all_allocations();

            // Idle phase
            std::cout << "Burst " << burst_cycle << ": Idle phase..." << std::endl;
            std::this_thread::sleep_for(std::chrono::seconds(3));

            burst_cycle++;
        }
    }

    void run_test() {
        cudaDeviceProp prop;
        cudaGetDeviceProperties(&prop, 0);
        std::cout << "GPU: " << prop.name << std::endl;
        std::cout << "Total GPU Memory: " << prop.totalGlobalMem / (1024*1024) << " MB" << std::endl;
        std::cout << "Free GPU Memory: " << get_free_memory() / (1024*1024) << " MB" << std::endl;
        std::cout << std::endl;

        if (config.pattern == "sequential") {
            run_sequential_pattern();
        } else if (config.pattern == "random") {
            run_random_pattern();
        } else if (config.pattern == "burst") {
            run_burst_pattern();
        }

        std::cout << "\nTest completed. Final cleanup..." << std::endl;
        cleanup_all_allocations();
        std::cout << "Final used memory: " << get_used_memory() / (1024*1024) << " MB" << std::endl;
    }
};

void print_usage(const char* program_name) {
    std::cout << "Usage: " << program_name << " [options]" << std::endl;
    std::cout << "Options:" << std::endl;
    std::cout << "  -s, --alloc-size SIZE     Allocation size in MB (default: 512)" << std::endl;
    std::cout << "  -p, --pattern PATTERN     Allocation pattern: sequential, random, burst (default: sequential)" << std::endl;
    std::cout << "  -d, --duration SECONDS    Test duration in seconds (default: 60)" << std::endl;
    std::cout << "  -m, --max-allocs COUNT    Maximum concurrent allocations (default: 10)" << std::endl;
    std::cout << "  -v, --verbose             Verbose output" << std::endl;
    std::cout << "  -h, --help                Show this help" << std::endl;
    std::cout << std::endl;
    std::cout << "Patterns:" << std::endl;
    std::cout << "  sequential: Allocate all, then free all, repeat" << std::endl;
    std::cout << "  random: Random allocation and deallocation" << std::endl;
    std::cout << "  burst: Rapid allocation bursts followed by idle periods" << std::endl;
}

int main(int argc, char* argv[]) {
    MemoryTestConfig config;

    static struct option long_options[] = {
        {"alloc-size", required_argument, 0, 's'},
        {"pattern", required_argument, 0, 'p'},
        {"duration", required_argument, 0, 'd'},
        {"max-allocs", required_argument, 0, 'm'},
        {"verbose", no_argument, 0, 'v'},
        {"help", no_argument, 0, 'h'},
        {0, 0, 0, 0}
    };

    int c;
    while ((c = getopt_long(argc, argv, "s:p:d:m:vh", long_options, nullptr)) != -1) {
        switch (c) {
            case 's':
                config.alloc_size_mb = std::atoi(optarg);
                break;
            case 'p':
                config.pattern = optarg;
                break;
            case 'd':
                config.duration_seconds = std::atoi(optarg);
                break;
            case 'm':
                config.max_allocations = std::atoi(optarg);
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

    // Validate pattern
    if (config.pattern != "sequential" && config.pattern != "random" && config.pattern != "burst") {
        std::cerr << "Error: Invalid pattern. Use sequential, random, or burst." << std::endl;
        return 1;
    }

    // Initialize CUDA
    int device_count;
    cudaGetDeviceCount(&device_count);
    if (device_count == 0) {
        std::cerr << "Error: No CUDA devices found." << std::endl;
        return 1;
    }

    try {
        GPUMemoryStressTester tester(config);
        tester.run_test();
    } catch (const std::exception& e) {
        std::cerr << "Error: " << e.what() << std::endl;
        return 1;
    }

    return 0;
}