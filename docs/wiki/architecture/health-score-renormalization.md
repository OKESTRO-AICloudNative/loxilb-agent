---
id: health-score-renormalization
title: Health score renormalization
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[health-score-algorithm]]"
  - "[[degrade-and-continue]]"
  - "[[decisions/decision-event-correlator-simplification]]"
tags: [concept, decision, phase-7]
sources:
  - pkg/gpumon/health_score.go:101-197
phase_introduced: 7
---

## What it is

Health score renormalization is the Phase 7 D-15 deterministic
formula `W'[t] = W[t] / S` (where `S = Σ_{t ∈ active terms} W[t]`)
that keeps the composite health score well-defined when a driver does
not expose all five weighted components. Always-on terms — temperature,
memory, utilization — come from `DeviceDriver.GetDeviceStats`.
Throttling and ECC are gated by `DeviceThermals` and `DeviceECC` type
assertions: when the assertion fails OR the call returns an error
OR the result is nil, the term drops out of `S`.

## Why it matters

Without renormalization, a driver missing one of the optional sub-
interfaces would produce a composite that sums to less than 1.0,
making the score not comparable to scores from drivers that DO have
all components. Cross-vendor routing decisions would then be silently
wrong: a healthy AMD GPU lacking ECC reporting would always score
worse than a healthy NVIDIA GPU. The Phase 7 plugin model and the
degrade-and-continue policy both required this fix; D-15 is the
mathematical guarantee that the algorithm stays well-defined as drivers
come and go.

## How it works

The implementation lives at `pkg/gpumon/health_score.go:129-197`. The
formal contract is documented inline at `:107-128`:

- Always-on terms: temperature, memory, utilization. `activeSum`
  starts at `weights.Temperature + weights.Memory + weights.Utilization`
  (`pkg/gpumon/health_score.go:146`).
- Throttling: gated at `:154-161`. Adds `weights.Throttling` to
  `activeSum` only if `d.(drivers.DeviceThermals)` succeeds AND
  `GetThrottlingState` returns a non-nil result without error.
- ECC: gated at `:168-174`. Adds `weights.Errors` to `activeSum` only
  if `d.(drivers.DeviceECC)` succeeds AND `GetECCErrors` returns a
  non-nil result without error.
- Renormalized weighted sum at `:178-186`:

```go
overall := tempScore*(weights.Temperature/activeSum) +
    memScore*(weights.Memory/activeSum) +
    utilScore*(weights.Utilization/activeSum)
if hasThermals {
    overall += throttleScore * (weights.Throttling / activeSum)
}
if hasECC {
    overall += errorScore * (weights.Errors / activeSum)
}
```

Three determinism guarantees (`pkg/gpumon/health_score.go:120-128`):

1. The active-term set is determined by the driver's static interface
   satisfaction — decided at registration time, NOT at runtime, so the
   score is stable as long as the driver does not crash mid-run.
2. Iteration order is FIXED: temp, mem, util, throttle, ecc — no map
   iteration, no nondeterministic float-sum ordering.
3. The NVIDIA driver implements all 3 sub-interfaces, so `activeSum =
   1.00` and the renormalized math is byte-identical to the pre-Phase-7
   weighted-sum math. The TEST-00 golden fixtures pass without
   modification.

The throttling hard-cut (force `DO_NOT_ROUTE`) only applies for
`DeviceThermals` consumers (`pkg/gpumon/health_score.go:192-195`); a
driver that does not expose thermal state cannot be hard-cut on
throttling.

## See also

- [[health-score-algorithm]] — the underlying weighted-sum algorithm
- [[degrade-and-continue]] — the upstream policy that makes renormalization necessary
- [[driver-interface]] — the optional sub-interfaces this gates on
- [[decisions/decision-event-correlator-simplification]] — sibling Phase 7/8.5 decision (cross-cluster)
