.DEFAULT_GOAL := build
bin=loxilb-agent
dock=loxilb-ebpf-agent

# Check if debug mode is enabled
ifdef DEBUG
GO_BUILD_TAGS := -tags debug
else
GO_BUILD_TAGS :=
endif

# CGO link flags for the loxilb-agent Go binary.
# libgpudp.a (built by gpu-ebpf/kernel/) contains embedded libbpf.a and exposes
# the C symbols consumed by pkg/gpumon via cgo. CUDA runtime libs are required
# at link time because gpu-ebpf/kernel/gpu_libdp.c includes CUDA headers.
export CGO_LDFLAGS := $(shell pwd)/gpu-ebpf/kernel/libgpudp.a -lelf -lz -lstdc++ -ldl -lpthread -lm -lcuda -lcudart

subsys:
	@echo "Setting up GPU eBPF dependencies..."
	@if [ ! -f gpu-ebpf/libbpf/.git ]; then \
		echo "Initializing libbpf submodule..."; \
		git submodule update --init --recursive gpu-ebpf/libbpf; \
	fi
	cd gpu-ebpf && $(MAKE)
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
#
# BPF2GO_CC: bpf2go invokes the C compiler to lower .bpf.c → .o. Ubuntu 22.04
# ships only clang-14 (no plain "clang"), so mirror the auto-detect already
# used in gpu-ebpf/common/common.mk and pin the env var bpf2go honours.
.PHONY: generate-ebpf
generate-ebpf: subsys
	@echo "Generating eBPF Go bindings with bpf2go..."
	@if ! command -v bpf2go > /dev/null 2>&1; then \
		echo "bpf2go not found — installing via go install..."; \
		go install github.com/cilium/ebpf/cmd/bpf2go@latest; \
	fi
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		echo "Using BPF2GO_CC=$$BPF2GO_CC"; \
		cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go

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
	sudo apt update
	sudo apt install -y \
		clang \
		llvm \
		libbpf-dev \
		linux-headers-$(shell uname -r) \
		libnvidia-ml-dev \
		nvidia-cuda-dev \
		wget \
		build-essential \
		libelf-dev \
		zlib1g-dev
	@echo "Installing bpftool from source (following loxilb pattern)..."
	./scripts/install-bpftool.sh
	@echo "Installing bpf2go (required for 'make generate-ebpf' / 'make build')..."
	go install github.com/cilium/ebpf/cmd/bpf2go@latest
	@echo ""
	@echo "✅ All dependencies installed successfully!"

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
# Plan 08 invokes this as the phase-close verification.
check-phase1:
	@echo "==> Phase 1 Success Criterion gates"
	@echo "[1/6] Grep term union (D-04/D-05/D-16)..."
	@bash tests/phase1/check_no_bpftime.sh
	@echo "[2/6] Duplicate type audit (DEAD-06)..."
	@bash tests/phase1/check_no_dup_types.sh
	@echo "[3/6] Makefile zero-token check (success criterion #5)..."
	@# Only the build section of the Makefile is checked — the check-phase1 target
	@# itself names the verification script and the grep pattern, so including it
	@# would always self-match.
	@BUILD_SECTION=$$(sed -n '/^check-phase1:$$/q;p' Makefile); \
	if printf '%s\n' "$$BUILD_SECTION" | grep -nE "bpftime|BPFTIME|ENABLE_GPU_DEVICE|LLVM_CONFIG|BPFTIME_DIR" >/dev/null 2>&1; then \
		echo "FAIL: Makefile build section still contains bpftime/BPFTIME/ENABLE_GPU_DEVICE/LLVM_CONFIG/BPFTIME_DIR tokens" >&2; \
		printf '%s\n' "$$BUILD_SECTION" | grep -nE "bpftime|BPFTIME|ENABLE_GPU_DEVICE|LLVM_CONFIG|BPFTIME_DIR" >&2; \
		exit 1; \
	fi
	@echo "[4/6] Go build clean (darwin cross-compile)..."
	@GOOS=darwin go build ./...
	@echo "[5/6] TEST-00 gRPC golden fixtures exist (D-19: prometheus_*.txt fixtures dropped)..."
	@test -s testdata/golden/grpc_GetEndpointHealth.json || { echo "FAIL: testdata/golden/grpc_GetEndpointHealth.json missing or empty (captured at Plan 01-08 close)" >&2; exit 1; }
	@test -s testdata/golden/grpc_QueryCapacity.json || { echo "FAIL: testdata/golden/grpc_QueryCapacity.json missing or empty (captured at Plan 01-08 close)" >&2; exit 1; }
	@echo "[6/6] Linux build (delegated — run via ./scripts/remote-gate.sh 'make build')"
	@echo "OK: all Phase 1 checks passed (criterion 6 delegated to remote-gate.sh)"