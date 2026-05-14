---
phase: 07-plugin-architecture
reviewed: 2026-05-15T00:00:00Z
depth: standard
files_reviewed: 71
files_reviewed_list:
  - options/banner.go
  - options/options.go
  - pkg/commonmon/collectors.go
  - pkg/commonmon/monitor.go
  - pkg/drivers/amd/doc.go
  - pkg/drivers/doc.go
  - pkg/drivers/driver.go
  - pkg/drivers/driver_test.go
  - pkg/drivers/intel/doc.go
  - pkg/drivers/nvidia/aux_monitors.go
  - pkg/drivers/nvidia/aux_monitors_stub.go
  - pkg/drivers/nvidia/common_probe_monitor_stub.go
  - pkg/drivers/nvidia/common_probe_monitor_wrapper.go
  - pkg/drivers/nvidia/cuda_types.go
  - pkg/drivers/nvidia/cuda_uprobe.go
  - pkg/drivers/nvidia/cuda_uprobe_test.go
  - pkg/drivers/nvidia/doc.go
  - pkg/drivers/nvidia/driver.go
  - pkg/drivers/nvidia/gpuebpf_linux.go
  - pkg/drivers/nvidia/gpuebpf_stub.go
  - pkg/drivers/nvidia/kernel_metrics_test.go
  - pkg/drivers/nvidia/kernel_symbolizer.go
  - pkg/drivers/nvidia/kernel_symbolizer_test.go
  - pkg/drivers/nvidia/kernel_topk_lru.go
  - pkg/drivers/nvidia/nvml_graceful_test.go
  - pkg/drivers/nvidia/nvml_linux.go
  - pkg/drivers/nvidia/nvml_stub.go
  - pkg/drivers/nvidia/nvml_test.go
  - pkg/drivers/nvidia/topk_lru_test.go
  - pkg/drivers/nvidia/types_linux.go
  - pkg/drivers/nvidia/types_stub.go
  - pkg/drivers/nvidia/vllm_hello_metrics_linux.go
  - pkg/drivers/nvidia/vllm_hello_monitor.go
  - pkg/drivers/nvidia/vllm_marker_monitor_wrapper.go
  - pkg/drivers/nvidia/vllm_marker_monitor_wrapper_stub.go
  - pkg/drivers/nvidia/vllm_types_stub.go
  - pkg/drivers/registry.go
  - pkg/drivers/registry_test.go
  - pkg/gpumon/CLAUDE.md
  - pkg/gpumon/health_score.go
  - pkg/gpumon/health_score_renorm_test.go
  - pkg/gpumon/kernel_metrics_test.go
  - pkg/gpumon/monitor.go
  - pkg/gpumon/nvml_score.go
  - pkg/gpumon/nvml_score_stub.go
  - pkg/gpumon/probes_sink.go
  - pkg/gpumon/prometheus.go
  - pkg/gpumon/types.go
  - pkg/probes/doc.go
  - pkg/probes/memory/collector.go
  - pkg/probes/memory/doc.go
  - pkg/probes/memory/memory.bpf.c
  - pkg/probes/memory/memory_linux.go
  - pkg/probes/memory/memory_stub.go
  - pkg/probes/memory/memory_test.go
  - pkg/probes/probe.go
  - pkg/probes/probe_test.go
  - pkg/probes/registry.go
  - pkg/probes/registry_test.go
  - pkg/probes/scheduler/collector.go
  - pkg/probes/scheduler/doc.go
  - pkg/probes/scheduler/scheduler.bpf.c
  - pkg/probes/scheduler/scheduler_linux.go
  - pkg/probes/scheduler/scheduler_stub.go
  - pkg/probes/scheduler/scheduler_test.go
  - pkg/probes/thermal/collector.go
  - pkg/probes/thermal/doc.go
  - pkg/probes/thermal/thermal.bpf.c
  - pkg/probes/thermal/thermal_linux.go
  - pkg/probes/thermal/thermal_stub.go
  - pkg/probes/thermal/thermal_test.go
  - scripts/remote-gate.sh
findings:
  critical: 2
  warning: 8
  info: 6
  total: 16
status: issues_found
---

# Phase 7: Code Review Report

**Reviewed:** 2026-05-15
**Depth:** standard
**Files Reviewed:** 71
**Status:** issues_found

## Summary

Phase 7 refactored the codebase into a plugin model: `pkg/drivers.DeviceDriver` (+ optional sub-interfaces), `pkg/probes.ProbeProvider` push-model interface, sibling RWMutex registries, and the relocation of all NVIDIA-specific code into `pkg/drivers/nvidia/`. The registry/interface design is sound and the degrade-and-continue wiring is consistent.

Two real bugs were found that affect correctness on the supported platform:

1. A **build-tag-pair method-signature mismatch** on `VLLMHelloMonitor.Stop` — the `_linux.go` sibling returns `error`, the `_stub.go` sibling returns nothing. This breaks the non-Linux (Darwin dev) build, which the project explicitly supports via the `_stub.go` pairing convention.
2. A **goroutine leak / `Start()` hang** in the three new probe `readEvents` loops: the ctx-watcher goroutine blocks on `<-ctx.Done()` forever when the reader exits via the externally-triggered `ErrClosed` path (i.e. `DetachProbes` called without ctx cancellation), and `defer wg.Wait()` then never returns.

The remaining findings are warnings (unbounded busy-loop on persistent ringbuf error in the CUDA uprobe path, an unwired CLI override for `probes.network.enabled`, dead `New` accounting field, etc.) and informational items.

## Critical Issues

### CR-01: `VLLMHelloMonitor.Stop` signature differs between `_linux.go` / `_stub.go` build-tag pair

**File:** `pkg/drivers/nvidia/vllm_hello_monitor.go:573` and `pkg/drivers/nvidia/vllm_types_stub.go:59`
**Issue:** The Linux build declares `func (m *VLLMHelloMonitor) Stop() error` (returns an `error`). The non-Linux stub declares `func (m *VLLMHelloMonitor) Stop()` (returns nothing). This is a mismatched method signature across a `//go:build linux` / `//go:build !linux` pair — per the review brief this is a bug, not by-design divergence. It breaks the Darwin dev build two ways:
- `pkg/drivers/nvidia/aux_monitors.go:237` does `_ = a.vllmHelloMon.Stop()` — assigning the result of `Stop()` is a compile error when `Stop()` has no return value. (`aux_monitors.go` is `//go:build linux`, so it compiles on Linux, but the type contract is still inconsistent and any non-Linux caller of `Stop()` that expects an `error` will not compile.)
- Any cross-platform code that type-switches or stores `VLLMHelloMonitor` and calls `Stop()` will see a different method set per platform.

**Fix:** Make the stub signature identical to the Linux side:
```go
// vllm_types_stub.go
func (m *VLLMHelloMonitor) Stop() error {
	// Silent no-op
	return nil
}
```

### CR-02: ctx-watcher goroutine leak + `Start()` hang in probe `readEvents` loops

**File:** `pkg/probes/memory/memory_linux.go:193-224`, `pkg/probes/scheduler/scheduler_linux.go:190-221`, `pkg/probes/thermal/thermal_linux.go:192-219`
**Issue:** `readEvents` spawns a ctx-watcher goroutine (`go func() { <-ctx.Done(); rb.Close() }()`) and `defer wg.Wait()`s it. The watcher only unblocks when `ctx` is cancelled. But the reader loop has a second exit path: when `rb.Read()` returns `ringbuf.ErrClosed` while `ctx.Err() == nil` (i.e. `DetachProbes` was called externally without cancelling ctx), the loop does `return nil` immediately. At that point:
- `ctx` was never cancelled, so the watcher goroutine is still blocked on `<-ctx.Done()` — **goroutine leak**.
- `defer wg.Wait()` runs before the function can return — and `wg.Wait()` blocks forever because the watcher will never call `wg.Done()`. **`Start()` (which calls `readEvents`) hangs forever**, blocking the parent errgroup and the Phase 6 PROD-01 10s shutdown bound.

`DetachProbes` is a public, idempotent method explicitly documented as "safe to call after a previous Detach" and is called by `Registry.DetachAll` independently of ctx, so this path is reachable in normal operation.

**Fix:** Give the watcher its own cancellation path so it always terminates, e.g.:
```go
watcherDone := make(chan struct{})
var wg sync.WaitGroup
wg.Add(1)
go func() {
	defer wg.Done()
	select {
	case <-ctx.Done():
		_ = rb.Close()
	case <-watcherDone:
	}
}()
defer wg.Wait()
defer close(watcherDone)
```
(`close(watcherDone)` must be deferred *before* `wg.Wait()` so it runs first on every return path.)

## Warnings

### WR-01: CUDA uprobe `ringBufferPollLoop` busy-loops with no backoff on persistent non-`ErrClosed` error

**File:** `pkg/drivers/nvidia/cuda_uprobe.go:662-670`
**Issue:** In the `default` branch of the poll loop, `m.ringReader.Read()` returns `(record, err)`. On any error that is *not* `ringbuf.ErrClosed`, the code logs nothing and does `continue` with no sleep/backoff. If the reader hits a sustained non-transient error (e.g. EBADF after an FD anomaly, or a kernel-side fault), this becomes a tight 100% CPU spin loop with no diagnostic output. The sibling probe readers (`memory/scheduler/thermal`) handle this correctly with consecutive-error counting + 50ms backoff + hard-fail after 10 errors; this older path does not.

**Fix:** Mirror the probe-package transient-error backoff: count consecutive errors, `time.Sleep(50 * time.Millisecond)` between retries, and return a hard error after a sustained storm. At minimum, log the error and add a short sleep.

### WR-02: `probes.network.enabled` CLI override is never restored in `LoadConfigWithOverrides`

**File:** `options/options.go:445-451, 535-546, 627-638`
**Issue:** `ProbesConfig` has four fields — `Scheduler`, `Memory`, `Thermal`, `Network`. `LoadConfigWithOverrides` saves and restores CLI overrides for `probes-scheduler-enabled`, `probes-memory-enabled`, `probes-thermal-enabled` but **not** `probes-network-enabled`. If a `probes-network-enabled` flag is wired into the CLI layer (the banner at `banner.go:100` already emits `probes.network.enabled`, implying the field is user-facing), the CLI value is silently dropped on config-file load — it is overwritten by the YAML/default value. Either the override handling is incomplete or the `Network` field is half-plumbed.

**Fix:** Add the missing save/restore lines for `probes-network-enabled` mirroring the other three probe fields, or document why `Network` intentionally has no CLI override (and confirm no CLI flag exists for it).

### WR-03: `parseEventFromBytes` swallows `binary.Read` payload-decode errors

**File:** `pkg/drivers/nvidia/cuda_uprobe.go:1112-1135`
**Issue:** The header fields are decoded with checked `binary.Read` calls (each `if err != nil { return nil, err }`). But every payload `binary.Read` (`&event.Memory`, `&event.Memcpy`, `&event.Memset`, `&event.Kernel`, `&event.Sync`, `&event.Device`, `&event.Leak`) discards the returned error. A truncated or malformed payload record will be silently accepted with a partially-zeroed payload struct, and `processEvent` will then aggregate garbage (e.g. `stats.TotalAllocBytes += event.Memory.Size` with a zero/partial `Size`). The new sibling probe decoders (`memory/scheduler/thermal`) all do explicit length checks before decoding.

**Fix:** Check each payload `binary.Read` error and `return nil, err` (or `return nil, fmt.Errorf(...)`) on failure, consistent with the header decode path.

### WR-04: `eventsDropped` / `parseErrors` atomic fields on probe structs are write-only

**File:** `pkg/probes/memory/memory_linux.go:91-92`, `pkg/probes/scheduler/scheduler_linux.go:88-89`, `pkg/probes/thermal/thermal_linux.go:90-91`
**Issue:** Each probe struct carries `eventsDropped atomic.Uint64` and `parseErrors atomic.Uint64`. `readEvents` increments them (`p.eventsDropped.Add(1)`, `p.parseErrors.Add(1)`) alongside the Prometheus counter increments — but nothing ever *reads* them. There is no accessor, no log line, no test assertion using `.Load()` (the `memory_test.go` test uses its own local `p.eventsDropped` only because it constructs a bare struct). The Prometheus counters (`m.metrics.eventsDropped` / `m.metrics.parseErrors`) are the real source of truth. The atomic fields are dead state — a maintenance hazard (a future contributor may "fix" one counter and not the other, causing silent divergence).

**Fix:** Either remove the atomic fields and rely solely on the Prometheus counters, or add an accessor + test that consumes them. If they exist for a planned accessor, add a `// TODO` referencing the plan.

### WR-05: `memoryProbe.LoadProbes` / `AttachProbes` take `ctx` but never use it; partial-load leak window

**File:** `pkg/probes/memory/memory_linux.go:99-120` (and scheduler/thermal siblings)
**Issue:** Two sub-issues:
1. `LoadProbes(ctx context.Context)` and `AttachProbes(ctx context.Context)` accept a context but never reference it — `loadMemoryTraceObjects` and `link.Kprobe` are blocking calls with no cancellation. A slow/hung BPF load cannot be aborted. This is a contract smell (the `ProbeProvider` interface mandates the ctx param) but at minimum should be documented.
2. In `LoadProbes`, if `ringbuf.NewReader` fails after `loadMemoryTraceObjects` succeeded, the code does `_ = objs.Close()` and returns — good. But there is no symmetric guard if a second concurrent `LoadProbes` races (the `p.mu` lock covers it, so this is OK) — noting only the unused-ctx half as the actionable item.

**Fix:** Either honor the context (e.g. wrap the load in a goroutine + select, or at least document "load is not cancellable, ctx reserved for future use") or drop the parameter is not possible since it is interface-mandated — so document it explicitly in each method's doc comment.

### WR-06: `min` shadows the Go 1.21 builtin in `cuda_uprobe.go`

**File:** `pkg/drivers/nvidia/cuda_uprobe.go:77-83`
**Issue:** `func min(a, b int) int` is a package-level redefinition of the predeclared `min` builtin (Go 1.21+, and `CLAUDE.md` states "Go 1.21+"). It is legal Go (package-level identifiers shadow builtins) but is a code smell: it silently overrides the builtin for the *entire `nvidia` package*, so any other file in `pkg/drivers/nvidia/` calling `min` gets this `int`-only version instead of the generic builtin — a surprising, action-at-a-distance footgun introduced by the relocation.

**Fix:** Delete the custom `min` and use the builtin (it is generic and handles `int`), or rename it to something unambiguous like `minInt` if a non-builtin is desired for clarity.

### WR-07: `prometheusExporterImpl.Stop` is not idempotent-safe against the errgroup Start path

**File:** `pkg/gpumon/prometheus.go:711-784, 792-813`
**Issue:** When `eg != nil`, `Start` registers a ctx-watcher via `eg.Go` that calls `e.server.Shutdown` on `ctx.Done` — but it never sets `e.running = false`. The separate `Stop()` method sets `e.running = false` under `e.mu`. On the errgroup path, `GPUMonitor.Close` *also* calls `e.exporter.Stop()` (`monitor.go:418-420`), which will call `e.server.Shutdown` a *second* time and then set `running = false`. Double `Shutdown` on an `http.Server` is benign (returns immediately), but `e.running` remains `true` for the entire window between ctx-cancel and the explicit `Stop()` — so any `Start()` retry in that window incorrectly errors with "already running", and the state flag no longer reflects reality. The two shutdown paths are not coordinated.

**Fix:** Have the errgroup ctx-watcher goroutine also acquire `e.mu` and set `e.running = false` after `Shutdown` returns, or route the errgroup path through `Stop()` so there is a single state-transition site.

### WR-08: `aux_monitors.go` `VLLMCommonMonitors.Start` always returns nil, masking RegisterMetrics/Start failures from the orchestrator

**File:** `pkg/drivers/nvidia/aux_monitors.go:199-225`
**Issue:** `Start` calls `RegisterMetrics()` and each monitor's `Start`, logs warnings on failure, but unconditionally `return nil`. The orchestrator (`monitor.go:386-390`) checks `if err := g.auxMon.Start(ctx); err != nil` — that branch is now permanently dead. A total failure to start *any* auxiliary monitor (e.g. all three fail to attach) is invisible to the orchestrator and to `agent_plugin_health`. The doc comment says this is intentional "degrade-and-continue", but unlike the driver/probe registries (which mark `agent_plugin_health` failed), the aux monitors have *no* health signal at all — a silently-broken vLLM marker monitor produces zero metrics and zero alerting surface.

**Fix:** At minimum, surface aux-monitor start failures through a health gauge or counter (mirroring `agent_plugin_health`). If `nil` return is truly intended, delete the dead `if err != nil` check in `monitor.go` so the contract is honest.

## Info

### IN-01: Stale doc-comment cross-references to pre-move file paths

**File:** `pkg/drivers/nvidia/cuda_uprobe.go:35` ("from cuda_runtime_monitor.c"), `options/options.go:178-180` (`pkg/gpumon/health_score.go:242`, `pkg/gpumon/nvml_linux.go:470`, `pkg/gpumon/grpc.go:258`)
**Issue:** Several doc comments reference file paths/line numbers that no longer exist after the Phase 7 relocation. `options.go:179` cites `pkg/gpumon/nvml_linux.go:470` as a `HealthScoreMin` cutoff site, but `nvml_linux.go` moved to `pkg/drivers/nvidia/nvml_linux.go` and the scoring code is in `pkg/gpumon/nvml_score.go`. These line-number citations rot fast and mislead future maintainers.
**Fix:** Replace line-number citations with symbol names (e.g. "see `generateRoutingRecommendation` in health_score.go") which survive edits.

### IN-02: `findProgramByName` declares `suffix` for the `tp/` branch but never uses it

**File:** `pkg/drivers/nvidia/cuda_uprobe.go:100-101`
**Issue:** In the tracepoint (`tp/`) branch, `suffix = ""` is assigned but `suffix` is never read in that branch (`searchPattern` is built from `"trace" + funcName` only). Dead assignment.
**Fix:** Remove the `suffix = ""` line in the `tp/` branch.

### IN-03: `GetDetailedStatistics` hardcodes `device_monitoring_enabled = false`

**File:** `pkg/drivers/nvidia/gpuebpf_linux.go:477`
**Issue:** `result["device_monitoring_enabled"] = false` is hardcoded, while `IsDeviceMonitoringEnabled()` (same file, line 263) computes the real value from the uprobe attach counters. The diagnostic map reports a value contradicting the live method. Confusing for anyone debugging via `GetDetailedStatistics`.
**Fix:** `result["device_monitoring_enabled"] = e.IsDeviceMonitoringEnabled()` (note the lock: `IsDeviceMonitoringEnabled` reads `e.cudaUprobeMonitor` without `e.mu`, while `GetDetailedStatistics` holds `e.mu.RLock()` — read the field directly or restructure to avoid the re-entrant lock).

### IN-04: Emoji in log messages contradicts project logging convention

**File:** `pkg/drivers/nvidia/cuda_uprobe.go` (many: lines 357, 544, 572, 582, 601, 624, 686, 745, etc.), `pkg/commonmon/monitor.go` (many: lines 479, 493, 504, etc.), `pkg/drivers/nvidia/aux_monitors.go` is clean
**Issue:** Numerous `slog` calls embed emoji (✅, 🔍, 🎯, ⚠️, 🔔, 🧹) in structured-log message strings. This is inherited code (relocated, not newly written), but it pollutes structured-log output and complicates log parsing/grepping. Not introduced by Phase 7, but worth flagging since these files were touched.
**Fix:** Strip emoji from `slog` message strings; if severity emphasis is wanted, use the log level.

### IN-05: `read_ringbuf_event` C helper is dead code

**File:** `pkg/commonmon/monitor.go:172-177`
**Issue:** The C function `read_ringbuf_event` is defined in the cgo preamble with a body that just `return -1; // Not implemented yet`. It is never called from Go. Dead code in the cgo bridge.
**Fix:** Delete the unused `read_ringbuf_event` C function.

### IN-06: `CommonProbeMonitor.Stop` and `.Close` are duplicates

**File:** `pkg/drivers/nvidia/common_probe_monitor_wrapper.go:186-199` (and `vllm_marker_monitor_wrapper.go:107-120`)
**Issue:** `Stop(ctx)` and `Close(ctx)` have byte-identical bodies (both just call `c.monitor.Stop()`). Same pattern in `VLLMMarkerMonitor` (`Stop` and `Close` both call `v.monitor.Stop(ctx)`). Two public methods that do exactly the same thing invites callers to use them inconsistently and the next maintainer to "fix" one and not the other.
**Fix:** Make one delegate to the other (`func (c *CommonProbeMonitor) Close(ctx) error { return c.Stop(ctx) }`) or drop the redundant method if no interface mandates both.

---

_Reviewed: 2026-05-15_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
