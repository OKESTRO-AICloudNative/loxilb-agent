# Phase 10 Feedback — Real-Hardware Findings from Phase 8

> **Purpose:** Phase 8 testbed runs on raw EC2 + Docker (no K8s). Real-hardware
> findings about cgroup parsing, NVML behavior under containerization, eBPF
> capability semantics, etc. are pre-work for Phase 10's K8S-01 cgroup parser
> and K8S-07 CAP_BPF DaemonSet manifest.
>
> Operators running Phase 8 waves: **append findings here as they surface.**
> Phase 10's `gsd-discuss-phase` / `gsd-plan-phase` orchestrator will read this
> file as canonical context.

## Format

Each finding follows this shape:

```
### YYYY-MM-DD — Short title
**Wave:** N
**Phase 10 implication:** What K8S-01/03/07 must do differently because of this
**Evidence:** Command + output excerpt that surfaced it
```

## Open findings (none yet — populate during Phase 8 execution)

_Phase 8 hasn't run yet. Update as waves reveal real-hardware behavior._

## Resolved findings (none yet)

_Once a Phase 10 plan absorbs a finding, move it here with a backreference to the plan ID._
