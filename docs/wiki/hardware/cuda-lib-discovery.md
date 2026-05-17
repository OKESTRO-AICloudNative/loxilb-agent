---
id: cuda-lib-discovery
title: CUDA runtime library discovery
type: concept
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/cuda-uprobe-monitor]]"
  - "[[nvidia-driver]]"
tags: [hardware, cuda, phase-2.1]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go:1105-1133
  - pkg/drivers/nvidia/cuda_uprobe.go:1135-1175
  - options/options.go:339-373
phase_introduced: "2.1"
---

## What it is

CUDA runtime discovery is the three-tier search path
`findCUDARuntimeLibrary` walks to locate `libcudart.so` at agent
startup so the CUDA uprobe monitor can attach kernel uprobes against
its symbols. The function lives at
`pkg/drivers/nvidia/cuda_uprobe.go:1105-1133`. Tier 2 is a built-in
ordered path list sourced from `options.PathsConfig.CUDALibSearchPaths`
(declared at `options/options.go:139-143`, defaulted at
`options/options.go:365-373`). Tier 3 scans `/proc/<pid>/maps` for any
already-loaded `libcudart.so` via
`scanProcMapsForCUDART` at
`pkg/drivers/nvidia/cuda_uprobe.go:1135-1175`.

## Why it matters

The CUDA uprobe monitor cannot attach without a concrete
`libcudart.so` path: kernel uprobes target a file inode, not a
library name. CUDA installs vary across hosts — `/usr/local/cuda-12.6`,
`/usr/local/cuda-12`, `/usr/local/cuda` symlinks, the Debian system
package at `/usr/lib/x86_64-linux-gnu`, custom Conda envs, or none at
all. A version-ordered Tier 2 list + a Tier 3 process-scan fallback
lets the agent attach reliably across that variation without
operator action. When discovery fails (no toolkit installed and no
CUDA processes running), the monitor returns a clear error rather
than silently attaching to a wrong library — see
[[probes/cuda-uprobe-monitor]] for the consumer-side handling.

## How it works

`findCUDARuntimeLibrary` (`pkg/drivers/nvidia/cuda_uprobe.go:1110-1133`)
walks two tiers in order; a Tier 1 caller-supplied `CUDARTPath` is
consulted by the caller before Tier 2 is reached
(`pkg/drivers/nvidia/cuda_uprobe.go:362` constructs the discovery
chain). Tier 2 iterates `searchPaths`, returning the first
`os.Stat`-confirmed entry; on empty input the function falls back to
`options.DefaultOptions().Paths.CUDALibSearchPaths`.

The 7-element default list at `options/options.go:365-372` is ordered
"newest, most-specific first" so a host with both CUDA 12.6 and the
generic `/usr/local/cuda` symlink resolves to 12.6:

| Order | Path | Purpose |
|-------|------|---------|
| 1 | `/usr/local/cuda-12.6/lib64/libcudart.so` | CUDA 12.6 primary |
| 2 | `/usr/local/cuda-12.6/lib64/libcudart.so.12` | CUDA 12.6 versioned soname |
| 3 | `/usr/local/cuda-12/lib64/libcudart.so` | CUDA 12.x generic |
| 4 | `/usr/local/cuda-12/lib64/libcudart.so.12` | CUDA 12.x versioned soname |
| 5 | `/usr/local/cuda-11/lib64/libcudart.so` | CUDA 11.x |
| 6 | `/usr/local/cuda/lib64/libcudart.so` | Toolkit generic symlink |
| 7 | `/usr/lib/x86_64-linux-gnu/libcudart.so` | Debian/Ubuntu system package |

When every Tier-2 path misses, the function invokes
`scanProcMapsForCUDART` (`pkg/drivers/nvidia/cuda_uprobe.go:1136-1165`).
That helper opens `/proc`, iterates every PID directory
(`pkg/drivers/nvidia/cuda_uprobe.go:1151-1162`), and runs
`scanMapsFile` (`pkg/drivers/nvidia/cuda_uprobe.go:1177-1202`) against
the corresponding `/proc/<pid>/maps`. The regexp
`libcudart\.so[.\d]*` (`pkg/drivers/nvidia/cuda_uprobe.go:1149`)
matches any libcudart soname; the line parser extracts the
last whitespace-delimited field, which is the resolved pathname for
the loaded library. The first hit wins.

The result is exposed to the uprobe monitor as a path AND a
multi-library list. `discoverAllCUDARuntimeLibraries` at
`pkg/drivers/nvidia/cuda_uprobe.go:1275` walks beyond the first hit
to find every libcudart variant the host carries (PyTorch, TensorFlow,
and custom installs frequently bundle their own); the `allCudartPaths`
field on `CUDAUprobeMonitor`
(`pkg/drivers/nvidia/cuda_uprobe.go:209`) carries the resulting slice
so the monitor can attach uprobes against every variant in turn.

## See also

- [[probes/cuda-uprobe-monitor]] — the consumer that calls `findCUDARuntimeLibrary` and attaches uprobes against the result
- [[nvidia-driver]] — the driver wrapper that hosts the CUDA uprobe monitor
