---
id: howto-build-from-source
title: How to build the agent from source
type: howto
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[howto-install-baremetal]]"
  - "[[reference/go-version-matrix]]"
  - "[[reference/supported-platforms-matrix]]"
  - "[[hardware/go-nvml-runtime-dlopen]]"
  - "[[architecture/linux-stub-pattern]]"
tags: [concept, phase-1]
sources:
  - Makefile
  - Makefile:33-86
  - Makefile:137-156
phase_introduced: 1
---

## What you will do

Build the `loxilb-agent` binary from source. The Makefile compiles the eBPF
programs (kernel-side) and the Go control plane (user-side) into a single
self-contained binary under `./loxilb-ebpf-agent` (or under the override path
defined by `BINARY_NAME`). Use this recipe when you need a custom build for
development, a fork, or a host where the prebuilt OCI image will not run.

## Prerequisites

- Go ≥ 1.21 (`reference/go-version-matrix` — Phase 3 DEP-05 baseline; the
  `go.mod` toolchain pin enforces the floor).
- `clang` and `llvm` (eBPF program compilation via `bpf2go`).
- `libbpf-dev` (eBPF helpers + header files).
- `linux-headers-$(uname -r)` (kernel BTF / CO-RE).
- `libnvidia-ml-dev` is **NOT** required at build time. Phase 3 DEP-01
  switched NVML to runtime `dlopen`, so the build is hermetic on hosts
  without the NVIDIA SDK ([[hardware/go-nvml-runtime-dlopen]]).
- On non-Linux dev hosts (darwin), only the Go portion compiles; the eBPF
  build is gated by build tags via the linux-stub pattern
  ([[architecture/linux-stub-pattern]]) so darwin `go build ./...` stays
  green for editor + CI use.

## Steps

1. **Install build dependencies.** The Makefile bundles an opinionated
   apt-based installer at `Makefile:137-156`:

   ```bash
   sudo make deps
   ```

   This installs `clang`, `llvm`, `libbpf-dev`, `linux-headers-$(uname -r)`,
   `bpftool`, and `bpf2go` via `go install`. Skip this step if you manage
   build dependencies yourself.

2. **Verify the toolchain is present.** Run the preflight check before the
   first build:

   ```bash
   make check-deps
   ```

   The `check-deps` target at `Makefile:160-180` validates that `go`,
   `clang`, `bpf2go`, and `bpftool` are on `PATH` and that the kernel
   headers directory exists; it fails fast with a remediation hint on
   first missing tool.

3. **Build the eBPF + Go binary.** A single target compiles both layers:

   ```bash
   make build
   ```

   The `build` target at `Makefile:80-86` first runs `generate-ebpf` (which
   invokes `bpf2go` and `clang` to compile BPF C → CO-RE bytecode embedded
   as Go variables), then runs `go build` over the user-side packages.
   First-time builds take ~60s; incremental builds take <10s.

4. **Build the vLLM marker library (optional, only if you will deploy
   vLLM monitoring).** The marker `.so` is built and installed separately
   per `Makefile:94-99`:

   ```bash
   make build-markers
   ```

   This produces `/usr/local/lib/libvllm_markers.so`, which vLLM pods
   `LD_PRELOAD` (see `[[howto-enable-vllm-monitoring]]`).

5. **Clean intermediate artifacts when reconfiguring.** A full clean is
   safe and removes both eBPF object files and Go test caches:

   ```bash
   make clean
   ```

   The `clean` target chains through `subsys-clean` at `Makefile:86-92` so
   eBPF `.output/` directories are wiped too.

## Verification

- `./loxilb-ebpf-agent --version` prints the embedded `BuildInfo` string
  (`main.go:68`) without errors.
- `file ./loxilb-ebpf-agent` reports `ELF 64-bit LSB executable, ...
  statically linked, with debug_info, ...`.
- `nm ./loxilb-ebpf-agent | grep -c 'loxilb_'` returns a non-zero count
  (the Prometheus metric registration symbols are present).
- `make test` exits 0 (per `Makefile:104` — runs the Go test suite over
  packages reachable from the build).
- On a non-Linux dev host, `GOOS=linux GOARCH=amd64 go build ./...` still
  succeeds even without `clang`, courtesy of the embedded BPF bytecode
  produced earlier on a Linux host (the Go side reads the bytes from a
  variable; CO-RE handles the kernel-side relocations at load).

## See also

- [[howto-install-baremetal]] — install the binary you just built + systemd unit
- [[reference/go-version-matrix]] — Go ≥ 1.21 floor since Phase 3 DEP-05
- [[reference/supported-platforms-matrix]] — kernel / NVIDIA / Go matrix
- [[hardware/go-nvml-runtime-dlopen]] — why `libnvidia-ml-dev` is no longer a build dep
- [[architecture/linux-stub-pattern]] — how the darwin build stays green
