---
phase: 07-plugin-architecture
verified: 2026-05-15T00:00:00Z
status: gaps_found
score: 3/5
overrides_applied: 0
gaps:
  - truth: "Scheduler, memory, and thermal probes expose their events as Prometheus metrics with bounded cardinality"
    status: failed
    reason: "ProbeProvider.Collectors() is defined and returns 3 counters per probe (events_total, events_dropped_total, parse_errors_total), but no code in the orchestrator (pkg/gpumon/monitor.go) or registration path ever calls Collectors() or calls prometheus.Register() on those collectors. The metrics will NOT appear at :9090/metrics. Zero calls to prometheus.Register/MustRegister exist anywhere in pkg/probes/. The probe doc-comments say 'Registered by probes.Registry consumers at startup (Plan 07-04 surface)' but Plan 07-04 never implemented this step."
    artifacts:
      - path: "pkg/probes/scheduler/collector.go"
        issue: "3 counters created via prometheus.NewCounter() but never registered with prometheus.DefaultRegisterer"
      - path: "pkg/probes/memory/collector.go"
        issue: "3 counters created via prometheus.NewCounter() but never registered with prometheus.DefaultRegisterer"
      - path: "pkg/probes/thermal/collector.go"
        issue: "3 counters created via prometheus.NewCounter() but never registered with prometheus.DefaultRegisterer"
      - path: "pkg/gpumon/monitor.go"
        issue: "StartAll path (line 375) and LoadAndAttachAll path (line 362) never call probe.Collectors() and never register probe metrics with the Prometheus exporter"
    missing:
      - "In pkg/gpumon/monitor.go's Start path (after LoadAndAttachAll), iterate g.probesReg.GetAll(), call p.Collectors() on each probe, and register the returned collectors with prometheus.DefaultRegisterer (or the exporter's registry). Pattern: for _, p := range g.probesReg.GetAll() { for _, c := range p.Collectors() { _ = prometheus.Register(c) } }"
      - "Add a RegisterProbeCollectors() method to the Prometheus exporter or inline the registration in the orchestrator's Start path, handling already-registered errors gracefully"
  - truth: "VLLMHelloMonitor.Stop() has identical exported method signatures across linux/_stub build-tag pair (Phase 4 STUB-01 invariant)"
    status: failed
    reason: "pkg/drivers/nvidia/vllm_hello_monitor.go (linux-only) declares Stop() error; pkg/drivers/nvidia/vllm_types_stub.go (!linux) declares Stop() with no return value. This is a mismatched method signature across a //go:build linux / //go:build !linux pair, violating the STUB-01 invariant. Darwin build currently passes because aux_monitors.go (the only caller of Stop()) is also linux-only, so no !linux code calls Stop() expecting an error. But the type contract is inconsistent: VLLMHelloMonitor has a different method set on Darwin vs. Linux."
    artifacts:
      - path: "pkg/drivers/nvidia/vllm_types_stub.go:59"
        issue: "func (m *VLLMHelloMonitor) Stop() — missing 'error' return value"
      - path: "pkg/drivers/nvidia/vllm_hello_monitor.go:573"
        issue: "func (m *VLLMHelloMonitor) Stop() error — Linux signature (correct)"
    missing:
      - "Change vllm_types_stub.go line 59 from 'func (m *VLLMHelloMonitor) Stop()' to 'func (m *VLLMHelloMonitor) Stop() error { return nil }' to match the Linux signature"
human_verification:
  - test: "CR-02: Goroutine leak in probe readEvents under DetachProbes-without-ctx-cancel path"
    expected: "When DetachProbes() is called without ctx cancellation (e.g., via Registry.DetachAll()), the ctx-watcher goroutine in readEvents should unblock and terminate so Start() can return. Currently: the watcher goroutine blocks on <-ctx.Done() indefinitely, defer wg.Wait() deadlocks, Start() hangs, blocking the Phase 6 PROD-01 10s shutdown bound."
    why_human: "pkg/probes/{memory,scheduler,thermal}/xxx_linux.go are //go:build linux stubs on Darwin and cannot be exercised. Verification requires a Linux host with CAP_BPF. Code review confirms the pattern: ErrClosed branch at lines ~216-223 does 'return nil' without cancelling ctx, leaving the wg-tracked goroutine blocked. Fix: close a watcherDone channel before wg.Wait() (see CR-02 in 07-REVIEW.md for the exact fix pattern)."
  - test: "SC-3: Smoke test for 'zero changes to existing pkg/* files' when adding a new hardware driver"
    expected: "Creating pkg/drivers/_smoke/smoke.go (implements DeviceDriver, returns 0 devices) and adding one Register() line in main.go should be sufficient to compile and have the driver initialized+health-tracked. The monitor's collectNVIDIADeviceStats() hardcodes driversReg.Get('nvidia') — verify whether a smoke AMD driver's stats would be collected or silently ignored."
    why_human: "Darwin can verify compilation but cannot verify that the new driver's GetDeviceStats() is actually called by the monitor loop. A Linux integration smoke test is needed to confirm whether the plan's 'one Register() call and done' claim is fully accurate end-to-end, or whether monitor.go changes are also needed for non-NVIDIA drivers."
  - test: "Probe Prometheus metrics appear at :9090/metrics on Linux after gap fix"
    expected: "After fixing the missing prometheus.Register() call for probe Collectors(), the metrics loxilb_agent_scheduler_events_total, loxilb_agent_memory_events_total, and loxilb_agent_thermal_events_total should appear in the Prometheus scrape output at :9090/metrics when the respective probes are enabled and running."
    why_human: "Cannot test actual Prometheus metric output on Darwin (probes are stubs). Requires Linux host with CAP_BPF and running agent."
---

# Phase 7: Plugin Architecture Verification Report

**Phase Goal:** Define extensible driver/probe interfaces and registration system; refactor NVIDIA code as first plugin only if Phases 1-6 are stable
**Verified:** 2026-05-15T00:00:00Z
**Status:** gaps_found
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | `DeviceDriver` and `ProbeProvider` interfaces defined with clear contracts and documented lifecycle expectations | VERIFIED | `pkg/drivers/driver.go`: DeviceDriver (5 core methods) + 3 sub-interfaces (DeviceThermals, DeviceECC, DeviceProcessMetrics) + 5 shared types. `pkg/probes/probe.go`: ProbeProvider (6 methods: Name, LoadProbes, AttachProbes, DetachProbes, Start, Collectors) + Sink + Event. Both with full doc comments covering lifecycle, Landmine 10 dichotomy, D-09/D-10 contract. `go build ./...` clean on Darwin. |
| 2 | Plugin registration system works — `Register()` call + health checking + graceful degradation when plugin fails | VERIFIED | `pkg/drivers/registry.go` Register() returns duplicate-name error; InitializeAll iterates all drivers, calls Initialize(), on failure logs slog.Warn + calls recordErr callback + calls health.SetPluginState("failed") (degrade-and-continue). `pkg/probes/registry.go` mirrors with LoadAndAttachAll. `agent_plugin_health{name,kind,state}` GaugeVec registered in prometheus.go. ApplyPluginHealth() + SetPluginState() wired in monitor.go Start path. main.go wires driversReg.Register("nvidia") + probesReg.Register("scheduler"/"memory"/"thermal") + monitor.UseDriversRegistry + monitor.UseProbesRegistry. |
| 3 | A new hardware driver can be added by creating a single new package and calling `Register()` — zero changes to existing files | PARTIAL | `pkg/drivers/amd/doc.go` and `pkg/drivers/intel/doc.go` exist as placeholder anchors. `pkg/drivers/` registry accepts any DeviceDriver via Register(). AMD/Intel docs say "call drivers.Register('amd', New(opts)) from main.go, and is done." **Limitation:** `pkg/gpumon/monitor.go` contains NVIDIA-specific collection methods (`collectNVIDIADeviceStats`, `collectNVIDIAProcessMetrics`) that hardcode `driversReg.Get("nvidia")`. A new AMD/Intel driver would register and be health-tracked but would NOT have its device stats collected by the monitor loop without modifying monitor.go. The SC-3 "zero changes to existing files" claim holds at the registry/interface layer but the full data pipeline is not generic yet. |
| 4 | (Tier B) Existing NVIDIA NVML + eBPF code is packaged as a plugin implementing both interfaces — no NVIDIA-specific code in core (`pkg/gpumon/`) | VERIFIED | All NVIDIA code relocated to `pkg/drivers/nvidia/`: NVIDIADriver implements DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics; nvml_linux.go + nvml_stub.go; cuda_uprobe.go + gpuebpf_linux.go/stub.go; vllm monitors (7 files). `pkg/gpumon/` does NOT import `pkg/drivers/nvidia` (circular import prevented by structural typing via local interfaces). `nvml_score.go` intentionally kept in pkg/gpumon per D-04 (TEST-00 golden-path preservation — uses generic GPUMetrics, not NVML-specific types). `collectNVIDIADeviceStats()` accesses NVIDIA only via `driversReg.Get("nvidia")` — no direct NVIDIA import in gpumon. `go list -deps ./pkg/gpumon/...` does not include pkg/drivers/nvidia. |
| 5 | (Tier B) Scheduler, memory-pressure, and thermal-pressure probes land in `pkg/probes/{scheduler,memory,thermal}/` each implementing `ProbeProvider`, registering via `Register()`, and exposing events as Prometheus metrics with bounded cardinality | FAILED | Probes exist and implement ProbeProvider (compile-time assertions in each package). Registered via main.go probesReg.Register(). Prometheus collectors defined (3 label-free counters per probe). **Gap:** `ProbeProvider.Collectors()` returns the collectors but the orchestrator (`pkg/gpumon/monitor.go`) **never calls** `Collectors()` and **never calls** `prometheus.Register()` on the returned collectors. The probe metrics will NOT appear at `:9090/metrics`. Zero `prometheus.Register`/`MustRegister` calls exist in `pkg/probes/`. The probe doc-comments say "Registered by probes.Registry consumers at startup (Plan 07-04 surface)" but this was never implemented. |

**Score:** 3/5 truths verified (SC-1, SC-2, SC-4 VERIFIED; SC-3 PARTIAL; SC-5 FAILED)

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|---------|--------|---------|
| `pkg/drivers/driver.go` | DeviceDriver + 3 sub-interfaces + 5 shared types | VERIFIED | 116 lines; DeviceDriver 5 methods; DeviceThermals/DeviceECC/DeviceProcessMetrics; DeviceInfo/DeviceStats/ProcessMetrics/ThrottlingState/ECCStats types. No CGO, no build tags. |
| `pkg/drivers/doc.go` | Package documentation | VERIFIED | Package drivers doc with PLUG-01/PLUG-03/PLUG-04 references |
| `pkg/drivers/registry.go` | Registry with Register()+InitializeAll degrade-and-continue | VERIFIED | Register()/Get()/GetAll()/Names()/InitializeAll(ctx,recordErr,health)/ShutdownAll(). RWMutex. PluginHealthSink interface. |
| `pkg/probes/probe.go` | ProbeProvider + Sink + Event | VERIFIED | ProbeProvider 6 methods; Sink.Emit(ctx,evt)error; Event{ProbeName,TimestampNs,PID,Data any}. |
| `pkg/probes/registry.go` | Probes registry with LoadAndAttachAll+StartAll | VERIFIED | Register()/LoadAndAttachAll()/StartAll(ctx,eg,sink)/DetachAll(). errgroup integration. |
| `pkg/drivers/nvidia/driver.go` | NVIDIADriver implementing DeviceDriver + 3 sub-interfaces | VERIFIED | NVIDIADriver{monitor,ebpfMonitor,auxMonitors}. All 5 DeviceDriver methods + GetThrottlingState/GetECCErrors/GetProcessMetrics. |
| `pkg/drivers/nvidia/nvml_linux.go` | NVML implementation relocated from pkg/gpumon | VERIFIED | Exists; nvmlMonitorImpl; nvml_stub.go counterpart; //go:build linux/!linux pair |
| `pkg/drivers/nvidia/cuda_uprobe.go` | CUDA uprobe relocated | VERIFIED | Exists; CUDAUprobeMonitor; gpuebpf_linux.go/gpuebpf_stub.go pair |
| `pkg/drivers/nvidia/vllm_hello_monitor.go` | vLLM hello monitor relocated | VERIFIED | Exists; VLLMHelloMonitor; but STUB-01 violation (Stop() signature mismatch) |
| `pkg/drivers/amd/doc.go` | AMD placeholder | VERIFIED | Package amd doc with Register() instructions; no exported symbols |
| `pkg/drivers/intel/doc.go` | Intel placeholder | VERIFIED | Package intel doc with Register() instructions; no exported symbols |
| `pkg/probes/scheduler/scheduler_linux.go` | Scheduler ProbeProvider | VERIFIED | schedulerProbe implements all 6 methods; bpf2go generated bindings; //go:build linux |
| `pkg/probes/scheduler/scheduler_stub.go` | Scheduler stub | VERIFIED | stubProbe; //go:build !linux; identical exported types (Options, SwitchEvent, New) |
| `pkg/probes/scheduler/collector.go` | Scheduler Prometheus collectors | PARTIAL | 3 counters defined; never registered with prometheus.Register() |
| `pkg/probes/memory/memory_linux.go` | Memory ProbeProvider | VERIFIED | memoryProbe implements all 6 methods; //go:build linux |
| `pkg/probes/memory/memory_stub.go` | Memory stub | VERIFIED | stubProbe; //go:build !linux |
| `pkg/probes/memory/collector.go` | Memory Prometheus collectors | PARTIAL | 3 counters defined; never registered with prometheus.Register() |
| `pkg/probes/thermal/thermal_linux.go` | Thermal ProbeProvider | VERIFIED | thermalProbe implements all 6 methods; //go:build linux |
| `pkg/probes/thermal/thermal_stub.go` | Thermal stub | VERIFIED | stubProbe; //go:build !linux |
| `pkg/probes/thermal/collector.go` | Thermal Prometheus collectors | PARTIAL | 3 counters defined; never registered with prometheus.Register() |
| `pkg/gpumon/probes_sink.go` | probesSinkAdapter implements probes.Sink | VERIFIED | probesSinkAdapter{}; Emit() honors ctx-cancel contract; slog.Debug route |
| `pkg/gpumon/prometheus.go` | agent_plugin_health gauge | VERIFIED | pluginHealth GaugeVec{name,kind,state}; ApplyPluginHealth(); SetPluginState() |
| `main.go` | Register sites + UseDriversRegistry + UseProbesRegistry | VERIFIED | Lines 244-293; nvidia/scheduler/memory/thermal Register calls; UseDriversRegistry/UseProbesRegistry/ApplyPluginHealth |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| main.go | driversReg.Register("nvidia", nvidia.New(opts)) | opts.Drivers.NVIDIA.Enabled gate | WIRED | Lines 252-256 |
| main.go | probesReg.Register("scheduler"/"memory"/"thermal") | opts.Probes.{Scheduler,Memory,Thermal}.Enabled gates | WIRED | Lines 263-286 |
| main.go | monitor.UseDriversRegistry(driversReg) + monitor.UseProbesRegistry(probesReg) | Pass registries to orchestrator | WIRED | Lines 292-293 |
| monitor.go Start | driversReg.InitializeAll(ctx, MakePluginErrorRecorder(), healthSink) | Degrade-and-continue | WIRED | Lines 355-358 |
| monitor.go Start | probesReg.LoadAndAttachAll(ctx, MakePluginErrorRecorder(), healthSink) | Degrade-and-continue | WIRED | Lines 362-365 |
| monitor.go Start | probesReg.StartAll(ctx, g.eg, newProbesSink()) | Errgroup join | WIRED | Lines 374-376 |
| main.go | exporter.ApplyPluginHealth(driversReg.Names(), probesReg.Names()) | Pre-create plugin_health label tuples | WIRED | Lines 329-331 |
| pkg/gpumon/health_score.go | drivers.DeviceThermals/DeviceECC type assertions | D-15 renormalization gating | WIRED | Lines 154/168 |
| NVIDIADriver.Initialize | nvmlMonitorImpl.Start() | Delegating to relocated NVML | WIRED | driver.go:96 |
| probesReg.LoadAndAttachAll | probe.Collectors() → prometheus.Register() | Expose probe metrics at /metrics | NOT_WIRED | probe.Collectors() is never called by the orchestrator; metrics are created but never registered |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|--------------|--------|-------------------|--------|
| `pkg/probes/scheduler/collector.go` | eventsTotal counter | Incremented in readEvents loop (Linux) | Yes (on Linux with CAP_BPF) | HOLLOW — counter is incremented but never registered with Prometheus DefaultRegisterer, so it does not flow to /metrics |
| `pkg/probes/memory/collector.go` | eventsTotal counter | Incremented in readEvents loop (Linux) | Yes (on Linux with CAP_BPF) | HOLLOW — same registration gap |
| `pkg/probes/thermal/collector.go` | eventsTotal counter | Incremented in readEvents loop (Linux) | Yes (on Linux with CAP_BPF) | HOLLOW — same registration gap |
| `pkg/gpumon/prometheus.go` | pluginHealth GaugeVec | SetPluginState() called from InitializeAll/LoadAndAttachAll | Yes | FLOWING — registered in prometheus.MustRegister block (line 667), wired through healthSink |
| `pkg/drivers/nvidia/driver.go` | DeviceStats from GetDeviceStats | nvmlMonitorImpl.GetDeviceStats() → NVML via go-nvml | Yes (on Linux with NVIDIA GPU) | FLOWING — wired through registry to collectNVIDIADeviceStats() in monitor.go |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Darwin full build | `go build ./...` | Exit 0, zero errors | PASS |
| Package tests (drivers+probes+gpumon+options) | `go test ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/... ./options/... -count=1 -race` | All PASS (ld warnings are pre-existing macOS toolchain artifact, per deferred-items.md 07-03) | PASS |
| DeviceDriver interface in pkg/drivers | `grep -c "type DeviceDriver interface" pkg/drivers/driver.go` | 1 | PASS |
| ProbeProvider interface in pkg/probes | `grep -c "type ProbeProvider interface" pkg/probes/probe.go` | 1 | PASS |
| NVIDIADriver implements DeviceDriver (compile-time) | `grep "var _ drivers.DeviceDriver" pkg/drivers/nvidia/nvml_test.go` | Present | PASS |
| Probe metrics NOT registered | `grep -rn "prometheus.Register" pkg/probes/` | 0 matches (no registration) | FAIL — metrics exist but not registered |
| VLLMHelloMonitor.Stop signature mismatch | `grep "func.*VLLMHelloMonitor.*Stop" pkg/drivers/nvidia/*.go` | linux: `Stop() error`; stub: `Stop()` — mismatched | FAIL |
| commonmon Phase 7 MON markers deleted | `grep -c "Phase 7 MON" pkg/commonmon/collectors.go pkg/commonmon/monitor.go` | 0 | PASS |
| pkg/gpumon does NOT import pkg/drivers/nvidia | `grep -rn "drivers/nvidia" pkg/gpumon/` | 0 matches (no circular import) | PASS |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|------------|------------|-------------|--------|---------|
| PLUG-01 | 07-01 | DeviceDriver interface — Initialize, GetDeviceCount, GetDeviceInfo, GetDeviceStats, Shutdown | SATISFIED | pkg/drivers/driver.go: 5 core methods + DeviceThermals + DeviceECC + DeviceProcessMetrics sub-interfaces + 5 shared types |
| PLUG-02 | 07-02 | ProbeProvider interface — LoadProbes, AttachProbes, DetachProbes, Start, Collectors; Sink.Emit | SATISFIED | pkg/probes/probe.go: all 6 ProbeProvider methods + Sink + Event |
| PLUG-03 | 07-03 | Plugin registration system — runtime-loadable drivers register via Register() | SATISFIED | pkg/drivers/registry.go + pkg/probes/registry.go; main.go Register sites |
| PLUG-04 | 07-04 | Plugin discovery + lifecycle + health checking + graceful degradation | SATISFIED | InitializeAll/LoadAndAttachAll degrade-and-continue; agent_plugin_health gauge; SetPluginState; ApplyPluginHealth |
| PLUG-05 | 07-05/06/07 | GPU/NVIDIA refactored as first plugin — NVML + eBPF code in pkg/drivers/nvidia/ | SATISFIED | NVIDIADriver implements all 4 interfaces; all NVIDIA code relocated; pkg/gpumon no longer imports nvidia |
| PLUG-06 | 07-08 | Package structure supports adding new hardware type with no core changes | PARTIAL | AMD/Intel placeholder packages exist; registry mechanism works. Limitation: monitor.go collection loop is NVIDIA-specific (collectNVIDIADeviceStats hardcodes "nvidia"); new driver stats would not be collected without monitor.go changes |
| MON-01 | 07-09 | Scheduler probe as ProbeProvider in pkg/probes/scheduler/ | PARTIAL | Package exists with all ProbeProvider methods; scheduler.bpf.c; bpf2go generate directive; registered via Register(). Gap: Collectors() never called; metrics not registered with Prometheus |
| MON-02 | 07-10 | Memory-pressure probe as ProbeProvider in pkg/probes/memory/ | PARTIAL | Same gap as MON-01: Package exists; probe works on Linux; metrics not registered |
| MON-03 | 07-11 | Thermal-pressure probe as ProbeProvider in pkg/probes/thermal/ | PARTIAL | Same gap as MON-01/02: Package exists; probe works on Linux; metrics not registered |

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|---------|--------|
| `pkg/drivers/nvidia/vllm_types_stub.go` | 59 | `func (m *VLLMHelloMonitor) Stop()` — missing `error` return vs. linux counterpart | WARNING | Violates STUB-01 paired-file invariant (Phase 4 requirement). Does not break Darwin build because the only caller (aux_monitors.go) is linux-only. Breaks the type contract: VLLMHelloMonitor has different method sets on Linux vs. non-Linux. |
| `pkg/probes/memory/memory_linux.go` | 216-223 | ErrClosed branch: `return nil` without cancelling ctx → ctx-watcher goroutine blocked on `<-ctx.Done()` → `defer wg.Wait()` deadlocks | WARNING (BLOCKER on Linux) | Goroutine leak + Start() hang when DetachProbes() called without ctx cancel. Affects all 3 probes (scheduler, memory, thermal). Breaks PROD-01 10s shutdown bound on Linux. |
| `pkg/probes/scheduler/scheduler_linux.go` | 213-220 | Same ErrClosed / wg.Wait deadlock pattern | WARNING (BLOCKER on Linux) | Same as above |
| `pkg/probes/thermal/thermal_linux.go` | 215-222 | Same ErrClosed / wg.Wait deadlock pattern | WARNING (BLOCKER on Linux) | Same as above |
| `pkg/probes/scheduler/collector.go` | 45-65 | `prometheus.NewCounter()` without `prometheus.Register()` call | BLOCKER | Metrics are created but not registered; will never appear at /metrics |
| `pkg/probes/memory/collector.go` | 45-65 | Same unregistered counter pattern | BLOCKER | Same as above |
| `pkg/probes/thermal/collector.go` | 45-65 | Same unregistered counter pattern | BLOCKER | Same as above |
| `pkg/gpumon/monitor.go` | 552, 590 | `collectNVIDIADeviceStats()` + `collectNVIDIAProcessMetrics()` hardcode `driversReg.Get("nvidia")` | WARNING | A new hardware driver registered via Register() would be initialized and health-tracked but would NOT have its device stats collected by the monitor loop. The SC-3/PLUG-06 "zero changes to existing files" claim is only partially true. |
| `options/options.go` | 445-545 | `probes.network.enabled` CLI override not saved/restored in LoadConfigWithOverrides (unlike scheduler/memory/thermal) | WARNING | If a `probes-network-enabled` CLI flag exists, its value is silently overwritten on config-file load. The banner at `banner.go:100` emits `probes.network.enabled`, implying this is user-facing. |
| `pkg/drivers/nvidia/cuda_uprobe.go` | 662-670 | Busy-loop on persistent non-ErrClosed error (no backoff, no logging) | WARNING | Can cause 100% CPU spin if ringbuf hits a sustained non-transient error. Sibling probe readers (memory/scheduler/thermal) handle this correctly with backoff. |

### Human Verification Required

#### 1. CR-02: Goroutine Leak in Probe readEvents Under DetachProbes-Without-Ctx-Cancel Path

**Test:** On a Linux host with CAP_BPF, enable the scheduler probe (opts.Probes.Scheduler.Enabled=true), start the agent, then call DetachProbes() directly (or simulate via Registry.DetachAll()) WITHOUT cancelling the parent context. Observe whether Start() returns within the Phase 6 PROD-01 10s shutdown bound.

**Expected:** Start() should return within 10s. With the current code it will hang indefinitely because: (a) DetachProbes closes the ringbuf, (b) rb.Read() returns ErrClosed, (c) ctx.Err() == nil so the code does `return nil`, (d) defer wg.Wait() runs, (e) the ctx-watcher goroutine is still blocked on `<-ctx.Done()`, (f) wg.Done() never fires.

**Fix per CR-02 in 07-REVIEW.md:** Add a `watcherDone chan struct{}` and `close(watcherDone)` as a defer before `wg.Wait()`, with the watcher using a select on both `ctx.Done()` and `watcherDone`. Applies to all 3 probe packages (scheduler/memory/thermal).

**Why human:** pkg/probes/{scheduler,memory,thermal}/*_linux.go are //go:build linux stubs on Darwin. Code structure confirms the deadlock is present but only reachable under Linux + CAP_BPF runtime.

#### 2. SC-3/PLUG-06: Smoke Test for "Zero Changes to pkg/* When Adding New Hardware Driver"

**Test:** On a Linux or Darwin host: (a) create pkg/drivers/_smoke/smoke.go implementing DeviceDriver returning 0 devices, (b) add ONE line to main.go: `driversReg.Register("smoke", smoke.New())`, (c) verify go build ./... succeeds, (d) run the agent and check that the smoke driver is initialized + health-tracked in agent_plugin_health AND that its (empty) device stats are collected.

**Expected:** Build should succeed (registry mechanism works). However, the smoke driver's stats will NOT be collected because `collectNVIDIADeviceStats()` in monitor.go hardcodes `driversReg.Get("nvidia")`. Verify: (d) should show agent_plugin_health{name="smoke",kind="driver",state="healthy"}=1 but NO smoke-driver device metrics in /metrics output.

**Why human:** Architectural claim in SC-3/PLUG-06 needs runtime validation to determine whether "zero changes to existing files" means only the registration path or also the full data pipeline.

#### 3. Probe Prometheus Metrics at :9090/metrics After Gap Fix

**Test:** After fixing the missing prometheus.Register() call (gap 1), enable scheduler probe (opts.Probes.Scheduler.Enabled=true), run the agent on Linux with CAP_BPF, and scrape :9090/metrics. Verify loxilb_agent_scheduler_events_total, loxilb_agent_scheduler_events_dropped_total, and loxilb_agent_scheduler_parse_errors_total appear.

**Expected:** All 3 scheduler counters (and their memory/thermal equivalents) appear in /metrics output with Help text matching the definitions in collector.go.

**Why human:** Cannot test actual Prometheus metric output on Darwin; probes are stubs. Requires Linux host with CAP_BPF and a running scheduler context-switch load.

### Gaps Summary

**Two blockers prevent SC-5 from being achieved:**

1. **Probe Prometheus metrics not registered (BLOCKER for SC-5):** The three probe packages (scheduler/memory/thermal) each define 3 bounded-cardinality Prometheus counters via `prometheus.NewCounter()` and expose them via `Collectors()`. However, NO code in the orchestrator (`pkg/gpumon/monitor.go`) calls `Collectors()` on any registered probe, and `prometheus.Register()` is never called for these collectors. The probe metrics will not appear at `:9090/metrics`. The fix is straightforward: after `probesReg.LoadAndAttachAll()` in `monitor.go`, iterate all probes, call `p.Collectors()`, and register each returned collector with `prometheus.Register()`.

2. **VLLMHelloMonitor.Stop() signature mismatch (BLOCKER for STUB-01 invariant):** The Linux implementation declares `Stop() error` but the non-Linux stub declares `Stop()` with no return value. This violates the Phase 4 STUB-01 paired-file invariant (identical exported signatures). The Darwin build currently passes because the only caller is also linux-only, but the type contract is inconsistent and cross-platform code handling VLLMHelloMonitor would see different method sets.

**Three warnings that need Linux human verification:**

3. **CR-02 goroutine leak in probe readEvents:** All three probe packages share the same deadlock pattern when DetachProbes() closes the ringbuf without ctx cancellation. The ctx-watcher goroutine is leaked and `defer wg.Wait()` deadlocks Start(). On Linux this violates the Phase 6 PROD-01 10s shutdown bound.

4. **SC-3/PLUG-06 monitor loop is NVIDIA-specific:** `collectNVIDIADeviceStats()` and `collectNVIDIAProcessMetrics()` hardcode `driversReg.Get("nvidia")`. A new AMD/Intel driver added via `Register()` alone would be initialized and health-tracked but would NOT contribute device stats to Prometheus or gRPC responses without additional monitor.go changes.

5. **WR-02 probes.network.enabled CLI override:** The `probes-network-enabled` flag is shown in the startup banner as user-visible but its value is not saved/restored in `LoadConfigWithOverrides` (unlike scheduler/memory/thermal). CLI value is silently overwritten on config-file load.

---

_Verified: 2026-05-15T00:00:00Z_
_Verifier: Claude (gsd-verifier)_
