[PRD]
# PRD: Triton Inference Server eBPF Marker Instrumentation

## System Architecture (Shared Context)

The loxilb-ebpf-agent is a two-layer observability system for AI inference workloads.

**Layer 1 — eBPF Kernel Space** (`gpu-ebpf/`): kprobe/uprobe BPF programs write events
to ring buffers and per-CPU maps. Compiled with Clang into BPF object files, loaded via
libbpf, and accessed from Go through `github.com/cilium/ebpf`.

**Layer 2 — Go Control Plane** (`pkg/`): collects and correlates events from three
independent sources:

```
┌──────────────────────────────────────────────────────────────────────┐
│  pkg/aimon/vllm/VLLMMarkerMonitor   (vLLM uprobe ring buffer)        │
│  pkg/aimon/triton/ [NEW]            (Triton uprobe ring buffer)      │
│  pkg/gpumon/                         (CUDA uprobe ring buffer)       │
│  pkg/commonmon/                      (TCP kprobe ring buffer)        │
└──────────────────────────────────────────────────────────────────────┘
         │ Per-framework FrameworkMonitor interface
         ▼
┌──────────────────────────────────────────────────────────────────────┐
│  pkg/aimon/common/EventCorrelator   (per-request lifecycle)          │
│  pkg/aimon/common/CrossLayerCorrelator  (CUDA + TCP attribution)     │
│  pkg/aimon/common/MetricsRegistry       (Prometheus metric defs)     │
└──────────────────────────────────────────────────────────────────────┘
         │ Prometheus :9090/metrics
         ▼
    loxilb load balancer (GPU-aware routing)
```

The key existing files this PRD extends are:
- `ai-framework-markers/vllm/` — reference implementation for the marker library pattern
- `ai-framework-markers/common/marker_common.h` — `AI_FRAMEWORK_TRITON = 4` already defined
- `gpu-ebpf/headers/ai_framework_common.bpf.h` — shared BPF ↔ Go struct layout (needs Triton structs)
- `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` — reference BPF implementation (831 lines)
- `pkg/aimon/vllm/vllm_marker_monitor.go` — reference Go monitor (928 lines)
- `pkg/aimon/common/monitor_interface.go` — `FrameworkTriton FrameworkType = 4` already defined

---

## Gap Analysis: Plan vs Actual Codebase

The `docs/TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md` design document
is architecturally sound, but the following gaps exist between the document and the
actual codebase state that this PRD must address:

| Gap | Document State | Codebase Reality | Action Required |
|-----|---------------|-----------------|-----------------|
| `ai-framework-markers/triton/` | Proposed | Does not exist | Create entire directory |
| `ai-framework-markers/Makefile` | Mentions triton | `triton` commented out as a stub | Uncomment and wire |
| Triton-specific BPF event structs | Implied | Missing from `ai_framework_common.bpf.h` | Add `triton_request_data`, `triton_infer_data` structs |
| `gpu-ebpf/programs/triton_marker_uprobe.bpf.c` | Proposed | Does not exist | Create file |
| BPF string argument for `model_name` | Not addressed | vLLM uses only integer args; strings require `bpf_probe_read_user_str()` | Explicit story for model name capture |
| `pkg/aimon/triton/` | Proposed as 3 files | Does not exist | Create single-file pattern matching vLLM |
| `options/options.go` | Not mentioned | Has `EnableVLLMMonitoring bool`; no Triton equivalent | Add `EnableTritonMonitoring` + `TritonMarkerLibPath` |
| `main.go` CLI flags | Not mentioned | Has `--enable-vllm-monitoring`; no Triton flag | Add `--enable-triton-monitoring` |
| `EventCh()` interface method | Not mentioned | `VLLMMarkerMonitor` gained `EventCh()` for CrossLayerCorrelator (US-303) | `TritonMarkerMonitor` must also implement it |
| `scripts/patch_triton.sh` | Proposed | Does not exist | Create script |
| `3rdparty/triton/` submodule | Referenced as patching target | Not present in workspace | Add git submodule registration |

**Already aligned** — the following are correctly in place:
- `AI_FRAMEWORK_TRITON = 4` in `marker_common.h` and `ai_framework_common.bpf.h` ✅
- `FrameworkTriton FrameworkType = 4` in `pkg/aimon/common/monitor_interface.go` ✅
- `FrameworkMonitor` interface to implement (Start, Stop, Initialize, etc.) ✅
- Ring buffer, per-CPU scratch map, and `bpf_ringbuf_output` patterns established ✅
- `init_event_header` / `noinline, used, __asm__ volatile` marker patterns established ✅
- `cilium/ebpf` for BPF object loading, `ringbuf.Reader` for event consumption ✅

---

## Phase Goals

This PRD covers four implementation phases:

1. **Phase 1 — Shared Data Layer**: Extend `ai_framework_common.bpf.h` with
   Triton-specific event structs needed by both the BPF program and Go parser.
2. **Phase 2 — C++ Marker Library**: Create `ai-framework-markers/triton/` with
   the weak-symbol shim, marker implementation, and Triton source patch.
3. **Phase 3 — Kernel Space**: Create `gpu-ebpf/programs/triton_marker_uprobe.bpf.c`
   with string-argument handling for `model_name`.
4. **Phase 4 — Go Control Plane**: Create `pkg/aimon/triton/` monitor, wire into
   `options/options.go`, `main.go`, and the `CrossLayerCorrelator`.

---

## Quality Gates

These commands must pass for every user story before it is considered complete:

```bash
make build          # Go + eBPF + CGO compile, no new warnings or errors
go test ./...       # All unit tests green (including new tests added by the story)
```

For stories that add a new BPF program:
```bash
cd gpu-ebpf && make
# Verify the new .bpf.o is produced, no verifier errors on load
```

For stories that add Prometheus metrics:
```bash
curl -s http://localhost:9090/metrics | grep loxilb_triton_
```

For stories that modify `ai_framework_common.bpf.h`:
```bash
cd gpu-ebpf && make check-sizes
# Confirms C struct sizes match Go struct sizes (US-T01 adds the check-sizes target)
```

---

## User Stories

---

### US-T01: Triton Event Structs in Shared BPF Header

**Description:** As a developer, I want Triton-specific event data structures defined
in `gpu-ebpf/headers/ai_framework_common.bpf.h` so that the BPF program and the Go
parser share a single verified source of truth for Triton event wire format.

**Context:** `ai_framework_common.bpf.h` currently defines only vLLM-specific structs
(`vllm_request_data`, `vllm_prefill_data`, etc.) and the common `ai_event_header`.
The Triton marker functions have different signatures from vLLM — notably, they carry
`model_name` (a string, stored as a 64-byte fixed char array in the event), `model_version`
(int64), and `protocol` (uint8: 0=HTTP, 1=gRPC). The BPF program cannot write a raw
string pointer into the ring buffer; it must copy bytes via `bpf_probe_read_user_str`.

**Acceptance Criteria:**
- [ ] Add the following structs to `gpu-ebpf/headers/ai_framework_common.bpf.h` in a
  clearly delimited `/* Triton-specific event data structures */` section after the
  existing vLLM structs:
  ```c
  /* Triton request arrive: HTTP/gRPC entry point */
  struct triton_request_arrive_data {
      __u64 request_id;       /* std::hash of request_id string */
      __s64 model_version;    /* -1 = latest */
      __u8  protocol;         /* 0 = HTTP, 1 = gRPC */
      __u8  reserved[3];
      char  model_name[64];   /* Null-terminated, copied via bpf_probe_read_user_str */
  } __attribute__((packed));

  /* Triton infer submit: after TRITONSERVER_ServerInferAsync() */
  struct triton_infer_submit_data {
      __u64 request_id;
      __u32 batch_size;
      __u32 input_count;
      char  model_name[64];
  } __attribute__((packed));

  /* Triton request complete: InferResponseComplete() callback */
  struct triton_request_complete_data {
      __u64 request_id;
      __u64 compute_start_ns;
      __u64 compute_end_ns;
      __u32 status;           /* 0 = success, non-zero = error code */
      __u8  reserved[4];
      char  model_name[64];
  } __attribute__((packed));

  /* Triton memory alloc/free: tensor buffer management */
  struct triton_memory_data {
      __u64 request_id;
      __u64 bytes;
      char  model_name[64];
  } __attribute__((packed));
  ```
- [ ] Add dedicated event type constants to the same header:
  ```c
  /* Triton-specific event types (80-89) */
  #define AI_EVENT_TRITON_REQUEST_ARRIVE   80
  #define AI_EVENT_TRITON_INFER_SUBMIT     81
  #define AI_EVENT_TRITON_REQUEST_COMPLETE 82
  #define AI_EVENT_TRITON_MEMORY_ALLOC     83
  #define AI_EVENT_TRITON_MEMORY_FREE      84
  ```
- [ ] Extend the `ai_framework_event` union in the same header with a `triton` variant:
  ```c
  union {
      /* ... existing vLLM fields ... */
      struct triton_request_arrive_data   triton_arrive;
      struct triton_infer_submit_data     triton_submit;
      struct triton_request_complete_data triton_complete;
      struct triton_memory_data           triton_memory;
  };
  ```
- [ ] Create `gpu-ebpf/utils/check_sizes.c` (if not already present from the vLLM PRD)
  that also prints `sizeof(struct triton_request_arrive_data)`,
  `sizeof(struct triton_request_complete_data)`, and the offset of `model_name`
  inside each struct
- [ ] Verify `make check-sizes` output shows Triton struct sizes ≥ 80 bytes (header 24
  + triton_request_arrive_data 80 bytes)
- [ ] Add `pkg/aimon/triton/event_types.go` with Go mirror constants:
  ```go
  const (
      AIEventTritonRequestArrive   = 80
      AIEventTritonInferSubmit     = 81
      AIEventTritonRequestComplete = 82
      AIEventTritonMemoryAlloc     = 83
      AIEventTritonMemoryFree      = 84
  )
  ```
- [ ] Add `pkg/aimon/triton/event_types_test.go` with `TestTritonEventTypeValues`
  that asserts each constant equals its expected integer (prevents drift from BPF header)
- [ ] `make build` and `go test ./pkg/aimon/triton/ -run TestTritonEventType -v` pass

---

### US-T02: Triton C++ Marker Library (`libtriton_markers.so`)

**Description:** As the instrumentation infrastructure, I want a C++ marker library
in `ai-framework-markers/triton/` that follows the `noinline, used, __asm__ volatile`
pattern from `ai-framework-markers/vllm/vllm_markers.c` so that eBPF uprobes have
stable, non-inlinable probe points on `libtriton_markers.so`.

**Context:** vLLM uses Python ctypes to load `libvllm_markers.so` at runtime; Triton
is a compiled C++ binary. The marker library is a standalone `.so` that Triton dlopen's
at startup via a weak-symbol shim. When `libtriton_markers.so` is absent, the shim
makes all calls no-ops — Triton runs unmodified. When the library is present and
dlopen succeeds, weak symbols resolve and eBPF uprobes can attach.

**Acceptance Criteria:**
- [ ] Create `ai-framework-markers/triton/triton_markers.h` with `extern "C"` linkage
  block exposing exactly these four marker functions:
  ```c
  void triton_mark_request_arrive(uint64_t request_id, const char* model_name,
                                   int64_t model_version, uint8_t protocol);
  void triton_mark_infer_submit(uint64_t request_id, const char* model_name,
                                 uint32_t batch_size, uint32_t input_count);
  void triton_mark_request_complete(uint64_t request_id, const char* model_name,
                                     uint32_t status, uint64_t compute_start_ns,
                                     uint64_t compute_end_ns);
  void triton_mark_memory_alloc(uint64_t request_id, const char* model_name,
                                 uint64_t bytes);
  void triton_mark_memory_free(uint64_t request_id, const char* model_name,
                                uint64_t bytes);
  ```
- [ ] Create `ai-framework-markers/triton/triton_markers.cc` implementing each function
  using the macro pattern from `vllm_markers.c`:
  - Each function body is `(void)arg; ... __asm__ __volatile__("" ::: "memory");`
  - All functions carry `__attribute__((noinline, used))`
  - Provide `triton_markers_init()` that stores a thread-local `ai_framework_ctx_t`
    (reusing the struct from `ai-framework-markers/common/marker_common.h`)
  - Provide `triton_markers_version() -> const char*` returning `"1.0.0"`
- [ ] Create `ai-framework-markers/triton/triton_markers_shim.h` as a **header-only**
  file (no `.cc` counterpart) implementing the weak-symbol + dlopen pattern:
  ```cpp
  // triton_markers_shim.h — header-only, no linkage dependency
  #pragma once
  #include <dlfcn.h>
  #include <stdint.h>

  // Declare weak symbols for all marker functions
  extern "C" {
  __attribute__((weak)) void triton_mark_request_arrive(
      uint64_t, const char*, int64_t, uint8_t);
  __attribute__((weak)) void triton_mark_infer_submit(
      uint64_t, const char*, uint32_t, uint32_t);
  __attribute__((weak)) void triton_mark_request_complete(
      uint64_t, const char*, uint32_t, uint64_t, uint64_t);
  __attribute__((weak)) void triton_mark_memory_alloc(
      uint64_t, const char*, uint64_t);
  __attribute__((weak)) void triton_mark_memory_free(
      uint64_t, const char*, uint64_t);
  }

  // Call once from Triton server startup (e.g., main.cc or http_server.cc init)
  inline void triton_markers_try_load() {
      static bool loaded = false;
      if (loaded) return;
      loaded = true;
      dlopen("libtriton_markers.so", RTLD_LAZY | RTLD_GLOBAL);
      // Weak symbols resolve if library found; remain NULL otherwise
  }
  ```
- [ ] Create `ai-framework-markers/triton/Makefile` modeled on `ai-framework-markers/vllm/Makefile`:
  - `include ../common/Makefile.common`
  - Builds `libtriton_markers.so` from `triton_markers.cc`
  - `CXXFLAGS += -std=c++17 -fPIC`
  - `install` target copies `.so` to `$(DESTDIR)$(LIBDIR)` and header to
    `$(DESTDIR)$(INCLUDEDIR)/triton/`
  - `symbols` target: `nm -D libtriton_markers.so | grep triton_mark`
  - `check-symbols` target verifies all five `triton_mark_*` symbols are present
- [ ] Update `ai-framework-markers/Makefile` to include Triton:
  - Add `triton` to the `all` target (from the existing commented-out stub)
  - Add `triton: $(MAKE) -C triton` rule
  - Add `triton` to `clean` and `install` rules
- [ ] `make -C ai-framework-markers/ triton` succeeds and produces `libtriton_markers.so`
- [ ] `nm -D ai-framework-markers/triton/libtriton_markers.so | grep triton_mark`
  shows all five symbols as `T` (global text)
- [ ] `make -C ai-framework-markers/ check-symbols` (for triton sub-target) passes

---

### US-T03: Triton Source Patch and Patching Script

**Description:** As a Triton operator, I want a minimal unified diff patch and an
automated script so that I can apply eBPF instrumentation to the Triton source tree
in one command without modifying CMakeLists.txt or breaking the existing build.

**Context:** The weak-symbol shim in `triton_markers_shim.h` means no CMakeLists.txt
change is needed. Only `src/http_server.cc` (~5 lines) and `src/grpc/infer_handler.cc`
(~5 lines) are touched. The patch is idempotent (guards against double-apply).

**Acceptance Criteria:**
- [ ] Create `ai-framework-markers/triton/triton_patch.diff` as a `git diff`-format
  unified patch covering exactly:
  - `src/http_server.cc`: `#include "triton_markers_shim.h"` near top includes;
    call `triton_markers_try_load()` once in the HTTP server constructor (or global
    init path);
    in `HandleInfer()`: compute `req_hash = std::hash<std::string>{}(request_id)`
    and call `if (triton_mark_request_arrive) triton_mark_request_arrive(...)`;
    in the `TRITONSERVER_ServerInferAsync()` call site: call
    `if (triton_mark_infer_submit) triton_mark_infer_submit(...)`;
    in `InferResponseComplete()`: call
    `if (triton_mark_request_complete) triton_mark_request_complete(...)`
  - `src/grpc/infer_handler.cc`: identical instrumentation for the gRPC path
    (`Process()` and `InferResponseComplete()`)
  - Each call site is guarded by a null check on the function pointer: the weak
    symbol is NULL when `libtriton_markers.so` is not present
  - Total patch: ≤ 55 lines added across both files
- [ ] Create `scripts/patch_triton.sh`:
  ```bash
  #!/bin/bash
  # Usage: ./scripts/patch_triton.sh [path/to/triton-src]
  TRITON_SRC="${1:-3rdparty/triton}"
  MARKER_DIR="ai-framework-markers/triton"

  [ -d "$TRITON_SRC" ] || { echo "Error: triton source not at $TRITON_SRC"; exit 1; }
  [ -f "$MARKER_DIR/triton_patch.diff" ] || { echo "Error: patch not found"; exit 1; }

  # Idempotency check
  if grep -q "triton_markers_shim.h" "$TRITON_SRC/src/http_server.cc" 2>/dev/null; then
      echo "Patch already applied — skipping"
      exit 0
  fi

  cd "$TRITON_SRC"
  patch -p1 --dry-run < "../../$MARKER_DIR/triton_patch.diff" || exit 1
  patch -p1 < "../../$MARKER_DIR/triton_patch.diff"
  cp "../../$MARKER_DIR/triton_markers_shim.h" src/
  echo "Patch applied. Rebuild Triton to activate markers."
  ```
- [ ] `scripts/patch_triton.sh` is executable (`chmod +x`)
- [ ] Running the script twice on a clean Triton source prints "Patch already applied"
  on the second invocation (idempotency)
- [ ] `./scripts/patch_triton.sh 3rdparty/triton` succeeds on the reference Triton
  checkout used by the team (version v2.65.0+)
- [ ] A `README.md` in `ai-framework-markers/triton/` documents the three-step operator
  workflow: (1) patch Triton source, (2) rebuild Triton, (3) install `libtriton_markers.so`

---

### US-T04: Triton eBPF Uprobe Program

**Description:** As the eBPF kernel layer, I want `gpu-ebpf/programs/triton_marker_uprobe.bpf.c`
that attaches uprobes to the five `triton_mark_*` functions in `libtriton_markers.so`
and writes structured events to a 16MB ring buffer, following the exact patterns
established in `vllm_marker_uprobe.bpf.c`.

**Context:** The key difference from vLLM is that Triton marker functions pass
`model_name` as a `const char*` (pointer argument). BPF cannot dereference user-space
pointers directly; `bpf_probe_read_user_str(dest, max_len, src_ptr)` must be used.
`PT_REGS_PARM2(ctx)` gives the pointer value; the BPF program copies up to 64 bytes.

**Acceptance Criteria:**
- [ ] Create `gpu-ebpf/programs/triton_marker_uprobe.bpf.c` with:
  - License header: `SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)`
  - Includes: `vmlinux.h`, `bpf_helpers.h`, `bpf_tracing.h`, `bpf_core_read.h`,
    `../headers/ai_framework_common.bpf.h`
  - `triton_marker_events` ring buffer map: `BPF_MAP_TYPE_RINGBUF`, 16MB
    (same as `vllm_marker_events` in `vllm_marker_uprobe.bpf.c`)
  - `triton_scratch_map` per-CPU array: `BPF_MAP_TYPE_PERCPU_ARRAY`, 1 entry,
    value type `struct ai_framework_event`
  - `triton_request_flight_map` hash map: tracks `request_id → start_ts` for
    compute duration calculation (key: `__u64`, value: `struct { __u64 start_ts; }`,
    max_entries 10240)
  - `init_triton_event_header()` static inline helper: same as `init_event_header()`
    but sets `hdr->framework_type = AI_FRAMEWORK_TRITON`
  - Five uprobe SEC handlers, named:
    `SEC("uprobe/triton_mark_request_arrive")` → `uprobe_triton_request_arrive`
    `SEC("uprobe/triton_mark_infer_submit")` → `uprobe_triton_infer_submit`
    `SEC("uprobe/triton_mark_request_complete")` → `uprobe_triton_request_complete`
    `SEC("uprobe/triton_mark_memory_alloc")` → `uprobe_triton_memory_alloc`
    `SEC("uprobe/triton_mark_memory_free")` → `uprobe_triton_memory_free`
- [ ] In each handler, `model_name` string is captured via:
  ```c
  __u64 model_name_ptr = PT_REGS_PARM2(ctx);  /* const char* */
  bpf_probe_read_user_str(event->triton_arrive.model_name,
                          sizeof(event->triton_arrive.model_name),
                          (const void *)model_name_ptr);
  ```
- [ ] In `uprobe_triton_request_arrive`: store `start_ts` in `triton_request_flight_map`
  keyed by `request_id` (PARM1) for duration tracking
- [ ] In `uprobe_triton_request_complete`: look up `triton_request_flight_map`,
  compute `duration_ns = bpf_ktime_get_ns() - start_ts`, clean up map entry
- [ ] Use `bpf_ringbuf_output(&triton_marker_events, event, sizeof(*event), 0)` for
  all five events (consistent with vLLM pattern — not `bpf_ringbuf_reserve/submit`)
- [ ] Add `triton_agent_stats` array map (key=0: submitted, key=1: dropped) with
  atomic increment on ringbuf failure, matching the US-402 BPF-drop-counter pattern
  from the vLLM PRD
- [ ] `cd gpu-ebpf && make` succeeds and `triton_marker_uprobe.bpf.o` is produced
- [ ] Add `triton_marker_uprobe.bpf.c` to the `programs/Makefile` compilation target
  (follow the existing pattern for `vllm_marker_uprobe.bpf.c`)
- [ ] BPF verifier passes on the target kernel (5.8+): confirm via
  `sudo bpftool prog load triton_marker_uprobe.bpf.o /sys/fs/bpf/triton_test`

---

### US-T05: `options.go` and `main.go` Triton Integration

**Description:** As the agent runtime, I want `--enable-triton-monitoring` and
`--triton-marker-lib` CLI flags so that Triton monitoring can be activated independently
from vLLM monitoring, following the exact flag and `Options` struct pattern established
for vLLM.

**Context:** `options/options.go` has `EnableVLLMMonitoring bool` and `main.go` has
`--enable-vllm-monitoring`. The same pattern must be repeated for Triton. The plan
document entirely omits this step — it is a required integration point for the agent.

**Acceptance Criteria:**
- [ ] Add to `options/options.go` `Options` struct, immediately after the vLLM block:
  ```go
  // Triton monitoring configuration
  EnableTritonMonitoring bool   `yaml:"enable_triton_monitoring"` // Enable Triton production monitoring
  TritonMarkerLibPath    string `yaml:"triton_marker_lib_path"`   // Path to libtriton_markers.so
  TritonBPFObjPath       string `yaml:"triton_bpf_obj_path"`      // Path to triton_marker_uprobe.bpf.o
  ```
- [ ] Add to `main.go` `rootCmd.PersistentFlags()` block, after the vLLM flags:
  ```go
  // Triton monitoring flags
  rootCmd.PersistentFlags().BoolVar(&opts.EnableTritonMonitoring, "enable-triton-monitoring", false, "Enable Triton Inference Server production monitoring")
  rootCmd.PersistentFlags().StringVar(&opts.TritonMarkerLibPath, "triton-marker-lib", "/usr/local/lib/libtriton_markers.so", "Path to libtriton_markers.so")
  rootCmd.PersistentFlags().StringVar(&opts.TritonBPFObjPath, "triton-bpf-obj", "/usr/local/lib/triton_marker_uprobe.bpf.o", "Path to triton_marker_uprobe.bpf.o")
  ```
- [ ] In `runAgent()` in `main.go`, add a conditional block after the vLLM monitor
  initialization block:
  ```go
  if opts.EnableTritonMonitoring {
      tritonMon := triton.NewTritonMarkerMonitor(triton.TritonMarkerMonitorConfig{
          MarkerLibPath: opts.TritonMarkerLibPath,
          BPFObjPath:    opts.TritonBPFObjPath,
          Instance:      opts.InstanceID,
      })
      if err := tritonMon.Initialize(ctx); err != nil {
          logrus.WithError(err).Warn("Triton monitor initialization failed — continuing without Triton monitoring")
      } else {
          go tritonMon.Start(ctx)
      }
  }
  ```
- [ ] `make build` passes with the new flags added
- [ ] `./gpu-agent --help` output includes `--enable-triton-monitoring` flag
- [ ] `go test ./options/ -v` passes (cover yaml round-trip of new fields)

---

### US-T06: TritonMarkerMonitor Go Implementation

**Description:** As the Go control plane, I want `pkg/aimon/triton/triton_marker_monitor.go`
implementing the `FrameworkMonitor` interface so that Triton inference request events
are read from the eBPF ring buffer, correlated per-request, and exposed via Prometheus
with `model_name` labels.

**Context:** Mirror the structure of `pkg/aimon/vllm/vllm_marker_monitor.go` (928 lines),
telescoped to Triton's 5-event vocabulary. Key differences: (1) event types are
`AI_EVENT_TRITON_*` (80–84) not vLLM types; (2) `model_name` is decoded as a 64-byte
null-terminated string from the event payload; (3) PID tracking still applies — the
Triton server process is a single multi-threaded C++ binary, not a multi-process Python
setup, so the per-PID uprobe link map is simpler.

**Acceptance Criteria:**
- [ ] Create `pkg/aimon/triton/triton_marker_monitor.go` with `//go:build linux`
- [ ] Define `TritonMarkerMonitorConfig` struct with fields:
  `MarkerLibPath string`, `BPFObjPath string`, `Instance string`,
  `RingBufSizeMB int` (default 16), `RequestTimeout time.Duration` (default 5min)
- [ ] Define `TritonMarkerMonitor` struct implementing `common.FrameworkMonitor`
  with fields:
  - `mu sync.RWMutex`
  - `markerLibPath string`, `bpfObjPath string`
  - `collection *ebpf.Collection`, `ringBuf *ringbuf.Reader`, `links []link.Link`
  - `correlator *common.EventCorrelator`
  - `metrics *TritonMetrics`
  - `selfMetrics *common.AgentSelfMetrics`
  - `outEventCh chan common.AIFrameworkEvent` (buffer 1000)
  - `initialized bool`, `running bool`
  - `stopCh chan struct{}`, `doneCh chan struct{}`
- [ ] Implement `Initialize(ctx context.Context) error`:
  - Load BPF object file from `bpfObjPath` using `ebpf.LoadCollectionSpec` + `ebpf.NewCollectionWithOptions`
  - Create `ringbuf.NewReader` from `collection.Maps["triton_marker_events"]`
  - Attach uprobes to `libtriton_markers.so` for all five marker functions: find the
    Triton server process PID by scanning `/proc/*/maps` for `libtriton_markers.so`
    (same discovery pattern as `VLLMMarkerMonitor` uses for `libvllm_markers.so`)
  - Initialize `correlator`, `metrics`, `selfMetrics`
- [ ] Implement `Start(ctx context.Context) error` launching three goroutines with `wg.Add(3)`:
  `readEvents()`, `processEvents()`, `periodicCleanup()`
- [ ] Implement `Stop() error` closing `stopCh`, waiting on `doneCh` with 10s timeout
- [ ] Implement `parseEvent(data []byte) (*tritonEvent, error)`:
  - Read `EventHeader` (first 24 bytes via `binary.LittleEndian`)
  - Assert `header.FrameworkType == AIFrameworkTriton (4)`
  - Parse payload based on `header.EventType` (80-84)
  - Decode `model_name`: `strings.TrimRight(string(payload[offset:offset+64]), "\x00")`
- [ ] Implement `processEvent(ev *tritonEvent)`:
  - `AI_EVENT_TRITON_REQUEST_ARRIVE (80)`: call `correlator.HandleRequestArrive`,
    emit `metrics.RequestsTotal.WithLabelValues(instance, modelName).Inc()`
  - `AI_EVENT_TRITON_REQUEST_COMPLETE (82)`: call `correlator.HandleRequestComplete`,
    compute duration, emit `metrics.RequestDuration.WithLabelValues(...)`. On
    complete, non-blocking send to `outEventCh`
  - `AI_EVENT_TRITON_INFER_SUBMIT (81)`: emit `metrics.InferSubmitsTotal`
  - `AI_EVENT_TRITON_MEMORY_ALLOC (83)` / `_FREE (84)`: emit `metrics.MemoryAllocated`
- [ ] `EventCh() <-chan common.AIFrameworkEvent` returns `m.outEventCh` (read-only)
  so `CrossLayerCorrelator` can subscribe without the monitor importing GPU/network pkgs
- [ ] `GetMetrics() []prometheus.Collector` returns all `TritonMetrics` and
  `selfMetrics` collectors
- [ ] `go build ./pkg/aimon/triton/` passes with no errors
- [ ] `go test ./pkg/aimon/triton/ -v` passes all unit tests defined in US-T07

---

### US-T07: TritonMarkerMonitor Tests and TritonMetrics

**Description:** As a developer, I want unit tests for `TritonMarkerMonitor` and a
verified `TritonMetrics` definition so that the Go monitor is testable without a live
kernel and Prometheus labels are correct from day one.

**Acceptance Criteria:**
- [ ] Add `TritonMetrics` struct to `pkg/aimon/triton/triton_marker_monitor.go` (or
  a separate `pkg/aimon/triton/triton_metrics.go`):
  ```go
  type TritonMetrics struct {
      // Per-request metrics — key label: model_name
      RequestsTotal    *prometheus.CounterVec   // labels: instance, model_name, protocol
      RequestDuration  *prometheus.HistogramVec // labels: instance, model_name, status
      InferSubmitsTotal *prometheus.CounterVec  // labels: instance, model_name
      // Batch metrics
      BatchSize        *prometheus.HistogramVec // labels: instance, model_name
      // Memory metrics
      MemoryAllocBytes *prometheus.GaugeVec     // labels: instance, model_name
  }
  ```
  - Namespace: `loxilb_triton`
  - Duration histogram buckets: 1ms, 5ms, 10ms, 50ms, 100ms, 500ms, 1s, 5s, 30s, 60s
- [ ] Implement `NewTritonMetrics(instance string) *TritonMetrics` following the pattern
  of `NewCommonMetrics()` in `pkg/aimon/common/metrics_registry.go`
- [ ] Create `pkg/aimon/triton/triton_marker_monitor_test.go`:
  - `TestParseTritonEvent_RequestArrive`: construct a synthetic 24-byte header +
    Triton arrive payload (request_id + model_version + protocol + 64-byte model_name);
    call `parseEvent`; assert `RequestID == expected_hash`, `ModelName == "my-llm-model"`,
    `Protocol == 0`
  - `TestParseTritonEvent_RequestComplete`: assert `ComputeStartNs`, `ComputeEndNs`,
    and `Status` decode correctly
  - `TestParseTritonEvent_ModelNameTruncated`: model_name buffer filled with 63 chars
    + null terminator; assert `len(ev.ModelName) == 63`
  - `TestTritonMetrics_AllCollectors`: `NewTritonMetrics("test")` returns non-nil for
    all 5 fields; `GetMetrics()` returns ≥ 5 collectors
  - `TestTritonMarkerMonitor_StopBeforeStart`: calling `Stop()` on an unstarted monitor
    returns nil without panic
  - `TestTritonMarkerMonitor_EventChBuffered`: inject a mock `RequestComplete` event
    into `processEvent`; assert one item readable from `EventCh()` without blocking
- [ ] `go test ./pkg/aimon/triton/ -v -run TestParse` passes
- [ ] `go test ./pkg/aimon/triton/ -v -run TestTriton` passes
- [ ] `go list -deps ./pkg/aimon/triton/ | grep -E "gpumon|commonmon"` returns empty
  (package import separation — Triton monitor must not import GPU/network packages)

---

### US-T08: CrossLayerCorrelator Triton Channel Wiring

**Description:** As the monitoring wiring layer, I want `CrossLayerCorrelator` to
accept a Triton event channel in addition to the vLLM event channel so that CUDA and
network attribution works for Triton inference requests without duplicating attribution
logic.

**Context:** US-302 (from the vLLM PRD) defines `CrossLayerCorrelator` with
`SetVLLMEventChannel`. Since Triton and vLLM share `EventCorrelator` for request
lifecycle, the same correlator handles Triton's `RequestArrive`/`RequestComplete`
events. The `CrossLayerCorrelator` needs a `SetTritonEventChannel` method that feeds
the same attribution logic.

**Acceptance Criteria:**
- [ ] Add `tritonEventCh <-chan common.AIFrameworkEvent` field to `CrossLayerCorrelator`
  struct in `pkg/aimon/common/cross_layer_correlator.go`
- [ ] Add `SetTritonEventChannel(ch <-chan common.AIFrameworkEvent)` method
- [ ] Extend the `run()` select loop with a `case ev, ok := <-c.tritonEventCh:` branch
  that calls the same `c.handleFrameworkEvent(ev)` handler used by the vLLM case
  (or extracts it to a shared helper if not already done)
- [ ] In `main.go` Triton initialization block: after `tritonMon.Start(ctx)`, wire:
  ```go
  if crossCorrelator != nil {
      crossCorrelator.SetTritonEventChannel(tritonMon.EventCh())
  }
  ```
- [ ] Unit test `TestCrossLayerCorrelator_TritonChannel`: inject a fake Triton
  `AIEventTritonRequestComplete` event matching an active `RequestState`; assert
  `CUDAPhaseStats.PrefillMemAllocBytes` is updated upon a subsequent CUDA event
  (same verification as the vLLM test, but using Triton event types)
- [ ] `go build ./...` passes with the new channel field
- [ ] `go test ./pkg/aimon/common/ -run TestCrossLayerCorrelator -v` passes

---

### US-T09: Triton Monitoring Grafana Dashboard

**Description:** As a platform operator, I want a Grafana dashboard JSON for Triton
request metrics so that I can visualize per-model inference latency, throughput, and
error rates alongside existing GPU metrics.

**Acceptance Criteria:**
- [ ] Create `monitoring/grafana/dashboards/triton-requests.json` following the
  structure of existing dashboards in `monitoring/grafana/dashboards/`
- [ ] Dashboard title: "Triton Inference Server — Request Metrics"
- [ ] Dashboard UID: `triton-requests` (deterministic, for stable links)
- [ ] Panels required:
  - **Request Throughput** (time series):
    `sum by (model_name) (rate(loxilb_triton_requests_total[1m]))`
  - **P50/P95/P99 Latency by Model** (time series):
    ```
    histogram_quantile(0.99, sum by (model_name, le) (
        rate(loxilb_triton_request_duration_seconds_bucket[5m])))
    ```
  - **Error Rate** (time series):
    `sum by (model_name) (rate(loxilb_triton_requests_total{status!="0"}[5m]))`
  - **Active Requests** (stat):
    `sum(loxilb_agent_monitor_active_requests{framework="triton"})`
  - **Active PIDs (Triton Processes)** (stat):
    `loxilb_agent_monitor_active_pids{framework="triton"}`
  - **BPF Drop Counter** (time series):
    `rate(loxilb_agent_monitor_ringbuf_bpf_drops_total{framework="triton"}[5m])`
  - **Memory Allocated by Model** (bar gauge):
    `loxilb_triton_memory_alloc_bytes`
- [ ] Dashboard is loadable via the `monitoring/docker-compose.yml` Grafana volume
  mount (follows the `monitoring/grafana/provisioning/` auto-provisioning path)
- [ ] Verify dashboard loads:
  ```bash
  cd monitoring && ./start.sh
  curl -s http://admin:admin@localhost:3000/api/dashboards/uid/triton-requests | \
      python3 -m json.tool | grep '"title"'
  # Expect: "title": "Triton Inference Server — Request Metrics"
  ```

---

## Functional Requirements

- FR-T01: All new files carry the Apache 2.0 license header (C++/Go) or
  `SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)` (eBPF/C)
- FR-T02: `TritonMarkerMonitor` must not import `pkg/gpumon` or `pkg/commonmon` —
  single-responsibility enforced at Go package import level (verified by `go list -deps`)
- FR-T03: `model_name` is always decoded as a null-terminated UTF-8 string, max 63
  usable characters (64-byte buffer with guaranteed null); truncation is silent (no error)
- FR-T04: Uprobe attachments in `TritonMarkerMonitor.Initialize()` must be idempotent;
  calling `Initialize()` twice returns nil on the second call without creating duplicate links
- FR-T05: BPF ring buffer size for Triton is 16MB (matching vLLM); configurable as
  `TritonMarkerMonitorConfig.RingBufSizeMB`
- FR-T06: Prometheus namespace for Triton request metrics is `loxilb_triton`;
  agent self-health metrics use namespace `loxilb_agent` with label `framework="triton"`
- FR-T07: `outEventCh` buffer size in `TritonMarkerMonitor` is 1,000 (matching FR-204
  from the vLLM PRD); emit is non-blocking via `select { case ch <- ev: default: drop }`
- FR-T08: `triton_mark_*` BPF uprobes use `AI_FRAMEWORK_TRITON (4)` as `framework_type`
  in the event header — this must be verified by the parse test (US-T07)
- FR-T09: All import sections in new Go files: stdlib / external / internal (3 sections,
  blank lines between); log tag for Triton monitor is `[triton-marker-monitor]`
- FR-T10: `Stop()` in `TritonMarkerMonitor` closes and drains `outEventCh` **after**
  `wg.Wait()` so that downstream `CrossLayerCorrelator` range loops terminate cleanly

---

## Non-Goals (Out of Scope)

- Triton Sequence Batcher per-sequence ID tracking (future work)
- Ensemble model request decomposition
- Triton's built-in OpenTelemetry / TraceManager integration
- Multi-instance Triton (multiple pods) ring buffer aggregation
- Backend-specific (TensorRT, ONNX, Python) internal profiling
- Triton model load/unload lifecycle events
- Windows or macOS Triton deployments (eBPF is Linux-only)

---

## New File Locations

| File | Description | Phase |
|------|-------------|-------|
| `ai-framework-markers/triton/triton_markers.h` | C++ marker function declarations (extern "C") | 2 |
| `ai-framework-markers/triton/triton_markers_shim.h` | Header-only weak-symbol + dlopen shim | 2 |
| `ai-framework-markers/triton/triton_markers.cc` | Noop marker implementations (noinline, used) | 2 |
| `ai-framework-markers/triton/Makefile` | Builds `libtriton_markers.so` | 2 |
| `ai-framework-markers/triton/triton_patch.diff` | Unified diff for Triton source instrumentation | 3 |
| `ai-framework-markers/triton/README.md` | Operator integration guide | 3 |
| `gpu-ebpf/programs/triton_marker_uprobe.bpf.c` | eBPF uprobe program (5 handlers, string capture) | 4 |
| `pkg/aimon/triton/triton_marker_monitor.go` | Go monitor implementing `FrameworkMonitor` | 4 |
| `pkg/aimon/triton/triton_marker_monitor_test.go` | Unit tests (parse, metrics, lifecycle) | 4 |
| `pkg/aimon/triton/event_types.go` | Go constants mirroring BPF header defines | 1 |
| `pkg/aimon/triton/event_types_test.go` | Compile-time constant drift prevention | 1 |
| `scripts/patch_triton.sh` | Automated Triton source patching script | 3 |
| `monitoring/grafana/dashboards/triton-requests.json` | Grafana dashboard | 4 |

**Modified Files:**

| File | Change |
|------|--------|
| `gpu-ebpf/headers/ai_framework_common.bpf.h` | Add triton event structs and constants (US-T01) |
| `gpu-ebpf/utils/check_sizes.c` | Add Triton struct size checks (US-T01) |
| `gpu-ebpf/programs/Makefile` | Add `triton_marker_uprobe.bpf.c` compilation target |
| `ai-framework-markers/Makefile` | Uncomment and wire `triton` target |
| `options/options.go` | Add `EnableTritonMonitoring`, `TritonMarkerLibPath`, `TritonBPFObjPath` |
| `main.go` | Add Triton CLI flags and monitor initialization block |
| `pkg/aimon/common/cross_layer_correlator.go` | Add `tritonEventCh` field and `SetTritonEventChannel()` |

---

## Technical Considerations

- **`bpf_probe_read_user_str` verifier constraint**: The BPF verifier requires the
  destination buffer to be on the BPF stack or in a map value; using the per-CPU
  scratch map `triton_scratch_map` (mirroring `vllm_scratch_map`) satisfies this.
  The destination `event->triton_arrive.model_name` lives in the scratch map value.
- **Weak symbol NULL check**: In production Triton deployments where `libtriton_markers.so`
  is not installed, the weak symbols remain NULL. Every call site in the patch must
  guard with `if (triton_mark_request_arrive) { ... }`. The BPF program is never
  loaded in this case, so no ring buffer activity occurs.
- **Single-process vs multi-process**: vLLM spawns multiple worker processes (one per
  GPU); `VLLMMarkerMonitor` maps uprobes per-PID. Triton is a single multi-threaded
  process. `TritonMarkerMonitor.Initialize()` needs to find one Triton PID
  (not a set), but should still use the same `/proc/*/maps` discovery pattern for
  robustness (Triton may restart with a new PID).
- **`model_name` as Prometheus label cardinality**: If a Triton deployment serves
  hundreds of models, `model_name` as a label can cause Prometheus cardinality explosion.
  The default `TritonMetrics` uses `model_name` as a label; a configurable
  `MaxModelLabelCardinality int` field in `TritonMarkerMonitorConfig` (default: 50)
  should replace high-cardinality model names with `"other"` in the label value.
  Implement this guard in `processEvent` before emitting metrics.
- **`std::hash<std::string>` portability**: The Triton patch uses C++ `std::hash` to
  convert the string `request_id` to a `uint64_t`. This hash is **not** stable across
  C++ implementations or platforms. The BPF program only uses it as an opaque key for
  the `triton_request_flight_map` duration tracking — it never needs to be reproduced
  from the Go side. The Go correlator uses `EventCorrelator`'s `requestKey{high, low, pid}`
  with `high = request_id` and `low = 0` for Triton (since there is no 128-bit UUID).
- **BPF program compile-time struct size**: `sizeof(struct ai_framework_event)` must
  be ≤ 512 bytes (BPF stack limit) when used as a per-CPU scratch value. Adding the
  Triton structs (largest is `triton_request_complete_data` at ~88 bytes) keeps the
  total union within limits — verify with `make check-sizes`.

---

## Open Questions

- Should `TritonMarkerMonitor` support **dynamic model collection** — discovering
  newly loaded Triton models and filtering uprobe events by model name? Suggested: no
  for v1.0; all models share the same uprobe attachment on `libtriton_markers.so`.
- Should the `MaxModelLabelCardinality` guard (see Technical Considerations) be a
  global option in `options.go` or per-monitor in `TritonMarkerMonitorConfig`?
  Suggested: per-monitor config for maximum flexibility.
- Should `triton_patch.diff` target Triton `main` branch or a pinned tag (v2.65.0)?
  Suggested: pin to the commit SHA of `3rdparty/triton` submodule once it is
  initialized, and document the target version in `ai-framework-markers/triton/README.md`.
[/PRD]
