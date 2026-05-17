---
id: nvidia-driver
title: NVIDIA driver — first DeviceDriver reference implementation
type: concept
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/driver-interface]]"
  - "[[architecture/plugin-architecture]]"
  - "[[nvml-interface-injection]]"
  - "[[nvml-graceful-boot]]"
  - "[[nvidia-aux-monitors]]"
  - "[[go-nvml-runtime-dlopen]]"
tags: [hardware, nvml, phase-7]
sources:
  - pkg/drivers/nvidia/driver.go
  - pkg/drivers/nvidia/nvml_linux.go:69-115
phase_introduced: 7
---

## What it is

`NVIDIADriver` is the first concrete implementation of the Phase 7
`pkg/drivers.DeviceDriver` contract. It lives at
`pkg/drivers/nvidia/driver.go:41-61` and adapts the internal
`nvmlMonitorImpl` (`pkg/drivers/nvidia/nvml_linux.go:69-99`) into the
five core `DeviceDriver` methods plus the three optional capability
sub-interfaces — `DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics`.
Compile-time satisfaction of all four interfaces is asserted via the
canonical `var _ drivers.X = (*NVIDIADriver)(nil)` block in
`nvml_test.go` (cited in the `NVIDIADriver` doc comment at
`pkg/drivers/nvidia/driver.go:35-40`).

## Why it matters

NVIDIA is the only vendor driver shipped today, so the rest of the
orchestrator — the Prometheus exporter, the gRPC server, the
health-score algorithm — exists entirely against the
`DeviceDriver` + optional sub-interfaces seen through this implementation.
The driver is also the only "reference impl" a contributor has when
following [[howto-add-new-driver]]: AMD and Intel ship as
documentation-only placeholders (see [[amd-driver-placeholder]] and
[[intel-driver-placeholder]]). If `NVIDIADriver` does not honor the
contract, every downstream consumer breaks at type-assertion time —
which is exactly the property [[architecture/driver-registry]] uses to
gate optional weighted terms via runtime type assertion.

## How it works

The 5 core `DeviceDriver` methods are thin adapters that delegate to
`nvmlMonitorImpl` and translate the internal `gpumon.GPUMetrics` shape
into the orchestrator-consumed `drivers.DeviceStats` shape:

- `Initialize(ctx)` at `pkg/drivers/nvidia/driver.go:95-97` calls
  `monitor.Start(ctx)`. The Phase 3 DEP-01 D-02 graceful-boot semantics
  (`libnvidia-ml.so` absent → log + return nil) live inside
  `nvmlMonitorImpl.Start` (`pkg/drivers/nvidia/nvml_linux.go:125-183`)
  and are preserved verbatim — see [[nvml-graceful-boot]].
- `GetDeviceCount` (`driver.go:100-102`) returns
  `monitor.GetDeviceCount()`.
- `GetDeviceInfo(deviceID)` (`driver.go:105-118`) reads
  `monitor.GetDeviceStats()`, asserts the device exists, and returns a
  `*drivers.DeviceInfo{Index, Name}` — UUID/PCIeBus stay empty until a
  future NVML refactor surfaces them.
- `GetDeviceStats(deviceID)` (`driver.go:121-142`) collects the
  per-poll hardware snapshot (Temperature, PowerUsage,
  MemoryUsed/Total/Free, GPUUtilization, MemoryUtilization, SMClock,
  MemClock) from the same `monitor.GetDeviceStats()` map.
- `Shutdown(ctx)` (`driver.go:145-147`) calls `monitor.Stop()` which
  cancels the polling goroutine and shuts NVML down.

The three optional sub-interfaces are implemented on the same receiver:

- `DeviceThermals.GetThrottlingState(deviceID)` at
  `pkg/drivers/nvidia/driver.go:152-163` — surfaces the boolean
  `IsThrottling` flag computed from the throttle-reason bitmask (see
  [[nvml-throttle-decode]]) plus the SM + memory clocks.
- `DeviceECC.GetECCErrors(deviceID)` at `driver.go:173-183` — returns
  `*ECCStats` with `UncorrectedErrors` populated from the single
  aggregated `VOLATILE_ECC` counter; `CorrectedErrors` stays 0 today
  (see [[nvml-ecc-decode]]).
- `DeviceProcessMetrics.GetProcessMetrics()` at `driver.go:188-200` —
  builds a `map[uint32]*ProcessMetrics` keyed by PID from
  `monitor.GetProcessMetrics()`.

Beyond the core contract, `NVIDIADriver` also carries two NVIDIA-only
surfaces injected into the orchestrator via accessor methods rather
than the cross-vendor interface: the kernel-uprobe monitor
(`EBPFMonitor()` at `driver.go:222-224`, surfaced through Phase 7
PLUG-05 Plan B) and the auxiliary monitor aggregate (`AuxMonitors()`
at `driver.go:259-261`, see [[nvidia-aux-monitors]]). These are
CUDA-specific and explicitly out of the cross-vendor `pkg/drivers`
contract.

## See also

- [[architecture/driver-interface]] — the 5-method core + 3 optional sub-interfaces this implements
- [[architecture/plugin-architecture]] — the Phase 7 plugin model that this is the first reference impl of
- [[nvml-interface-injection]] — the test seam on `nvmlMonitorImpl` that makes this hermetically testable
- [[nvml-graceful-boot]] — `libnvidia-ml.so`-absent path preserved inside `Initialize`
- [[nvidia-aux-monitors]] — the vLLM marker/hello + common-probe aggregate the driver also carries
- [[go-nvml-runtime-dlopen]] — why no `libnvidia-ml-dev` build dependency is needed
