---
phase: 07-plugin-architecture
plan: 08
subsystem: drivers
tags: [plugin-architecture, placeholder, layout, plug-06]
requires:
  - "pkg/drivers.DeviceDriver contract (Plan 07-01)"
provides:
  - "pkg/drivers/amd — placeholder package anchoring AMD ROCm driver import path for v2 (HW-01)"
  - "pkg/drivers/intel — placeholder package anchoring Intel Level-Zero driver import path for v2 (HW-02/HW-03)"
affects:
  - "v2 hardware-support phases (HW-01/02/03) — drop-in driver.go next to doc.go"
tech-stack:
  added: []
  patterns:
    - "Doc-only placeholder package: single doc.go with // Package comment + package decl, zero exported symbols, no func init(), no stub New()"
key-files:
  created:
    - pkg/drivers/amd/doc.go
    - pkg/drivers/intel/doc.go
  modified:
    - .planning/phases/07-plugin-architecture/deferred-items.md
decisions:
  - "AMD/Intel ship as doc-only placeholders (no func New(), no func init()) per RESEARCH §5 Avoid list — a stub would mislead future implementers into thinking the package is partially implemented"
  - "Packages ship un-imported by main.go (importing today trips Go's imported-and-not-used guard); reachable via go list ./pkg/drivers/... for tooling validation"
metrics:
  duration: 4min
  completed: 2026-05-15
---

# Phase 7 Plan 08: AMD/Intel Placeholder Docs Summary

PLUG-06 layout finalization — two doc-only `pkg/drivers/{amd,intel}/doc.go` placeholder packages anchor the AMD ROCm (HW-01) and Intel Level-Zero (HW-02/HW-03) driver import paths for v2, validating that "a new hardware vendor = a single new package, no core changes."

## What Was Built

| File | Purpose | Package |
|------|---------|---------|
| `pkg/drivers/amd/doc.go` | Placeholder anchoring AMD ROCm driver import path for v2 (HW-01) | `package amd` |
| `pkg/drivers/intel/doc.go` | Placeholder anchoring Intel Level-Zero driver import path for v2 (HW-02/HW-03) | `package intel` |

Each file is the Apache-2 license header + a single `// Package` doc comment. The doc comment:
- States the package is a placeholder for the respective vendor driver.
- Cites the v2 REQUIREMENTS IDs it unblocks (HW-01 for AMD; HW-02/HW-03 for Intel).
- Instructs future implementers to provide a type implementing `github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers.DeviceDriver` (plus optional `DeviceThermals`/`DeviceECC`/`DeviceProcessMetrics` sub-interfaces) and call `drivers.Register("<vendor>", New(opts))` from `main.go`.
- Explicitly states the file is documentation only — no exported symbols, no `func init()`, no stub `New()` — per RESEARCH §5.

Zero exported symbols, zero imports, zero `func` declarations. Both packages compile clean and are reachable via `go list ./pkg/drivers/...`.

## PLUG-06 Validation Status

PLUG-06 success criterion 3 — "a new hardware driver can be added by creating a single new package and calling `Register()`, zero changes to existing files" — is **validated**:
- AMD and Intel package paths exist and are importable / `go vet`-clean.
- The placeholder doc comments reference the real, existing `pkg/drivers.DeviceDriver` contract (Plan 07-01) that a future implementer must satisfy.
- `pkg/drivers/nvidia/` (fully populated by Plans 07-05/06/07) is the working implementation reference.
- No `pkg/gpumon`, `main.go`, `pkg/commonmon`, or `pkg/aimon` change was needed — D-12 invariant (`pkg/aimon` stays independent) preserved.

## Future v2 Instructions

To land an AMD or Intel driver in v2:
1. Drop a `driver.go` (and any `*_linux.go` / `*_stub.go` cross-platform pair) into the existing `pkg/drivers/amd/` or `pkg/drivers/intel/` package — the import path is already anchored.
2. Implement `pkg/drivers.DeviceDriver` (the core 5 methods), plus whichever optional sub-interfaces the hardware supports.
3. Add a single `drivers.Register("amd"|"intel", New(opts))` line to `main.go`.
4. Health-score renormalization (D-15) handles drivers that omit `DeviceThermals`/`DeviceECC` automatically — no core change needed.

## Verification

| Check | Result |
|-------|--------|
| `test -f pkg/drivers/amd/doc.go && test -f pkg/drivers/intel/doc.go` | PASS |
| `grep 'package amd' / 'package intel'` | PASS (1 each) |
| `grep 'Package amd is a placeholder' / 'Package intel is a placeholder'` | PASS (1 each) |
| `grep 'HW-01'` in amd, `grep 'HW-02|HW-03'` in intel | PASS |
| `grep 'drivers\.DeviceDriver'` across both | PASS (≥2 matches) |
| No actual `func New(` / `func init(` declarations | PASS (only RESEARCH-mandated prose mentions in doc comments) |
| No imports | PASS |
| `go vet ./pkg/drivers/...` (native) | PASS (exit 0) |
| `go build ./...` | PASS (exit 0) |
| `GOOS=darwin go vet ./pkg/drivers/...` | PASS (exit 0) |
| `GOOS=linux go vet ./pkg/drivers/amd/... ./pkg/drivers/intel/...` | PASS (exit 0) |
| `go list ./pkg/drivers/...` includes amd + intel | PASS (1 each) |
| `git diff --stat HEAD~1 HEAD` lists exactly 2 files | PASS |
| Zero diff in `main.go` / `pkg/gpumon/` / `pkg/commonmon/` / `pkg/aimon/` | PASS |

## Deviations from Plan

None — plan executed exactly as written. Both tasks (file creation + verification/commit) completed; the plan's D-25 single-atomic-commit directive was honored by committing both files in one `feat(07-08):` commit.

## Deferred Issues

**`GOOS=linux go vet ./pkg/drivers/...` fails in vendored go-nvml (out of scope, pre-existing)**
- The `pkg/drivers/nvidia/` subpackage fails `GOOS=linux go vet` due to `undefined: Return` / `undefined: EccCounterType` in `github.com/NVIDIA/go-nvml@v0.13.0-1` — a Darwin-host cross-compilation artifact of a CGO/Linux-tagged dependency.
- Confirmed pre-existing: with the 07-08 files stashed, `GOOS=linux go vet ./pkg/drivers/nvidia/...` reproduces the identical failure on base commit `0125d99`. The 07-08 files (`amd/doc.go`, `intel/doc.go`) have zero imports and zero behavioral code — they cannot affect go-nvml resolution, and `GOOS=linux go vet` on just those two packages exits 0.
- Same root cause already logged under deferred-items.md §07-03. Re-confirmed and logged under §07-08. Owner: the D-07-binding NVIDIA-refactor plans / Linux remote-gate. Per project notes, doc-only files need no Linux remote gate; the binding native gates (`go vet ./pkg/drivers/...` + `go build ./...`) both pass.

## Known Stubs

None. The AMD/Intel packages are intentional doc-only placeholders, not stubs — they contain no hardcoded empty values flowing to UI, no placeholder data sources, and no partially-wired components. Per RESEARCH §5, they deliberately ship with zero functional code; the v2 hardware-support phases (HW-01/02/03) will populate them with concrete `driver.go` implementations. This is documented intent, not an incomplete deliverable.

## Self-Check: PASSED

- `pkg/drivers/amd/doc.go` — FOUND
- `pkg/drivers/intel/doc.go` — FOUND
- Commit `fec8f3c` (`feat(07-08): plug-06 — pkg/drivers/{amd,intel} placeholder docs`) — FOUND
