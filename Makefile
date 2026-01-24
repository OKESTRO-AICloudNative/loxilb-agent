.DEFAULT_GOAL := build
bin=loxilb-agent
dock=loxilb-ebpf-agent

# Check if debug mode is enabled
ifdef DEBUG
GO_BUILD_TAGS := -tags debug
else
GO_BUILD_TAGS :=
endif

subsys:
	@echo "Setting up GPU eBPF dependencies..."
	@if [ ! -f gpu-ebpf/libbpf/.git ]; then \
		echo "Initializing libbpf submodule..."; \
		git submodule update --init --recursive gpu-ebpf/libbpf; \
	fi
	cd gpu-ebpf && $(MAKE)

subsys-clean:
	cd gpu-ebpf && $(MAKE) clean

build: subsys
	@go build $(GO_BUILD_TAGS) -o ${bin} -ldflags="-X 'main.BuildInfo=${shell date '+%Y_%m_%d_%Hh:%Mm'}-${shell git branch --show-current}'"
	@if [ -n "$(GO_BUILD_TAGS)" ]; then \
		echo "Built with tags: $(GO_BUILD_TAGS)"; \
	fi

clean: subsys-clean
	go clean
	rm -f ${bin}

test:
	go test ./...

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
	@echo "Installing system dependencies..."
	sudo apt update
	sudo apt install -y clang llvm libbpf-dev linux-headers-$(shell uname -r) libnvidia-ml-dev nvidia-cuda-dev wget build-essential
	@echo "Installing bpftool from source (following loxilb pattern)..."
	./scripts/install-bpftool.sh
	@echo "All dependencies installed successfully!"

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

.PHONY: build clean test run docker subsys subsys-clean test-ebpf test-nvml api-gen deps test-workloads test-basic test-scenarios