---
id: nvml-graceful-boot
title: NVML graceful boot on libnvidia-ml.so absence
type: concept
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvidia-driver]]"
  - "[[architecture/degrade-and-continue]]"
  - "[[go-nvml-runtime-dlopen]]"
  - "[[decision-go-nvml-dlopen]]"
tags: [hardware, nvml, phase-3]
sources:
  - pkg/drivers/nvidia/nvml_linux.go:117-183
phase_introduced: 3
---

## What it is

Graceful boot is the Phase 3 DEP-01 D-02 behavior wired into
`nvmlMonitorImpl.Start` so that the agent boots cleanly on hosts where
`libnvidia-ml.so` is absent — CPU-only nodes, air-gapped builds,
container images that intentionally omit the NVIDIA userland. Instead
of failing at startup, the NVML monitor logs a one-shot warning,
leaves `deviceCount=0` and `deviceStats` empty, marks itself running
(so `Stop()` becomes a no-op), and returns `nil`. The
[[nvidia-driver]] propagates that `nil` straight up through
`Registry.InitializeAll`, so the agent continues to operate without
NVIDIA device metrics.

## Why it matters

Without this path, every CPU-only or air-gapped deployment would have
to either install `libnvidia-ml.so` (defeating the point) or strip the
NVIDIA driver out of `main.go`'s registration block. Graceful boot is
also the operational pre-condition that makes the
[[architecture/degrade-and-continue]] policy meaningful: the driver
registry's [[architecture/driver-registry]] reports
`agent_plugin_health{name="nvidia"}` as `healthy` even with zero
devices, because `Initialize` did not return an error — the operator
sees an empty device count rather than a crashed agent. Other NVML
initialization failures (DRIVER_NOT_LOADED, NO_PERMISSION, …) still
surface as real errors so they are not silently swallowed.

## How it works

`Start` examines the return code from `nvml.Init()` and forks based on
the specific code (`pkg/drivers/nvidia/nvml_linux.go:133-145`):

```go
rc := n.lib.Init()
if rc != nvml.SUCCESS {
    if rc == nvml.ERROR_LIBRARY_NOT_FOUND {
        slog.Warn("nvml unavailable — GPU device metrics will be empty",
            "error", n.lib.ErrorString(rc))
        n.deviceCount = 0
        n.deviceStats = make(map[int]*gpumon.GPUMetrics)
        n.running = true
        // No pollLoop spawned — short-circuit per D-02 step 4.
        return nil
    }
    return fmt.Errorf("failed to initialize NVML: %s", n.lib.ErrorString(rc))
}
```

Four invariants make this path safe:

1. **One-shot log.** The `slog.Warn` happens once per agent process
   (Start is called once on Initialize). There is no per-poll retry
   that would generate log noise.
2. **No goroutine spawned.** The pollLoop goroutine
   (`pkg/drivers/nvidia/nvml_linux.go:225-244`) is only launched on
   the happy path (`n.wg.Add(1); go n.pollLoop()` at `:177-178`). The
   graceful branch short-circuits before that, so there is no
   goroutine to leak.
3. **`Stop` is correct.** `Stop` (`pkg/drivers/nvidia/nvml_linux.go:186-205`)
   gates the `nvml.Shutdown` call on `n.initialized`, which is only
   set after a successful `nvml.Init`. The graceful branch leaves
   `initialized=false`, so `Stop` skips `Shutdown` and returns nil.
4. **`SetPollingInterval` is nil-safe.** The CONF-06 SIGHUP-reload
   tuner at `pkg/drivers/nvidia/nvml_linux.go:246-254` checks
   `n.pollingTicker != nil` before calling `Reset` — and `pollingTicker`
   is only constructed inside `pollLoop`, so the graceful path stays a
   no-op for runtime config reloads as well.

This branch is hermetically testable via the
[[nvml-interface-injection]] seam: a fake that returns
`nvml.ERROR_LIBRARY_NOT_FOUND` exercises the entire degrade path
without needing a real NVIDIA-less host. See
`pkg/drivers/nvidia/nvml_graceful_test.go` for the coverage.

## See also

- [[nvidia-driver]] — the NVIDIADriver that propagates the nil return through Initialize
- [[architecture/degrade-and-continue]] — the Phase 7 D-06 policy this implements at the NVML layer
- [[go-nvml-runtime-dlopen]] — why `libnvidia-ml.so` can be absent in the first place
