# Multi-stage build for loxilb-ebpf-agent
# Stage 1: Build eBPF programs
FROM ubuntu:22.04 AS ebpf-builder
# Purpose: compile gpu-ebpf programs + libbpf static lib

RUN apt-get update && apt-get install -y \
    clang-14 \
    llvm-14 \
    libbpf-dev \
    libelf-dev \
    zlib1g-dev \
    linux-headers-generic \
    linux-tools-common \
    gcc \
    pkg-config \
    git \
    make \
    && rm -rf /var/lib/apt/lists/*
# Notes:
#   - bpftool is a virtual package on ubuntu:22.04 (provided by linux-tools-*
#     kernel-version-specific packages). linux-tools-common ships the bpftool
#     wrapper. Since this stage only COMPILES eBPF programs (clang does that,
#     not bpftool) and bpftool is needed at runtime on the target host (not
#     inside the image build), the wrapper is sufficient.
#   - gcc + pkg-config are required by libbpf's Makefile: $(CC) defaults to
#     `cc` (gcc), not clang, and pkg-config is used to resolve libelf/zlib.
#     The eBPF programs themselves are compiled with clang (set via
#     update-alternatives below), but libbpf the userspace library is a
#     normal C library and builds with gcc.

# Set clang-14 as default
RUN update-alternatives --install /usr/bin/clang clang /usr/bin/clang-14 100
RUN update-alternatives --install /usr/bin/llc llc /usr/bin/llc-14 100

WORKDIR /build

# Copy eBPF source
COPY gpu-ebpf/ ./gpu-ebpf/

# Build libbpf (uses submodule sources copied at line 25 — no remote clone override)
WORKDIR /build/gpu-ebpf/libbpf/src
RUN make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install

# Build eBPF programs
WORKDIR /build/gpu-ebpf/kernel
RUN make

# Stage 2: Build marker libraries (vLLM instrumentation)
FROM ubuntu:22.04 AS marker-builder
# Purpose: build vLLM instrumentation marker shared library

RUN apt-get update && apt-get install -y \
    gcc \
    make \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /build

# Copy marker source
COPY ai-framework-markers/ ./ai-framework-markers/

# Build vLLM marker library — explicit `all` target.
# `make` (no target) does NOT default to `all` here because Makefile.common is
# `include`d first and contributes `install-headers` as the first non-pattern
# rule, which then becomes the default target. The result is a layer that
# returns 0 but doesn't actually build libvllm_markers.so. Explicit `all` +
# `test -f` make the failure surface immediately.
WORKDIR /build/ai-framework-markers/vllm
RUN make all && test -f libvllm_markers.so

# Stage 3: Build Go binary
FROM golang:1.24.13 AS go-builder
# Purpose: compile loxilb-agent Go binary linking against libgpudp.a (cgo)

# Install C build dependencies (libnvidia-ml-dev intentionally absent —
# NVML is loaded via runtime dlopen by github.com/NVIDIA/go-nvml; the
# nvidia/cuda runtime base image provides libnvidia-ml.so. See DEP-01.)
RUN apt-get update && apt-get install -y \
    libbpf-dev \
    libelf-dev \
    zlib1g-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Copy go mod files first for better caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Copy built eBPF artifacts
COPY --from=ebpf-builder /build/gpu-ebpf/kernel/libgpudp.a ./gpu-ebpf/kernel/
COPY --from=ebpf-builder /build/gpu-ebpf/kernel/*.o ./gpu-ebpf/kernel/
COPY --from=ebpf-builder /build/gpu-ebpf/libbpf/src/build ./gpu-ebpf/libbpf/src/build/
COPY --from=ebpf-builder /build/gpu-ebpf/libbpf/src/libbpf.a ./gpu-ebpf/libbpf/src/

# Build the Go binary
RUN CGO_ENABLED=1 GOOS=linux go build -o loxilb-agent \
    -ldflags="-s -w -X main.Version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)" \
    .

# Stage 4: Final runtime image
# ubuntu:24.04 used instead of nvidia/cuda:12.x-base-ubuntu22.04 because the Go
# binary is compiled against GLIBC 2.38+ (Ubuntu 24.04). NVML and CUDA driver
# libs are injected at runtime by the NVIDIA Container Runtime (--gpus all).
# libcudart is mounted via -v /usr/local/cuda-X.Y:/usr/local/cuda-X.Y:ro.
FROM ubuntu:24.04
# Purpose: runtime image; NVIDIA Container Runtime injects libnvidia-ml.so for go-nvml dlopen (DEP-01)

# Install runtime dependencies
RUN apt-get update && apt-get install -y \
    libelf1 \
    zlib1g \
    libbpf1 \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Create non-root user (for non-privileged operations)
RUN useradd -r -s /bin/false gpuagent

WORKDIR /app

# Copy binary and eBPF objects
COPY --from=go-builder /app/loxilb-agent .
COPY --from=ebpf-builder /build/gpu-ebpf/kernel/*.o /opt/loxilb/gpu/

# Copy marker libraries for vLLM instrumentation
# These are exposed on hostPath for vLLM pods to use via LD_PRELOAD.
# marker-builder stage unconditionally builds libvllm_markers.so via `make`;
# if that fails the build aborts earlier, so this COPY is always safe.
RUN mkdir -p /opt/loxilb/markers
COPY --from=marker-builder /build/ai-framework-markers/vllm/libvllm_markers.so /opt/loxilb/markers/

# Copy default config
RUN mkdir -p /etc/loxilb-agent
COPY manifests/configmap.yaml /etc/loxilb-agent/default-config.yaml

# The container needs to run privileged for eBPF
# Ports:
#   9090  - Prometheus metrics
#   50051 - gRPC API
#   8888  - MCP server
EXPOSE 9090 50051 8888

ENTRYPOINT ["/app/loxilb-agent"]
CMD ["--config=/etc/loxilb-agent/config.yaml"]
