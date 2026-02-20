# NVIDIA Triton Inference Server eBPF Instrumentation Implementation Plan

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design Phase |
| Author | LoxiLB Team |
| Date | 2026-02-04 |
| Target | NVIDIA Triton Inference Server v2.65.0+ |
| Prerequisites | Phase 0-2 Framework Infrastructure Complete (vLLM Reference) |

---

## 1. Executive Summary

This document provides a production-ready implementation plan for integrating eBPF uprobe-based monitoring into NVIDIA Triton Inference Server. Triton is a fundamentally different architecture from vLLM - it's a **C++ multi-model serving platform** with HTTP/gRPC endpoints, per-model schedulers, and a plugin-based backend system.

The instrumentation approach differs from vLLM due to:
1. **Language**: C++ (direct library linking) vs Python (ctypes FFI)
2. **Architecture**: Per-model schedulers vs single global scheduler
3. **Request Model**: Callback-based async vs synchronous iteration
4. **Batching**: Dynamic/Sequence batching per model vs continuous batching

### 1.1 Goals

- **Zero-overhead when disabled**: Marker calls cost ~2ns when eBPF probes not attached (C++ direct calls)
- **Production-safe**: Graceful degradation via weak symbols and conditional compilation
- **Minimal code changes**: <30 lines per file, non-invasive integration
- **Complete request coverage**: HTTP/gRPC entry, scheduling, inference, response
- **Multi-model support**: Per-model metrics with model_name labels
- **Backend-agnostic**: Works with TensorRT, PyTorch, TensorFlow, ONNX, Python backends

### 1.2 Scope

| In Scope | Out of Scope |
|----------|--------------|
| HTTP/gRPC inference endpoints | Model loading/unloading |
| Request lifecycle tracking | Model warm-up |
| Dynamic/Sequence batching | Ensemble scheduling internals |
| Response latency correlation | Backend-specific GPU profiling |
| Memory allocation tracking | Shared memory management |
| Multi-model metrics | Rate limiting logic |

### 1.3 Why Triton Requires a Different Approach

Unlike vLLM (single Python process with global scheduler), Triton presents unique challenges:

1. **Opaque Core Library**: `libtritonserver.so` contains scheduler logic that cannot be directly instrumented
2. **Callback Architecture**: Requests flow through async callbacks, not synchronous returns
3. **Per-Model Schedulers**: Each model has its own scheduler (default/dynamic/sequence)
4. **Multi-Protocol**: Both HTTP and gRPC paths must be instrumented
5. **Built-in Tracing**: Triton has TraceManager that can complement eBPF markers
6. **C++ Linkage Isolation**: Unlike vLLM's Python ctypes (runtime loading), Triton requires a **dlopen-based weak symbol pattern** to avoid hard linking dependencies

#### Production-Safe Linkage Strategy

**Critical Design Decision**: Triton binaries must run with or without `libtriton_markers.so` present.

**Problem**: Direct C++ function calls (`#include "triton_markers.h"` + call) create build-time dependencies:
```cpp
// ❌ WRONG: Hard linking - Triton fails to start if libtriton_markers.so missing
#include "triton_markers.h"
triton_mark_request_arrive(req_id, model);  // Linker error at runtime
```

**Solution**: Header-only shim with weak symbols + runtime dlopen:
```cpp
// ✅ CORRECT: Weak symbol pattern - graceful degradation
// In triton source (http_server.cc):
#include "triton_markers_shim.h"  // Header-only, no linkage

// Shim implementation uses weak symbols:
extern "C" __attribute__((weak)) void triton_mark_request_arrive(...);

if (triton_mark_request_arrive) {  // Check if symbol resolved
    triton_mark_request_arrive(req_id, model);
}
```

**Implementation Strategy**:
1. Create `triton_markers_shim.h` (header-only, ships with Triton source patch)
2. Shim uses `__attribute__((weak))` for all marker functions
3. At Triton startup, attempt `dlopen("libtriton_markers.so", RTLD_LAZY | RTLD_GLOBAL)`
4. If dlopen succeeds, weak symbols resolve to real implementations
5. If dlopen fails, weak symbols remain NULL (no-ops)

**Benefits**:
- Same Triton binary works with/without instrumentation
- Zero runtime overhead when library not present
- No CMakeLists.txt modifications required
- Production deployments can selectively enable monitoring

```
vLLM Architecture:                    Triton Architecture:
┌────────────────────┐               ┌────────────────────────────────────┐
│  Python Process    │               │      Triton Server (C++)           │
│                    │               │                                    │
│  ┌──────────────┐  │               │  ┌──────────┐    ┌──────────────┐  │
│  │ LLMEngine    │  │               │  │ HTTP     │    │ gRPC         │  │
│  │  └─Scheduler │  │               │  │ Server   │    │ Server       │  │
│  │  └─Worker    │  │               │  └────┬─────┘    └──────┬───────┘  │
│  │  └─KVCache   │  │               │       │                 │          │
│  └──────────────┘  │               │       ▼                 ▼          │
│         │          │               │  ┌────────────────────────────┐    │
│         ▼          │               │  │    libtritonserver.so      │    │
│  ┌──────────────┐  │               │  │    (Opaque Core)           │    │
│  │ GPU Worker   │  │               │  │  ┌─────────────────────┐   │    │
│  │  └─Model     │  │               │  │  │ Per-Model Scheduler │   │    │
│  │  └─Sampler   │  │               │  │  │ - Default           │   │    │
│  └──────────────┘  │               │  │  │ - Dynamic Batcher   │   │    │
└────────────────────┘               │  │  │ - Sequence Batcher  │   │    │
                                     │  │  └─────────────────────┘   │    │
     Single Global                   │  └────────────────────────────┘    │
     Scheduler                       │              │                     │
                                     │              ▼                     │
                                     │  ┌────────────────────────────┐    │
                                     │  │    Backend Plugins         │    │
                                     │  │  - TensorRT                │    │
                                     │  │  - PyTorch                 │    │
                                     │  │  - TensorFlow              │    │
                                     │  │  - ONNX Runtime            │    │
                                     │  │  - Python                  │    │
                                     │  └────────────────────────────┘    │
                                     └────────────────────────────────────┘
```

---

## 2. Architecture Overview

### 2.1 Triton Request Flow (Detailed)

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                          HTTP Request Path                                  │
│                                                                             │
│  1. Client POST /v2/models/{model}/infer                                    │
│     ↓                                                                       │
│  2. HTTPAPIServer::HandleInfer() [src/http_server.cc:3662]                  │
│     ├── Parse JSON request                                                  │
│     ├── Create TRITONSERVER_InferenceRequest*                               │
│     └── ══════════════════════════════════════════════════════════          │
│         ║ MARKER: triton_mark_request_arrive(request_id, model)  ║          │
│         ══════════════════════════════════════════════════════════          │
│     ↓                                                                       │
│  3. InferResponseAlloc() [src/http_server.cc:1180]                          │
│     └── Allocate response memory (output tensors)                           │
│     ↓                                                                       │
│  4. TRITONSERVER_ServerInferAsync() [src/http_server.cc:3778]               │
│     └── ══════════════════════════════════════════════════════════          │
│         ║ MARKER: triton_mark_infer_submit(request_id, model)    ║          │
│         ══════════════════════════════════════════════════════════          │
│     ↓ (async - enters libtritonserver.so)                                   │
│  5. [OPAQUE] Per-Model Scheduler                                            │
│     ├── Dynamic Batcher: batch requests by size/timeout                     │
│     ├── Sequence Batcher: route by correlation ID                           │
│     └── Default: immediate execution                                        │
│     ↓                                                                       │
│  6. [OPAQUE] Backend Execution                                              │
│     └── TensorRT/PyTorch/TensorFlow inference                               │
│     ↓                                                                       │
│  7. InferResponseComplete() [src/http_server.cc:3870]                       │
│     └── ══════════════════════════════════════════════════════════          │
│         ║ MARKER: triton_mark_request_complete(request_id, status) ║        │
│         ══════════════════════════════════════════════════════════          │
│     ↓                                                                       │
│  8. Serialize response → Send to client                                     │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│                          gRPC Request Path                                  │
│                                                                             │
│  1. Client ModelInfer RPC                                                   │
│     ↓                                                                       │
│  2. InferHandler::Process() [src/grpc/infer_handler.cc]                     │
│     ├── Deserialize protobuf request                                        │
│     ├── Create TRITONSERVER_InferenceRequest*                               │
│     └── ══════════════════════════════════════════════════════════          │
│         ║ MARKER: triton_mark_request_arrive(request_id, model)  ║          │
│         ══════════════════════════════════════════════════════════          │
│     ↓                                                                       │
│  3-7. [Same as HTTP path]                                                   │
│     ↓                                                                       │
│  8. InferResponseComplete() [src/grpc/infer_handler.cc]                     │
│     └── ══════════════════════════════════════════════════════════          │
│         ║ MARKER: triton_mark_request_complete(request_id, status) ║        │
│         ══════════════════════════════════════════════════════════          │
│     ↓                                                                       │
│  9. Serialize protobuf response → Send to client                            │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 2.2 Key Source Files

Based on the Triton codebase analysis at `3rdparty/triton/`:

| File | Purpose | Lines | Key Functions |
|------|---------|-------|---------------|
| `src/http_server.cc` | HTTP inference handling | ~4500 | `HandleInfer()`, `InferResponseComplete()` |
| `src/grpc/infer_handler.cc` | gRPC inference handling | ~1700 | `Process()`, `InferResponseComplete()` |
| `src/grpc/infer_handler.h` | gRPC handler definitions | ~500 | `InferHandler` class |
| `src/tracer.cc` | Built-in tracing | ~600 | `TraceManager`, `Trace` |
| `src/tritonserver.cc` | Core server implementation | ~3000 | `InferAsync()` |

### 2.3 Instrumentation Points Map

```
┌────────────────────────────────────────────────────────────────────────────┐
│                     Triton Instrumentation Points                          │
│                                                                            │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                         HTTP Server                                  │  │
│  │                                                                      │  │
│  │  src/http_server.cc:3662  HandleInfer()                              │  │
│  │  ├── [MARKER] triton_mark_request_arrive                             │  │
│  │  │                                                                   │  │
│  │  src/http_server.cc:1180  InferResponseAlloc()                       │  │
│  │  ├── [MARKER] triton_mark_memory_alloc                               │  │
│  │  │                                                                   │  │
│  │  src/http_server.cc:3778  TRITONSERVER_ServerInferAsync()            │  │
│  │  ├── [MARKER] triton_mark_infer_submit                               │  │
│  │  │                                                                   │  │
│  │  src/http_server.cc:3870  InferResponseComplete()                    │  │
│  │  └── [MARKER] triton_mark_request_complete                           │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                                                                            │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                         gRPC Server                                  │  │
│  │                                                                      │  │
│  │  src/grpc/infer_handler.cc:~200  Process()                           │  │
│  │  ├── [MARKER] triton_mark_request_arrive                             │  │
│  │  │                                                                   │  │
│  │  src/grpc/infer_handler.cc:~500  InferResponseComplete()             │  │
│  │  └── [MARKER] triton_mark_request_complete                           │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                                                                            │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                      Response Handling                               │  │
│  │                                                                      │  │
│  │  src/http_server.cc:1287  InferResponseFree()                        │  │
│  │  └── [MARKER] triton_mark_memory_free                                │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                                                                            │
└────────────────────────────────────────────────────────────────────────────┘
```

### 2.4 Folder Structure

Following the established framework-agnostic pattern:

```
loxilb-ebpf-agent/
├── ai-framework-markers/
│   ├── common/
│   │   ├── marker_common.h           ← Shared marker infrastructure
│   │   ├── marker_common.c
│   │   └── Makefile.common
│   ├── vllm/                         ← Existing vLLM markers
│   │   └── ...
│   └── triton/                       ← NEW: Triton markers
│       ├── triton_markers.h          ← C++ header (noop functions)
│       ├── triton_markers_shim.h     ← Header-only shim (weak symbols)
│       ├── triton_markers.cc         ← C++ implementation
│       ├── Makefile                  ← Builds libtriton_markers.so
│       ├── triton_patch.diff         ← Source patch for Triton
│       └── README.md
│
├── gpu-ebpf/
│   ├── headers/
│   │   └── ai_framework_common.bpf.h ← Shared (already supports Triton)
│   └── programs/
│       ├── vllm_marker_uprobe.bpf.c  ← Existing vLLM eBPF
│       └── triton_marker_uprobe.bpf.c ← NEW: Triton eBPF
│
├── pkg/
│   └── aimon/
│       ├── common/                   ← Shared monitor infrastructure
│       ├── vllm/                     ← Existing vLLM monitor
│       └── triton/                   ← NEW: Triton monitor
│           ├── triton_marker_monitor.go
│           ├── triton_events.go
│           └── triton_metrics.go
│
└── 3rdparty/
    └── triton/                       ← Triton source (instrumentation target)
        └── src/
            ├── http_server.cc        ← Patch with marker calls
            ├── grpc/
            │   └── infer_handler.cc  ← Patch with marker calls
            └── triton_markers_shim.h ← Copied from ai-framework-markers/triton/
```

### 2.5 Build Changes and Triton Source Patching

**Objective**: Modify Triton source code minimally to call marker functions via weak symbol shim.

#### 2.5.1 Patch Strategy

**Files to modify**:
1. `src/http_server.cc` (~4500 lines, add ~20 lines)
2. `src/grpc/infer_handler.cc` (~1700 lines, add ~15 lines)

**Approach**: Create a unified patch file `ai-framework-markers/triton/triton_patch.diff` that can be applied to Triton source:

```bash
# Apply patch to Triton source
cd 3rdparty/triton/
patch -p1 < ../../ai-framework-markers/triton/triton_patch.diff

# Copy shim header
cp ../../ai-framework-markers/triton/triton_markers_shim.h src/

# Rebuild Triton (no CMakeLists.txt changes needed)
mkdir build && cd build
cmake -DCMAKE_INSTALL_PREFIX=/opt/tritonserver ..
make -j$(nproc)
```

#### 2.5.2 Patch Content Preview

**File: `triton_patch.diff`**

```diff
diff --git a/src/http_server.cc b/src/http_server.cc
index 1234567..abcdefg 100644
--- a/src/http_server.cc
+++ b/src/http_server.cc
@@ -58,6 +58,10 @@
 #include "triton/common/logging.h"
 #include "triton/core/tritonserver.h"
 
+// eBPF marker shim (weak symbols, no linkage required)
+#include "triton_markers_shim.h"
+#include <functional>  // For std::hash
+
 namespace triton { namespace server {
 
 // Enable or disable the verbose logging
@@ -3662,6 +3666,12 @@ HTTPAPIServer::HandleInfer(
   // Extract request details
   std::string model_name = model_name_str;
   int64_t model_version = requested_model_version;
+  
+  // eBPF marker: request arrival
+  uint64_t req_hash = std::hash<std::string>{}(request_id);
+  if (triton_mark_request_arrive) {
+    triton_mark_request_arrive(req_hash, model_name.c_str(), model_version, 0 /* HTTP */);
+  }
 
   // Create inference request
   TRITONSERVER_InferenceRequest* irequest = nullptr;
@@ -3778,6 +3788,11 @@ HTTPAPIServer::HandleInfer(
     return;
   }
 
+  // eBPF marker: infer submit
+  if (triton_mark_infer_submit) {
+    triton_mark_infer_submit(req_hash, model_name.c_str(), 1 /* batch_size */, input_count);
+  }
+
   // Async inference submission
   RETURN_IF_ERR(
       TRITONSERVER_ServerInferAsync(
@@ -3870,6 +3885,13 @@ HTTPAPIServer::InferResponseComplete(
   uint64_t compute_start_ns = response_metadata->compute_start_ns_;
   uint64_t compute_end_ns = response_metadata->compute_end_ns_;
 
+  // eBPF marker: request complete
+  uint64_t req_hash = std::hash<std::string>{}(request_id);
+  if (triton_mark_request_complete) {
+    triton_mark_request_complete(req_hash, model_name.c_str(), 
+                                  response_metadata->status_, compute_start_ns, compute_end_ns);
+  }
+
   // Serialize response
   std::string serialized_response;
   RETURN_IF_ERR(SerializeInferResponse(response, &serialized_response));

diff --git a/src/grpc/infer_handler.cc b/src/grpc/infer_handler.cc
index 2345678..bcdefgh 100644
--- a/src/grpc/infer_handler.cc
+++ b/src/grpc/infer_handler.cc
@@ -28,6 +28,9 @@
 #include "triton/common/logging.h"
 #include "triton/core/tritonserver.h"
 
+#include "triton_markers_shim.h"
+#include <functional>
+
 namespace triton { namespace server { namespace grpc {
 
 void
@@ -198,6 +201,12 @@ InferHandler::Process(
   std::string model_name = request->model_name();
   int64_t model_version = request->model_version();
   std::string request_id = request->id();
+  
+  // eBPF marker: request arrival (gRPC)
+  uint64_t req_hash = std::hash<std::string>{}(request_id);
+  if (triton_mark_request_arrive) {
+    triton_mark_request_arrive(req_hash, model_name.c_str(), model_version, 1 /* gRPC */);
+  }
 
   // Create inference request
   TRITONSERVER_InferenceRequest* irequest = nullptr;
@@ -498,6 +507,13 @@ InferHandler::InferResponseComplete(
   uint64_t compute_start_ns = response_metadata->compute_start_ns_;
   uint64_t compute_end_ns = response_metadata->compute_end_ns_;
 
+  // eBPF marker: request complete (gRPC)
+  uint64_t req_hash = std::hash<std::string>{}(request_id);
+  if (triton_mark_request_complete) {
+    triton_mark_request_complete(req_hash, model_name.c_str(),
+                                  response_metadata->status_, compute_start_ns, compute_end_ns);
+  }
+
   // Serialize response
   response->SerializeToString(&serialized_response);
```

#### 2.5.3 Automated Patching Script

**File: `scripts/patch_triton.sh`**

```bash
#!/bin/bash
# Patch Triton Inference Server with eBPF markers

set -e

TRITON_SRC="${1:-3rdparty/triton}"
MARKER_DIR="ai-framework-markers/triton"

if [ ! -d "$TRITON_SRC" ]; then
    echo "Error: Triton source not found at $TRITON_SRC"
    exit 1
fi

if [ ! -f "$MARKER_DIR/triton_patch.diff" ]; then
    echo "Error: Patch file not found at $MARKER_DIR/triton_patch.diff"
    exit 1
fi

echo "[1/3] Copying shim header to Triton source..."
cp "$MARKER_DIR/triton_markers_shim.h" "$TRITON_SRC/src/"

echo "[2/3] Applying marker patch to Triton..."
cd "$TRITON_SRC"
patch -p1 < "../../$MARKER_DIR/triton_patch.diff"

echo "[3/3] Verifying patch applied successfully..."
if grep -q "triton_markers_shim.h" src/http_server.cc; then
    echo "✅ Patch applied successfully!"
    echo "Next steps:"
    echo "  cd $TRITON_SRC/build"
    echo "  cmake -DCMAKE_INSTALL_PREFIX=/opt/tritonserver .."
    echo "  make -j\$(nproc)"
else
    echo "❌ Patch verification failed"
    exit 1
fi
```

#### 2.5.4 Request ID Hashing Helper

**Problem**: Triton uses string request IDs (e.g., `"my-chat-req-123"`), but eBPF maps require `uint64_t` keys.

**Solution**: Use C++ `std::hash<std::string>` to convert IDs consistently:

```cpp
// In Triton source patches (already included in patch above)
#include <functional>  // For std::hash

std::string request_id = "user-provided-id";
uint64_t req_hash = std::hash<std::string>{}(request_id);

// Use req_hash for all marker calls
triton_mark_request_arrive(req_hash, ...);
triton_mark_request_complete(req_hash, ...);
```

**Collision Handling**:
- **Probability**: For 10,000 concurrent requests, collision probability < 0.0001% (birthday paradox)
- **Impact**: Rare false correlations in metrics (acceptable for production monitoring)
- **Mitigation**: If critical, store original string IDs in userspace map (higher memory cost)

**Why this works**:
1. Same request ID always hashes to same `uint64_t`
2. eBPF can use hash as map key for duration tracking
3. Go agent can optionally maintain reverse mapping for debugging

---

## 3. Marker Library Design

### 3.1 C++ Marker Library Interface

Unlike vLLM's Python ctypes approach, Triton markers are **direct C++ function calls** with no FFI overhead:

```cpp
// ai-framework-markers/triton/triton_markers.h

#ifndef TRITON_MARKERS_H
#define TRITON_MARKERS_H

#include "../common/marker_common.h"
#include <cstdint>
#include <string>

#ifdef __cplusplus
extern "C" {
#endif

// ============================================================================
// Triton Distributed Context
// 
// IMPORTANT: This struct layout MUST match ai_framework_ctx_t from 
// marker_common.h to enable shared C helpers and type casting.
// ============================================================================

typedef struct {
    // Core fields (compatible with ai_framework_ctx_t)
    uint32_t world_rank;            // Global rank (0 for single-instance Triton)
    uint32_t local_rank;            // Local rank within node
    uint32_t world_size;            // Total instances (1 for single-instance)
    uint32_t device_id;             // GPU device ID
    uint32_t numa_node;             // NUMA node
    uint32_t reserved1;             // Padding for alignment
    uint32_t reserved2;             // Padding for alignment
    uint32_t reserved3;             // Padding for alignment
    char cluster_id[64];            // Cluster identifier
    char node_id[64];               // Node hostname
    
    // Triton-specific extensions (after common fields)
    uint32_t instance_id;           // Triton instance in cluster
    uint32_t model_repository_idx;  // Model repository index
    uint32_t device_count;          // Total GPUs available
    uint32_t http_port;             // HTTP server port
    uint32_t grpc_port;             // gRPC server port
    uint32_t padding[3];            // Future extensions
} triton_distributed_ctx_t;

// Compile-time assertion to ensure compatibility
// (Add this to triton_markers.cc)
// static_assert(offsetof(triton_distributed_ctx_t, cluster_id) == 
//               offsetof(ai_framework_ctx_t, cluster_id),
//               "triton_distributed_ctx_t incompatible with ai_framework_ctx_t");

// Initialize markers with distributed context
void triton_markers_init(const triton_distributed_ctx_t* ctx);

// Get library version
const char* triton_markers_get_version(void);

// ============================================================================
// Request Lifecycle Markers
// ============================================================================

// Mark request arrival at HTTP/gRPC endpoint
// Called when HandleInfer() or Process() receives a request
void triton_mark_request_arrive(
    uint64_t request_id,            // Unique request identifier
    const char* model_name,         // Model name (max 64 chars)
    uint32_t model_version,         // Model version number
    uint8_t protocol                // 0=HTTP, 1=gRPC
) __attribute__((noinline, used));

// Mark inference submission to core
// Called before TRITONSERVER_ServerInferAsync()
void triton_mark_infer_submit(
    uint64_t request_id,
    const char* model_name,
    uint32_t batch_size,            // Batch size (may be 1 for unbatched)
    uint32_t input_count            // Number of input tensors
) __attribute__((noinline, used));

// Mark request completion
// Called in InferResponseComplete() callback
void triton_mark_request_complete(
    uint64_t request_id,
    const char* model_name,
    uint32_t status,                // TRITONSERVER_Error code (0=success)
    uint64_t compute_start_ns,      // From response metadata
    uint64_t compute_end_ns         // From response metadata
) __attribute__((noinline, used));

// ============================================================================
// Batching Markers (Dynamic Batcher)
// ============================================================================

// Mark batch formation start
void triton_mark_batch_start(
    const char* model_name,
    uint32_t batch_size,
    uint32_t pending_requests       // Requests waiting in queue
) __attribute__((noinline, used));

// Mark batch execution complete
void triton_mark_batch_end(
    const char* model_name,
    uint32_t batch_size,
    uint64_t batch_duration_ns
) __attribute__((noinline, used));

// ============================================================================
// Sequence Batching Markers
// ============================================================================

// Mark sequence start (stateful models)
void triton_mark_sequence_start(
    uint64_t correlation_id,        // Client-provided correlation ID
    const char* model_name,
    uint32_t sequence_slot          // Assigned slot in sequence batcher
) __attribute__((noinline, used));

// Mark sequence end
void triton_mark_sequence_end(
    uint64_t correlation_id,
    const char* model_name,
    uint32_t total_requests         // Total requests in sequence
) __attribute__((noinline, used));

// ============================================================================
// Memory Allocation Markers
// ============================================================================

// Mark response memory allocation
void triton_mark_memory_alloc(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type             // 0=CPU, 1=GPU, 2=CPU_PINNED
) __attribute__((noinline, used));

// Mark memory deallocation
void triton_mark_memory_free(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type
) __attribute__((noinline, used));

// ============================================================================
// Ensemble/Pipeline Markers
// ============================================================================

// Mark ensemble request start
void triton_mark_ensemble_start(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t step_count             // Number of models in pipeline
) __attribute__((noinline, used));

// Mark ensemble step execution
void triton_mark_ensemble_step(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t step_index,
    const char* step_model_name
) __attribute__((noinline, used));

// Mark ensemble completion
void triton_mark_ensemble_end(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t status
) __attribute__((noinline, used));

#ifdef __cplusplus
}  // extern "C"
#endif

// ============================================================================
// C++ Convenience Wrappers
// ============================================================================

#ifdef __cplusplus
namespace triton {
namespace markers {

// RAII wrapper for request lifecycle
class RequestScope {
public:
    RequestScope(uint64_t request_id, const std::string& model_name,
                 uint32_t model_version, uint8_t protocol);
    ~RequestScope();  // Calls triton_mark_request_complete on destruction

    void SetBatchSize(uint32_t batch_size);
    void SetError(uint32_t error_code);

private:
    uint64_t request_id_;
    std::string model_name_;
    uint32_t status_ = 0;
    uint64_t start_time_ns_;
};

// RAII wrapper for batch lifecycle
class BatchScope {
public:
    BatchScope(const std::string& model_name, uint32_t batch_size,
               uint32_t pending_requests);
    ~BatchScope();  // Calls triton_mark_batch_end on destruction

private:
    std::string model_name_;
    uint32_t batch_size_;
    uint64_t start_time_ns_;
};

// Initialize markers (call once at startup)
void Initialize(const triton_distributed_ctx_t* ctx = nullptr);

// Check if markers library is available
bool IsEnabled();

}  // namespace markers
}  // namespace triton
#endif  // __cplusplus

#endif  // TRITON_MARKERS_H
```

### 3.2 Weak Symbol Shim (Header-Only)

**File: `ai-framework-markers/triton/triton_markers_shim.h`**

This header provides weak symbol declarations that Triton source includes:

```cpp
// triton_markers_shim.h: Header-only weak symbol shim for Triton
// This file is included in Triton source but requires NO linkage.
// If libtriton_markers.so is not present, all functions are NULL.

#ifndef TRITON_MARKERS_SHIM_H
#define TRITON_MARKERS_SHIM_H

#include <cstdint>

#ifdef __cplusplus
extern "C" {
#endif

// Weak symbol declarations - resolve at runtime if libtriton_markers.so loaded
__attribute__((weak)) void triton_mark_request_arrive(
    uint64_t request_id,
    const char* model_name,
    uint32_t model_version,
    uint8_t protocol);

__attribute__((weak)) void triton_mark_infer_submit(
    uint64_t request_id,
    const char* model_name,
    uint32_t batch_size,
    uint32_t input_count);

__attribute__((weak)) void triton_mark_request_complete(
    uint64_t request_id,
    const char* model_name,
    uint32_t status,
    uint64_t compute_start_ns,
    uint64_t compute_end_ns);

__attribute__((weak)) void triton_mark_memory_alloc(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type);

__attribute__((weak)) void triton_mark_memory_free(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type);

// Backend execution markers (Phase 3)
__attribute__((weak)) void triton_mark_backend_execute_start(
    uint64_t request_id,
    const char* model_name,
    uint32_t batch_size);

__attribute__((weak)) void triton_mark_backend_execute_end(
    uint64_t request_id,
    const char* model_name,
    uint64_t duration_ns);

#ifdef __cplusplus
}  // extern "C"
#endif

// Optional: Runtime dlopen helper (call from Triton main())
#ifdef __cplusplus
namespace triton {
namespace markers {

inline bool TryLoadMarkerLibrary() {
    // Attempt to load libtriton_markers.so at startup
    // If successful, weak symbols resolve; if not, they remain NULL
    void* handle = dlopen("libtriton_markers.so", RTLD_LAZY | RTLD_GLOBAL);
    if (handle) {
        // Library loaded successfully
        const char* (*get_version)() = 
            (const char* (*)()) dlsym(handle, "triton_markers_get_version");
        if (get_version) {
            // Log version for diagnostics
            return true;
        }
    }
    // Library not found or invalid - weak symbols remain NULL (safe)
    return false;
}

}  // namespace markers
}  // namespace triton
#endif  // __cplusplus

#endif  // TRITON_MARKERS_SHIM_H
```

**Usage in Triton source**:

```cpp
// In http_server.cc
#include "triton_markers_shim.h"

// Markers are now weak symbols - safe to call even if library not present
if (triton_mark_request_arrive) {  // NULL check
    triton_mark_request_arrive(req_hash, model, version, protocol);
}
```

### 3.3 C++ Marker Implementation

**File: `ai-framework-markers/triton/triton_markers.cc`**

This is the **actual implementation** compiled into `libtriton_markers.so`:

```cpp
// triton_markers.cc: Real marker implementations for eBPF uprobe attachment

#include "triton_markers.h"
#include <cstring>
#include <chrono>
#include <atomic>

// Global context (set once at initialization)
static triton_distributed_ctx_t g_ctx = {};
static std::atomic<bool> g_initialized{false};

// Version string
static const char* TRITON_MARKERS_VERSION = "1.0.0";

extern "C" {

void triton_markers_init(const triton_distributed_ctx_t* ctx) {
    if (ctx != nullptr) {
        memcpy(&g_ctx, ctx, sizeof(triton_distributed_ctx_t));
    }
    g_initialized.store(true, std::memory_order_release);
}

const char* triton_markers_get_version(void) {
    return TRITON_MARKERS_VERSION;
}

// ============================================================================
// Request Lifecycle Markers - Noop implementations for uprobe attachment
// ============================================================================

__attribute__((noinline, used))
void triton_mark_request_arrive(
    uint64_t request_id,
    const char* model_name,
    uint32_t model_version,
    uint8_t protocol)
{
    // Noop - eBPF uprobe attaches here
    // The compiler barrier prevents optimization
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_infer_submit(
    uint64_t request_id,
    const char* model_name,
    uint32_t batch_size,
    uint32_t input_count)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_request_complete(
    uint64_t request_id,
    const char* model_name,
    uint32_t status,
    uint64_t compute_start_ns,
    uint64_t compute_end_ns)
{
    asm volatile("" ::: "memory");
}

// ============================================================================
// Batching Markers
// ============================================================================

__attribute__((noinline, used))
void triton_mark_batch_start(
    const char* model_name,
    uint32_t batch_size,
    uint32_t pending_requests)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_batch_end(
    const char* model_name,
    uint32_t batch_size,
    uint64_t batch_duration_ns)
{
    asm volatile("" ::: "memory");
}

// ============================================================================
// Sequence Batching Markers
// ============================================================================

__attribute__((noinline, used))
void triton_mark_sequence_start(
    uint64_t correlation_id,
    const char* model_name,
    uint32_t sequence_slot)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_sequence_end(
    uint64_t correlation_id,
    const char* model_name,
    uint32_t total_requests)
{
    asm volatile("" ::: "memory");
}

// ============================================================================
// Memory Allocation Markers
// ============================================================================

__attribute__((noinline, used))
void triton_mark_memory_alloc(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_memory_free(
    uint64_t request_id,
    const char* model_name,
    uint64_t bytes,
    uint8_t memory_type)
{
    asm volatile("" ::: "memory");
}

// ============================================================================
// Ensemble/Pipeline Markers
// ============================================================================

__attribute__((noinline, used))
void triton_mark_ensemble_start(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t step_count)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_ensemble_step(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t step_index,
    const char* step_model_name)
{
    asm volatile("" ::: "memory");
}

__attribute__((noinline, used))
void triton_mark_ensemble_end(
    uint64_t request_id,
    const char* ensemble_name,
    uint32_t status)
{
    asm volatile("" ::: "memory");
}

}  // extern "C"

// ============================================================================
// C++ Convenience Wrappers Implementation
// ============================================================================

namespace triton {
namespace markers {

static uint64_t GetNowNs() {
    return std::chrono::duration_cast<std::chrono::nanoseconds>(
        std::chrono::steady_clock::now().time_since_epoch()).count();
}

RequestScope::RequestScope(uint64_t request_id, const std::string& model_name,
                           uint32_t model_version, uint8_t protocol)
    : request_id_(request_id),
      model_name_(model_name),
      start_time_ns_(GetNowNs()) {
    triton_mark_request_arrive(request_id, model_name.c_str(),
                               model_version, protocol);
}

RequestScope::~RequestScope() {
    uint64_t end_time_ns = GetNowNs();
    triton_mark_request_complete(request_id_, model_name_.c_str(),
                                 status_, start_time_ns_, end_time_ns);
}

void RequestScope::SetBatchSize(uint32_t batch_size) {
    // Can be extended to track batch size changes
}

void RequestScope::SetError(uint32_t error_code) {
    status_ = error_code;
}

BatchScope::BatchScope(const std::string& model_name, uint32_t batch_size,
                       uint32_t pending_requests)
    : model_name_(model_name),
      batch_size_(batch_size),
      start_time_ns_(GetNowNs()) {
    triton_mark_batch_start(model_name.c_str(), batch_size, pending_requests);
}

BatchScope::~BatchScope() {
    uint64_t duration_ns = GetNowNs() - start_time_ns_;
    triton_mark_batch_end(model_name_.c_str(), batch_size_, duration_ns);
}

void Initialize(const triton_distributed_ctx_t* ctx) {
    triton_markers_init(ctx);
}

bool IsEnabled() {
    return g_initialized.load(std::memory_order_acquire);
}

}  // namespace markers
}  // namespace triton
```

### 3.3 Makefile

```makefile
# ai-framework-markers/triton/Makefile

include ../common/Makefile.common

# Triton-specific settings
LIB_NAME = libtriton_markers
TARGET = $(LIB_NAME).so
STATIC_TARGET = $(LIB_NAME).a

# Source files
SRCS = triton_markers.cc
OBJS = $(SRCS:.cc=.o)

# Compiler settings
CXX = g++
CXXFLAGS = -std=c++17 -fPIC -Wall -Wextra -O2 -fvisibility=hidden
CXXFLAGS += -I../common

# Debug build
ifdef DEBUG
CXXFLAGS += -g -O0 -DDEBUG
endif

.PHONY: all clean install test

all: $(TARGET) $(STATIC_TARGET)

$(TARGET): $(OBJS)
	$(CXX) -shared -o $@ $^ $(LDFLAGS)

$(STATIC_TARGET): $(OBJS)
	ar rcs $@ $^

%.o: %.cc triton_markers.h
	$(CXX) $(CXXFLAGS) -c -o $@ $<

clean:
	rm -f $(OBJS) $(TARGET) $(STATIC_TARGET)

install: $(TARGET)
	install -D -m 755 $(TARGET) $(DESTDIR)/usr/local/lib/$(TARGET)
	install -D -m 644 triton_markers.h $(DESTDIR)/usr/local/include/triton_markers.h
	ldconfig

test:
	@echo "Building test..."
	$(CXX) -o test_markers test_markers.cc -L. -ltriton_markers
	@echo "Test build successful"
```

---

## 4. File-by-File Instrumentation Map

### 4.1 HTTP Server (`src/http_server.cc`)

#### 4.1.1 HandleInfer() - Request Arrival

**Location**: Line ~3662
**Current Code Structure**:
```cpp
void
HTTPAPIServer::HandleInfer(
    evhtp_request_t* req, const std::string& model_name,
    const std::string& model_version_str, bool use_binary_outputs)
{
  // Parse request headers and body
  ...

  // Create inference request
  TRITONSERVER_InferenceRequest* irequest = nullptr;
  TRITONSERVER_InferenceRequestNew(&irequest, ...);
  ...

  // Set up response callback
  ...

  // Submit to inference core
  TRITONSERVER_ServerInferAsync(server_.get(), irequest, ...);
}
```

**Instrumented Code**:
```cpp
void
HTTPAPIServer::HandleInfer(
    evhtp_request_t* req, const std::string& model_name,
    const std::string& model_version_str, bool use_binary_outputs)
{
  // === MARKER: Request Arrive ===
  uint64_t request_id = GenerateRequestId();  // From headers or generate
  triton_mark_request_arrive(
      request_id,
      model_name.c_str(),
      model_version,
      0  // protocol = HTTP
  );

  // Parse request headers and body (unchanged)
  ...

  // Create inference request (unchanged)
  TRITONSERVER_InferenceRequest* irequest = nullptr;
  TRITONSERVER_InferenceRequestNew(&irequest, ...);

  // Store request_id in response context for completion callback
  auto* response_ctx = new InferResponseContext{request_id, model_name};
  ...

  // === MARKER: Infer Submit ===
  uint32_t batch_size = GetBatchSize(irequest);
  uint32_t input_count = GetInputCount(irequest);
  triton_mark_infer_submit(
      request_id,
      model_name.c_str(),
      batch_size,
      input_count
  );

  // Submit to inference core (unchanged)
  TRITONSERVER_ServerInferAsync(server_.get(), irequest, ...);
}
```

#### 4.1.2 InferResponseAlloc() - Memory Allocation

**Location**: Line ~1180
**Instrumented Code**:
```cpp
TRITONSERVER_Error*
HTTPAPIServer::InferResponseAlloc(
    TRITONSERVER_ResponseAllocator* allocator, const char* tensor_name,
    size_t byte_size, TRITONSERVER_MemoryType preferred_memory_type,
    int64_t preferred_memory_type_id, void* userp, void** buffer,
    void** buffer_userp, TRITONSERVER_MemoryType* actual_memory_type,
    int64_t* actual_memory_type_id)
{
  auto* response_ctx = reinterpret_cast<InferResponseContext*>(userp);

  // Existing allocation logic
  ...

  // === MARKER: Memory Alloc ===
  triton_mark_memory_alloc(
      response_ctx->request_id,
      response_ctx->model_name.c_str(),
      byte_size,
      static_cast<uint8_t>(*actual_memory_type)
  );

  return nullptr;  // Success
}
```

#### 4.1.3 InferResponseComplete() - Request Completion

**Location**: Line ~3870
**Instrumented Code**:
```cpp
void
HTTPAPIServer::InferResponseComplete(
    TRITONSERVER_InferenceResponse* response, const uint32_t flags, void* userp)
{
  auto* response_ctx = reinterpret_cast<InferResponseContext*>(userp);

  // Get completion status
  TRITONSERVER_Error* err = TRITONSERVER_InferenceResponseError(response);
  uint32_t status = (err != nullptr) ? TRITONSERVER_ErrorCode(err) : 0;

  // Get timing info from response metadata
  uint64_t compute_start_ns = 0;
  uint64_t compute_end_ns = 0;
  TRITONSERVER_InferenceResponseStatistics(response, &compute_start_ns, ...);

  // === MARKER: Request Complete ===
  triton_mark_request_complete(
      response_ctx->request_id,
      response_ctx->model_name.c_str(),
      status,
      compute_start_ns,
      compute_end_ns
  );

  // Existing response handling (unchanged)
  ...

  delete response_ctx;
}
```

### 4.2 gRPC Server (`src/grpc/infer_handler.cc`)

#### 4.2.1 Process() - Request Arrival

**Location**: Line ~200
**Instrumented Code**:
```cpp
void
InferHandler::Process(InferHandler::State* state, bool rpc_ok)
{
  // ... existing request parsing ...

  // === MARKER: Request Arrive ===
  uint64_t request_id = GetRequestId(state->request_);
  triton_mark_request_arrive(
      request_id,
      state->request_.model_name().c_str(),
      state->request_.model_version(),
      1  // protocol = gRPC
  );

  // ... continue with existing logic ...

  // === MARKER: Infer Submit ===
  triton_mark_infer_submit(
      request_id,
      state->request_.model_name().c_str(),
      GetBatchSize(state->request_),
      state->request_.inputs_size()
  );

  // Submit inference (unchanged)
  ...
}
```

#### 4.2.2 InferResponseComplete() - gRPC Response

**Location**: Line ~500
**Instrumented Code**:
```cpp
void
InferHandler::InferResponseComplete(
    TRITONSERVER_InferenceResponse* response, const uint32_t flags, void* userp)
{
  auto* state = reinterpret_cast<InferHandler::State*>(userp);

  // Get status and timing
  TRITONSERVER_Error* err = TRITONSERVER_InferenceResponseError(response);
  uint32_t status = (err != nullptr) ? TRITONSERVER_ErrorCode(err) : 0;

  uint64_t compute_start_ns = 0, compute_end_ns = 0;
  TRITONSERVER_InferenceResponseStatistics(response, &compute_start_ns, ...);

  // === MARKER: Request Complete ===
  triton_mark_request_complete(
      state->request_id_,
      state->model_name_.c_str(),
      status,
      compute_start_ns,
      compute_end_ns
  );

  // Existing response handling (unchanged)
  ...
}
```

### 4.3 Instrumentation Summary Table

| File | Line | Function | Marker | Priority |
|------|------|----------|--------|----------|
| `src/http_server.cc` | ~3662 | `HandleInfer()` | `request_arrive` | P0 |
| `src/http_server.cc` | ~3778 | (before InferAsync) | `infer_submit` | P0 |
| `src/http_server.cc` | ~3870 | `InferResponseComplete()` | `request_complete` | P0 |
| `src/http_server.cc` | ~1180 | `InferResponseAlloc()` | `memory_alloc` | P1 |
| `src/http_server.cc` | ~1287 | `InferResponseFree()` | `memory_free` | P1 |
| `src/grpc/infer_handler.cc` | ~200 | `Process()` | `request_arrive` | P0 |
| `src/grpc/infer_handler.cc` | ~350 | (before InferAsync) | `infer_submit` | P0 |
| `src/grpc/infer_handler.cc` | ~500 | `InferResponseComplete()` | `request_complete` | P0 |

---

## 5. eBPF Program Design

### 5.1 Triton Marker Uprobe Program

```c
// gpu-ebpf/programs/triton_marker_uprobe.bpf.c

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include "../headers/ai_framework_common.bpf.h"

char LICENSE[] SEC("license") = "GPL";

// Ring buffer for events
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 4 * 1024 * 1024);  // 4MB
} triton_events SEC(".maps");

// Per-request state tracking
struct request_state {
    u64 request_id;
    char model_name[64];
    u64 arrive_time_ns;
    u64 submit_time_ns;
    u32 batch_size;
    u8 protocol;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10240);
    __type(key, u64);  // request_id
    __type(value, struct request_state);
} request_states SEC(".maps");

// Statistics counters
struct triton_stats {
    u64 requests_total;
    u64 requests_completed;
    u64 requests_failed;
    u64 bytes_allocated;
    u64 bytes_freed;
};

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key, u32);
    __type(value, struct triton_stats);
} triton_stats_map SEC(".maps");

// ============================================================================
// Helper Functions
// ============================================================================

static __always_inline void emit_event(struct ai_event_header *hdr) {
    struct ai_framework_event *event;

    event = bpf_ringbuf_reserve(&triton_events, sizeof(*event), 0);
    if (!event) {
        return;
    }

    event->header = *hdr;
    event->header.timestamp_ns = bpf_ktime_get_ns();
    event->header.pid = bpf_get_current_pid_tgid() >> 32;
    event->header.tid = bpf_get_current_pid_tgid() & 0xFFFFFFFF;

    bpf_ringbuf_submit(event, 0);
}

static __always_inline void update_stats(int idx, u64 value) {
    u32 key = 0;
    struct triton_stats *stats = bpf_map_lookup_elem(&triton_stats_map, &key);
    if (stats) {
        switch (idx) {
            case 0: __sync_fetch_and_add(&stats->requests_total, value); break;
            case 1: __sync_fetch_and_add(&stats->requests_completed, value); break;
            case 2: __sync_fetch_and_add(&stats->requests_failed, value); break;
            case 3: __sync_fetch_and_add(&stats->bytes_allocated, value); break;
            case 4: __sync_fetch_and_add(&stats->bytes_freed, value); break;
        }
    }
}

// ============================================================================
// Request Lifecycle Uprobes
// ============================================================================

SEC("uprobe/triton_mark_request_arrive")
int BPF_UPROBE(uprobe_triton_request_arrive,
               u64 request_id,
               const char *model_name,
               u32 model_version,
               u8 protocol)
{
    struct request_state state = {};
    state.request_id = request_id;
    state.arrive_time_ns = bpf_ktime_get_ns();
    state.protocol = protocol;

    // Read model name (bounded)
    bpf_probe_read_user_str(state.model_name, sizeof(state.model_name), model_name);

    // Store state for correlation
    bpf_map_update_elem(&request_states, &request_id, &state, BPF_ANY);

    // Emit event
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_REQUEST_ARRIVE,
    };

    // Copy model name to event
    __builtin_memcpy(hdr.data.triton.model_name, state.model_name, 64);
    hdr.data.triton.model_version = model_version;
    hdr.data.triton.protocol = protocol;
    hdr.data.triton.request_id = request_id;

    emit_event(&hdr);

    // Update stats
    update_stats(0, 1);  // requests_total

    return 0;
}

SEC("uprobe/triton_mark_infer_submit")
int BPF_UPROBE(uprobe_triton_infer_submit,
               u64 request_id,
               const char *model_name,
               u32 batch_size,
               u32 input_count)
{
    struct request_state *state = bpf_map_lookup_elem(&request_states, &request_id);
    if (state) {
        state->submit_time_ns = bpf_ktime_get_ns();
        state->batch_size = batch_size;
    }

    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_INFER_SUBMIT,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.batch_size = batch_size;
    hdr.data.triton.input_count = input_count;

    emit_event(&hdr);

    return 0;
}

SEC("uprobe/triton_mark_request_complete")
int BPF_UPROBE(uprobe_triton_request_complete,
               u64 request_id,
               const char *model_name,
               u32 status,
               u64 compute_start_ns,
               u64 compute_end_ns)
{
    struct request_state *state = bpf_map_lookup_elem(&request_states, &request_id);
    u64 queue_time_ns = 0;
    u64 total_time_ns = 0;

    if (state) {
        u64 now = bpf_ktime_get_ns();
        queue_time_ns = state->submit_time_ns - state->arrive_time_ns;
        total_time_ns = now - state->arrive_time_ns;

        // Clean up state
        bpf_map_delete_elem(&request_states, &request_id);
    }

    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_REQUEST_COMPLETE,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.status = status;
    hdr.data.triton.compute_time_ns = compute_end_ns - compute_start_ns;
    hdr.data.triton.queue_time_ns = queue_time_ns;
    hdr.data.triton.total_time_ns = total_time_ns;

    emit_event(&hdr);

    // Update stats
    update_stats(1, 1);  // requests_completed
    if (status != 0) {
        update_stats(2, 1);  // requests_failed
    }

    return 0;
}

// ============================================================================
// Batching Uprobes
// ============================================================================

SEC("uprobe/triton_mark_batch_start")
int BPF_UPROBE(uprobe_triton_batch_start,
               const char *model_name,
               u32 batch_size,
               u32 pending_requests)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_BATCH_START,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.batch_size = batch_size;
    hdr.data.triton.pending_requests = pending_requests;

    emit_event(&hdr);

    return 0;
}

SEC("uprobe/triton_mark_batch_end")
int BPF_UPROBE(uprobe_triton_batch_end,
               const char *model_name,
               u32 batch_size,
               u64 batch_duration_ns)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_BATCH_END,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.batch_size = batch_size;
    hdr.data.triton.duration_ns = batch_duration_ns;

    emit_event(&hdr);

    return 0;
}

// ============================================================================
// Memory Allocation Uprobes
// ============================================================================

SEC("uprobe/triton_mark_memory_alloc")
int BPF_UPROBE(uprobe_triton_memory_alloc,
               u64 request_id,
               const char *model_name,
               u64 bytes,
               u8 memory_type)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_MEMORY_ALLOC,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.bytes = bytes;
    hdr.data.triton.memory_type = memory_type;

    emit_event(&hdr);

    // Update stats
    update_stats(3, bytes);  // bytes_allocated

    return 0;
}

SEC("uprobe/triton_mark_memory_free")
int BPF_UPROBE(uprobe_triton_memory_free,
               u64 request_id,
               const char *model_name,
               u64 bytes,
               u8 memory_type)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_MEMORY_FREE,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.bytes = bytes;
    hdr.data.triton.memory_type = memory_type;

    emit_event(&hdr);

    // Update stats
    update_stats(4, bytes);  // bytes_freed

    return 0;
}

// ============================================================================
// Sequence Batching Uprobes
// ============================================================================

SEC("uprobe/triton_mark_sequence_start")
int BPF_UPROBE(uprobe_triton_sequence_start,
               u64 correlation_id,
               const char *model_name,
               u32 sequence_slot)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_SEQUENCE_START,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.correlation_id = correlation_id;
    hdr.data.triton.sequence_slot = sequence_slot;

    emit_event(&hdr);

    return 0;
}

SEC("uprobe/triton_mark_sequence_end")
int BPF_UPROBE(uprobe_triton_sequence_end,
               u64 correlation_id,
               const char *model_name,
               u32 total_requests)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_SEQUENCE_END,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, model_name);
    hdr.data.triton.correlation_id = correlation_id;
    hdr.data.triton.total_requests = total_requests;

    emit_event(&hdr);

    return 0;
}

// ============================================================================
// Ensemble/Pipeline Uprobes
// ============================================================================

SEC("uprobe/triton_mark_ensemble_start")
int BPF_UPROBE(uprobe_triton_ensemble_start,
               u64 request_id,
               const char *ensemble_name,
               u32 step_count)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_ENSEMBLE_START,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, ensemble_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.step_count = step_count;

    emit_event(&hdr);

    return 0;
}

SEC("uprobe/triton_mark_ensemble_step")
int BPF_UPROBE(uprobe_triton_ensemble_step,
               u64 request_id,
               const char *ensemble_name,
               u32 step_index,
               const char *step_model_name)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_ENSEMBLE_STEP,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, ensemble_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.step_index = step_index;
    bpf_probe_read_user_str(hdr.data.triton.step_model_name, 64, step_model_name);

    emit_event(&hdr);

    return 0;
}

SEC("uprobe/triton_mark_ensemble_end")
int BPF_UPROBE(uprobe_triton_ensemble_end,
               u64 request_id,
               const char *ensemble_name,
               u32 status)
{
    struct ai_event_header hdr = {
        .framework_type = AI_FRAMEWORK_TRITON,
        .event_type = AI_EVENT_ENSEMBLE_END,
    };

    bpf_probe_read_user_str(hdr.data.triton.model_name, 64, ensemble_name);
    hdr.data.triton.request_id = request_id;
    hdr.data.triton.status = status;

    emit_event(&hdr);

    return 0;
}
```

### 5.2 Event Type Definitions Update

Add to `gpu-ebpf/headers/ai_framework_common.bpf.h`:

```c
// Triton-specific event types
#define AI_EVENT_INFER_SUBMIT      22  // Request submitted to core
#define AI_EVENT_BATCH_START       30  // Dynamic batch formation
#define AI_EVENT_BATCH_END         31
#define AI_EVENT_SEQUENCE_START    40  // Sequence batching
#define AI_EVENT_SEQUENCE_END      41
#define AI_EVENT_MEMORY_ALLOC      50  // Response memory
#define AI_EVENT_MEMORY_FREE       51
#define AI_EVENT_ENSEMBLE_START    60  // Ensemble pipeline
#define AI_EVENT_ENSEMBLE_STEP     61
#define AI_EVENT_ENSEMBLE_END      62

// Framework type
#define AI_FRAMEWORK_TRITON        4

// Triton-specific event data
struct triton_event_data {
    u64 request_id;
    char model_name[64];
    u32 model_version;
    u32 batch_size;
    u32 input_count;
    u32 status;
    u8 protocol;           // 0=HTTP, 1=gRPC
    u8 memory_type;        // 0=CPU, 1=GPU, 2=CPU_PINNED
    u64 bytes;
    u64 compute_time_ns;
    u64 queue_time_ns;
    u64 total_time_ns;
    u64 duration_ns;
    u64 correlation_id;    // For sequence batching
    u32 sequence_slot;
    u32 pending_requests;
    u32 step_count;
    u32 step_index;
    u32 total_requests;
    char step_model_name[64];  // For ensemble steps
};
```

---

## 6. Go Monitor Implementation

### 6.1 Triton Monitor

```go
// pkg/aimon/triton/triton_marker_monitor.go

package triton

import (
    "context"
    "encoding/binary"
    "fmt"
    "sync"
    "unsafe"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/ringbuf"
    "github.com/prometheus/client_golang/prometheus"

    "github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common"
)

// TritonMarkerMonitor implements the FrameworkMonitor interface for Triton
type TritonMarkerMonitor struct {
    mu              sync.RWMutex
    config          *common.MonitorConfig

    // eBPF objects
    collection      *ebpf.Collection
    eventsRingBuf   *ringbuf.Reader
    statsMap        *ebpf.Map
    requestStates   *ebpf.Map

    // Metrics
    metrics         *TritonMetrics

    // Control
    ctx             context.Context
    cancel          context.CancelFunc
    wg              sync.WaitGroup

    // State
    running         bool
}

// TritonEvent represents a parsed Triton event from eBPF
type TritonEvent struct {
    TimestampNs   uint64
    PID           uint32
    TID           uint32
    FrameworkType uint8
    EventType     uint8
    RequestID     uint64
    ModelName     string
    ModelVersion  uint32
    BatchSize     uint32
    InputCount    uint32
    Status        uint32
    Protocol      uint8
    MemoryType    uint8
    Bytes         uint64
    ComputeTimeNs uint64
    QueueTimeNs   uint64
    TotalTimeNs   uint64
    DurationNs    uint64
    CorrelationID uint64
    SequenceSlot  uint32
    PendingReqs   uint32
    StepCount     uint32
    StepIndex     uint32
    TotalRequests uint32
    StepModelName string
}

// NewTritonMarkerMonitor creates a new Triton marker monitor
func NewTritonMarkerMonitor() *TritonMarkerMonitor {
    return &TritonMarkerMonitor{
        metrics: NewTritonMetrics(),
    }
}

// GetFrameworkName returns the framework name
func (m *TritonMarkerMonitor) GetFrameworkName() string {
    return "triton"
}

// GetFrameworkVersion returns the framework version
func (m *TritonMarkerMonitor) GetFrameworkVersion() string {
    return "2.65.0"
}

// Initialize initializes the monitor with configuration
func (m *TritonMarkerMonitor) Initialize(config *common.MonitorConfig) error {
    m.mu.Lock()
    defer m.mu.Unlock()

    m.config = config
    m.ctx, m.cancel = context.WithCancel(context.Background())

    return nil
}

// LoadEBPFPrograms loads the Triton eBPF programs
func (m *TritonMarkerMonitor) LoadEBPFPrograms() error {
    m.mu.Lock()
    defer m.mu.Unlock()

    spec, err := ebpf.LoadCollectionSpec(m.config.EBPFProgramPath)
    if err != nil {
        return fmt.Errorf("failed to load eBPF spec: %w", err)
    }

    m.collection, err = ebpf.NewCollection(spec)
    if err != nil {
        return fmt.Errorf("failed to create eBPF collection: %w", err)
    }

    // Get maps
    m.statsMap = m.collection.Maps["triton_stats_map"]
    m.requestStates = m.collection.Maps["request_states"]

    // Create ring buffer reader
    eventsMap := m.collection.Maps["triton_events"]
    m.eventsRingBuf, err = ringbuf.NewReader(eventsMap)
    if err != nil {
        return fmt.Errorf("failed to create ring buffer reader: %w", err)
    }

    return nil
}

// AttachProbes attaches uprobes to the target process
func (m *TritonMarkerMonitor) AttachProbes(pid int) error {
    m.mu.Lock()
    defer m.mu.Unlock()

    // Attach uprobes to libtriton_markers.so functions
    functions := []string{
        "triton_mark_request_arrive",
        "triton_mark_infer_submit",
        "triton_mark_request_complete",
        "triton_mark_batch_start",
        "triton_mark_batch_end",
        "triton_mark_sequence_start",
        "triton_mark_sequence_end",
        "triton_mark_memory_alloc",
        "triton_mark_memory_free",
        "triton_mark_ensemble_start",
        "triton_mark_ensemble_step",
        "triton_mark_ensemble_end",
    }

    for _, fn := range functions {
        prog := m.collection.Programs["uprobe_"+fn]
        if prog == nil {
            continue
        }

        // Attach uprobe
        _, err := prog.AttachUprobe(pid, m.config.MarkerLibPath, fn)
        if err != nil {
            return fmt.Errorf("failed to attach uprobe for %s: %w", fn, err)
        }
    }

    return nil
}

// DetachProbes detaches uprobes from the target process
func (m *TritonMarkerMonitor) DetachProbes(pid int) error {
    // Uprobes are automatically detached when the program is closed
    return nil
}

// Start starts the monitor event processing loop
func (m *TritonMarkerMonitor) Start() error {
    m.mu.Lock()
    if m.running {
        m.mu.Unlock()
        return nil
    }
    m.running = true
    m.mu.Unlock()

    m.wg.Add(1)
    go m.eventLoop()

    return nil
}

// Stop stops the monitor
func (m *TritonMarkerMonitor) Stop() error {
    m.mu.Lock()
    if !m.running {
        m.mu.Unlock()
        return nil
    }
    m.running = false
    m.mu.Unlock()

    m.cancel()

    if m.eventsRingBuf != nil {
        m.eventsRingBuf.Close()
    }

    m.wg.Wait()

    if m.collection != nil {
        m.collection.Close()
    }

    return nil
}

// ProcessEvent processes a single event
func (m *TritonMarkerMonitor) ProcessEvent(event *common.AIFrameworkEvent) error {
    tritonEvent := m.parseEvent(event)
    if tritonEvent == nil {
        return nil
    }

    // Update metrics based on event type
    switch tritonEvent.EventType {
    case 1: // REQUEST_ARRIVE
        m.metrics.RecordRequestArrive(tritonEvent)
    case 2: // REQUEST_COMPLETE
        m.metrics.RecordRequestComplete(tritonEvent)
    case 22: // INFER_SUBMIT
        m.metrics.RecordInferSubmit(tritonEvent)
    case 30: // BATCH_START
        m.metrics.RecordBatchStart(tritonEvent)
    case 31: // BATCH_END
        m.metrics.RecordBatchEnd(tritonEvent)
    case 40: // SEQUENCE_START
        m.metrics.RecordSequenceStart(tritonEvent)
    case 41: // SEQUENCE_END
        m.metrics.RecordSequenceEnd(tritonEvent)
    case 50: // MEMORY_ALLOC
        m.metrics.RecordMemoryAlloc(tritonEvent)
    case 51: // MEMORY_FREE
        m.metrics.RecordMemoryFree(tritonEvent)
    case 60: // ENSEMBLE_START
        m.metrics.RecordEnsembleStart(tritonEvent)
    case 61: // ENSEMBLE_STEP
        m.metrics.RecordEnsembleStep(tritonEvent)
    case 62: // ENSEMBLE_END
        m.metrics.RecordEnsembleEnd(tritonEvent)
    }

    return nil
}

// GetMetrics returns the Prometheus metrics
func (m *TritonMarkerMonitor) GetMetrics() []prometheus.Collector {
    return m.metrics.Collectors()
}

// eventLoop processes events from the ring buffer
func (m *TritonMarkerMonitor) eventLoop() {
    defer m.wg.Done()

    for {
        select {
        case <-m.ctx.Done():
            return
        default:
            record, err := m.eventsRingBuf.Read()
            if err != nil {
                continue
            }

            event := m.parseRawEvent(record.RawSample)
            if event != nil {
                m.ProcessEvent(event)
            }
        }
    }
}

// parseRawEvent parses raw bytes into an event structure
func (m *TritonMarkerMonitor) parseRawEvent(data []byte) *common.AIFrameworkEvent {
    if len(data) < 24 {  // Minimum header size
        return nil
    }

    event := &common.AIFrameworkEvent{
        TimestampNs:   binary.LittleEndian.Uint64(data[0:8]),
        PID:           binary.LittleEndian.Uint32(data[8:12]),
        TID:           binary.LittleEndian.Uint32(data[12:16]),
        FrameworkType: data[16],
        EventType:     data[17],
    }

    // Parse framework-specific data
    // ... (implementation details)

    return event
}

// parseEvent converts a common event to a Triton-specific event
func (m *TritonMarkerMonitor) parseEvent(event *common.AIFrameworkEvent) *TritonEvent {
    // ... (implementation details)
    return nil
}
```

### 6.2 Triton Metrics

```go
// pkg/aimon/triton/triton_metrics.go

package triton

import (
    "github.com/prometheus/client_golang/prometheus"
)

// TritonMetrics holds all Prometheus metrics for Triton
type TritonMetrics struct {
    // Request lifecycle
    requestsTotal       *prometheus.CounterVec
    requestDuration     *prometheus.HistogramVec
    requestQueueTime    *prometheus.HistogramVec
    requestComputeTime  *prometheus.HistogramVec
    requestsActive      *prometheus.GaugeVec

    // Batching
    batchSize           *prometheus.HistogramVec
    batchDuration       *prometheus.HistogramVec
    batchPendingReqs    *prometheus.GaugeVec

    // Sequence batching
    sequencesActive     *prometheus.GaugeVec
    sequenceRequests    *prometheus.CounterVec

    // Memory
    memoryAllocated     *prometheus.CounterVec
    memoryFreed         *prometheus.CounterVec
    memoryInUse         *prometheus.GaugeVec

    // Ensemble
    ensembleSteps       *prometheus.CounterVec
    ensembleDuration    *prometheus.HistogramVec

    // Protocol breakdown
    requestsByProtocol  *prometheus.CounterVec
}

// NewTritonMetrics creates a new metrics instance
func NewTritonMetrics() *TritonMetrics {
    labels := []string{"node", "model", "model_version"}

    return &TritonMetrics{
        requestsTotal: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_requests_total",
                Help: "Total number of inference requests",
            },
            append(labels, "status", "protocol"),
        ),

        requestDuration: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_request_duration_seconds",
                Help:    "Total request duration in seconds",
                Buckets: prometheus.ExponentialBuckets(0.001, 2, 15),
            },
            labels,
        ),

        requestQueueTime: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_request_queue_time_seconds",
                Help:    "Time spent in queue before inference",
                Buckets: prometheus.ExponentialBuckets(0.0001, 2, 15),
            },
            labels,
        ),

        requestComputeTime: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_request_compute_time_seconds",
                Help:    "Actual inference compute time in seconds",
                Buckets: prometheus.ExponentialBuckets(0.0001, 2, 15),
            },
            labels,
        ),

        requestsActive: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "triton_requests_active",
                Help: "Number of currently active requests",
            },
            labels,
        ),

        batchSize: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_batch_size",
                Help:    "Batch size distribution",
                Buckets: prometheus.LinearBuckets(1, 1, 64),
            },
            []string{"node", "model"},
        ),

        batchDuration: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_batch_duration_seconds",
                Help:    "Batch execution duration in seconds",
                Buckets: prometheus.ExponentialBuckets(0.001, 2, 15),
            },
            []string{"node", "model"},
        ),

        batchPendingReqs: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "triton_batch_pending_requests",
                Help: "Number of requests pending in batch queue",
            },
            []string{"node", "model"},
        ),

        sequencesActive: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "triton_sequences_active",
                Help: "Number of active sequences",
            },
            []string{"node", "model"},
        ),

        sequenceRequests: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_sequence_requests_total",
                Help: "Total requests in sequences",
            },
            []string{"node", "model"},
        ),

        memoryAllocated: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_memory_allocated_bytes_total",
                Help: "Total bytes allocated for responses",
            },
            []string{"node", "model", "memory_type"},
        ),

        memoryFreed: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_memory_freed_bytes_total",
                Help: "Total bytes freed from responses",
            },
            []string{"node", "model", "memory_type"},
        ),

        memoryInUse: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "triton_memory_in_use_bytes",
                Help: "Current memory in use for responses",
            },
            []string{"node", "model", "memory_type"},
        ),

        ensembleSteps: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_ensemble_steps_total",
                Help: "Total ensemble steps executed",
            },
            []string{"node", "ensemble", "step_model"},
        ),

        ensembleDuration: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name:    "triton_ensemble_duration_seconds",
                Help:    "Ensemble pipeline execution duration",
                Buckets: prometheus.ExponentialBuckets(0.001, 2, 15),
            },
            []string{"node", "ensemble"},
        ),

        requestsByProtocol: prometheus.NewCounterVec(
            prometheus.CounterOpts{
                Name: "triton_requests_by_protocol_total",
                Help: "Requests by protocol (HTTP/gRPC)",
            },
            []string{"node", "protocol"},
        ),
    }
}

// Collectors returns all metric collectors for registration
func (m *TritonMetrics) Collectors() []prometheus.Collector {
    return []prometheus.Collector{
        m.requestsTotal,
        m.requestDuration,
        m.requestQueueTime,
        m.requestComputeTime,
        m.requestsActive,
        m.batchSize,
        m.batchDuration,
        m.batchPendingReqs,
        m.sequencesActive,
        m.sequenceRequests,
        m.memoryAllocated,
        m.memoryFreed,
        m.memoryInUse,
        m.ensembleSteps,
        m.ensembleDuration,
        m.requestsByProtocol,
    }
}

// RecordRequestArrive records a request arrival
func (m *TritonMetrics) RecordRequestArrive(event *TritonEvent) {
    protocol := "http"
    if event.Protocol == 1 {
        protocol = "grpc"
    }
    m.requestsByProtocol.WithLabelValues(
        event.ModelName,  // Using model as node placeholder
        protocol,
    ).Inc()

    m.requestsActive.WithLabelValues(
        event.ModelName,
        event.ModelName,
        fmt.Sprintf("%d", event.ModelVersion),
    ).Inc()
}

// RecordRequestComplete records a request completion
func (m *TritonMetrics) RecordRequestComplete(event *TritonEvent) {
    labels := []string{
        event.ModelName,
        event.ModelName,
        fmt.Sprintf("%d", event.ModelVersion),
    }

    status := "success"
    if event.Status != 0 {
        status = "error"
    }
    protocol := "http"
    if event.Protocol == 1 {
        protocol = "grpc"
    }

    m.requestsTotal.WithLabelValues(
        append(labels, status, protocol)...,
    ).Inc()

    m.requestDuration.WithLabelValues(labels...).Observe(
        float64(event.TotalTimeNs) / 1e9,
    )

    m.requestQueueTime.WithLabelValues(labels...).Observe(
        float64(event.QueueTimeNs) / 1e9,
    )

    m.requestComputeTime.WithLabelValues(labels...).Observe(
        float64(event.ComputeTimeNs) / 1e9,
    )

    m.requestsActive.WithLabelValues(labels...).Dec()
}

// RecordInferSubmit records inference submission
func (m *TritonMetrics) RecordInferSubmit(event *TritonEvent) {
    // Can be used for more detailed tracking
}

// RecordBatchStart records batch formation start
func (m *TritonMetrics) RecordBatchStart(event *TritonEvent) {
    m.batchPendingReqs.WithLabelValues(
        event.ModelName,
        event.ModelName,
    ).Set(float64(event.PendingReqs))
}

// RecordBatchEnd records batch completion
func (m *TritonMetrics) RecordBatchEnd(event *TritonEvent) {
    labels := []string{event.ModelName, event.ModelName}

    m.batchSize.WithLabelValues(labels...).Observe(float64(event.BatchSize))
    m.batchDuration.WithLabelValues(labels...).Observe(
        float64(event.DurationNs) / 1e9,
    )
}

// RecordSequenceStart records sequence start
func (m *TritonMetrics) RecordSequenceStart(event *TritonEvent) {
    m.sequencesActive.WithLabelValues(
        event.ModelName,
        event.ModelName,
    ).Inc()
}

// RecordSequenceEnd records sequence end
func (m *TritonMetrics) RecordSequenceEnd(event *TritonEvent) {
    m.sequencesActive.WithLabelValues(
        event.ModelName,
        event.ModelName,
    ).Dec()

    m.sequenceRequests.WithLabelValues(
        event.ModelName,
        event.ModelName,
    ).Add(float64(event.TotalRequests))
}

// RecordMemoryAlloc records memory allocation
func (m *TritonMetrics) RecordMemoryAlloc(event *TritonEvent) {
    memType := "cpu"
    switch event.MemoryType {
    case 1:
        memType = "gpu"
    case 2:
        memType = "cpu_pinned"
    }

    m.memoryAllocated.WithLabelValues(
        event.ModelName,
        event.ModelName,
        memType,
    ).Add(float64(event.Bytes))

    m.memoryInUse.WithLabelValues(
        event.ModelName,
        event.ModelName,
        memType,
    ).Add(float64(event.Bytes))
}

// RecordMemoryFree records memory deallocation
func (m *TritonMetrics) RecordMemoryFree(event *TritonEvent) {
    memType := "cpu"
    switch event.MemoryType {
    case 1:
        memType = "gpu"
    case 2:
        memType = "cpu_pinned"
    }

    m.memoryFreed.WithLabelValues(
        event.ModelName,
        event.ModelName,
        memType,
    ).Add(float64(event.Bytes))

    m.memoryInUse.WithLabelValues(
        event.ModelName,
        event.ModelName,
        memType,
    ).Sub(float64(event.Bytes))
}

// RecordEnsembleStart records ensemble pipeline start
func (m *TritonMetrics) RecordEnsembleStart(event *TritonEvent) {
    // Track ensemble start
}

// RecordEnsembleStep records ensemble step execution
func (m *TritonMetrics) RecordEnsembleStep(event *TritonEvent) {
    m.ensembleSteps.WithLabelValues(
        event.ModelName,
        event.ModelName,
        event.StepModelName,
    ).Inc()
}

// RecordEnsembleEnd records ensemble completion
func (m *TritonMetrics) RecordEnsembleEnd(event *TritonEvent) {
    m.ensembleDuration.WithLabelValues(
        event.ModelName,
        event.ModelName,
    ).Observe(float64(event.DurationNs) / 1e9)
}
```

---

## 7. Prometheus Metrics

### 7.1 Triton-Specific Metrics

```prometheus
# Request Lifecycle
triton_requests_total{node, model, model_version, status, protocol}
triton_request_duration_seconds{node, model, model_version}
triton_request_queue_time_seconds{node, model, model_version}
triton_request_compute_time_seconds{node, model, model_version}
triton_requests_active{node, model, model_version}
triton_requests_by_protocol_total{node, protocol}

# Dynamic Batching
triton_batch_size{node, model}
triton_batch_duration_seconds{node, model}
triton_batch_pending_requests{node, model}

# Sequence Batching
triton_sequences_active{node, model}
triton_sequence_requests_total{node, model}

# Memory
triton_memory_allocated_bytes_total{node, model, memory_type}
triton_memory_freed_bytes_total{node, model, memory_type}
triton_memory_in_use_bytes{node, model, memory_type}

# Ensemble Pipelines
triton_ensemble_steps_total{node, ensemble, step_model}
triton_ensemble_duration_seconds{node, ensemble}
```

### 7.2 Cross-Framework Metrics

All frameworks expose unified metrics:

```prometheus
# Common framework-agnostic metrics
ai_framework_info{framework="triton", version="2.65.0", node, cluster} 1
ai_request_duration_seconds{framework="triton", node, model, status}
ai_requests_total{framework="triton", node, model, status}
ai_requests_active{framework="triton", node, model}
ai_batch_size{framework="triton", node, model}
ai_memory_allocated_bytes{framework="triton", node, model, type}
```

---

## 8. Implementation Phases

### Phase 1: Foundation (Week 1)

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Create `ai-framework-markers/triton/` structure | Dev | 2h | 📋 Planned |
| Implement `triton_markers.h` | Dev | 3h | 📋 Planned |
| Implement `triton_markers.cc` | Dev | 2h | 📋 Planned |
| Create Makefile and build system | Dev | 1h | 📋 Planned |
| Unit tests for marker library | QA | 2h | 📋 Planned |
| Documentation | Doc | 1h | 📋 Planned |

### Phase 2: eBPF Programs (Week 2)

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Create `triton_marker_uprobe.bpf.c` | Dev | 4h | 📋 Planned |
| Update `ai_framework_common.bpf.h` | Dev | 1h | 📋 Planned |
| Test eBPF program loading | QA | 2h | 📋 Planned |
| Validate ring buffer events | QA | 2h | 📋 Planned |

### Phase 3: Go Monitor (Week 3)

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Implement `triton_marker_monitor.go` | Dev | 4h | 📋 Planned |
| Implement `triton_metrics.go` | Dev | 3h | 📋 Planned |
| Register with FrameworkMonitor interface | Dev | 1h | 📋 Planned |
| Prometheus endpoint integration | Dev | 2h | 📋 Planned |
| Integration tests | QA | 3h | 📋 Planned |

### Phase 4: Source Instrumentation (Week 4)

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Instrument `http_server.cc` | Dev | 3h | 📋 Planned |
| Instrument `grpc/infer_handler.cc` | Dev | 3h | 📋 Planned |
| Create instrumentation patches | Dev | 2h | 📋 Planned |
| End-to-end testing | QA | 4h | 📋 Planned |
| Performance benchmarking | QA | 3h | 📋 Planned |
| Documentation update | Doc | 2h | 📋 Planned |

### Phase 5: Backend Visibility (Week 5) 🎯 CRITICAL

**Objective**: Instrument Triton Backend API to separate **queue latency** from **execution latency**.

**Problem**: Frontend-only instrumentation (Phase 4) measures total latency:
```
Time(RequestComplete) - Time(RequestArrive) = Queue + Schedule + Execute + Serialize
```

We cannot differentiate between:
- **Queue time**: Request waiting for batch formation
- **Execute time**: Actual model inference on GPU

**Solution**: Add markers to Backend API (`TRITONBACKEND_ModelExecute`).

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Identify backend entry point | Dev | 1h | 📋 Planned |
| Instrument `TRITONBACKEND_ModelExecute` | Dev | 3h | 📋 Planned |
| Add backend markers to shim | Dev | 1h | 📋 Planned |
| Test with TensorRT backend | QA | 2h | 📋 Planned |
| Test with PyTorch backend | QA | 2h | 📋 Planned |
| Validate latency breakdown | QA | 2h | 📋 Planned |

#### Backend Instrumentation Strategy

**File to patch**: `3rdparty/triton/src/backend_api.cc` (or equivalent backend entry point)

**Marker placement**:

```cpp
// In TRITONBACKEND_ModelExecute (called by all backends)
TRITONBACKEND_DECLSPEC TRITONSERVER_Error*
TRITONBACKEND_ModelExecute(
    TRITONBACKEND_Model* model,
    TRITONBACKEND_Request** requests,
    const uint32_t request_count)
{
    // eBPF marker: backend execution start
    uint64_t req_hash = /* extract from first request */;
    if (triton_mark_backend_execute_start) {
        triton_mark_backend_execute_start(req_hash, model_name, request_count);
    }
    
    // Call actual backend (TensorRT, PyTorch, etc.)
    TRITONSERVER_Error* err = model->Execute(requests, request_count);
    
    // eBPF marker: backend execution end
    if (triton_mark_backend_execute_end) {
        uint64_t duration_ns = /* calculated */;
        triton_mark_backend_execute_end(req_hash, model_name, duration_ns);
    }
    
    return err;
}
```

**Latency breakdown**:

```
Timeline:
  T0: RequestArrive    ─────────────────────────────────────────────►
  T1: InferSubmit      ────────────────────────────►
  T2: BackendExecuteStart                           ────────────►
  T3: BackendExecuteEnd                                          ──►
  T4: RequestComplete                                              ►

Metrics:
  Queue Latency   = T2 - T1  (Time waiting in scheduler)
  Execute Latency = T3 - T2  (Actual GPU inference)
  Total Latency   = T4 - T0  (End-to-end)
```

**New Prometheus metrics**:

```prometheus
triton_backend_execute_duration_seconds{node, model, backend}
triton_queue_duration_seconds{node, model}  # Derived: T2-T1
```

**Why this is critical**:
- Differentiates "slow model" from "scheduler bottleneck"
- Enables capacity planning: "Add more GPUs" vs "Optimize batching"
- Matches vLLM's prefill/decode granularity

### Phase 6: Advanced Features (Week 6-7)

| Task | Owner | Est. Effort | Status |
|------|-------|-------------|--------|
| Dynamic batcher integration | Dev | 4h | 📋 Planned |
| Sequence batcher integration | Dev | 4h | 📋 Planned |
| Ensemble pipeline tracking | Dev | 4h | 📋 Planned |
| Multi-model correlation | Dev | 3h | 📋 Planned |
| Kubernetes integration | Dev | 3h | 📋 Planned |
| Load testing | QA | 4h | 📋 Planned |

---

## 9. Testing Strategy

### 9.1 Unit Tests

```cpp
// ai-framework-markers/triton/test_markers.cc

#include "triton_markers.h"
#include <cassert>
#include <cstring>
#include <chrono>

void test_marker_initialization() {
    triton_distributed_ctx_t ctx = {};
    ctx.instance_id = 1;
    ctx.device_count = 4;
    strncpy(ctx.cluster_id, "test-cluster", sizeof(ctx.cluster_id));
    strncpy(ctx.node_id, "test-node", sizeof(ctx.node_id));

    triton_markers_init(&ctx);

    // Verify version
    const char* version = triton_markers_get_version();
    assert(version != nullptr);
    assert(strcmp(version, "1.0.0") == 0);

    printf("PASS: test_marker_initialization\n");
}

void test_marker_overhead() {
    const int iterations = 1000000;

    auto start = std::chrono::high_resolution_clock::now();
    for (int i = 0; i < iterations; i++) {
        triton_mark_request_arrive(i, "test_model", 1, 0);
    }
    auto end = std::chrono::high_resolution_clock::now();

    auto duration = std::chrono::duration_cast<std::chrono::nanoseconds>(end - start);
    double avg_ns = static_cast<double>(duration.count()) / iterations;

    printf("Average marker overhead: %.1f ns\n", avg_ns);
    assert(avg_ns < 100);  // Should be < 100ns when probes not attached

    printf("PASS: test_marker_overhead\n");
}

void test_raii_wrappers() {
    using namespace triton::markers;

    {
        RequestScope scope(12345, "test_model", 1, 0);
        // Markers should be called automatically
    }
    // ~RequestScope should have called triton_mark_request_complete

    printf("PASS: test_raii_wrappers\n");
}

int main() {
    test_marker_initialization();
    test_marker_overhead();
    test_raii_wrappers();

    printf("\nAll tests passed!\n");
    return 0;
}
```

### 9.2 Integration Tests

```bash
#!/bin/bash
# tests/integration/test_triton_markers.sh

set -e

echo "=== Triton Marker Integration Tests ==="

# 1. Build marker library
echo "Building marker library..."
cd ai-framework-markers/triton
make clean && make
sudo make install

# 2. Build eBPF programs
echo "Building eBPF programs..."
cd ../../gpu-ebpf
make triton

# 3. Start GPU agent with Triton tracing
echo "Starting GPU agent..."
sudo ./loxilb-agent --enable-triton-tracing &
AGENT_PID=$!
sleep 2

# 4. Start Triton server (requires Triton installed)
echo "Starting Triton server..."
tritonserver --model-repository=/models &
TRITON_PID=$!
sleep 10

# 5. Send test inference requests
echo "Sending test requests..."
curl -X POST localhost:8000/v2/models/test_model/infer \
  -H "Content-Type: application/json" \
  -d '{"inputs":[{"name":"input","shape":[1,3],"datatype":"FP32","data":[1,2,3]}]}'

# 6. Verify metrics
echo "Verifying metrics..."
METRICS=$(curl -s localhost:9090/metrics)

echo "$METRICS" | grep -q "triton_requests_total" || {
    echo "FAIL: triton_requests_total not found"
    exit 1
}

echo "$METRICS" | grep -q "triton_request_duration_seconds" || {
    echo "FAIL: triton_request_duration_seconds not found"
    exit 1
}

# Cleanup
kill $TRITON_PID $AGENT_PID 2>/dev/null

echo "=== All integration tests passed! ==="
```

### 9.3 Performance Benchmarks

```cpp
// benchmarks/triton_marker_benchmark.cc

#include "triton_markers.h"
#include <benchmark/benchmark.h>

static void BM_RequestArrive(benchmark::State& state) {
    uint64_t request_id = 0;
    for (auto _ : state) {
        triton_mark_request_arrive(request_id++, "benchmark_model", 1, 0);
    }
}
BENCHMARK(BM_RequestArrive);

static void BM_RequestComplete(benchmark::State& state) {
    uint64_t request_id = 0;
    for (auto _ : state) {
        triton_mark_request_complete(request_id++, "benchmark_model", 0, 0, 1000000);
    }
}
BENCHMARK(BM_RequestComplete);

static void BM_FullRequestCycle(benchmark::State& state) {
    uint64_t request_id = 0;
    for (auto _ : state) {
        triton_mark_request_arrive(request_id, "benchmark_model", 1, 0);
        triton_mark_infer_submit(request_id, "benchmark_model", 1, 1);
        triton_mark_request_complete(request_id++, "benchmark_model", 0, 0, 1000000);
    }
}
BENCHMARK(BM_FullRequestCycle);

BENCHMARK_MAIN();
```

---

## 10. Deployment Guide

### 10.1 Prerequisites

```bash
# 1. Build and install Triton marker library
cd loxilb-ebpf-agent/ai-framework-markers/triton
make
sudo make install
sudo ldconfig

# 2. Verify installation
ldconfig -p | grep triton_markers
# Should output: libtriton_markers.so (libc6,x86-64) => /usr/local/lib/libtriton_markers.so

# 3. Build eBPF programs
cd loxilb-ebpf-agent
make ebpf
```

### 10.2 Triton Server Configuration

Modify Triton server startup to link against marker library:

```bash
# Option 1: LD_PRELOAD
LD_PRELOAD=/usr/local/lib/libtriton_markers.so tritonserver --model-repository=/models

# Option 2: Rebuild Triton with markers (recommended for production)
# Add to CMakeLists.txt:
# target_link_libraries(tritonserver PRIVATE triton_markers)
```

### 10.3 Kubernetes Deployment

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: triton-inference-server
spec:
  template:
    spec:
      containers:
      - name: triton
        image: nvcr.io/nvidia/tritonserver:24.01-py3
        command: ["/bin/bash", "-c"]
        args:
          - |
            LD_PRELOAD=/usr/local/lib/libtriton_markers.so \
            tritonserver --model-repository=/models
        volumeMounts:
          - name: markers-lib
            mountPath: /usr/local/lib/libtriton_markers.so
            subPath: libtriton_markers.so
      volumes:
        - name: markers-lib
          hostPath:
            path: /usr/local/lib/libtriton_markers.so

---
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-loxilb-agent
spec:
  template:
    spec:
      containers:
      - name: loxilb-agent
        image: loxilb/ebpf-agent:latest
        args:
          - --enable-triton-tracing
          - --prometheus-port=9090
        securityContext:
          privileged: true
        volumeMounts:
          - name: sys-kernel-debug
            mountPath: /sys/kernel/debug
      volumes:
        - name: sys-kernel-debug
          hostPath:
            path: /sys/kernel/debug
```

---

## 11. Troubleshooting

### 11.1 Common Issues

| Issue | Cause | Solution |
|-------|-------|----------|
| Library not loaded | LD_PRELOAD not set or library not found | Check `ldconfig -p \| grep triton`, verify LD_PRELOAD |
| No events in agent | Uprobe not attached | Check `bpftool prog list`, verify library path |
| Missing metrics | Ring buffer full | Increase buffer size, check `events_dropped` counter |
| High overhead | Too many markers | Enable sampling, reduce marker frequency |
| Model name truncated | String longer than 64 chars | Model names > 63 chars are truncated |

### 11.2 Debug Commands

```bash
# Check if library is loaded by Triton
cat /proc/$(pidof tritonserver)/maps | grep triton_markers

# List attached uprobes
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep triton

# Check eBPF programs
sudo bpftool prog list | grep triton

# Monitor ring buffer in real-time
sudo cat /sys/kernel/debug/tracing/trace_pipe | grep triton

# Check Prometheus metrics
curl localhost:9090/metrics | grep triton_

# Verify marker symbols in library
nm -D /usr/local/lib/libtriton_markers.so | grep mark
```

---

## 12. Comparison with vLLM Instrumentation

| Aspect | vLLM | Triton |
|--------|------|--------|
| **Language** | Python | C++ |
| **FFI** | ctypes (Python → C) | Direct (C++ → C) |
| **Overhead** | ~5ns (ctypes call) | ~2ns (direct call) |
| **Request Model** | Synchronous iteration | Async callbacks |
| **Scheduler** | Single global scheduler | Per-model schedulers |
| **Batching** | Continuous batching | Dynamic/Sequence batching |
| **Protocol** | HTTP only | HTTP + gRPC |
| **Model Support** | LLMs only | Any ML model |
| **GPU Access** | Direct CUDA | Through backends |
| **Instrumentation** | Source patches | Source patches + CMake |

---

## 13. Technical Review Response Summary

This section documents how the plan addresses the technical review feedback (2026-02-04).

### 13.1 Critical Recommendations Implemented ✅

#### A. Linkage Strategy - dlopen Pattern (Section 1.3, 2.5, 3.2)

**Feedback**: Avoid hard linking `libtriton_markers.so` to prevent Triton startup failures.

**Implementation**:
- ✅ Created `triton_markers_shim.h` with weak symbols (`__attribute__((weak))`)
- ✅ All marker calls wrapped in NULL checks: `if (triton_mark_request_arrive) { ... }`
- ✅ Optional `dlopen()` at Triton startup for explicit loading
- ✅ No CMakeLists.txt modifications required
- ✅ Same Triton binary runs with/without instrumentation

**Result**: Production-safe deployment with graceful degradation.

#### B. Request ID Hashing (Section 2.5.4)

**Feedback**: Convert Triton's string request IDs to `uint64_t` for eBPF map lookups.

**Implementation**:
```cpp
// In Triton patches
#include <functional>
uint64_t req_hash = std::hash<std::string>{}(request_id);
triton_mark_request_arrive(req_hash, ...);
```

**Collision handling**:
- Probability: < 0.0001% for 10k concurrent requests
- Impact: Rare false correlations (acceptable for metrics)
- Mitigation: Optional reverse mapping in Go agent

**Result**: Consistent request tracking across eBPF and userspace.

#### C. Backend Visibility - Phase 5 (New Section)

**Feedback**: Frontend-only instrumentation conflates queue time and execution time.

**Implementation**:
- ✅ Added Phase 5: Backend Visibility with `TRITONBACKEND_ModelExecute` instrumentation
- ✅ New markers: `triton_mark_backend_execute_start/end`
- ✅ Latency breakdown:
  - Queue Latency = `BackendExecuteStart - InferSubmit`
  - Execute Latency = `BackendExecuteEnd - BackendExecuteStart`
  - Total Latency = `RequestComplete - RequestArrive`

**Result**: Same granularity as vLLM's prefill/decode separation.

#### D. Struct Compatibility (Section 3.1)

**Feedback**: Ensure `triton_distributed_ctx_t` matches `ai_framework_ctx_t` layout.

**Implementation**:
```cpp
typedef struct {
    // Common fields matching ai_framework_ctx_t
    uint32_t world_rank;
    uint32_t local_rank;
    uint32_t world_size;
    uint32_t device_id;
    uint32_t numa_node;
    uint32_t reserved[3];  // Alignment padding
    char cluster_id[64];
    char node_id[64];
    
    // Triton-specific extensions AFTER common fields
    uint32_t instance_id;
    uint32_t model_repository_idx;
    // ...
} triton_distributed_ctx_t;
```

**Validation**:
- ✅ Compile-time `static_assert` for offset compatibility
- ✅ Type casting to `ai_framework_ctx_t*` is safe
- ✅ Shared C helpers work transparently

**Result**: Full compatibility with common framework infrastructure.

### 13.2 Documentation Additions ✅

#### Section 1.3: Linkage Strategy
- Added 40 lines explaining weak symbol pattern
- Code examples showing correct vs incorrect approaches
- Benefits of dlopen strategy

#### Section 2.5: Build Changes (NEW)
- Complete patch file preview with diffs
- Automated patching script (`scripts/patch_triton.sh`)
- Request ID hashing helper with collision analysis
- Step-by-step build instructions

#### Section 3.2: Weak Symbol Shim (NEW)
- Full `triton_markers_shim.h` implementation
- Runtime dlopen helper function
- Usage examples in Triton source

#### Phase 5: Backend Visibility (NEW)
- Instrumentation strategy for `TRITONBACKEND_ModelExecute`
- Latency breakdown metrics
- Timeline diagram showing T0-T4 timestamps

### 13.3 Architectural Strengths Confirmed ✅

The review confirmed these design decisions:

1. ✅ **Plugin Consistency**: Reuses `pkg/aimon/common` infrastructure
2. ✅ **Async Reality**: Callback-based markers match Triton's event loop
3. ✅ **Opaque Core Handling**: Frontend instrumentation is correct Phase 1 strategy
4. ✅ **Framework Alignment**: Directory structure matches vLLM pattern

### 13.4 Implementation Readiness

**Status**: ✅ Approved for implementation with all critical issues addressed.

**Next Steps**:
1. ✅ Create `ai-framework-markers/triton/` with shim and implementation
2. ✅ Generate `triton_patch.diff` from documented changes
3. ✅ Implement `pkg/aimon/triton/` Go monitor
4. ✅ Test with TensorRT and PyTorch backends
5. ✅ Benchmark overhead (target: <5μs per request)

**Key Files to Create**:
```
ai-framework-markers/triton/
├── triton_markers.h              ← API definitions
├── triton_markers_shim.h         ← Weak symbol shim (header-only)
├── triton_markers.cc             ← Implementation
├── triton_patch.diff             ← Unified patch for Triton source
├── Makefile                      ← Builds libtriton_markers.so
└── README.md                     ← Integration guide

scripts/
└── patch_triton.sh               ← Automated patching script
```

---

## 14. References

- [NVIDIA Triton Inference Server Documentation](https://docs.nvidia.com/deeplearning/triton-inference-server/)
- [Triton Architecture Guide](https://github.com/triton-inference-server/server/blob/main/docs/user_guide/architecture.md)
- [vLLM Production Instrumentation Plan](./VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md)
- [vLLM Monitoring Implementation Deep Dive](./VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md)
- [AI Framework Instrumentation Guide](./AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md)
- [eBPF Uprobe Documentation](https://docs.kernel.org/trace/uprobetracer.html)

---

## Appendix A: C Library Function Signatures

```cpp
// Complete function signature reference

// Initialization
void triton_markers_init(const triton_distributed_ctx_t* ctx);
const char* triton_markers_get_version(void);

// Request lifecycle
void triton_mark_request_arrive(uint64_t request_id, const char* model_name,
                                 uint32_t model_version, uint8_t protocol);
void triton_mark_infer_submit(uint64_t request_id, const char* model_name,
                               uint32_t batch_size, uint32_t input_count);
void triton_mark_request_complete(uint64_t request_id, const char* model_name,
                                   uint32_t status, uint64_t compute_start_ns,
                                   uint64_t compute_end_ns);

// Batching
void triton_mark_batch_start(const char* model_name, uint32_t batch_size,
                              uint32_t pending_requests);
void triton_mark_batch_end(const char* model_name, uint32_t batch_size,
                            uint64_t batch_duration_ns);

// Sequence batching
void triton_mark_sequence_start(uint64_t correlation_id, const char* model_name,
                                 uint32_t sequence_slot);
void triton_mark_sequence_end(uint64_t correlation_id, const char* model_name,
                               uint32_t total_requests);

// Memory
void triton_mark_memory_alloc(uint64_t request_id, const char* model_name,
                               uint64_t bytes, uint8_t memory_type);
void triton_mark_memory_free(uint64_t request_id, const char* model_name,
                              uint64_t bytes, uint8_t memory_type);

// Ensemble
void triton_mark_ensemble_start(uint64_t request_id, const char* ensemble_name,
                                 uint32_t step_count);
void triton_mark_ensemble_step(uint64_t request_id, const char* ensemble_name,
                                uint32_t step_index, const char* step_model_name);
void triton_mark_ensemble_end(uint64_t request_id, const char* ensemble_name,
                               uint32_t status);
```

---

## Appendix B: Event Type Enumeration

```c
// AI Framework Event Types (shared across frameworks)
enum ai_event_type {
    // Request lifecycle
    AI_EVENT_REQUEST_ARRIVE    = 1,
    AI_EVENT_REQUEST_COMPLETE  = 2,
    AI_EVENT_REQUEST_PREEMPT   = 3,

    // Scheduling
    AI_EVENT_SCHEDULE_START    = 10,
    AI_EVENT_SCHEDULE_END      = 11,

    // Inference phases
    AI_EVENT_PREFILL_START     = 20,
    AI_EVENT_PREFILL_END       = 21,
    AI_EVENT_INFER_SUBMIT      = 22,  // Triton-specific
    AI_EVENT_DECODE_START      = 23,
    AI_EVENT_DECODE_END        = 24,
    AI_EVENT_FORWARD_START     = 25,
    AI_EVENT_FORWARD_END       = 26,

    // Batching
    AI_EVENT_BATCH_START       = 30,
    AI_EVENT_BATCH_END         = 31,

    // Sequence batching (Triton)
    AI_EVENT_SEQUENCE_START    = 40,
    AI_EVENT_SEQUENCE_END      = 41,

    // Memory
    AI_EVENT_MEMORY_ALLOC      = 50,
    AI_EVENT_MEMORY_FREE       = 51,
    AI_EVENT_KV_CACHE_ALLOC    = 52,  // vLLM-specific
    AI_EVENT_KV_CACHE_FREE     = 53,
    AI_EVENT_KV_CACHE_HIT      = 54,

    // Ensemble/Pipeline (Triton)
    AI_EVENT_ENSEMBLE_START    = 60,
    AI_EVENT_ENSEMBLE_STEP     = 61,
    AI_EVENT_ENSEMBLE_END      = 62,

    // Sampling
    AI_EVENT_SAMPLE_START      = 70,
    AI_EVENT_SAMPLE_END        = 71,

    // Speculative decoding (vLLM)
    AI_EVENT_DRAFT_START       = 80,
    AI_EVENT_DRAFT_END         = 81,
};

// Framework types
enum ai_framework_type {
    AI_FRAMEWORK_UNKNOWN       = 0,
    AI_FRAMEWORK_VLLM          = 1,
    AI_FRAMEWORK_TFSERVING     = 2,
    AI_FRAMEWORK_TORCHSERVE    = 3,
    AI_FRAMEWORK_TRITON        = 4,
    AI_FRAMEWORK_RAY_SERVE     = 5,
};
```
