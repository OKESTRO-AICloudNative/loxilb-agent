# loxilb-ebpf-agent build system
# Targets:
#   build (default)  Compile loxilb-agent binary; runs generate-ebpf + subsys
#   generate-ebpf    Run bpf2go on cuda_runtime_trace.bpf.c -> pkg/drivers/nvidia/cudatrace_x86_bpfel.go
#   subsys           Build gpu-ebpf/{kernel,programs} via gpu-ebpf/Makefile
#   check-deps       Validate toolchain (run once on a fresh build host before build)
#   clean            Remove binary + bpf2go-generated files + subsys artifacts
#   docker           Build container image (multi-stage; see Dockerfile)
#   test             go test ./... (use 'sudo make test-ebpf' for kernel-loading tests)
#   deps             Install Ubuntu 22.04 system dependencies
#
# Build-discipline (PROJECT.md §Constraints D-07): commits touching pkg/gpumon/,
# pkg/commonmon/, pkg/aimon/, or any cgo file MUST run
# './scripts/remote-gate.sh "make build"' as a Linux-build gate before commit.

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
	@echo "✅ eBPF subsystem built ($(shell uname -s))"

# Generate eBPF Go bindings using bpf2go
# Output: pkg/drivers/nvidia/cudatrace_x86_bpfel.go — NOT committed to git; must exist before go build.
# Re-run whenever gpu-ebpf/programs/cuda_runtime_trace.bpf.c changes.
#
# Phase 7 PLUG-05 Plan B (D-04): the CUDA uprobe code relocated from
# pkg/gpumon/ to pkg/drivers/nvidia/ — the go-generate call site moved with it.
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
		cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./vllm_hello_monitor.go
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/aimon/vllm && BPF2GO_CC=$$BPF2GO_CC go generate ./vllm_marker_monitor.go
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/probes/scheduler && BPF2GO_CC=$$BPF2GO_CC go generate ./scheduler_linux.go
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/probes/memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go
	@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
		cd pkg/probes/thermal && BPF2GO_CC=$$BPF2GO_CC go generate ./thermal_linux.go

subsys-clean:
	cd gpu-ebpf && $(MAKE) clean

# build depends on generate-ebpf, NOT subsys directly.
# Reason: go build needs pkg/drivers/nvidia/cudatrace_x86_bpfel.go (created by bpf2go/go generate).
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
	@echo "Note: bpf2go-generated files (pkg/drivers/nvidia/cudatrace_x86_bpfel.go etc.) are also removed by subsys-clean via go clean"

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

# Run the wiki convention lint (frontmatter + citations + MOCs + inbound +
# link-integrity + 4 more). Source-of-truth: docs/wiki/CONVENTIONS.md.
# Requires Python 3 and PyYAML (pip install pyyaml).
.PHONY: wiki-lint
wiki-lint:
	@python3 scripts/wiki_lint.py docs/wiki/ --check all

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

# Phase 9 D-14/D-16: per-category coverage gate (60% hard threshold across 4 categories).
# Canonical Linux measurement per D-15 — runs on the AWS testbed via remote-gate.sh.
.PHONY: test-coverage
test-coverage:
	@./scripts/test-coverage.sh

run:
	sudo ./$(bin)

# Docker build
docker:
	docker build -t ${dock}:latest .

docker-arm64:
	docker buildx build --platform linux/arm64 -t ${dock}:arm64-latest .

# Install dependencies
deps:
	@echo "Installing system dependencies for Ubuntu 22.04 / 24.04..."
	sudo apt update
	sudo apt install -y \
		clang \
		llvm \
		libbpf-dev \
		linux-headers-$(shell uname -r) \
		wget \
		build-essential \
		libelf-dev \
		zlib1g-dev
	@# CUDA dev headers + stub libs needed for -lcuda -lcudart at link time.
	@# Ubuntu 22.04: nvidia-cuda-dev available from system repos.
	@# Ubuntu 24.04: nvidia-cuda-dev not in system repos — must use NVIDIA CUDA keyring
	@#   (cuda-keyring package installs during vllm_node.sh user_data bootstrap).
	@UBUNTU_VER=$$(. /etc/os-release && echo $$VERSION_ID); \
	if [ "$$UBUNTU_VER" = "22.04" ]; then \
		echo "Installing CUDA dev packages (Ubuntu 22.04 path)..."; \
		sudo apt install -y libnvidia-ml-dev nvidia-cuda-dev; \
	else \
		echo "Ubuntu $$UBUNTU_VER: CUDA dev packages expected from NVIDIA CUDA keyring (cuda-keyring_1.1-1 already installed by user_data)."; \
		sudo apt install -y cuda-cudart-dev-12-6 cuda-crt-12-6 2>/dev/null || sudo apt install -y cuda-toolkit-12-6; \
		sudo bash -c 'echo /usr/local/cuda/lib64/stubs > /etc/ld.so.conf.d/cuda-stubs.conf && ldconfig'; \
	fi
	@echo "Installing bpftool from source (following loxilb pattern)..."
	./scripts/install-bpftool.sh
	@echo "Installing bpf2go (required for 'make generate-ebpf' / 'make build')..."
	go install github.com/cilium/ebpf/cmd/bpf2go@latest
	@echo ""
	@echo "✅ All dependencies installed successfully!"

# Validate build toolchain. Run this once on a fresh build host before 'make build'.
# Mandatory tools fail-fast with a one-line remediation hint; informational tools warn-only.
check-deps:
	@echo "==> Validating build toolchain..."
	@FAIL=0; \
	command -v clang >/dev/null 2>&1 || command -v clang-14 >/dev/null 2>&1 || { echo "  ✗ missing: clang or clang-14 (sudo apt install clang)"; FAIL=1; }; \
	command -v llc >/dev/null 2>&1 || command -v llc-14 >/dev/null 2>&1 || { echo "  ✗ missing: llc or llc-14 (sudo apt install llvm)"; FAIL=1; }; \
	{ pkg-config --exists libbpf 2>/dev/null || test -f /usr/include/bpf/bpf.h; } || { echo "  ✗ missing: libbpf-dev (sudo apt install libbpf-dev)"; FAIL=1; }; \
	{ pkg-config --exists libelf 2>/dev/null || test -f /usr/include/libelf.h; } || { echo "  ✗ missing: libelf-dev (sudo apt install libelf-dev)"; FAIL=1; }; \
	{ pkg-config --exists zlib 2>/dev/null || test -f /usr/include/zlib.h; } || { echo "  ✗ missing: zlib1g-dev (sudo apt install zlib1g-dev)"; FAIL=1; }; \
	command -v bpftool >/dev/null 2>&1 || { echo "  ✗ missing: bpftool (./scripts/install-bpftool.sh)"; FAIL=1; }; \
	command -v go >/dev/null 2>&1 || { echo "  ✗ missing: go (https://go.dev/dl/)"; FAIL=1; }; \
	if command -v go >/dev/null 2>&1; then \
		GOVER=$$(go version | awk '{print $$3}' | sed 's/go//'); \
		MAJOR=$$(echo $$GOVER | cut -d. -f1); MINOR=$$(echo $$GOVER | cut -d. -f2); \
		if [ "$$MAJOR" -lt 1 ] || { [ "$$MAJOR" -eq 1 ] && [ "$$MINOR" -lt 21 ]; }; then \
			echo "  ✗ go version $$GOVER < 1.21 (required by log/slog; PROJECT.md §Constraints)"; FAIL=1; \
		fi; \
	fi; \
	command -v bpf2go >/dev/null 2>&1 || echo "  ℹ bpf2go not found (auto-installed by 'make generate-ebpf')"; \
	{ test -d /usr/local/cuda 2>/dev/null || test -f /usr/include/cuda.h 2>/dev/null; } || echo "  ℹ cuda dev headers not found (only required if linking -lcuda -lcudart directly; runtime base ships these)"; \
	test -f /usr/include/nvidia-ml.h 2>/dev/null && echo "  ℹ libnvidia-ml-dev found (no longer required after DEP-01 go-nvml runtime dlopen)"; \
	if [ "$$FAIL" -eq 0 ]; then echo "✅ all mandatory build dependencies satisfied"; else echo "✗ missing dependencies — install above then retry"; exit 1; fi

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

.PHONY: build clean test run docker subsys subsys-clean generate-ebpf test-ebpf test-nvml test-commonmon api-gen deps check-deps build-markers lint wiki-lint test-workloads test-basic test-scenarios test-coverage