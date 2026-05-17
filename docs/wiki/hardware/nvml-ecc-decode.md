---
id: nvml-ecc-decode
title: NVML ECC error decode
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[architecture/driver-interface]]"
  - "[[architecture/health-score-algorithm]]"
tags: [hardware, nvml]
sources:
  - pkg/drivers/nvidia/driver.go:165-183
  - pkg/drivers/nvidia/nvml_linux.go:336-338
phase_introduced: 3
---

## What it lists

The fields and counter semantics returned by
`NVIDIADriver.GetECCErrors`
(`pkg/drivers/nvidia/driver.go:173-183`), and the single underlying
NVML call that today populates them
(`pkg/drivers/nvidia/nvml_linux.go:336-338`). The driver-side type is
`drivers.ECCStats` from `pkg/drivers/driver.go:70-74`.

## Why it matters

ECC error counts are the only signal the agent has for "this GPU's
memory is degrading." The single aggregated `UncorrectedErrors`
counter gates the 10% ECC weight inside
[[architecture/health-score-algorithm]] and surfaces through
[[architecture/driver-interface]] via `DeviceECC.GetECCErrors`. The
counter is the routing input loxilb uses to evict an endpoint whose
GPU is throwing uncorrectable memory errors before the workload
crashes.

## How it works

`NVIDIADriver.GetECCErrors` is the driver-side surface
(`pkg/drivers/nvidia/driver.go:173-183`):

```go
return &drivers.ECCStats{
    CorrectedErrors:   0,
    UncorrectedErrors: m.ECCErrors,
}, nil
```

`m.ECCErrors` is populated inside `collectDeviceMetrics` from
`device.GetTotalEccErrors(nvml.MEMORY_ERROR_TYPE_UNCORRECTED,
nvml.VOLATILE_ECC)` (`pkg/drivers/nvidia/nvml_linux.go:336-338`).
There is exactly one NVML call backing the entire `ECCStats` struct
today.

| Field | NVML source | Semantics today |
|-------|--------------|-----------------|
| `CorrectedErrors` | (none — hardcoded 0) | Pinned to 0. A future NVML refactor splits the single counter into corrected + uncorrected; the Phase 7 PLUG-05 plan deliberately did not change the TEST-00 golden behavior, so this stays 0 until that refactor lands. |
| `UncorrectedErrors` | `device.GetTotalEccErrors(MEMORY_ERROR_TYPE_UNCORRECTED, VOLATILE_ECC)` | Total volatile (since-last-reset) uncorrectable ECC errors across the device's memory regions. Monotonically increasing while the device is healthy; zero on a fresh boot. Aggregated counter — does not distinguish DRAM vs L2 vs shared-memory regions. |

`VOLATILE_ECC` (as opposed to `AGGREGATE_ECC`) deliberately tracks
only errors since the last GPU reset, not lifetime totals: a routing
decision should react to recent degradation, not to a 6-month-old
event that has long since been forgiven. The doc comment at
`pkg/drivers/nvidia/driver.go:166-172` documents this choice and the
"single aggregated counter today" caveat.

The `GetECCErrors` method is hermetically testable through the
[[nvml-interface-injection]] seam: a fake `device.GetTotalEccErrors`
return value drives the entire decode path without a real ECC-capable
GPU. See `pkg/drivers/nvidia/nvml_test.go` for the coverage hook.

## See also

- [[nvidia-driver]] — the `DeviceECC.GetECCErrors` adapter on `*NVIDIADriver`
- [[architecture/driver-interface]] — the `DeviceECC` sub-interface contract
- [[architecture/health-score-algorithm]] — the 10%-weighted ECC term that consumes `UncorrectedErrors`
