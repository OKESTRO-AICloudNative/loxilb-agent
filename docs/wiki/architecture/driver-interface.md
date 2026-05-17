---
id: driver-interface
title: DeviceDriver interface
type: api
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[plugin-architecture]]"
  - "[[driver-registry]]"
  - "[[hardware/nvidia-driver]]"
tags: [api, phase-7]
sources:
  - pkg/drivers/driver.go:76-116
phase_introduced: 7
---

## What it is

`DeviceDriver` is the Phase 7 contract every vendor driver implements.
It has 5 core methods that the orchestrator depends on, plus three
optional capability sub-interfaces — `DeviceThermals`, `DeviceECC`,
`DeviceProcessMetrics` — that drivers MAY satisfy. The capability
pattern mirrors `io.Reader` / `io.ReaderAt`: the orchestrator type-
asserts at runtime to gate vendor-specific behavior without widening
the core contract.

## Why it matters

Every consumer in `pkg/gpumon` — the Prometheus exporter, the gRPC
server, the health-score algorithm — reads GPU state exclusively
through `DeviceDriver` and the three optional sub-interfaces. The
contract is what lets AMD and Intel drivers land later (Plans
07-08 / v2 HW-01) without touching the orchestrator. It is also the
gate the renormalization algorithm uses to decide which weighted
terms participate in a given driver's score — see
[[health-score-renormalization]].

## How it works

The 5 core methods (`pkg/drivers/driver.go:88-94`):

```go
type DeviceDriver interface {
    Initialize(ctx context.Context) error
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    GetDeviceStats(deviceID int) (*DeviceStats, error)
    Shutdown(ctx context.Context) error
}
```

- `Initialize(ctx)` is called by `Registry.InitializeAll`
  (`pkg/drivers/registry.go:127-145`). Failure here triggers degrade-
  and-continue: the driver is marked `failed` and the agent keeps
  running.
- `GetDeviceCount` / `GetDeviceInfo` are read once per discovery cycle;
  `GetDeviceInfo` returns the static identity (`DeviceInfo` at
  `pkg/drivers/driver.go:23-28`: Index, UUID, Name, PCIeBus).
- `GetDeviceStats` is called per metrics-collection tick. `DeviceStats`
  (`pkg/drivers/driver.go:39-49`) is the orchestrator-consumed subset
  of GPUMetrics: Temperature, PowerUsage, MemoryUsed, MemoryTotal,
  MemoryFree, GPUUtilization, MemoryUtilization, SMClock, MemClock.
- `Shutdown` is called by `Registry.ShutdownAll`
  (`pkg/drivers/registry.go:150-156`) on agent termination, best-effort
  (errors are not propagated).

The three optional sub-interfaces (`pkg/drivers/driver.go:96-116`):

- `DeviceThermals.GetThrottlingState(deviceID)` — returns a
  `*ThrottlingState` (`pkg/drivers/driver.go:62-68`: IsThrottling,
  ClockSM, ClockMemory). Gates the 15% throttling weight in the
  health-score renormalization.
- `DeviceECC.GetECCErrors(deviceID)` — returns a `*ECCStats`
  (`pkg/drivers/driver.go:70-74`: CorrectedErrors, UncorrectedErrors).
  Gates the 10% ECC weight.
- `DeviceProcessMetrics.GetProcessMetrics()` — returns a
  `map[uint32]*ProcessMetrics` keyed by PID. Used by the Prometheus
  exporter to emit per-PID GPU memory.

The NVIDIA driver at `pkg/drivers/nvidia/driver.go` (see
[[hardware/nvidia-driver]]) implements all 5 core methods plus all 3
optional sub-interfaces. AMD/Intel placeholder packages
(`pkg/drivers/amd/doc.go`, `pkg/drivers/intel/doc.go`) anchor the
v2 import paths.

## See also

- [[plugin-architecture]] — the overall Phase 7 plugin model
- [[driver-registry]] — registry that holds and drives DeviceDriver instances
- [[hardware/nvidia-driver]] — the NVIDIA implementation of this contract (cross-cluster)
