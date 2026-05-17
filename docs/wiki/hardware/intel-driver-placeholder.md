---
id: intel-driver-placeholder
title: Intel driver placeholder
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
  - pkg/drivers/intel/doc.go
phase_introduced: 7
---

## What it is

`pkg/drivers/intel/` ships exactly one file —
`pkg/drivers/intel/doc.go` — that anchors the import path for a
future Intel Level-Zero `DeviceDriver` implementation. The file is
documentation only: no exported symbols, no `func init()`, no stub
`New()` constructor. The package declaration sits at
`pkg/drivers/intel/doc.go:33` (`package intel`) and the documentation
block sits at `pkg/drivers/intel/doc.go:15-32`.

## Why it matters

The placeholder exists for two reasons:

1. **Import-path anchor.** When the future v2 Intel driver lands per
   `REQUIREMENTS.md` HW-02 / HW-03, the import path
   `github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/intel` is
   already stable. The driver lands as a single new file in the same
   package — no registry changes, no main.go restructuring, no
   contract negotiation needed beyond satisfying the existing
   [[architecture/driver-interface]] contract.
2. **Wiki / IDE discoverability.** A contributor opening
   `pkg/drivers/` in their IDE sees `intel/` next to `nvidia/` and
   `amd/`. The doc comment in `doc.go` tells them exactly what to
   do to implement the driver — see step 1 of
   [[howto-add-new-driver]] for the recipe that uses this file as
   the starting template.

Per Phase 7 RESEARCH §5 the placeholder deliberately omits a stub
`New()` and `func init()`. A stub `New() *IntelDriver` that returns
an unimplemented driver would mislead future implementers into
thinking the package is partially implemented and would also make
`drivers.Register("intel", ...)` succeed at startup against a driver
whose every method panics. The package is therefore strictly empty
documentation until the real implementation lands.

## How it works

The doc-only convention is enforced by what
`pkg/drivers/intel/doc.go` explicitly does NOT contain. Reading the
file (`pkg/drivers/intel/doc.go:15-32`):

- The package comment block names the future implementer's task:
  provide a type satisfying `pkg/drivers.DeviceDriver` plus any
  optional sub-interfaces (`DeviceThermals`, `DeviceECC`,
  `DeviceProcessMetrics`).
- The comment names the registration site: call
  `drivers.Register("intel", New(opts))` from `main.go` (mirroring
  the existing `drivers.Register("nvidia", nvidia.New(opts))` call
  site).
- The comment links the requirement: `REQUIREMENTS.md HW-02 / HW-03`
  (Intel discrete GPU / Intel NPU / IPU coverage) is the v2 work
  item that closes this placeholder.

Until then, the file makes the package a valid Go target
(`go build ./pkg/drivers/intel/` succeeds) without contributing any
runtime behavior. The driver registry is never populated with an
`"intel"` entry, so the orchestrator's
`drivers.Registry.GetAll()` (`pkg/drivers/registry.go:87-95`) returns
only `"nvidia"` today.

The Intel placeholder is structurally identical to
[[amd-driver-placeholder]] — both anchor a future vendor driver
behind a single documentation-only `doc.go`. When the real Intel
driver lands, the implementer will follow [[howto-add-new-driver]]
step-by-step. The reference implementation for shape, naming, and
lifecycle is the NVIDIA driver — see [[nvidia-driver]].

## See also

- [[nvidia-driver]] — the only concrete `DeviceDriver` implementation today; the reference for the future Intel driver
- [[howto-add-new-driver]] — the step-by-step recipe a future Intel driver implementer follows
- [[architecture/driver-interface]] — the contract the future Intel driver must satisfy
