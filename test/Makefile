# CUDA Test Build Configuration
# Builds test_cuda_minimal.c for eBPF monitoring validation

# CUDA toolkit paths (adjust if needed)
CUDA_HOME ?= /usr/local/cuda
NVCC := $(CUDA_HOME)/bin/nvcc

# Compiler flags
CFLAGS := -I$(CUDA_HOME)/include
LDFLAGS := -L$(CUDA_HOME)/lib64 -lcuda -lcudart

# Default target - auto-detect CUDA availability
all: auto-build

# Auto-detect and build appropriate version
auto-build:
	@if command -v nvidia-smi >/dev/null 2>&1; then \
		echo "✅ CUDA detected - building real CUDA test"; \
		$(MAKE) cuda-build; \
	else \
		echo "⚠️  CUDA not detected - building mock version"; \
		$(MAKE) mock-build; \
	fi

# Build real CUDA test binary
cuda-build: test_cuda_minimal.c
	@echo "🔨 Building real CUDA test binary..."
	@if [ -f "$(NVCC)" ]; then \
		echo "✅ Using NVCC compiler"; \
		$(NVCC) -o test_cuda_minimal test_cuda_minimal.c; \
	else \
		echo "   Trying gcc with CUDA libraries..."; \
		gcc -o test_cuda_minimal test_cuda_minimal.c $(CFLAGS) $(LDFLAGS); \
	fi
	@echo "✅ Real CUDA test built successfully!"

# Build mock CUDA test (for systems without CUDA)
mock-build: test_cuda_mock.c
	@echo "🔨 Building mock CUDA test binary..."
	gcc -o test_cuda_minimal test_cuda_mock.c
	@echo "✅ Mock CUDA test built successfully!"

# Alternative: build with GCC (if NVCC not available)
gcc-build: test_cuda_minimal.c
	@echo "🔨 Building with GCC + CUDA libraries..."
	gcc -o test_cuda_minimal test_cuda_minimal.c $(CFLAGS) $(LDFLAGS)

# Test if CUDA is available
test-cuda:
	@echo "🧪 Testing CUDA availability..."
	@nvidia-smi --query-gpu=name --format=csv,noheader || echo "❌ NVIDIA GPU not detected"
	@which nvcc > /dev/null && echo "✅ NVCC found: $$(which nvcc)" || echo "⚠️  NVCC not found"
	@ls $(CUDA_HOME)/lib64/libcudart.so* 2>/dev/null && echo "✅ CUDA runtime found" || echo "⚠️  CUDA runtime not found"

# Run the test
run: test_cuda_minimal
	@echo "🚀 Running CUDA test for eBPF monitoring..."
	@echo "   This will trigger cudaMalloc/cudaFree calls that should be captured by eBPF"
	./test_cuda_minimal

# Clean build artifacts
clean:
	rm -f test_cuda_minimal

.PHONY: all auto-build cuda-build mock-build gcc-build test-cuda run clean