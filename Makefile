.DEFAULT_GOAL := build
bin=loxilb-agent
dock=loxilb-ebpf-agent

# bpftime paths (check both user install and custom install)
BPFTIME_USER_DIR := $(HOME)/.bpftime
BPFTIME_CUSTOM_DIR := 3rdparty/bpftime/install
BPFTIME_DIR := $(shell [ -d "$(BPFTIME_USER_DIR)" ] && echo "$(BPFTIME_USER_DIR)" || echo "$(BPFTIME_CUSTOM_DIR)")
BPFTIME_LIB_NAME := $(shell [ -f "$(BPFTIME_USER_DIR)/libbpftime-agent.so" ] && echo "bpftime-agent" || echo "bpftime-runtime")

# Check if debug mode is enabled
ifdef DEBUG
GO_BUILD_TAGS := -tags debug
else
GO_BUILD_TAGS :=
endif

# CGO flags for bpftime integration (if ENABLE_GPU_DEVICE=1)
ifdef ENABLE_GPU_DEVICE
ifeq ($(ENABLE_GPU_DEVICE),1)
export CGO_CFLAGS := -DENABLE_GPU_DEVICE -I$(BPFTIME_DIR)/include

# Phase 3: Full bpftime C++ API integration
# Discover bpftime library locations (check multiple possible paths)
BPFTIME_BUILD_DIR := 3rdparty/bpftime/build
BPFTIME_USER_DIR := $(HOME)/.bpftime
BPFTIME_INSTALL_DIR := 3rdparty/bpftime/install/lib

# All required static libraries for nv_attach_impl
BPFTIME_NV_ATTACH_STATIC := $(BPFTIME_BUILD_DIR)/attach/nv_attach_impl/libbpftime_nv_attach_impl.a
BPFTIME_LLVM_VM_STATIC := $(BPFTIME_BUILD_DIR)/vm/compat/llvm-vm/libbpftime_llvm_vm.a
BPFTIME_LLVM_BPF_VM_STATIC := $(BPFTIME_BUILD_DIR)/vm/compat/llvm-vm/libllvmbpf_vm.a
BPFTIME_VM_CORE_STATIC := $(BPFTIME_BUILD_DIR)/vm/vm-core/libbpftime_vm.a
BPFTIME_SPDLOG_STATIC := $(BPFTIME_BUILD_DIR)/third_party/spdlog/libspdlog.a
BPFTIME_FRIDA_GUM_STATIC := $(BPFTIME_BUILD_DIR)/FridaGum-prefix/src/FridaGum/libfrida-gum.a

# Check which library directory exists
ifeq ($(shell test -f $(BPFTIME_USER_DIR)/libbpftime-agent.so && echo yes),yes)
    # User installation in ~/.bpftime (preferred)
    BPFTIME_LIB_DIRS := -L$(BPFTIME_USER_DIR) -Wl,-rpath,$(BPFTIME_USER_DIR)
else ifeq ($(shell test -f $(BPFTIME_BUILD_DIR)/runtime/agent/libbpftime-agent.so && echo yes),yes)
    # Build directory
    BPFTIME_LIB_DIRS := -L$(BPFTIME_BUILD_DIR)/runtime/agent -Wl,-rpath,$(BPFTIME_BUILD_DIR)/runtime/agent
else ifeq ($(shell test -f $(BPFTIME_INSTALL_DIR)/libbpftime-agent.so && echo yes),yes)
    # Install directory
    BPFTIME_LIB_DIRS := -L$(BPFTIME_INSTALL_DIR) -Wl,-rpath,$(BPFTIME_INSTALL_DIR)
else
    $(warning ⚠️  bpftime libraries not found. Run: ./scripts/setup_bpftime.sh)
    BPFTIME_LIB_DIRS := -L$(BPFTIME_BUILD_DIR)/runtime/agent
endif

# Link bpftime-agent (shared) and all static dependencies if they exist
ifeq ($(shell test -f $(BPFTIME_NV_ATTACH_STATIC) && echo yes),yes)
    # Phase 3: Link all required static libraries with proper dependency order
    # Order matters: libraries must come before their dependencies
    STATIC_LIBS := -Wl,--whole-archive $(BPFTIME_NV_ATTACH_STATIC) -Wl,--no-whole-archive
    
    # Add VM core library if exists
    ifeq ($(shell test -f $(BPFTIME_VM_CORE_STATIC) && echo yes),yes)
        STATIC_LIBS += $(BPFTIME_VM_CORE_STATIC)
    endif
    
    # Add LLVM VM libraries if exist (both are needed)
    ifeq ($(shell test -f $(BPFTIME_LLVM_VM_STATIC) && echo yes),yes)
        STATIC_LIBS += $(BPFTIME_LLVM_VM_STATIC)
    endif
    
    ifeq ($(shell test -f $(BPFTIME_LLVM_BPF_VM_STATIC) && echo yes),yes)
        STATIC_LIBS += $(BPFTIME_LLVM_BPF_VM_STATIC)
    endif
    
    # Add spdlog if exists
    ifeq ($(shell test -f $(BPFTIME_SPDLOG_STATIC) && echo yes),yes)
        STATIC_LIBS += $(BPFTIME_SPDLOG_STATIC)
    endif
    
    # Add frida-gum if exists
    ifeq ($(shell test -f $(BPFTIME_FRIDA_GUM_STATIC) && echo yes),yes)
        STATIC_LIBS += $(BPFTIME_FRIDA_GUM_STATIC)
    endif
    
    # Detect LLVM version and libraries
    # Try llvm-config-17 first (bpftime uses LLVM 17), then fallback to generic llvm-config
    # Use shared library (-lLLVM-17) instead of all static libs to avoid Polly and other optional components
    LLVM_CONFIG := $(shell which llvm-config-17 2>/dev/null || which llvm-config 2>/dev/null)
    ifneq ($(LLVM_CONFIG),)
        LLVM_VERSION := $(shell $(LLVM_CONFIG) --version 2>/dev/null | cut -d. -f1)
        LLVM_LDFLAGS := $(shell $(LLVM_CONFIG) --ldflags 2>/dev/null)
        # Use shared LLVM library (simpler, avoids missing Polly/ISL)
        LLVM_LIBS := $(LLVM_LDFLAGS) -lLLVM-$(LLVM_VERSION)
    else
        # Fallback: try common LLVM library locations
        LLVM_LIBS := $(shell test -f /usr/lib/llvm-17/lib/libLLVM-17.so && echo "-L/usr/lib/llvm-17/lib -lLLVM-17" || \
                              test -f /usr/lib/x86_64-linux-gnu/libLLVM-17.so.1 && echo "-lLLVM-17" || \
                              test -f /usr/lib/llvm-18/lib/libLLVM-18.so && echo "-L/usr/lib/llvm-18/lib -lLLVM-18" || \
                              echo "-lLLVM")
    endif
    
    # Final link command: shared lib + static libs + LLVM + system libs
    # NOTE: Export once to avoid CGO duplication (CGO may still duplicate, so we add -Wl,--allow-multiple-definition)
    # libgpudp.a contains embedded libbpf.a - use absolute path for CGO
    export CGO_LDFLAGS := $(BPFTIME_LIB_DIRS) -lbpftime-agent $(STATIC_LIBS) \
        $(shell pwd)/gpu-ebpf/kernel/libgpudp.a $(LLVM_LIBS) -Wl,--allow-multiple-definition -lstdc++ -ldl -lpthread -lm -lz -lcuda -lcudart
else
    # Fall back to just bpftime-agent (may contain nv_attach_impl symbols)
    export CGO_LDFLAGS := $(BPFTIME_LIB_DIRS) -lbpftime-agent $(shell pwd)/gpu-ebpf/kernel/libgpudp.a -lstdc++ -ldl -lcuda -lcudart
endif
endif
endif

subsys:
	@echo "Setting up GPU eBPF dependencies..."
	@if [ ! -f gpu-ebpf/libbpf/.git ]; then \
		echo "Initializing libbpf submodule..."; \
		git submodule update --init --recursive gpu-ebpf/libbpf; \
	fi
	@echo "Using bpftime from: $(BPFTIME_DIR)"
	cd gpu-ebpf && $(MAKE) ENABLE_GPU_DEVICE=$(ENABLE_GPU_DEVICE)
	@echo ""
	@echo "✅ eBPF subsystem built:"
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		echo "   - Tier 1 common probe programs (gpu-ebpf/programs/)"; \
		echo "     * network_kprobe.bpf.o (TCP/IP monitoring)"; \
		echo "     * network_sockops.bpf.o (socket operations)"; \
		echo "   ℹ️  GPU kernel module skipped on macOS (build on Ubuntu 22.04)"; \
	else \
		echo "   - GPU monitoring programs (gpu-ebpf/kernel/)"; \
		echo "   - Tier 1 common probe programs (gpu-ebpf/programs/)"; \
		echo "     * network_kprobe.bpf.o (TCP/IP monitoring)"; \
		echo "     * network_sockops.bpf.o (socket operations)"; \
	fi
	@echo ""

# Generate eBPF Go bindings using bpf2go
# Output: pkg/gpumon/cudaTrace_bpfel.go — NOT committed to git; must exist before go build.
# Re-run whenever gpu-ebpf/programs/cuda_runtime_trace.bpf.c changes.
.PHONY: generate-ebpf
generate-ebpf: subsys
	@echo "Generating eBPF Go bindings with bpf2go..."
	@if ! command -v bpf2go > /dev/null 2>&1; then \
		echo "bpf2go not found — installing via go install..."; \
		go install github.com/cilium/ebpf/cmd/bpf2go@latest; \
	fi
	cd pkg/gpumon && go generate ./cuda_uprobe.go

subsys-clean:
	cd gpu-ebpf && $(MAKE) clean

# build depends on generate-ebpf, NOT subsys directly.
# Reason: go build needs pkg/gpumon/cudaTrace_bpfel.go (created by bpf2go/go generate).
# That file is not committed to git — it is generated from the compiled .bpf.o output.
# Chain: build → generate-ebpf → subsys → (eBPF compile) → (bpf2go) → go build
build: generate-ebpf
	@go build $(GO_BUILD_TAGS) -o ${bin} -ldflags="-X 'main.BuildInfo=${shell date '+%Y_%m_%d_%Hh:%Mm'}-${shell git branch --show-current}'"
	@if [ -n "$(GO_BUILD_TAGS)" ]; then \
		echo "Built with tags: $(GO_BUILD_TAGS)"; \
	fi

clean: subsys-clean
	go clean
	rm -f ${bin}
	@echo "Note: bpf2go-generated files (pkg/gpumon/cudaTrace_bpfel.go etc.) are also removed by subsys-clean via go clean"

# Build and install the vLLM instrumentation marker library.
# One-time setup on the remote testbed — must run before 'make build' or 'make test'.
# Requires: gcc, make, sudo
build-markers:
	@echo "Building and installing vLLM marker library..."
	cd ai-framework-markers/vllm && sudo make clean && sudo make && sudo make install
	sudo ldconfig
	@echo "✅ Marker library installed to /usr/local/lib/libvllm_markers.so"

# Run linter
lint:
	golangci-lint run ./...

test:
	go test ./...

# Run common probe tests (Tier 1)
test-commonmon:
	@echo "Running Tier 1 Common Probe tests..."
	go test -v ./pkg/commonmon/...

# Test eBPF loading without running full agent
test-ebpf:
	sudo go test -tags ebpf_test ./pkg/gpumon/

# Test NVML integration
test-nvml:
	go test -tags nvml_test ./pkg/gpumon/

run:
	sudo ./$(bin)

# Docker build
docker:
	docker build -t ${dock}:latest .

docker-arm64:
	docker buildx build --platform linux/arm64 -t ${dock}:arm64-latest .

# Install dependencies
deps:
	@echo "Installing system dependencies for Ubuntu 22.04..."
	@echo "Adding LLVM 17 repository..."
	wget -O - https://apt.llvm.org/llvm-snapshot.gpg.key | sudo apt-key add - || true
	sudo add-apt-repository -y "deb http://apt.llvm.org/jammy/ llvm-toolchain-jammy-17 main" || true
	sudo apt update
	sudo apt install -y \
		clang-17 \
		llvm-17 \
		llvm-17-dev \
		libbpf-dev \
		linux-headers-$(shell uname -r) \
		libnvidia-ml-dev \
		nvidia-cuda-dev \
		wget \
		build-essential \
		libelf-dev \
		zlib1g-dev \
		libzstd-dev \
		libboost-all-dev \
		binutils-dev \
		libyaml-cpp-dev
	@echo "Installing bpftool from source (following loxilb pattern)..."
	./scripts/install-bpftool.sh
	@echo "Installing bpf2go (required for 'make generate-ebpf' / 'make build')..."
	go install github.com/cilium/ebpf/cmd/bpf2go@latest
	@echo ""
	@echo "✅ All dependencies installed successfully!"
	@echo ""
	@echo "For GPU device monitoring (Phase 1 MVP):"
	@echo "  1. Run: ./scripts/setup_bpftime.sh"
	@echo "  2. Build: make -C gpu-ebpf ENABLE_GPU_DEVICE=1"
	@echo "  3. Build agent: CGO_CFLAGS=\"-DENABLE_GPU_DEVICE\" make"

# Generate API code from protobuf/swagger
api-gen:
	cd api && ./build_api.sh

# Build test workloads
test-workloads:
	@echo "Building GPU test workloads..."
	cd test-workloads && $(MAKE) all

# Build basic test workloads (no CUDA required)
test-basic:
	@echo "Building basic test workloads (no CUDA required)..."
	cd test-workloads && $(MAKE) basic-only

# Run comprehensive test scenarios
test-scenarios: test-workloads
	@echo "Running comprehensive test scenarios..."
	cd test-workloads && ./test_scenarios.sh

.PHONY: build clean test run docker subsys subsys-clean generate-ebpf test-ebpf test-nvml test-commonmon api-gen deps build-markers lint test-workloads test-basic test-scenarios check-phase1

# Phase 1 closing gate: chains all 6 success-criterion checks for Dead Code Removal.
# Pre-Wave-1 this target is EXPECTED to fail at step [1/6] (bpftime grep gate)
# until Plans 02-07 land. Plan 08 invokes this as the phase-close verification.
check-phase1:
	@echo "==> Phase 1 Success Criterion gates"
	@echo "[1/6] Grep term union (D-04/D-05/D-16)..."
	@bash tests/phase1/check_no_bpftime.sh
	@echo "[2/6] Duplicate type audit (DEAD-06)..."
	@bash tests/phase1/check_no_dup_types.sh
	@echo "[3/6] Makefile zero-token check (success criterion #5)..."
	@if grep -nE "bpftime|BPFTIME|ENABLE_GPU_DEVICE|LLVM_CONFIG|BPFTIME_DIR" Makefile >/dev/null 2>&1; then \
		echo "FAIL: Makefile still contains bpftime/BPFTIME/ENABLE_GPU_DEVICE/LLVM_CONFIG/BPFTIME_DIR tokens" >&2; \
		grep -nE "bpftime|BPFTIME|ENABLE_GPU_DEVICE|LLVM_CONFIG|BPFTIME_DIR" Makefile >&2; \
		exit 1; \
	fi
	@echo "[4/6] Go build clean (darwin cross-compile)..."
	@GOOS=darwin go build ./...
	@echo "[5/6] TEST-00 gRPC golden fixtures exist (D-19: prometheus_*.txt fixtures dropped)..."
	@test -s testdata/golden/grpc_GetEndpointHealth.json || { echo "FAIL: testdata/golden/grpc_GetEndpointHealth.json missing or empty (captured at Plan 01-08 close)" >&2; exit 1; }
	@test -s testdata/golden/grpc_QueryCapacity.json || { echo "FAIL: testdata/golden/grpc_QueryCapacity.json missing or empty (captured at Plan 01-08 close)" >&2; exit 1; }
	@echo "[6/6] Linux build (delegated — run via ./scripts/remote-gate.sh 'make build')"
	@echo "OK: all Phase 1 checks passed (criterion 6 delegated to remote-gate.sh)"