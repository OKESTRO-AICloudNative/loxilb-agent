---
id: amd-driver-placeholder
title: AMD driver placeholder
type: concept
audience: [developer]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[howto-add-new-driver]]"
  - "[[architecture/driver-interface]]"
tags: [hardware, phase-7]
sources:
  - pkg/drivers/amd/doc.go
phase_introduced: 7
---

## What it is

`pkg/drivers/amd/` ships exactly one file —
`pkg/drivers/amd/doc.go` — that anchors the import path for a future
AMD ROCm `DeviceDriver` implementation. The file is documentation
only: no exported symbols, no `func init()`, no stub `New()`
constructor. The package declaration sits at
`pkg/drivers/amd/doc.go:32` (`package amd`) and the documentation
block sits at `pkg/drivers/amd/doc.go:15-31`.

## Why it matters

The placeholder exists for two reasons:

1. **Import-path anchor.** When the future v2 AMD driver lands per
   `REQUIREMENTS.md` HW-01, the import path
   `github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/amd` is already
   stable. The driver lands as a single new file in the same package
   — no registry changes, no main.go restructuring, no contract
   negotiation needed beyond satisfying the existing
   [[architecture/driver-interface]] contract.
2. **Wiki / IDE discoverability.** A contributor opening
   `pkg/drivers/` in their IDE sees `amd/` next to `nvidia/` and
   `intel/`. The doc comment in `doc.go` tells them exactly what to
   do to implement the driver — see step 1 of
   [[howto-add-new-driver]] for the recipe that uses this file as
   the starting template.

Per Phase 7 RESEARCH §5 the placeholder deliberately omits a stub
`New()` and `func init()`. A stub `New() *AMDDriver` that returns an
unimplemented driver would mislead future implementers into thinking
the package is partially implemented and would also make
`drivers.Register("amd", ...)` succeed at startup against a driver
whose every method panics. The package is therefore strictly empty
documentation until the real implementation lands.

## How it works

The doc-only convention is enforced by what `pkg/drivers/amd/doc.go`
explicitly does NOT contain. Reading the file
(`pkg/drivers/amd/doc.go:15-31`):

- The package comment block names the future implementer's task:
  provide a type satisfying `pkg/drivers.DeviceDriver` plus any
  optional sub-interfaces (`DeviceThermals`, `DeviceECC`,
  `DeviceProcessMetrics`).
- The comment names the registration site: call
  `drivers.Register("amd", New(opts))` from `main.go` (mirroring the
  existing `drivers.Register("nvidia", nvidia.New(opts))` call site).
- The comment links the requirement: `REQUIREMENTS.md HW-01` (AMD
  ROCm support) is the v2 work item that closes this placeholder.

Until then, the file makes the package a valid Go target
(`go build ./pkg/drivers/amd/` succeeds) without contributing any
runtime behavior. The driver registry is never populated with an
`"amd"` entry, so the orchestrator's
`drivers.Registry.GetAll()` (`pkg/drivers/registry.go:87-95`) returns
only `"nvidia"` today.

When the real AMD driver lands, the implementer will follow
[[howto-add-new-driver]] step-by-step. The reference implementation
for shape, naming, and lifecycle is the NVIDIA driver — see
[[nvidia-driver]].

## See also

- [[nvidia-driver]] — the only concrete `DeviceDriver` implementation today; the reference for the future AMD driver
- [[howto-add-new-driver]] — the step-by-step recipe a future AMD driver implementer follows
- [[architecture/driver-interface]] — the contract the future AMD driver must satisfy
