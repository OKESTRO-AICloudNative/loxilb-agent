---
id: nvml-interface-injection
title: NVML interface injection on nvmlMonitorImpl
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[architecture/test-seam-discipline]]"
  - "[[architecture/linux-stub-pattern]]"
tags: [hardware, nvml, phase-9.1]
sources:
  - pkg/drivers/nvidia/nvml_linux.go:69-115
phase_introduced: "9.1"
---

## What it is

The `lib nvml.Interface` field on `nvmlMonitorImpl` is the canonical
Phase 9.1-02 test seam that makes every NVML-dependent code path in
`pkg/drivers/nvidia/` testable under `go test ./...` without a real
NVIDIA driver and without root. The field declaration sits at
`pkg/drivers/nvidia/nvml_linux.go:79`; its production default is set
to `nvml.New()` inside `NewNVMLMonitorReal`
(`pkg/drivers/nvidia/nvml_linux.go:104-115`); a sibling
`fake_nvml_test.go` in the same package supplies a struct-based fake
that returns canned `Device` / `Memory` / `Utilization` / `Process`
values.

## Why it matters

Before Phase 9.1-02 the only way to reach `nvmlMonitorImpl.Start`,
`collectDeviceStats`, `collectProcessStats`, or the throttle/ECC
decode paths was to load `libnvidia-ml.so` against a real driver on a
real NVIDIA GPU. That made unit testing on darwin impossible and made
Linux CI flaky against driver-version drift. By routing every NVML
call through an interface field set at construction time, every
production path the NVIDIA driver exposes through
[[nvidia-driver]] becomes exercisable hermetically — Phase 9.1's
coverage uplift on `pkg/drivers/nvidia/` rides directly on this seam.

The seam is also the gate that keeps `nvml-graceful-boot` honest: the
ERROR_LIBRARY_NOT_FOUND branch can only be tested by injecting a fake
that returns that exact `nvml.Return` code, since on a real NVIDIA host
the library is always present. See [[nvml-graceful-boot]] for the
boot-time behavior and how the fake exercises it.

## How it works

The struct field is declared at `pkg/drivers/nvidia/nvml_linux.go:79`:

```go
lib nvml.Interface
```

The doc comment above it (`nvml_linux.go:73-78`) calls out the
production-safety property: because `nvmlMonitorImpl` is unexported
and the field is unexported, no caller outside `pkg/drivers/nvidia/`
can inject a fake — only the package's own `_test.go` files can.
Combined with Go's build-time exclusion of `_test.go` from production
binaries, this means the seam cannot leak into a shipped agent.

`NewNVMLMonitorReal` sets the production default at
`pkg/drivers/nvidia/nvml_linux.go:109-114`:

```go
return &nvmlMonitorImpl{
    lib: nvml.New(),
    ...
}, nil
```

Tests construct an `nvmlMonitorImpl` directly with a fake `lib` field
populated. Every method on `nvmlMonitorImpl` that touches NVML —
`Start` (`nvml_linux.go:133-145`), `Stop` (`nvml_linux.go:196-204`),
`collectDeviceMetrics` (`nvml_linux.go:303-340`), and
`collectProcessStats` (`nvml_linux.go:342-380`) — routes through
`n.lib.X(...)` instead of calling `nvml.X(...)` package functions, so
the fake is the surface seen by the code under test.

This pattern is the first of the four canonical seams documented in
[[architecture/test-seam-discipline]]. The discipline list mandates
that every new driver follow the same shape: an unexported interface
field, a production default set in a constructor, and same-package
fakes for testing.

## See also

- [[nvidia-driver]] — the NVIDIADriver adapter that wraps this seam'd monitor
- [[architecture/test-seam-discipline]] — the four-pattern discipline list this is pattern #1
- [[architecture/linux-stub-pattern]] — the darwin-build sibling pattern that lives alongside this seam
