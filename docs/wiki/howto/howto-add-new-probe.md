---
id: howto-add-new-probe
title: How to add a new ProbeProvider plugin
type: howto
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/probe-provider-interface]]"
  - "[[architecture/probe-registry]]"
  - "[[architecture/plugin-architecture]]"
  - "[[architecture/test-seam-discipline]]"
  - "[[probes/scheduler-probe]]"
  - "[[probes/memory-probe]]"
  - "[[probes/thermal-probe]]"
tags: [probe, phase-7]
sources:
  - pkg/probes/probe.go:80-118
  - pkg/probes/registry.go
  - pkg/probes/scheduler
phase_introduced: 7
---

## What you will do

Add a new kernel-eBPF probe (a new kprobe / tracepoint / uprobe
surface) to the agent as a Phase 7 `ProbeProvider` plugin. After
completing this recipe the new probe loads its BPF object at startup,
attaches to its hook points, streams decoded events through a
ringbuffer to a per-probe Prometheus collector, and participates in
the agent's lifecycle without modifications to the orchestrator.

## Why it matters

The probe contract is the kernel-side sibling of the driver contract.
Three reference probes already follow this recipe —
[[probes/scheduler-probe]], [[probes/memory-probe]],
[[probes/thermal-probe]] — and all three share an identical layout
under `pkg/probes/<name>/`. Following this recipe is what keeps that
sibling-symmetric layout intact, which in turn is what makes the
Phase 9.1 ringbuf test seam work uniformly across all probes. Skipping
the test seam (step 6) silently de-tests the ringbuf consumer
goroutine — the single most fragile path inside any probe.

## How it works

The recipe is a numbered list of ten concrete steps. Each step has a
single verifiable outcome and cites a reference implementation to
imitate.

1. **Create the package directory.** Add `pkg/probes/<name>/` with the
   sibling-symmetric layout the existing probes use. Reference the
   directory shape of `pkg/probes/scheduler/`,
   `pkg/probes/memory/`, or `pkg/probes/thermal/`. Each carries a
   `.bpf.c` source, a generated bpf2go Go binding, a
   `<name>_linux.go` implementation, a `<name>_stub.go` darwin
   sibling, and a `collector.go` for Prometheus collectors.

2. **Author the BPF source.** Write `<name>.bpf.c` against the same
   helper-header set the existing probes use. Reference examples:
   `pkg/probes/scheduler/scheduler.bpf.c` (sched-switch tracepoint),
   `pkg/probes/memory/memory.bpf.c` (oom_kill_process kprobe),
   `pkg/probes/thermal/thermal.bpf.c` (thermal_zone_trip kprobe).
   Keep maps small and bounded so the verifier accepts the program
   on every supported kernel.

3. **Generate Go bindings via bpf2go.** Add a `//go:generate` line
   for `github.com/cilium/ebpf/cmd/bpf2go` at the top of
   `<name>_linux.go`. The relative paths to `../../../gpu-ebpf/` are
   3 levels deep because the package lives at `pkg/probes/<name>/` —
   mirror the directive used at
   `pkg/drivers/nvidia/cuda_uprobe.go:3` (which uses the same
   3-level relative path shape) when wiring includes.

4. **Implement the `ProbeProvider` six methods.** Create the
   `<name>_linux.go` Go file under `//go:build linux` and implement
   the six methods declared at `pkg/probes/probe.go:80-118`:
   `Name`, `LoadProbes`, `AttachProbes`, `DetachProbes`, `Start`,
   `Collectors`. Assert compile-time satisfaction with the canonical
   `var _ probes.ProbeProvider = (*<Name>Probe)(nil)` block in a
   sibling `_test.go` file. The doc comments on the interface
   methods (`pkg/probes/probe.go:82-117`) document the lifecycle
   semantics — `LoadProbes` is idempotent, `AttachProbes` is safe
   after Detach, `Start` returns once the goroutine has been spawned.

5. **Add the `_stub.go` darwin sibling.** Create `<name>_stub.go`
   under `//go:build !linux` with matching package-level signatures
   so `go vet ./...` stays green on darwin. Follow the pattern
   documented in [[architecture/linux-stub-pattern]]. Stub
   implementations return errors with a clear "linux-only" message;
   they exist solely so darwin builds compile.

6. **Wire the `ringbufReader` interface seam.** Declare a narrow
   local interface in `<name>_linux.go` that the `*ringbuf.Reader`
   satisfies structurally:
   ```go
   type ringbufReader interface {
       Read() (ringbuf.Record, error)
       Close() error
   }
   ```
   This is the Phase 9.1-06 test seam — the same interface lives in
   `pkg/probes/scheduler/`, `pkg/probes/memory/`, and
   `pkg/probes/thermal/`. The consumer goroutine inside `Start`
   reads through this interface, so unit tests can construct a
   struct-based fake that feeds canned records and returns `io.EOF`.
   See [[architecture/test-seam-discipline]] for the full discipline
   list this is pattern #3.

7. **Wire registration in `main.go`.** Add a constructor
   `New(opts <Name>Options)` and call
   `probes.Register("<name>", <name>.New(opts))` from the `runAgent`
   block in `main.go`. Gate the call on
   `opts.Probes.<Name>.Enabled` (defaults to false; probes are
   opt-in). Reference the existing scheduler / memory / thermal
   registration sites in `main.go` for the exact shape.

8. **Extend `options.ProbesConfig`.** Add a per-probe enabled flag
   under `options.Probes.<Name>` (Phase 7 D-08 schema convention).
   The existing scheduler / memory / thermal flags are the
   reference shape.

9. **Honor cardinality guards in `Collectors()`.** The probe owns
   its Prometheus collectors and is responsible for keeping label
   cardinality bounded. Follow the per-probe `collector.go` pattern
   used by the existing probes (e.g. the per-PID top-K eviction
   pattern in [[probes/per-pid-topk-lru]] when the metric is
   per-PID). Unbounded label cardinality is the single biggest
   operational hazard introduced by a new probe.

10. **Add unit tests covering the ringbuf consumer.** Use the
    `ringbufReader` seam from step 6 to drive the consumer goroutine
    with canned events. The Phase 9.1-06 sibling-symmetric coverage
    pattern requires four test cases per probe: `TransientBackoff`,
    `HardFailure`, `ContextCancel`, and `RingbufClosed`. Mirror the
    test file layout in `pkg/probes/scheduler/`,
    `pkg/probes/memory/`, or `pkg/probes/thermal/`.

## Verification

After completing the ten steps, confirm:

- `make build` succeeds on both Linux and darwin.
- `go test ./pkg/probes/<name>/...` passes hermetically (no root,
  no kernel attach) thanks to the ringbuf seam from step 6 and the
  test cases from step 10.
- `main.go` contains exactly one
  `probes.Register("<name>", <name>.New(opts))` call site, gated on
  `opts.Probes.<Name>.Enabled`.
- A scrape of `:9090/metrics` after agent startup with the probe
  enabled exposes the probe's collectors plus
  `agent_plugin_health{name="<name>",kind="probe"}` with a value of
  `1` (healthy).
- The probe respects the agent's graceful-shutdown budget: on
  SIGTERM the consumer goroutine drains the ringbuf, calls
  `DetachProbes`, and returns within the Phase 6 PROD-01 10-second
  bound documented in [[architecture/graceful-shutdown-errgroup]].

## See also

- [[architecture/probe-provider-interface]] — the contract this recipe satisfies
- [[architecture/probe-registry]] — the registry the new probe registers into
- [[architecture/plugin-architecture]] — the broader Phase 7 plugin model
- [[architecture/test-seam-discipline]] — the four-pattern discipline step 6 follows
- [[probes/scheduler-probe]] — reference probe implementation (kprobe on `finish_task_switch`)
- [[probes/memory-probe]] — reference probe implementation (kprobe on `oom_kill_process`)
- [[probes/thermal-probe]] — reference probe implementation (kprobe on `thermal_zone_trip`)
- [[howto-add-new-driver]] — sibling recipe for adding a new `DeviceDriver` plugin
