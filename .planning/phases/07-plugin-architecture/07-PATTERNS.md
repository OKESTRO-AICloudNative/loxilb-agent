# Phase 7: Plugin Architecture - Pattern Map

**Mapped:** 2026-05-14
**Files analyzed:** 27 (10 new packages, 13 file moves, 4 in-place edits)
**Analogs found:** 27 / 27 (100%)

All new and modified files have strong codebase analogs. Phase 7 is structural — every plan is "do what these existing files already do."

---

## File Classification

### New Tier-A files (interfaces + registries)

| New File | Role | Data Flow | Closest Analog | Match Quality |
|----------|------|-----------|----------------|---------------|
| `pkg/drivers/driver.go` | interface (model) | request-response | `pkg/gpumon/types.go:206-225` (`EBPFMonitor` + `NVMLMonitor`) | exact (subsumes both) |
| `pkg/drivers/registry.go` | registry (service) | CRUD | `pkg/aimon/common/monitor_interface.go:192-268` (`MonitorRegistry`) | exact (verbatim shape, type sub only) |
| `pkg/drivers/driver_test.go` | test | unit | `pkg/gpumon/self_metrics_test.go` (typed-enum t.Skip wave-0 pattern) | role-match |
| `pkg/drivers/registry_test.go` | test | unit | `pkg/aimon/common/monitor_registry_test.go` (implied analog) | role-match |
| `pkg/drivers/doc.go` | doc | n/a | `pkg/aimon/common/monitor_interface.go:17-18` (package-doc style) | role-match |
| `pkg/probes/probe.go` | interface (model) | event-driven push | `pkg/aimon/common/monitor_interface.go:153-181` (`FrameworkMonitor`) | exact |
| `pkg/probes/registry.go` | registry (service) | CRUD | `pkg/aimon/common/monitor_interface.go:202-268` | exact |
| `pkg/probes/probe_test.go` | test | unit | `pkg/aimon/vllm/eventch_test.go` (Sink/channel contract precedent) | role-match |
| `pkg/probes/registry_test.go` | test | unit | (mirror `pkg/drivers/registry_test.go`) | role-match |
| `pkg/probes/doc.go` | doc | n/a | (mirror `pkg/drivers/doc.go`) | role-match |

### New probe packages (MON-01/02/03)

| New File | Role | Data Flow | Closest Analog | Match Quality |
|----------|------|-----------|----------------|---------------|
| `pkg/probes/scheduler/scheduler.bpf.c` | eBPF source | kernel-side | `gpu-ebpf/programs/network_kprobe.bpf.c` + `gpu-ebpf/headers/tier1_sched.bpf.h` | role-match |
| `pkg/probes/scheduler/scheduler_linux.go` | provider (probe) | event-driven push (ringbuf) | `pkg/aimon/vllm/vllm_marker_monitor.go:660-770` (readEvents ringbuf loop) | exact (push model precedent) |
| `pkg/probes/scheduler/scheduler_stub.go` | provider stub | (no-op) | `pkg/gpumon/nvml_stub.go` | exact (stub pair convention) |
| `pkg/probes/scheduler/scheduler_test.go` | test | unit | `pkg/aimon/vllm/parse_test.go` + `pkg/aimon/vllm/eventch_test.go` | role-match |
| `pkg/probes/scheduler/collector.go` | collector (utility) | transform | `pkg/commonmon/collectors.go:520-532` (existing `SchedCollector` skeleton) | exact (skeleton already exists) |
| `pkg/probes/memory/*` | (same shape as scheduler) | — | (mirror scheduler analogs) | exact |
| `pkg/probes/thermal/*` | (same shape as scheduler) | — | (mirror scheduler analogs) | exact |

### New driver placeholders

| New File | Role | Data Flow | Closest Analog | Match Quality |
|----------|------|-----------|----------------|---------------|
| `pkg/drivers/amd/doc.go` | doc (placeholder) | n/a | `pkg/aimon/common/monitor_interface.go:17-18` (package-doc style) | role-match |
| `pkg/drivers/intel/doc.go` | doc (placeholder) | n/a | (mirror amd/doc.go) | role-match |

### File moves (PLUG-05 Plan A/B/C — Tier B)

| Source File | Target Location | Role | Closest Behavioral Analog | Notes |
|-------------|----------------|------|---------------------------|-------|
| `pkg/gpumon/nvml_linux.go` | `pkg/drivers/nvidia/nvml_linux.go` | driver | (self — preserves implementation) | Plan A — pure Go, no CGO |
| `pkg/gpumon/nvml_stub.go` | `pkg/drivers/nvidia/nvml_stub.go` | driver stub | (self) | Plan A — stub-pair convention |
| `pkg/gpumon/cuda_uprobe.go` | `pkg/drivers/nvidia/cuda_uprobe.go` | probe (NVIDIA-internal) | (self) | Plan B — bpf2go path rewrite |
| `pkg/gpumon/cuda_types.go` | `pkg/drivers/nvidia/cuda_types.go` | model | (self) | Plan B |
| `pkg/gpumon/gpuebpf_linux.go` | `pkg/drivers/nvidia/gpuebpf_linux.go` | service | (self) | Plan B — CGO `${SRCDIR}` rewrite |
| `pkg/gpumon/gpuebpf_stub.go` | `pkg/drivers/nvidia/gpuebpf_stub.go` | service stub | (self) | Plan B |
| `pkg/gpumon/types_linux.go` | `pkg/drivers/nvidia/types_linux.go` | model | (self) | Plan B |
| `pkg/gpumon/types_stub.go` | `pkg/drivers/nvidia/types_stub.go` | model stub | (self) | Plan B |
| `pkg/gpumon/vllm_hello_monitor.go` | `pkg/drivers/nvidia/vllm_hello_monitor.go` | service | (self) | Plan C — CGO `${SRCDIR}` rewrite |
| `pkg/gpumon/vllm_hello_metrics_linux.go` | `pkg/drivers/nvidia/vllm_hello_metrics_linux.go` | metrics | (self) | Plan C |
| `pkg/gpumon/vllm_marker_monitor_wrapper.go` | `pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go` | adapter | (self) | Plan C |
| `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` | `pkg/drivers/nvidia/vllm_marker_monitor_wrapper_stub.go` | adapter stub | (self) | Plan C |
| `pkg/gpumon/vllm_types_stub.go` | `pkg/drivers/nvidia/vllm_types_stub.go` | model stub | (self) | Plan C |
| `pkg/gpumon/common_probe_monitor_wrapper.go` | `pkg/drivers/nvidia/common_probe_monitor_wrapper.go` | adapter | (self) | Plan C |
| `pkg/gpumon/common_probe_monitor_stub.go` | `pkg/drivers/nvidia/common_probe_monitor_stub.go` | adapter stub | (self) | Plan C |

### Modified in-place

| File | Role | Change Type | Analog for the Edit | Match Quality |
|------|------|-------------|---------------------|---------------|
| `main.go` | bootstrap | add Register call sites + errgroup workers | `main.go:218-286` (existing `SetBuildInfo`, `UseErrgroup`, `eg.Go` MCP pattern) | exact |
| `pkg/gpumon/monitor.go` | orchestrator | swap concrete types for registries | `pkg/gpumon/monitor.go:33-77` (existing GPUMonitor struct shape) | exact |
| `pkg/gpumon/types.go` | model | delete `EBPFMonitor` + `NVMLMonitor` interfaces (lines 206-225) | (deletion — no new pattern) | n/a |
| `pkg/gpumon/prometheus.go` | exporter | add `agent_plugin_health` gauge | `pkg/gpumon/prometheus.go:236-298` (`gpuTemperature` GaugeVec pattern) | exact |
| `pkg/gpumon/self_metrics.go` | metrics | add 9th `ComponentPlugin` to typed enum + `RecordPluginError` export | `pkg/gpumon/self_metrics.go:55-95` (existing `componentName` enum) | exact |
| `pkg/gpumon/grpc.go` | gRPC server | consume registry through GPUMonitor (no API change) | (preserves Phase 1 TEST-00 golden contract; no signature change) | role-match |
| `pkg/gpumon/health_score.go` | scoring | sub-interface type assertions + renormalization | `pkg/gpumon/health_score.go:50-98` (existing weighted-sum) | exact |
| `pkg/commonmon/collectors.go` | collector | delete 3 stubs at lines 530/548/566 | (deletion) | n/a |
| `pkg/commonmon/monitor.go` | service | delete Phase 7 markers at lines 435/795/867 | (deletion) | n/a |
| `Makefile` | build | add 3 `go generate` lines for new probe packages | `Makefile:49-58` (existing `generate-ebpf` target) | exact |

### New gpumon test files

| New File | Role | Data Flow | Closest Analog |
|----------|------|-----------|----------------|
| `pkg/gpumon/plugin_health_test.go` | test | unit | `pkg/gpumon/self_metrics_test.go` (allow-list assertion pattern) |
| `pkg/gpumon/health_score_renorm_test.go` | test | unit | `pkg/gpumon/golden_test.go` (table-driven score fixtures) |

---

## Pattern Assignments

### `pkg/drivers/driver.go` (interface, request-response)

**Analog:** `pkg/gpumon/types.go:206-225` (`EBPFMonitor` + `NVMLMonitor` interfaces being subsumed) and `pkg/aimon/common/monitor_interface.go:153-181` (interface design conventions).

**License-header + package-doc pattern** (analog `pkg/aimon/common/monitor_interface.go:1-25`):

```go
/*
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * ...
 */

// Package drivers defines the DeviceDriver plugin contract used by
// pkg/gpumon's orchestrator to consume vendor-specific GPU hardware
// abstractions (NVIDIA NVML today; AMD ROCm and Intel Level-Zero in v2).
package drivers

import "context"
```

**Core interface shape pattern** (analog `pkg/gpumon/types.go:215-225` — exact line range to subsume):

```go
// NVMLMonitor interface for NVML device monitoring   // <-- DELETED in Plan 07-05
type NVMLMonitor interface {
    Start(ctx context.Context) error
    Stop() error
    GetDeviceStats() map[int]*GPUMetrics
    GetDeviceCount() int
    GetProcessMetrics() map[uint32]*ProcessMetrics
    SetPollingInterval(d time.Duration)
}
```

becomes (in `pkg/drivers/driver.go`):

```go
// DeviceDriver is the contract every vendor driver MUST implement.
// Core 5 methods per PLUG-01 (REQUIREMENTS.md).
type DeviceDriver interface {
    Initialize(ctx context.Context) error
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    GetDeviceStats(deviceID int) (*DeviceStats, error)
    Shutdown(ctx context.Context) error
}
```

**Sub-interface pattern** (Go-idiomatic `io.Reader` / `io.ReaderAt` style — no direct codebase analog, but the rationale is `pkg/gpumon/health_score.go:79-85` where `ECCErrors` and `IsThrottling` are already vendor-specific fields):

```go
type ThrottlingState struct {
    IsThrottling bool
    ClockSM      uint32
    ClockMemory  uint32
}

type DeviceThermals interface {
    GetThrottlingState(deviceID int) (*ThrottlingState, error)
}

type ECCStats struct {
    CorrectedErrors   uint64
    UncorrectedErrors uint64
}

type DeviceECC interface {
    GetECCErrors(deviceID int) (*ECCStats, error)
}

type DeviceProcessMetrics interface {
    GetProcessMetrics() (map[uint32]*ProcessMetrics, error)
}
```

**`DeviceInfo` / `DeviceStats` field set** — derive from `pkg/gpumon/types.go:27-56` (`GPUMetrics` + `ProcessMetrics`); planner decides the minimal subset during 07-02 by grepping `pkg/gpumon/{prometheus,grpc,health_score}.go` for reads.

---

### `pkg/drivers/registry.go` (service, CRUD)

**Analog:** `pkg/aimon/common/monitor_interface.go:192-268` — the exact shape Phase 7 mirrors verbatim per D-05.

**Locking-conventions docstring pattern** (analog lines 192-201):

```go
// Registry manages registered DeviceDriver plugins.
//
// Locking conventions (mirror MonitorRegistry at
// pkg/aimon/common/monitor_interface.go:194-201):
//   - mu protects the drivers map from concurrent access.
//   - Register and Unregister take a write lock (mu.Lock).
//   - Get takes a read lock (mu.RLock).
//   - GetAll takes a read lock and returns a shallow copy of the map.
//   - InitializeAll / ShutdownAll take a read lock to iterate; they do not
//     modify the map, only call methods on the contained drivers.
type Registry struct {
    mu      sync.RWMutex
    drivers map[string]DeviceDriver
}
```

**Constructor + map-init pattern** (analog lines 208-212):

```go
func NewRegistry() *Registry {
    return &Registry{
        drivers: make(map[string]DeviceDriver),
    }
}
```

**Register / Unregister write-lock pattern** (analog lines 215-225). Phase 7 adds duplicate-name detection per Landmine 8 ("`agent_plugin_health` registration timing"):

```go
// Register adds a driver to the registry. Returns an error if `name`
// is already registered — mirrors aimon's MonitorRegistry semantics but
// surfaces duplicates at startup (PLUG-03 D-05) instead of silently
// overwriting (which aimon does because FrameworkType is type-safe).
func (r *Registry) Register(name string, d DeviceDriver) error {
    r.mu.Lock()
    defer r.mu.Unlock()
    if _, dup := r.drivers[name]; dup {
        return fmt.Errorf("driver %q already registered", name)
    }
    r.drivers[name] = d
    return nil
}
```

**Get read-lock pattern** (analog lines 228-234):

```go
func (r *Registry) Get(name string) (DeviceDriver, bool) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    d, ok := r.drivers[name]
    return d, ok
}
```

**GetAll shallow-copy pattern** (analog lines 236-247):

```go
// GetAll returns a copy of all registered drivers. The returned map is
// independent of the registry's internal state and safe to iterate without
// holding any lock.
func (r *Registry) GetAll() map[string]DeviceDriver {
    r.mu.RLock()
    defer r.mu.RUnlock()
    result := make(map[string]DeviceDriver, len(r.drivers))
    for k, v := range r.drivers {
        result[k] = v
    }
    return result
}
```

**InitializeAll degrade-and-continue pattern** (NEW vs. aimon's fail-fast `StartAll` at lines 250-259 — Phase 7 D-06 inverts the semantics). Analog for the degrade pattern: `pkg/gpumon/nvml_linux.go:113-121` (`nvml.ERROR_LIBRARY_NOT_FOUND` graceful path):

```go
// InitializeAll calls Initialize on every registered driver. Failed drivers
// are marked `state=failed` in the agent_plugin_health gauge and the
// agent continues with the rest (Phase 7 D-06 degrade-and-continue).
//
// Compare to MonitorRegistry.StartAll at
// pkg/aimon/common/monitor_interface.go:250-259 which fails-fast on first
// error; Phase 7 inverts because plugin failure is operationally degraded
// (NVML graceful boot precedent at pkg/gpumon/nvml_linux.go:113-121).
func (r *Registry) InitializeAll(ctx context.Context, health PluginHealthSink) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    for name, d := range r.drivers {
        if err := d.Initialize(ctx); err != nil {
            slog.Warn("plugin disabled", "name", name, "kind", "driver", "err", err)
            gpumon.RecordPluginError(fmt.Errorf("driver %s: %w", name, err))
            health.SetState(name, "driver", "failed")
            continue
        }
        health.SetState(name, "driver", "healthy")
    }
}
```

**ShutdownAll best-effort iteration** (analog lines 262-268):

```go
func (r *Registry) ShutdownAll(ctx context.Context) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    for _, d := range r.drivers {
        _ = d.Shutdown(ctx)
    }
}
```

---

### `pkg/probes/probe.go` (interface, event-driven push)

**Analog:** `pkg/aimon/common/monitor_interface.go:153-181` (`FrameworkMonitor` interface shape — exact verb set: `Initialize` / `LoadEBPFPrograms` / `AttachProbes` / `DetachProbes` / `GetMetrics`).

**Interface shape** (analog `FrameworkMonitor` at lines 154-180):

```go
// ProbeProvider is the contract every probe package implements.
// Mirrors FrameworkMonitor at
// pkg/aimon/common/monitor_interface.go:153-181 with two differences:
//   1. Verbs renamed for kernel-probe context (LoadProbes instead of
//      LoadEBPFPrograms; push-via-Sink instead of ProcessEvent pull).
//   2. AttachProbes/DetachProbes are PID-agnostic — probe owns its
//      attach lifecycle internally (kprobes are global, not per-PID).
type ProbeProvider interface {
    Name() string
    LoadProbes(ctx context.Context) error
    AttachProbes(ctx context.Context) error
    DetachProbes(ctx context.Context) error
    Start(ctx context.Context, sink Sink) error
    Collectors() []prometheus.Collector
}
```

**Event type pattern** (analog `pkg/aimon/common/monitor_interface.go:107-151` — `AIFrameworkEvent` struct):

```go
// Event is a decoded probe event. Probes own the event shape — core does
// not mandate fields beyond ProbeName + TimestampNs + PID. Probe-specific
// fields land under Data and are downcast by Sink consumers keyed on
// ProbeName.
type Event struct {
    ProbeName   string
    TimestampNs uint64
    PID         uint32
    Data        any
}
```

**Sink interface pattern** — derived from `pkg/aimon/vllm/vllm_marker_monitor.go:131-133` (existing channel-based emit) generalized:

```go
// Sink consumes events emitted by ProbeProvider.Start. Core implements
// Sink to fan out into Prometheus collectors / metric updates.
//
// Implementations MUST NOT block on Emit longer than the probe's ringbuf
// read cycle (~50ms). Implementations MAY drop on saturation; on drop
// they SHOULD increment a per-probe dropped-events counter (mirrors
// pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177 outEventsDropped).
type Sink interface {
    Emit(ctx context.Context, evt Event) error
}
```

---

### `pkg/probes/registry.go` (service, CRUD)

**Analog:** identical shape to `pkg/drivers/registry.go` (sibling package per D-11). Same verbatim port from `pkg/aimon/common/monitor_interface.go:202-268`, plus `StartAll`/`StopAll` follow the probe-goroutine errgroup pattern.

**StartAll spawn-on-errgroup pattern** — analog `main.go:259-268` (existing GPUMonitor errgroup worker) + `pkg/commonmon/monitor.go:448` (`m.eg.Go(m.processEvents)`):

```go
// StartAll spawns each probe's Start(ctx, sink) on the provided errgroup.
// Mirrors main.go:259-268 (the gpu-monitor top-level worker) and
// pkg/commonmon/monitor.go:448 (commonmon internal worker spawn).
//
// Per Landmine 10: probe goroutines that return a non-context-cancel
// error WILL cancel sibling errgroup workers (errgroup semantics). This
// is the hard-failure path; the soft-failure (Initialize/Load/Attach
// degrade-and-continue) path is in InitializeAll above.
func (r *Registry) StartAll(ctx context.Context, eg *errgroup.Group, sink Sink) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    for name, p := range r.probes {
        name, p := name, p
        eg.Go(func() error {
            if err := p.Start(ctx, sink); err != nil {
                if errors.Is(err, context.Canceled) {
                    return nil // D-12 context-cancel masking
                }
                return fmt.Errorf("probe %s: %w", name, err)
            }
            return nil
        })
    }
}
```

---

### `pkg/probes/scheduler/scheduler_linux.go` (provider, event-driven push)

**Analog:** `pkg/aimon/vllm/vllm_marker_monitor.go` — the canonical push-model ringbuf consumer.

**Build-tag + go:generate header pattern** (analog `pkg/gpumon/cuda_uprobe.go:1-3`):

```go
//go:build linux

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 schedTrace ./scheduler.bpf.c -- -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include

/*
 * Copyright (c) 2024-2026 LoxiLB Authors
 * ...
 */

package scheduler
```

**Imports pattern** (analog `pkg/aimon/vllm/vllm_marker_monitor.go:34-50`):

```go
import (
    "context"
    "fmt"
    "log/slog"
    "sync"
    "sync/atomic"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/ringbuf"
    "github.com/prometheus/client_golang/prometheus"

    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)
```

**Ring-buffer reader skeleton pattern** (analog `pkg/aimon/vllm/vllm_marker_monitor.go:660-760` — readEvents goroutine):

```go
// readEvents is the canonical push-model ringbuf reader.
// Pattern copied verbatim from
// pkg/aimon/vllm/vllm_marker_monitor.go:660-760.
func (p *schedulerProbe) readEvents(ctx context.Context, sink probes.Sink) error {
    var consecutiveErrors int
    var lastErrorTime time.Time

    for {
        select {
        case <-ctx.Done():
            slog.Info("scheduler probe stopping", "reason", "ctx done")
            return nil
        default:
        }

        record, err := p.ringBuf.Read()
        if err != nil {
            if err == ringbuf.ErrClosed {
                return nil
            }
            // Transient backoff (same as vllm monitor lines 706-731).
            // ...
            continue
        }

        evt, perr := p.decodeEvent(record.RawSample)
        if perr != nil {
            atomic.AddUint64(&p.parseErrors, 1)
            continue
        }

        // Non-blocking emit with drop-on-saturation
        // (mirrors vllm_marker_monitor.go:1171-1177).
        if err := sink.Emit(ctx, evt); err != nil {
            atomic.AddUint64(&p.eventsDropped, 1)
        }
    }
}
```

**eBPF collection load pattern** (analog `pkg/aimon/vllm/vllm_marker_monitor.go:321-340`):

```go
func (p *schedulerProbe) LoadProbes(ctx context.Context) error {
    p.mu.Lock()
    defer p.mu.Unlock()

    objs := &schedTraceObjects{}   // <-- generated by bpf2go directive
    if err := loadSchedTraceObjects(objs, nil); err != nil {
        return fmt.Errorf("load scheduler BPF objects: %w", err)
    }
    p.objs = objs

    rb, err := ringbuf.NewReader(objs.SchedEvents)
    if err != nil {
        objs.Close()
        return fmt.Errorf("open ring buffer: %w", err)
    }
    p.ringBuf = rb
    return nil
}
```

**Collectors() pattern** (analog `pkg/aimon/vllm/vllm_marker_monitor.go:1183-1195`):

```go
func (p *schedulerProbe) Collectors() []prometheus.Collector {
    return p.metrics.AllCollectors()
}
```

---

### `pkg/probes/scheduler/scheduler_stub.go` (provider stub, no-op)

**Analog:** `pkg/gpumon/nvml_stub.go` — the canonical Phase 4 STUB-01 paired-file convention.

**Build-tag + license + identical-signatures pattern** (analog `pkg/gpumon/nvml_stub.go:1-44`):

```go
//go:build !linux

/*
 * Copyright (c) 2024-2026 LoxiLB Authors
 * ...
 */

package scheduler

import (
    "context"
    "fmt"
    "runtime"

    "github.com/prometheus/client_golang/prometheus"
    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// New returns a stub probe on non-Linux platforms (Phase 4 STUB-01).
// All methods return runtime.GOOS-aware errors so the orchestrator's
// degrade-and-continue path (D-06) marks it failed cleanly.
func New(_ Options) probes.ProbeProvider { return &stubProbe{} }

type stubProbe struct{}

func (s *stubProbe) Name() string                                          { return "scheduler" }
func (s *stubProbe) LoadProbes(_ context.Context) error                    { return fmt.Errorf("scheduler probe not supported on %s", runtime.GOOS) }
func (s *stubProbe) AttachProbes(_ context.Context) error                  { return nil }
func (s *stubProbe) DetachProbes(_ context.Context) error                  { return nil }
func (s *stubProbe) Start(_ context.Context, _ probes.Sink) error          { return nil }
func (s *stubProbe) Collectors() []prometheus.Collector                    { return nil }
```

---

### `main.go` (bootstrap, request-response)

**Analog:** `main.go:218-286` — the existing `SetBuildInfo` + `UseErrgroup` + `eg.Go` worker pattern.

**Register call-site pattern** (insert between `gpumon.SetBuildInfo` line 218 and `eg, gctx := errgroup.WithContext(ctx)` line 220):

```go
// Phase 7 PLUG-03 D-05: explicit driver + probe registration.
// Errors surface at startup (return value, not panic) so the operator
// sees a misconfigured plugin immediately.
driversReg := drivers.NewRegistry()
if opts.Drivers.NVIDIA.Enabled {
    if err := driversReg.Register("nvidia", nvidia.New(opts)); err != nil {
        return fmt.Errorf("register nvidia driver: %w", err)
    }
}

probesReg := probes.NewRegistry()
if opts.Probes.Scheduler.Enabled {
    if err := probesReg.Register("scheduler", scheduler.New(scheduler.Options{})); err != nil {
        return fmt.Errorf("register scheduler probe: %w", err)
    }
}
if opts.Probes.Memory.Enabled {
    if err := probesReg.Register("memory", memory.New(memory.Options{})); err != nil {
        return fmt.Errorf("register memory probe: %w", err)
    }
}
if opts.Probes.Thermal.Enabled {
    if err := probesReg.Register("thermal", thermal.New(thermal.Options{})); err != nil {
        return fmt.Errorf("register thermal probe: %w", err)
    }
}

// Hand the registries to the orchestrator (Plan 07-05 swap).
monitor.UseDriversRegistry(driversReg)
monitor.UseProbesRegistry(probesReg)
```

**Errgroup-worker pattern** (analog `main.go:259-268` for gpu-monitor and `main.go:274-286` for MCP server) — Phase 7 spawns probe workers via `probesReg.StartAll(gctx, eg, sink)` AFTER `monitor.UseErrgroup(eg)` line 229.

---

### `pkg/gpumon/self_metrics.go` (metrics, transform)

**Analog (self):** `pkg/gpumon/self_metrics.go:55-95` — extend the existing typed-enum.

**Exact edit pattern** (per RESEARCH.md §8 — single atomic commit):

```go
// pkg/gpumon/self_metrics.go diff against current

 const (
     ComponentNVML        componentName = "nvml"
     ComponentEBPF        componentName = "ebpf"
     ComponentGRPC        componentName = "grpc"
     ComponentMCP         componentName = "mcp"
     ComponentPrometheus  componentName = "prometheus"
     ComponentKubernetes  componentName = "kubernetes"
     ComponentConfig      componentName = "config"
     ComponentCardinality componentName = "cardinality"
+    ComponentPlugin      componentName = "plugin"   // Phase 7 D-06 (amends Phase 6 D-11)
 )

 var allComponents = []componentName{
     ComponentNVML, ComponentEBPF, ComponentGRPC, ComponentMCP,
     ComponentPrometheus, ComponentKubernetes, ComponentConfig, ComponentCardinality,
+    ComponentPlugin,
 }
```

**`RecordPluginError` export pattern** (append at end of file — analog the existing `recordError` at lines 90-95):

```go
// RecordPluginError increments agent_errors_total{component="plugin"}
// from outside the gpumon package. Used by pkg/drivers and pkg/probes
// for the degrade-and-continue path (Phase 7 D-06).
//
// Preserves the D-11 typed-enum invariant: bare-string call sites
// remain a compile error because componentName stays unexported.
func RecordPluginError(err error) { recordError(ComponentPlugin, err) }
```

---

### `pkg/gpumon/prometheus.go` (exporter, transform)

**Analog (self):** `pkg/gpumon/prometheus.go:236-298` — GaugeVec registration pattern.

**`agent_plugin_health` gauge registration** (analog the `gpuTemperature` block at lines 236-243):

```go
// Phase 7 PLUG-04 D-07: agent_plugin_health gauge with bounded
// cardinality (|plugins| × 3 states).
e.pluginHealth = prometheus.NewGaugeVec(
    prometheus.GaugeOpts{
        Namespace: ns,  // "loxilb_agent"
        Name:      "plugin_health",
        Help:      "Plugin health state — 1 if the plugin is in the given state, 0 otherwise. Mutually exclusive labels per plugin.",
    },
    []string{"name", "kind", "state"},
)
```

Pre-create all label tuples at zero, mirroring `registerErrorsTotal` at `self_metrics.go:161-163`:

```go
// Pre-create state tuples per Landmine 8 (gauge registration timing).
// Called after registries are populated and before exporter.Start.
func (e *prometheusExporterImpl) ApplyPluginHealth(drv []string, prb []string) {
    states := []string{"healthy", "degraded", "failed"}
    for _, name := range drv {
        for _, s := range states {
            e.pluginHealth.WithLabelValues(name, "driver", s).Set(0)
        }
    }
    for _, name := range prb {
        for _, s := range states {
            e.pluginHealth.WithLabelValues(name, "probe", s).Set(0)
        }
    }
}
```

---

### `pkg/gpumon/health_score.go` (scoring, transform)

**Analog (self):** `pkg/gpumon/health_score.go:50-98` — the existing weighted-sum.

**Type-assertion gating pattern** (NEW; sketch from RESEARCH.md §6):

```go
// Phase 7 D-15 sub-interface gating. NVIDIA driver implements all 3
// sub-interfaces — produces byte-identical output to the pre-Phase-7
// math (golden_test.go guards this). Future AMD/Intel drivers that
// omit DeviceThermals or DeviceECC see the term drop out and the
// remaining weights renormalize per the deterministic formula:
//   W'[t] = W[t] / S  where S = sum of active weights.
// Iteration order is fixed (temp, mem, util, throttle, ecc) — no map
// iteration, no nondeterministic float-sum order.
func CalculateHealthScoreFromDriver(
    d drivers.DeviceDriver,
    deviceID int,
    processStats map[uint32]*ProcessMetrics,
) *HealthScore {
    stats, _ := d.GetDeviceStats(deviceID)
    weights := DefaultHealthWeights()

    // Always-on terms (core 5-method DeviceDriver guarantees stats).
    tempScore := calculateTemperatureScore(uint32(stats.Temperature))
    memScore := calculateMemoryScore(stats.MemoryUsed, stats.MemoryTotal)
    utilScore := calculateUtilizationScore(stats.GPUUtilization)
    activeSum := weights.Temperature + weights.Memory + weights.Utilization

    // DeviceThermals — gated by type assertion.
    var throttleScore float64
    var isThrottling bool
    hasThermals := false
    if t, ok := d.(drivers.DeviceThermals); ok {
        if ts, err := t.GetThrottlingState(deviceID); err == nil {
            throttleScore = calculateThrottlingScore(0, ts.ClockSM, ts.ClockMemory)
            isThrottling = ts.IsThrottling
            activeSum += weights.Throttling
            hasThermals = true
        }
    }

    // DeviceECC — gated by type assertion.
    var errorScore float64
    hasECC := false
    if e, ok := d.(drivers.DeviceECC); ok {
        if eccs, err := e.GetECCErrors(deviceID); err == nil {
            errorScore = calculateErrorScore(eccs.CorrectedErrors + eccs.UncorrectedErrors)
            activeSum += weights.Errors
            hasECC = true
        }
    }

    overall := tempScore*(weights.Temperature/activeSum) +
               memScore*(weights.Memory/activeSum) +
               utilScore*(weights.Utilization/activeSum)
    if hasThermals {
        overall += throttleScore * (weights.Throttling / activeSum)
    }
    if hasECC {
        overall += errorScore * (weights.Errors / activeSum)
    }

    return &HealthScore{
        Overall:        overall,
        Temperature:    tempScore,
        Memory:         memScore,
        GPU:            utilScore,
        Throttling:     isThrottling,
        ErrorRate:      1.0 - errorScore,
        Recommendation: generateRoutingRecommendation(overall, isThrottling),
    }
}
```

**Determinism verification cases** (RESEARCH §6 — 4 cases must hold; preserve `pkg/gpumon/health_score.go:237-262` recommendation cutoff verbatim).

---

### `pkg/drivers/nvidia/nvml_linux.go` (driver, request-response — Plan A move)

**Analog (self):** `pkg/gpumon/nvml_linux.go:1-120` — file moves intact; only import paths change.

**Build-tag header pattern preserved** (line 1):

```go
//go:build linux
```

**Critical: graceful-boot path preserved** (analog lines 113-121 — Phase 3 DEP-01 D-02 invariant):

```go
// DEP-01 D-02 graceful path: when libnvidia-ml.so is absent at runtime,
// nvml.Init() returns ERROR_LIBRARY_NOT_FOUND -- emit one-shot slog.Warn,
// leave deviceCount=0 / deviceStats empty, mark running so Stop() is a
// no-op, and return nil so the agent boots on CPU-only / air-gapped hosts.
rc := nvml.Init()
if rc != nvml.SUCCESS {
    if rc == nvml.ERROR_LIBRARY_NOT_FOUND {
        slog.Warn("nvml unavailable — GPU device metrics will be empty",
            "error", nvml.ErrorString(rc))
        n.deviceCount = 0
        n.deviceStats = make(map[int]*GPUMetrics)
        n.running = true
```

**This path becomes `(*nvidiaDriver).Initialize`** post-move — same body, new method receiver.

---

### `pkg/drivers/nvidia/cuda_uprobe.go` (probe, event-driven — Plan B move)

**Analog (self):** `pkg/gpumon/cuda_uprobe.go:1-3` — `//go:generate` directive needs relative-path rewrite.

**Old directive** (3 levels of `../`):

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 cudaTrace ../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../gpu-ebpf/programs -I../../gpu-ebpf/headers -I../../gpu-ebpf/libbpf/src/build/usr/include
```

**New directive** (`pkg/drivers/nvidia/cuda_uprobe.go` — one deeper):

```go
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target amd64 cudaTrace ../../../gpu-ebpf/programs/cuda_runtime_trace.bpf.c -- -I../../../gpu-ebpf/programs -I../../../gpu-ebpf/headers -I../../../gpu-ebpf/libbpf/src/build/usr/include
```

---

### `pkg/drivers/nvidia/vllm_hello_monitor.go` (service — Plan C move)

**Analog (self):** `pkg/gpumon/vllm_hello_monitor.go:29-30` — CGO `${SRCDIR}` directive needs relative-path rewrite.

**Old CGO directives:**

```go
/*
#cgo CFLAGS: -I${SRCDIR}/../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../gpu-ebpf/kernel/libgpudp.a -lelf -lz
*/
```

**New CGO directives** (one `../` deeper):

```go
/*
#cgo CFLAGS: -I${SRCDIR}/../../../gpu-ebpf/libbpf/src/build/usr/include
#cgo LDFLAGS: ${SRCDIR}/../../../gpu-ebpf/kernel/libgpudp.a -lelf -lz
*/
```

**Landmine 3 — `import "C"` ordering:** preserve `import "C"` as the LAST import in the import block, immediately preceded by the `#cgo` comment block. `pkg/gpumon/vllm_hello_monitor.go:260` has `import "C"` deep in the file — must move verbatim, not naive-reorder.

---

### `Makefile` (build orchestrator)

**Analog (self):** `Makefile:49-58` — `generate-ebpf` target.

**Current pattern** (line 58):

```makefile
cd pkg/gpumon && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go
```

**Post-Plan-07-06 + 07-09/10/11 pattern** (per RESEARCH §11):

```makefile
@BPF2GO_CC=$$(command -v clang >/dev/null 2>&1 && echo clang || (test -x /usr/bin/clang-14 && echo clang-14) || echo clang); \
    echo "Using BPF2GO_CC=$$BPF2GO_CC"; \
    cd pkg/drivers/nvidia && BPF2GO_CC=$$BPF2GO_CC go generate ./cuda_uprobe.go && \
    cd ../../../pkg/probes/scheduler && BPF2GO_CC=$$BPF2GO_CC go generate ./scheduler_linux.go && \
    cd ../memory && BPF2GO_CC=$$BPF2GO_CC go generate ./memory_linux.go && \
    cd ../thermal && BPF2GO_CC=$$BPF2GO_CC go generate ./thermal_linux.go
```

---

### `pkg/drivers/{amd,intel}/doc.go` (placeholder doc)

**Analog:** `pkg/aimon/common/monitor_interface.go:17-18` (package-doc style).

**Pattern** (per RESEARCH §5 — single doc-only file, no exported symbols):

```go
// Package amd is a placeholder for the AMD ROCm driver implementation.
//
// Phase 7 (PLUG-06) anchors the import path so future v2 work (REQUIREMENTS
// HW-01) can land an AMD DeviceDriver via a single new file in this package
// without changing the import path or registry contract.
//
// To implement: provide a type implementing
// github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers.DeviceDriver (plus any
// optional sub-interfaces — DeviceThermals, DeviceECC, DeviceProcessMetrics)
// and call drivers.Register("amd", New(opts)) from main.go.
package amd
```

**Avoid** (per RESEARCH §5): stub `New()`, `func init()`, design speculation.

---

## Shared Patterns

### License header (BSD/Apache-2 boilerplate)

**Source:** `pkg/aimon/common/monitor_interface.go:1-15` (verbatim) and `pkg/gpumon/nvml_linux.go:3-17`.

**Apply to:** Every new `.go` file in `pkg/drivers/` and `pkg/probes/`.

```go
/*
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
```

### Build-tag pair convention (Phase 4 STUB-01)

**Source:** `pkg/gpumon/nvml_linux.go:1` (`//go:build linux`) paired with `pkg/gpumon/nvml_stub.go:1` (`//go:build !linux`).

**Apply to:** Every new probe and driver — `pkg/probes/{scheduler,memory,thermal}/X_linux.go` paired with `X_stub.go`; `pkg/drivers/nvidia/{...}_linux.go` paired with `{...}_stub.go`.

**Identical exported signatures** between paired files (Phase 4 STUB-01 invariant — STUB-01-AUDIT.md guards this).

### Errgroup goroutine join (Phase 3 DEP-03 D-06)

**Source:** `main.go:259-268` (gpu-monitor worker) and `pkg/commonmon/monitor.go:448` (`m.eg.Go(m.processEvents)`).

**Apply to:** Every long-lived goroutine in `pkg/probes/{scheduler,memory,thermal}/`. Context-cancel masking (D-12) is mandatory:

```go
eg.Go(func() error {
    if err := worker(gctx); err != nil {
        if errors.Is(err, context.Canceled) {
            return nil // D-12
        }
        return fmt.Errorf("scheduler probe: %w", err)
    }
    return nil
})
```

### Ringbuf-reader transient-error backoff (BUG-04 / Phase 3 reconnect)

**Source:** `pkg/aimon/vllm/vllm_marker_monitor.go:706-755` — exact pattern.

**Apply to:** Every probe in `pkg/probes/{scheduler,memory,thermal}/`. Reconnect after `maxReconnectAttempts`, classify transient (io.EOF / repeated <1s) vs. permanent.

### Non-blocking emit + drop counter (US-402-style backpressure)

**Source:** `pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177` — exact pattern.

```go
// Non-blocking emit to outEventCh for cross-layer correlation.
select {
case m.outEventCh <- *event:
default:
    atomic.AddUint64(&m.outEventsDropped, 1)
}
```

**Apply to:** Every probe's `Sink.Emit` call site. The Sink itself MAY drop and SHOULD increment a per-probe `events_dropped_total` counter.

### Per-package locking conventions docstring

**Source:** `pkg/aimon/common/monitor_interface.go:192-201` (existing template).

**Apply to:** `pkg/drivers/registry.go` and `pkg/probes/registry.go`. Make locking discipline a contract, not a convention.

### `recordError` typed-enum (Phase 6 D-11)

**Source:** `pkg/gpumon/self_metrics.go:50-95`.

**Apply to:** All plugin failure paths in `pkg/drivers/` and `pkg/probes/`. Call `gpumon.RecordPluginError(err)` (new exported wrapper) — preserves the unexported `componentName` invariant.

### Phase 5 CONF-03 precedence (CLI > env > YAML > default)

**Source:** Phase 5 D-13 / `options/options.go:60-68` (Enable* flag chain).

**Apply to:** New `drivers.X.enabled` / `probes.X.enabled` keys. Drivers default `true`, probes default `false` (D-08).

### Wave-0 t.Skip scaffold

**Source:** Phase 02-00, 02.1-01, 03-01, 05-01, 06-01 patterns (e.g., `pkg/gpumon/self_metrics_test.go` precedent — `t.Skip("Phase X — un-gated by Plan Y")`).

**Apply to:** All Phase 7 Wave-0 test scaffolds (Plan 07-01). Tests compile green and t.Skip; subsequent plans un-gate.

### Mock implementation suffix (`_stub.go` mock types)

**Source:** `pkg/gpumon/types.go:240-314` — `mockEBPFMonitor` / `mockNVMLMonitor` shape.

**Apply to:** `pkg/drivers/nvidia/nvml_stub.go` (already exists as analog) and any future probe stubs that need a non-trivial mock.

---

## No Analog Found

None. Every Phase 7 file has a concrete codebase template. The only "novel" component is the `Sink.Emit(ctx, evt) error` signature itself, and even that is derived from `pkg/aimon/vllm/vllm_marker_monitor.go:131` (`outEventCh chan common.AIFrameworkEvent`) generalized to an interface for vendor neutrality.

| Concern | Reason None Listed |
|---------|-------------------|
| `Sink` interface | Derived from `pkg/aimon/vllm/vllm_marker_monitor.go:131,1171` channel-based emit; planner finalizes signature in Plan 07-02 |
| `DeviceInfo` / `DeviceStats` field set | Derived as the consumer-driven minimal subset of `pkg/gpumon/types.go:27-56` (`GPUMetrics` + `ProcessMetrics`); planner finalizes during Plan 07-02 by grepping `pkg/gpumon/{prometheus,grpc,health_score}.go` reads |

---

## Metadata

**Analog search scope:**
- `pkg/aimon/common/` (registry pattern source-of-truth)
- `pkg/aimon/vllm/` (push-model + stop/restart precedent)
- `pkg/gpumon/` (existing orchestrator + types to subsume)
- `pkg/commonmon/` (existing probe-lifecycle pattern + 3 stubs to delete)
- `main.go` (bootstrap + errgroup integration)
- `Makefile` + `gpu-ebpf/programs/Makefile` (build chain)
- `gpu-ebpf/headers/tier1_{sched,memory,thermal}.bpf.h` (MON-01/02/03 event headers — reused as-is, not extracted)

**Files scanned:** ~40 Go files; ~12 read for code excerpts.

**Pattern extraction date:** 2026-05-14

**Cross-references for planner:**
- Phase 6 D-11 amendment touchpoints: `pkg/gpumon/self_metrics.go:55-73,90-95,161-163`
- Phase 1 TEST-00 golden contract: `pkg/gpumon/golden_test.go:41,74-79` (Landmine 5)
- Phase 4 STUB-01 audit: `STUB-01-AUDIT.md` (path-pointer updates in-plan per Landmine 1)
- bpf2go output file path landmine: `Makefile:43` ("NOT committed to git") + Landmine 2
- Build-gate dependency: `./scripts/remote-gate.sh "make build"` required for Plans 07-06 and 07-07
