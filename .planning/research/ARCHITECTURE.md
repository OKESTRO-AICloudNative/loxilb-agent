# Architecture Patterns

**Domain:** Go + eBPF GPU Monitoring Agent (Production Cleanup)
**Researched:** 2026-03-29
**Overall Confidence:** HIGH (based on codebase analysis + verified ecosystem patterns)

## Current State Assessment

The agent has a solid 4-layer architecture (kernel eBPF, Go data plane, service integration, orchestration) but suffers from three structural problems:

1. **bpftime contamination**: Dead shared-memory code (`shared_memory_subscriber.go`, `bpftime_reader.go`, `bpftime_file_reader.go`) is interleaved with live CGO bridge code, making it unclear what is production path vs experiment.
2. **Flat package structure in `pkg/gpumon/`**: 20+ files in a single package mixing eBPF bridge, NVML, types, stubs, vLLM wrappers, Prometheus, gRPC, and mock implementations. No internal boundary enforcement.
3. **Inconsistent stub pattern**: Some stubs return errors (`NewEBPFMonitorReal`), some return mock data (`CalculateHealthScore` returns 0.8), some types are duplicated between stub and real files (`DeviceStats` in stub, `NVMLConfig` in stub vs real code).

## Recommended Architecture

After cleanup, the agent should follow a **pipeline architecture** with clear component boundaries, inspired by production eBPF agents like netobserv-ebpf-agent and the cilium/ebpf ecosystem patterns.

```
cmd/agent/
  main.go                    # Entry point, lifecycle management

internal/
  ebpf/                      # eBPF data plane (kernel interaction)
    loader.go                # Program loading, map access
    loader_linux.go          # CGO bridge (real implementation)
    loader_stub.go           # No-op for non-Linux dev
    ringbuf.go               # Ring buffer reader goroutine
    types.go                 # Shared kernel-userspace structs
    gen.go                   # //go:generate bpf2go directive

  nvml/                      # NVIDIA device metrics
    driver.go                # Interface definition
    driver_linux.go          # Real NVML via CGO
    driver_stub.go           # No-op stub
    health.go                # Health score calculation

  vllm/                      # vLLM framework monitor
    monitor.go               # Uprobe-based marker monitor
    events.go                # Event types and parsing
    phase.go                 # Prefill/decode phase detection
    metrics.go               # vLLM-specific Prometheus metrics

  correlator/                # Cross-layer correlation
    correlator.go            # Main correlation engine
    request_state.go         # Per-request state machine
    types.go                 # CUDACrossLayerEvent, etc.

  network/                   # Common probe network monitor
    monitor.go               # Existing commonmon functionality
    collectors.go            # Prometheus collectors
    tracker.go               # Connection tracking

  export/                    # External API surface
    prometheus.go            # Metrics registry + HTTP handler
    grpc.go                  # loxilb gRPC service
    mcp.go                   # MCP server (optional)

  config/                    # Configuration
    config.go                # Unified config struct
    validate.go              # Validation logic

pkg/                         # Only truly reusable types
  types/                     # Shared types (GPUMetrics, HealthScore, etc.)
    gpu.go
    process.go
    health.go
```

### Component Boundaries

| Component | Responsibility | Communicates With | Direction |
|-----------|---------------|-------------------|-----------|
| `internal/ebpf` | Load eBPF programs, read ring buffers, expose per-process stats | `correlator` via Go channels | Push (ring buffer events) |
| `internal/nvml` | Poll NVIDIA GPU device metrics, compute health scores | `export/prometheus` via method calls | Pull (polling) |
| `internal/vllm` | Attach uprobes to vLLM markers, parse framework events | `correlator` via Go channels | Push (uprobe events) |
| `internal/correlator` | Receive events from 3 sources, correlate by RequestID/PID | `export/prometheus` via metric updates | Internal aggregation |
| `internal/network` | eBPF-based network event capture (TCP, socket ops) | `correlator` via Go channels | Push (network events) |
| `internal/export` | Expose Prometheus metrics, gRPC API, MCP tools | External systems | Pull (scrape/query) |
| `internal/config` | Parse CLI flags + YAML config, validate | All components at init | One-time at startup |
| `pkg/types` | Shared data structures (GPUMetrics, HealthScore) | Used by all `internal/` packages | Import |

### Data Flow

```
Kernel Space                          User Space
-----------                           ----------

eBPF kprobes/uprobes                  internal/ebpf/
  cuda_runtime_trace.bpf.c  ------>     ringbuf.go (reader goroutine)
  vllm_marker_uprobe.bpf.c  ------>       |
  network_kprobe.bpf.c      ------>       | Go channels (typed, buffered)
                                          |
                                          v
                                    internal/correlator/
NVML C API                            correlator.go
  nvmlDeviceGetTemperature   ------>     - receives from 3 channels
  nvmlDeviceGetMemoryInfo    ------>     - correlates by RequestID + PID
  nvmlDeviceGetUtilization   ------>     - TTL-based cleanup
                                          |
                                          v
                                    internal/export/
                                      prometheus.go --> :9090/metrics
                                      grpc.go      --> :50051 (loxilb)
                                      mcp.go       --> :8888 (optional)
```

**Key data flow rules:**
- Events always flow kernel -> ebpf reader -> channel -> correlator -> export
- NVML metrics flow via polling (not channels) since they are device-level, not event-driven
- The correlator is the only component that writes to cross-layer metrics
- Export layer is read-only (pulls from correlator state and NVML cache)

## Patterns to Follow

### Pattern 1: Interface at Package Boundary, Implementation via Build Tags

**What:** Define interfaces in platform-neutral files. Implement in `_linux.go` and `_stub.go` files using build tags. The constructor function name is the same in both files; the build tag selects which one compiles.

**Why:** The current codebase has `NewEBPFMonitorReal` in both linux and stub files, but mock implementations are also in `types.go`. This creates confusion about what gets used when. One clear pattern eliminates ambiguity.

**When:** Every platform-dependent component (eBPF, NVML, CUDA).

**Example:**
```go
// internal/ebpf/loader.go (no build tags - always compiled)
type Loader interface {
    Start(ctx context.Context) error
    Stop() error
    ProcessStatsChan() <-chan ProcessEvent
}

// internal/ebpf/loader_linux.go
//go:build linux

func NewLoader(cfg Config) (Loader, error) {
    // Real CGO-based implementation
    return &linuxLoader{cfg: cfg}, nil
}

// internal/ebpf/loader_stub.go
//go:build !linux

func NewLoader(cfg Config) (Loader, error) {
    return &stubLoader{}, nil
}
```

**Confidence:** HIGH -- this is the standard Go pattern for cross-platform builds, used by cilium/ebpf itself.

### Pattern 2: Typed Channels for Inter-Component Communication

**What:** Each event producer (eBPF, vLLM, network) owns a typed, buffered channel. The correlator reads from all three using a `select` statement. Channel buffer size is configurable.

**Why:** The current codebase uses unbuffered channels which create tight coupling and backpressure issues. Buffered channels with drop-on-full semantics match the eBPF ring buffer model and prevent one slow consumer from blocking producers.

**When:** All event flow between components.

**Example:**
```go
// internal/correlator/correlator.go
type Correlator struct {
    cudaCh    <-chan CUDAEvent
    vllmCh    <-chan VLLMEvent
    networkCh <-chan NetworkEvent
    metrics   *prometheus.Registry
}

func (c *Correlator) Run(ctx context.Context) error {
    for {
        select {
        case <-ctx.Done():
            return ctx.Err()
        case ev := <-c.cudaCh:
            c.handleCUDA(ev)
        case ev := <-c.vllmCh:
            c.handleVLLM(ev)
        case ev := <-c.networkCh:
            c.handleNetwork(ev)
        }
    }
}
```

**Confidence:** HIGH -- netobserv-ebpf-agent uses this exact pattern (ETL pipeline with channels between stages).

### Pattern 3: Embed bpf2go Output, Not CGO Static Libraries

**What:** Use `cilium/ebpf` with `bpf2go` to generate Go bindings from compiled eBPF `.c` files. The generated `.go` files embed the compiled `.o` bytecode. No CGO needed for eBPF program loading.

**Why:** The current Makefile has a 100+ line CGO linking section for bpftime that is being removed. After bpftime removal, the remaining CGO dependency should be minimized. For pure eBPF (kprobes, uprobes, ring buffers), `cilium/ebpf` provides a pure-Go path. CGO is still needed for NVML only.

**Caveat:** The project currently uses a CGO-based approach inherited from loxilb (`gpu-ebpf/kernel/libgpudp.a`). A full migration to pure-Go ebpf-go would be a significant scope change. The recommendation is:
- **Phase 1**: Keep CGO bridge for existing programs, remove bpftime linking
- **Phase 2 (future)**: Migrate eBPF loading to cilium/ebpf pure-Go where possible

**Confidence:** MEDIUM -- the migration path is clear but scope must be controlled. Keeping CGO for now (as PROJECT.md states) is the right call for this cleanup milestone.

### Pattern 4: Single Package for Shared Types

**What:** Move all shared data structures (`GPUMetrics`, `ProcessMetrics`, `HealthScore`, `CUDAProcessStats`) to a single `pkg/types/` package. Internal packages import from there; no circular dependencies.

**Why:** Currently `types.go` in `pkg/gpumon/` defines everything, including mock implementations. The 20+ file flat package makes it impossible to enforce boundaries. Extracting types to a leaf package enables proper dependency direction.

**When:** First step of any refactoring -- types must be stable before moving implementations.

**Confidence:** HIGH -- standard Go practice, reduces coupling.

## Anti-Patterns to Avoid

### Anti-Pattern 1: Mock Implementations in Production Type Files

**What:** `types.go` currently contains `mockEBPFMonitor`, `mockNVMLMonitor`, `mockPrometheusExporter`, and `mockGRPCServer` alongside real interfaces and types.

**Why bad:** These mocks compile into the production binary. They create confusion about what is real vs test code. They make it hard to understand the actual dependency graph.

**Instead:** Use build-tag stubs for platform-dependent code (`_stub.go`). Use test-only mocks in `_test.go` files. For integration test fakes, put them in a `testutil` package.

### Anti-Pattern 2: Shared Memory / File-Based IPC for eBPF Events

**What:** `shared_memory_subscriber.go` and `bpftime_file_reader.go` implement shared-memory pub/sub and file-based event reading as alternative paths to ring buffers.

**Why bad:** These are bpftime artifacts. Ring buffers are the standard, kernel-supported mechanism for eBPF-to-userspace communication. Maintaining two event transport mechanisms doubles the testing surface and creates subtle consistency bugs.

**Instead:** Remove entirely. Use ring buffers as the sole kernel-to-userspace transport. If file-based testing is needed, use recorded ring buffer dumps.

### Anti-Pattern 3: God Monitor Struct

**What:** `GPUMonitor` in `monitor.go` holds references to eBPF, NVML, Prometheus, gRPC, vLLM hello, vLLM marker, vLLM phase, vLLM metrics, vLLM hello metrics, and common probe monitors. It is the single point of coupling.

**Why bad:** Every new feature adds another field. Testing requires mocking everything. Startup/shutdown order is implicit.

**Instead:** Use a lightweight orchestrator in `cmd/agent/main.go` that creates each component independently and wires them via channels. Each component owns its own lifecycle (`Start`/`Stop`). The orchestrator manages startup order and graceful shutdown via `errgroup.Group`.

### Anti-Pattern 4: Config Types Scattered Across Stubs

**What:** `NVMLConfig` is defined in `nvml_stub.go`, `EBPFMonitorConfig` is in `types.go`, `SimpleHealthScoreConfig` is in `nvml_stub.go`. Configuration types live in platform-specific files.

**Why bad:** Config structures should be platform-neutral (they describe *what* to configure, not *how*). Putting them in stub files means they are not visible to other packages on Linux builds.

**Instead:** All config types go in `internal/config/config.go` (platform-neutral). Both Linux and stub implementations import from there.

## Refactoring Order (Build Dependencies)

The cleanup tasks have a strict dependency order based on what can be safely removed/moved without breaking the build at each step.

### Phase 1: Remove Dead Code (No Structural Change)
**Dependency:** None. Safe to do first.
- Delete `shared_memory_subscriber.go`
- Delete `bpftime_file_reader.go`
- Remove bpftime-related fields from `EBPFMonitorConfig` (`EnableGPUDeviceReader`, `BpftimeShmPath`)
- Strip bpftime sections from `Makefile` (lines 1-109 of current Makefile are almost entirely bpftime linking)
- Remove `ENABLE_GPU_DEVICE` conditional logic

**Build impact:** Makefile becomes dramatically simpler. No functional change.

### Phase 2: Extract Shared Types
**Dependency:** Phase 1 (cleaner to extract from already-cleaned code).
- Create `pkg/types/` with `GPUMetrics`, `ProcessMetrics`, `HealthScore`, `CUDAProcessStats`, `GPUKernelMetric`
- Move all config types to `internal/config/` (or keep in `options/` if that package is staying)
- Remove mock implementations from `types.go`
- Update all imports

**Build impact:** Import paths change. All packages must compile cleanly.

### Phase 3: Split `pkg/gpumon/` into Internal Packages
**Dependency:** Phase 2 (types must be in a shared package first to avoid circular imports).
- Move `gpuebpf_linux.go` + `gpuebpf_stub.go` -> `internal/ebpf/`
- Move `nvml_linux.go` + `nvml_stub.go` -> `internal/nvml/`
- Move `prometheus.go` -> `internal/export/`
- Move `grpc.go` -> `internal/export/`
- Move vLLM-related files -> `internal/vllm/`
- Move `monitor.go` orchestration into `cmd/agent/main.go`

**Build impact:** Major restructure. This is the big bang phase. Do it in one commit.

### Phase 4: Clean Correlation Engine
**Dependency:** Phase 3 (correlator needs to import from the new internal packages).
- Simplify `CrossLayerCorrelator` to receive from typed channels only
- Remove `EventCorrelator` if redundant with `CrossLayerCorrelator` (currently both exist)
- Ensure TTL cleanup is deterministic (not timer-based race condition)
- Add proper metrics for correlation hits/misses

**Build impact:** Functional change to event processing. Requires integration testing.

### Phase 5: Consistent Stub Pattern
**Dependency:** Phase 3 (stubs are in their new locations).
- Audit every `_stub.go`: must return errors (not mock data), implement same interface, define no types
- Ensure `go build ./...` passes on macOS (the development platform)
- Add CI check for `GOOS=darwin go build ./...`

**Build impact:** Development experience improvement. No production functional change.

### Phase 6: Build System Simplification
**Dependency:** Phase 1 (bpftime removal), Phase 3 (new package layout).
- Simplify Makefile to: `make ebpf` (compile eBPF C), `make generate` (bpf2go), `make build` (go build)
- Remove all ENABLE_GPU_DEVICE conditionals
- Remove LLVM detection logic (only needed for bpftime)
- Document the build chain: eBPF C -> clang -> .bpf.o -> bpf2go -> Go bindings -> go build

**Build impact:** Developer onboarding improvement.

## Scalability Considerations

| Concern | Current (1 GPU node) | At 10 GPU nodes | At 100 GPU nodes |
|---------|----------------------|------------------|-------------------|
| Ring buffer sizing | 16MB default, adequate | Same per-node | Same per-node (agent is per-node) |
| Correlation state | In-memory hash map with TTL | Same (per-node) | Same (per-node, no cross-node correlation) |
| Prometheus cardinality | ~50 metrics per GPU | ~500 total | ~5000 total; need label discipline |
| gRPC connections | 1 connection to loxilb | 10 connections | 100 connections; loxilb must handle |
| Build time | eBPF compile + Go build ~2min | N/A (built once, deployed as DaemonSet) | Same |

The agent is deployed per-node as a DaemonSet, so scalability is primarily about per-node resource efficiency (already good at <5% CPU, ~150MB RAM) and Prometheus cardinality management.

## Sources

- [netobserv-ebpf-agent architecture](https://github.com/netobserv/netobserv-ebpf-agent/blob/main/docs/architecture.md) -- ETL pipeline pattern, ring buffer + hashmap polling (HIGH confidence)
- [cilium/ebpf (ebpf-go)](https://github.com/cilium/ebpf) -- Pure-Go eBPF library, bpf2go code generation (HIGH confidence)
- [ebpf-go documentation](https://ebpf-go.dev/) -- Project structure, generated code organization (HIGH confidence)
- [cilium/ebpf discussion #1748](https://github.com/cilium/ebpf/discussions/1748) -- Generated code import patterns (MEDIUM confidence)
- [libbpfgo](https://github.com/aquasecurity/libbpfgo) -- CGO-based alternative, static linking pattern (MEDIUM confidence)
- [Falco kernel events architecture](https://falco.org/docs/concepts/event-sources/kernel/architecture/) -- Kernel-userspace separation, ring buffer pattern (HIGH confidence)
- [Go project structure clean architecture](https://dasroot.net/posts/2026/01/go-project-structure-clean-architecture/) -- `internal/` vs `pkg/` patterns (MEDIUM confidence)
- [eBPF observability architecture](https://calmops.com/architecture/ebpf-observability-architecture-next-generation-monitoring/) -- General eBPF observability patterns (LOW confidence)
- Codebase analysis: `pkg/gpumon/`, `pkg/aimon/`, `Makefile`, `gpu-ebpf/` -- Direct inspection (HIGH confidence)
