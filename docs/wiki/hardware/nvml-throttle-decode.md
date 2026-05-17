---
id: nvml-throttle-decode
title: NVML throttle-reason decode
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[architecture/health-score-algorithm]]"
  - "[[architecture/driver-interface]]"
tags: [hardware, nvml]
sources:
  - pkg/drivers/nvidia/nvml_linux.go:294-335
phase_introduced: 3
---

## What it lists

The five `nvml.ClocksThrottleReason*` constants the agent interprets as
"the device is actively throttling," the bitmask aggregation that turns
them into a single `IsThrottling` boolean on `gpumon.GPUMetrics`, and
the routing impact of each constant. The `GpuIdle` reason (`0x01`) is
intentionally excluded — it represents normal idle, not throttling.
The list lives as the `throttleMaskAny` constant at
`pkg/drivers/nvidia/nvml_linux.go:297-301`.

## Why it matters

The throttle-reason bitmask is the only signal the agent has for
"this GPU is alive but cannot accept full-rate work." The boolean
`IsThrottling` flag derived from it gates the 15% throttling weight
inside [[architecture/health-score-algorithm]] and surfaces through
[[architecture/driver-interface]] via `DeviceThermals.GetThrottlingState`.
If the decode list drifts from the go-nvml constant set, the health
score silently lies about routing safety and loxilb's routing
decisions go wrong without an obvious error path.

## How it works

The constant aggregation at
`pkg/drivers/nvidia/nvml_linux.go:297-301`:

```go
const throttleMaskAny = nvml.ClocksThrottleReasonHwThermalSlowdown |
    nvml.ClocksThrottleReasonSwThermalSlowdown |
    nvml.ClocksThrottleReasonHwPowerBrakeSlowdown |
    nvml.ClocksThrottleReasonSwPowerCap |
    nvml.ClocksThrottleReasonHwSlowdown
```

`collectDeviceMetrics` reads the live bitmask via
`device.GetCurrentClocksThrottleReasons()`
(`pkg/drivers/nvidia/nvml_linux.go:333-335`) and sets
`metrics.IsThrottling = reasons&throttleMaskAny != 0`. The header
comment block at `pkg/drivers/nvidia/nvml_linux.go:34-40` maps the
go-nvml constants back to their pre-Phase-3 raw bit values for
future-archaeology — the legacy code used `0x04 | 0x08 | 0x20 | 0x40 | 0x80`.

| Constant | Raw bit | Human meaning | Routing impact |
|----------|---------|---------------|-----------------|
| `nvml.ClocksThrottleReasonHwSlowdown` | `0x08` | Hardware slowdown: a low-priority hardware safety throttle (e.g., HW slowdown signal asserted; PMon power excursion). | Treat as throttling. The device is not at full clocks; loxilb should de-prefer this endpoint. |
| `nvml.ClocksThrottleReasonSwPowerCap` | `0x04` | Software-enforced power-cap throttle: an operator-set or driver-policy power limit is being honored. | Treat as throttling. The cap was chosen for a reason (datacenter PDU, customer SLA); avoid driving more work through this GPU. |
| `nvml.ClocksThrottleReasonHwPowerBrakeSlowdown` | `0x80` | Hardware power-brake slowdown: external HW signal forcing clocks down (e.g., PSU brown-out, GPIO power-brake assertion). | Treat as throttling. This is a hardware-asserted safety condition; the device cannot make routing guarantees. |
| `nvml.ClocksThrottleReasonHwThermalSlowdown` | `0x40` | Hardware thermal slowdown: temperature threshold triggered HW thermal throttling. | Treat as throttling. The GPU is hot enough that silicon is protecting itself; de-prefer aggressively. |
| `nvml.ClocksThrottleReasonSwThermalSlowdown` | `0x20` | Software thermal slowdown: driver/firmware is actively reducing clocks to manage temperature. | Treat as throttling. The driver is already throttling proactively; loxilb should keep new conversations off this endpoint. |

The `GpuIdle` reason (`nvml.ClocksThrottleReasonGpuIdle`, `0x01`) is
deliberately not part of the mask: it means the device has no active
work and is in a power-save state, not that it would underperform if
work arrived.

## See also

- [[nvidia-driver]] — the `DeviceThermals.GetThrottlingState` adapter that surfaces the boolean
- [[architecture/health-score-algorithm]] — the 15%-weighted term gated on this boolean
- [[architecture/driver-interface]] — the `DeviceThermals` sub-interface contract
