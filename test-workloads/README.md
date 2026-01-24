# GPU Agent Test Workloads

This directory contains CUDA test programs designed to validate the loxilb GPU agent's monitoring capabilities.

## Test Programs

### 1. **simple_gpu_load.cu**
- Basic GPU computation (matrix multiplication)
- Configurable duration and intensity
- Tests basic GPU utilization monitoring

### 2. **memory_stress_test.cu**
- GPU memory allocation/deallocation patterns
- Tests memory tracking accuracy
- Configurable memory sizes and patterns

### 3. **multi_stream_test.cu**
- Multiple CUDA streams with concurrent operations
- Tests process-level GPU resource attribution
- Validates concurrent workload monitoring

### 4. **burst_workload.cu**
- Burst pattern GPU usage (high activity followed by idle)
- Tests agent responsiveness to GPU state changes
- Simulates real-world inference workload patterns

### 5. **vllm_simulator.cu**
- Simulates vLLM-like inference patterns
- Realistic GPU memory usage patterns
- Tests production workload monitoring

## Build Instructions

```bash
# Compile all test programs
make test-workloads

# Compile individual programs
nvcc -o simple_gpu_load simple_gpu_load.cu
nvcc -o memory_stress_test memory_stress_test.cu -lcudart
```

## Usage Examples

```bash
# Basic GPU load test
./simple_gpu_load --duration 30 --intensity high

# Memory stress test
./memory_stress_test --alloc-size 1024MB --pattern sequential

# Multi-stream concurrent test
./multi_stream_test --streams 4 --duration 60

# Burst pattern test
./burst_workload --burst-duration 5 --idle-duration 3 --cycles 10

# vLLM simulation
./vllm_simulator --model-size 7B --batch-size 4 --sequence-length 512
```

## Monitoring Commands

Run these while test workloads are active:

```bash
# Monitor GPU agent metrics
watch -n 1 'curl -s http://localhost:9090/metrics | grep -E "gpu_(utilization|memory|process)"'

# Monitor NVIDIA stats
watch -n 1 'nvidia-smi --query-gpu=utilization.gpu,memory.used --format=csv'

# Check eBPF process correlation
sudo bpftool map dump name gpu_proc_stats_map
```