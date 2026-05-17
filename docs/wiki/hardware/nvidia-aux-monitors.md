---
id: nvidia-aux-monitors
title: NVIDIA auxiliary-monitor aggregate
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[architecture/plugin-architecture]]"
  - "[[architecture/degrade-and-continue]]"
tags: [hardware, phase-7]
sources:
  - pkg/drivers/nvidia/aux_monitors.go:42-152
  - pkg/drivers/nvidia/aux_monitors.go:197-256
phase_introduced: 7
---

## What it is

`VLLMCommonMonitors` is the NVIDIA-internal aggregate of the
CUDA-specific auxiliary monitors that the NVIDIA driver carries
alongside the cross-vendor `DeviceDriver` contract. It coordinates
three monitors: the vLLM production marker monitor, the vLLM hello
tracing monitor (mutually exclusive with marker), and the Tier 1
common-probe monitor. The struct definition lives at
`pkg/drivers/nvidia/aux_monitors.go:42-53`; lifecycle management lives
in the same file at `:197-256`.

This aggregate exists because Phase 7 PLUG-05 Plan C relocated these
monitors out of `pkg/gpumon/monitor.go` and into the NVIDIA driver
package — vLLM and common-probe instrumentation rely on uprobes
against `libvllm_markers.so` and `libgpudp.a`, both of which are
CUDA-specific and therefore not part of any cross-vendor interface.

## Why it matters

The aggregate is the wiring point that lets the orchestrator drive
the NVIDIA-specific auxiliary surface through a single
`AuxMonitors().Start(ctx)` / `.Stop()` pair instead of fanning out to
three independent constructors. It is also the
[[architecture/degrade-and-continue]] enforcement boundary: each
construction failure is logged via `slog.Warn` and the corresponding
field is left nil; each start failure is collected via `errors.Join`
and returned as an aggregate so the orchestrator can decide whether
to surface a startup error. A failed auxiliary monitor never aborts
the agent.

The orchestrator reaches the aggregate via a structural-typing seam:
`pkg/gpumon` never names `*VLLMCommonMonitors` directly (which would
introduce a circular import). Instead `main.go` calls
`GPUMonitor.UseAuxMonitors(nvidiaDriver.AuxMonitors())`
(`pkg/drivers/nvidia/driver.go:259-261` exposes the accessor) and the
orchestrator works against a local structural interface. This mirrors
the Plan 07-06 `ebpfKernelMonitor` injection pattern documented in
[[architecture/plugin-architecture]].

## How it works

`NewVLLMCommonMonitors(opts)`
(`pkg/drivers/nvidia/aux_monitors.go:61-151`) inspects three opts
flags and gates construction on each:

1. **vLLM marker (production)** — `opts.EnableVLLMMonitoring`. Construction
   call at `pkg/drivers/nvidia/aux_monitors.go:72-87`; failure logs
   `slog.Warn` and leaves `vllmMarkerMon=nil`. Paths come from
   `opts.Paths.VLLMMarkerBPFPath` + `opts.Paths.MarkerLibPath`
   (Phase 5 CONF-01 operator-overridable).
2. **vLLM hello (verification)** — `opts.EnableVLLMHelloTracing`. Mutually
   exclusive with marker; constructed only when marker is disabled.
   Construction at `pkg/drivers/nvidia/aux_monitors.go:88-109`.
3. **Common-probe (Tier 1)** — `opts.EnableCommonProbe`. Construction at
   `pkg/drivers/nvidia/aux_monitors.go:114-148`. The
   `commonProbeConfig.Enable*` flags are filled from
   `opts.ProbeCategories` (`network`, `scheduler`, `memory`,
   `thermal`); unknown category strings log a warning and are skipped.

`RegisterMetrics` (`pkg/drivers/nvidia/aux_monitors.go:158-195`)
registers Prometheus collectors for the marker and common-probe
monitors. The hello monitor registers its own collectors inside
`initMetrics`, so the aggregate skips it.
`prometheus.AlreadyRegisteredError` is tolerated to support test
re-registration.

`Start(ctx)` (`pkg/drivers/nvidia/aux_monitors.go:203-238`) calls
`RegisterMetrics` then walks the three monitors in order. Per-monitor
failures are appended to a local `errs` slice and the aggregated
result is returned via `errors.Join(errs...)`. The all-success path
returns `nil` because `errors.Join(nil...)` returns `nil`. This is
the WR-08 (07-REVIEW.md) "errgroup-style aggregate" fix that makes
the orchestrator's `err != nil` check at
`pkg/gpumon/monitor.go:387` live.

`Stop()` (`pkg/drivers/nvidia/aux_monitors.go:242-256`) is best-effort:
errors from each monitor's `Close` / `Stop` are swallowed (mirrors
the pre-Phase-7 `GPUMonitor.Close` teardown behavior verbatim).

## See also

- [[nvidia-driver]] — the parent `NVIDIADriver` that constructs this aggregate
- [[architecture/plugin-architecture]] — Phase 7 PLUG-05 plan + the structural-typing seam pattern
- [[architecture/degrade-and-continue]] — the failure policy the aggregate enforces at construction + start
