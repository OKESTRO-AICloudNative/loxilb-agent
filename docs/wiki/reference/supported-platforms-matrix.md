---
id: supported-platforms-matrix
title: Supported platforms matrix
type: reference
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[hardware/cuda-lib-discovery]]"
  - "[[hardware/nvidia-driver]]"
tags: [reference, hardware, phase-1]
sources:
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md:67-75
  - pkg/drivers/nvidia/cuda_uprobe.go:209
  - options/options.go:365-373
phase_introduced: 1
---

## What it lists

The agent's supported-platform matrix per `.planning/REQUIREMENTS.md`
SUPPORT-01. Operators use this table to verify that their cluster
meets the agent's runtime requirements before deployment.

## Why it matters

Misalignment between the agent's expectations and the host environment
is the most common deployment failure: an older kernel cannot load BPF
ringbufs (eBPF RINGBUF requires ≥5.8); a newer Kubernetes might have
removed an API the agent relies on; an old NVIDIA driver does not
expose NVML 12.x features. SUPPORT-01 documents the bracket the agent
guarantees, and CI validates at least one kernel from each tier.

## How it works

| Component         | Minimum                                    | Recommended                          | Notes                                                                                                                                |
|-------------------|--------------------------------------------|--------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------|
| Linux kernel      | 4.18 (with `privileged: true` DaemonSet)    | 5.8+ (with `CAP_BPF` DaemonSet)      | eBPF RINGBUF requires ≥5.8. K8S-07 uses `securityContext.capabilities.add: [BPF, PERFMON, NET_ADMIN]` on ≥5.8 nodes.                  |
| Kubernetes        | 1.24                                       | 1.28 — 1.30                          | CSI / Device Plugin / SecurityContext stability. SUPPORT-01 commits to 1.24 – 1.30 forward-looking.                                  |
| NVIDIA driver     | 515                                        | 535+ (matches `nvidia/cuda:12.2` base) | NVML 12.x features (volatile ECC, throttle decode). Driver versions below 515 may surface partial NVML.                              |
| Go toolchain      | 1.21 (downstream forks)                    | 1.24.x (current build)               | DEP-05: `log/slog` from stdlib requires ≥1.21. `go.mod` declares `go 1.24.0`.                                                        |
| CUDA library      | 11.x (legacy systems)                      | 12.x preferred                       | 8-entry default discovery path: `/usr/local/cuda-12.6/lib64`, `/usr/local/cuda-12/lib64`, `/usr/local/cuda-11/lib64`, system fallbacks. |
| OS                | Linux production                            | Ubuntu 22.04 / RHEL 9                | macOS supported for development only via stub builds (no eBPF, no NVML).                                                            |
| Architecture      | amd64                                      | amd64                                | arm64 is a follow-on per PKG-03 (NVIDIA driver layout differs on Jetson / Grace Hopper).                                              |

### CUDA library default search list

Default `paths.cuda_lib_search_paths` at
`options/options.go:365-373` (operator-overridable):

1. `/usr/local/cuda-12.6/lib64/libcudart.so` — CUDA 12.6 primary
2. `/usr/local/cuda-12.6/lib64/libcudart.so.12`
3. `/usr/local/cuda-12/lib64/libcudart.so` — CUDA 12.x generic
4. `/usr/local/cuda-12/lib64/libcudart.so.12`
5. `/usr/local/cuda-11/lib64/libcudart.so` — CUDA 11.x legacy
6. `/usr/local/cuda/lib64/libcudart.so` — generic symlink
7. `/usr/lib/x86_64-linux-gnu/libcudart.so` — system library
8. `/usr/lib64/libcudart.so` — RPM-distro system library

When none of these resolve, the agent falls back to a
`/proc/<pid>/maps` scan via `pkg/drivers/nvidia/cuda_uprobe.go` — see
[[hardware/cuda-lib-discovery]] for the multi-library `allCudartPaths`
discovery.

## See also

- [[hardware/cuda-lib-discovery]] — `allCudartPaths` runtime discovery
- [[hardware/nvidia-driver]] — NVIDIA-side DeviceDriver impl
