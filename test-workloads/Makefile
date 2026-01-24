# Makefile for GPU Agent Test Workloads
#
# Builds CUDA test programs for validating loxilb GPU agent functionality

NVCC := nvcc
CUDA_ARCH := -arch=sm_70  # Adjust based on your GPU architecture
CUDA_FLAGS := -O2 -g --compiler-options -Wall
CUDA_LIBS := -lcudart -lcurand

# Check for CUDA installation
CUDA_PATH ?= /usr/local/cuda
ifneq ($(wildcard $(CUDA_PATH)/bin/nvcc),)
    NVCC_PATH := $(CUDA_PATH)/bin/nvcc
else
    NVCC_PATH := $(shell which nvcc 2>/dev/null)
endif

# Target executables (only include source files that exist)
TARGETS = simple_gpu_load memory_stress_test vllm_simulator
BASIC_TARGETS = basic_gpu_test

# Default target
all: check-cuda $(TARGETS) $(BASIC_TARGETS)

# Check for CUDA availability
check-cuda:
	@if [ -z "$(NVCC_PATH)" ]; then \
		echo "Error: CUDA compiler (nvcc) not found."; \
		echo "Please install CUDA toolkit or set CUDA_PATH environment variable."; \
		exit 1; \
	fi
	@echo "Using CUDA compiler: $(NVCC_PATH)"

# Individual targets
simple_gpu_load: simple_gpu_load.cu
	$(NVCC_PATH) $(CUDA_ARCH) $(CUDA_FLAGS) -o $@ $< $(CUDA_LIBS)

memory_stress_test: memory_stress_test.cu
	$(NVCC_PATH) $(CUDA_ARCH) $(CUDA_FLAGS) -o $@ $< $(CUDA_LIBS)

vllm_simulator: vllm_simulator.cu
	$(NVCC_PATH) $(CUDA_ARCH) $(CUDA_FLAGS) -o $@ $< $(CUDA_LIBS)

# NOTE: multi_stream_test and burst_workload are planned for future implementation
# When adding these tests, create the .cu files and uncomment the targets below:
# multi_stream_test: multi_stream_test.cu
# 	$(NVCC_PATH) $(CUDA_ARCH) $(CUDA_FLAGS) -o $@ $< $(CUDA_LIBS)
#
# burst_workload: burst_workload.cu
# 	$(NVCC_PATH) $(CUDA_ARCH) $(CUDA_FLAGS) -o $@ $< $(CUDA_LIBS)

# Test runner
test: all
	@echo "Running basic test suite..."
	@echo "Test 1: Simple GPU Load (30 seconds, low intensity)"
	./simple_gpu_load --duration 30 --intensity low --verbose
	@echo ""
	@echo "Test 2: Memory Pattern Test (30 seconds, sequential)"
	./memory_stress_test --duration 30 --pattern sequential --alloc-size 256 --verbose
	@echo ""
	@echo "Test 3: vLLM Simulation (60 seconds, 3B model)"
	./vllm_simulator --model-size 3B --duration 60 --batch-size 2 --verbose

# Quick validation test
quick-test: simple_gpu_load
	./simple_gpu_load --duration 10 --intensity low

# Install test scripts
install: all
	mkdir -p /opt/loxilb/gpu-tests
	cp $(TARGETS) /opt/loxilb/gpu-tests/
	cp *.cu /opt/loxilb/gpu-tests/
	cp README.md /opt/loxilb/gpu-tests/
	cp test_scenarios.sh /opt/loxilb/gpu-tests/

# Clean build artifacts
clean:
	rm -f $(TARGETS) $(BASIC_TARGETS) *.o

# Basic CPU test (no CUDA required)
basic_gpu_test: basic_gpu_test.c
	$(CC) -Wall -O2 -g -o $@ $<

# No-CUDA fallback target
basic-only: basic_gpu_test
	@echo "Built basic test (no CUDA required)"
help:
	@echo "Available targets:"
	@echo "  all              - Build all test programs (requires CUDA)"
	@echo "  basic-only       - Build basic test (no CUDA required)"
	@echo "  check-cuda       - Verify CUDA installation"
	@echo "  simple_gpu_load  - Build basic GPU load tester"
	@echo "  memory_stress_test - Build GPU memory stress tester"
	@echo "  vllm_simulator   - Build vLLM workload simulator"
	@echo "  basic_gpu_test   - Build basic process simulation test"
	@echo "  test             - Run basic test suite"
	@echo "  quick-test       - Run quick validation test"
	@echo "  install          - Install tests to /opt/loxilb/gpu-tests"
	@echo "  clean            - Clean build artifacts"
	@echo "  help             - Show this help"
	@echo ""
	@echo "Environment variables:"
	@echo "  CUDA_PATH        - Path to CUDA installation (default: /usr/local/cuda)"
	@echo "  CUDA_ARCH        - CUDA architecture (default: sm_70)"

.PHONY: all basic-only check-cuda test quick-test install clean help