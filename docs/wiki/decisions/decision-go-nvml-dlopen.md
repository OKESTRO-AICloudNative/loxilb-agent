---
id: decision-go-nvml-dlopen
title: Replace hand-rolled NVML CGO with go-nvml runtime dlopen
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[hardware/go-nvml-runtime-dlopen]]"
  - "[[hardware/nvml-graceful-boot]]"
tags: [decision, nvml, phase-3]
sources:
  - .planning/phases/03-dependency-modernization/03-02-SUMMARY.md
  - .planning/REQUIREMENTS.md
phase_introduced: 3
---

## What was decided

Phase 3 DEP-01 deleted 86 hand-rolled CGO wrappers around the NVIDIA
Management Library (libnvidia-ml.so) and replaced them with the NVIDIA/go-nvml
library used in runtime-dlopen mode. The agent no longer links against
`libnvidia-ml-dev` at build time; instead go-nvml opens the shared library
at first use with `dlopen("libnvidia-ml.so.1", RTLD_LAZY|RTLD_NODELETE)` and
resolves symbols on demand. The build environment dropped the
`libnvidia-ml-dev` package, and `apt install`-driven container builds got
appreciably simpler.

## Why

The hand-rolled wrappers were 86 functions of `//export`-style CGO with
parallel error handling, parallel return-value translation, and a stale
1.x-era subset of the NVML surface. Every NVML upgrade required hand-touching
the wrappers. The NVIDIA/go-nvml library wraps the *full* NVML surface,
is upstream-maintained as new NVML versions ship, and supports runtime
dlopen — which means the agent can boot on a host without libnvidia-ml.so
present and degrade gracefully rather than crash on a missing symbol. The
combination eliminates a build dependency (no libnvidia-ml-dev), eliminates
86 lines of bespoke wrapper code, and gives the agent a future-proof
upgrade path.

## Consequences

When libnvidia-ml.so is absent at runtime (CPU-only nodes, AMD/Intel-only
nodes, containers with the NVIDIA driver bind-mount missing), the agent
emits a `nvml_unavailable` log line and continues without the NVML probe —
all NVML-fed metrics (`gpu_*` family) are zero, but the rest of the agent
runs. See [[hardware/nvml-graceful-boot]] for the absent-library code path
and [[hardware/go-nvml-runtime-dlopen]] for the dlopen pattern. Future
hardware drivers that wrap vendor shared libraries should follow the same
pattern: runtime dlopen with graceful-absent handling rather than build-time
linkage.

## See also

- [[hardware/go-nvml-runtime-dlopen]] — the dlopen implementation pattern
- [[hardware/nvml-graceful-boot]] — the absent-library code path
