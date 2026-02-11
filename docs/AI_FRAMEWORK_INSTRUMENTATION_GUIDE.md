# AI Framework eBPF Instrumentation Guide

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Active |
| Author | LoxiLB Team |
| Date | 2026-02-03 |
| Audience | Framework Developers, Platform Engineers |

---

## 1. Overview

This guide provides a comprehensive framework for integrating eBPF-based monitoring into AI inference frameworks using a standardized approach. The architecture supports multiple frameworks including vLLM, TensorFlow Serving, PyTorch Serve, NVIDIA Triton, and custom inference engines.

### 1.1 Design Principles

1. **Zero-overhead when disabled**: Marker functions are noop stubs; cost only when eBPF probes attached
2. **Framework-agnostic**: Common patterns applicable to any AI serving system
3. **Language-agnostic**: Supports Python, C++, Java, Go, Rust
4. **Production-safe**: Graceful degradation if marker libraries unavailable
5. **Minimal intrusion**: <50 lines of code changes per framework file

---

## 2. Architecture Overview

### 2.1 Component Stack

```
┌─────────────────────────────────────────────────────────────────────────┐
│                     AI Framework Process                                │
│                                                                         │
│  ┌───────────────────────────────────────────────────────────────────┐  │
│  │         Framework Code (vLLM, TFServing, TorchServe, etc.)        │  │
│  │                                                                   │  │
│  │         import markers  OR  #include "framework_markers.h"        │  │
│  │         markers.mark_request_start(...)                           │  │
│  └───────────────────────────┬───────────────────────────────────────┘  │
│                              │ FFI (ctypes/JNI/cgo)                     │
│                              ▼                                          │
│  ┌───────────────────────────────────────────────────────────────────┐  │
│  │      libframework_markers.so (Noop C Functions)                   │  │
│  │                                                                   │  │
│  │      framework_mark_request_start(...) __attribute__((noinline))  │  │
│  │      framework_mark_batch_process(...) __attribute__((noinline))  │  │
│  │      framework_mark_inference_start(...) __attribute__((noinline))   │
│  └───────────────────────────────────────────────────────────────────┘  │
└───────────────────────────────┼─────────────────────────────────────────┘
                                │ eBPF Uprobe
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                        Kernel Space (eBPF)                              │
│                                                                         │
│  ┌───────────────────────────────────────────────────────────────────┐  │
│  │  framework_trace.bpf.c                                            │  │
│  │                                                                   │  │
│  │  SEC("uprobe/framework_mark_request_start")                       │  │
│  │  SEC("uprobe/framework_mark_batch_process")                       │  │
│  │  SEC("uprobe/framework_mark_inference_start")                     │  │
│  │                                                                   │  │
│  │  Ring Buffer: ai_framework_events (1MB per CPU)                   │  │
│  └───────────────────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼ Userspace Polling
┌─────────────────────────────────────────────────────────────────────────┐
│                      loxilb-ebpf-agent (Go)                             │
│                                                                         │
│  ┌──────────────────┐   ┌──────────────────┐   ┌────────────────────┐   │
│  │ FrameworkMonitor │──▶│ EventCorrelator  │──▶│ PrometheusExporter │   │
│  │ (Plugin)         │   │ (PID→Request)    │   │ (:9090/metrics)    │   │
│  └──────────────────┘   └──────────────────┘   └────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────┘
```

### 2.2 Directory Structure

```
loxilb-ebpf-agent/
├── ai-framework-markers/          ← Framework marker libraries
│   ├── common/
│   │   ├── marker_common.h        ← Shared infrastructure
│   │   ├── marker_common.c
│   │   └── Makefile.common
│   ├── vllm/                      ← vLLM markers
│   │   ├── vllm_markers.h
│   │   ├── vllm_markers.c
│   │   ├── vllm_markers.py        ← Python bindings
│   │   ├── Makefile
│   │   └── README.md
│   ├── tensorflow-serving/        ← TensorFlow Serving markers
│   │   ├── tfserving_markers.h
│   │   ├── tfserving_markers.cc
│   │   ├── Makefile
│   │   └── README.md
│   └── torchserve/                ← PyTorch Serve markers
│       ├── torchserve_markers.h
│       ├── torchserve_markers.c
│       ├── torchserve_markers.py
│       ├── Makefile
│       └── README.md
│
├── gpu-ebpf/
│   ├── programs/
│   │   ├── ai_framework_common.bpf.h    ← Shared eBPF structures
│   │   ├── vllm_phase_trace.bpf.c       ← vLLM-specific eBPF
│   │   ├── tfserving_trace.bpf.c        ← TFServing-specific eBPF
│   │   └── torchserve_trace.bpf.c       ← TorchServe-specific eBPF
│   └── userspace/
│       └── ai_framework_loader.c         ← Dynamic eBPF loader
│
└── pkg/
    └── aimon/                            ← Go framework monitors
        ├── common/
        │   ├── monitor_interface.go      ← Plugin interface
        │   ├── event_correlator.go
        │   └── metrics_registry.go
        ├── vllm/
        │   ├── vllm_monitor.go
        │   ├── vllm_events.go
        │   └── vllm_metrics.go
        ├── tfserving/
        │   └── ...
        └── torchserve/
            └── ...
```

---

## 3. Common Marker Library Interface

### 3.1 Shared Data Structures

All frameworks share a common context structure:

```c
// ai-framework-markers/common/marker_common.h

#ifndef AI_FRAMEWORK_MARKER_COMMON_H
#define AI_FRAMEWORK_MARKER_COMMON_H

#include <stdint.h>

// Common distributed context
typedef struct {
    uint32_t world_rank;              // Process rank in distributed setting
    uint32_t world_size;              // Total number of processes
    uint32_t device_id;               // GPU/accelerator device ID
    uint32_t tensor_parallel_rank;    // Tensor parallelism rank
    uint32_t pipeline_parallel_rank;  // Pipeline parallelism rank
    uint32_t data_parallel_rank;      // Data parallelism rank
    char cluster_id[64];              // Cluster identifier
    char node_id[64];                 // Node/host identifier
} ai_framework_ctx_t;

// Common marker types (extendable by frameworks)
enum ai_marker_type {
    // Request lifecycle (1-9)
    AI_MARKER_REQUEST_ARRIVE = 1,
    AI_MARKER_REQUEST_COMPLETE = 2,
    AI_MARKER_REQUEST_PREEMPT = 3,
    AI_MARKER_REQUEST_ERROR = 4,
    
    // Batch/scheduling (10-19)
    AI_MARKER_BATCH_START = 10,
    AI_MARKER_BATCH_END = 11,
    AI_MARKER_SCHEDULE_START = 12,
    AI_MARKER_SCHEDULE_END = 13,
    
    // Inference execution (20-29)
    AI_MARKER_INFERENCE_START = 20,
    AI_MARKER_INFERENCE_END = 21,
    AI_MARKER_PREFILL_START = 22,
    AI_MARKER_PREFILL_END = 23,
    AI_MARKER_DECODE_START = 24,
    AI_MARKER_DECODE_END = 25,
    
    // Cache/memory (30-39)
    AI_MARKER_CACHE_ALLOC = 30,
    AI_MARKER_CACHE_FREE = 31,
    AI_MARKER_CACHE_HIT = 32,
    AI_MARKER_CACHE_MISS = 33,
    
    // Sampling/postprocessing (40-49)
    AI_MARKER_SAMPLE_START = 40,
    AI_MARKER_SAMPLE_END = 41,
    
    // Framework-specific (100+)
    AI_MARKER_FRAMEWORK_SPECIFIC = 100,
};

// Initialization function (all frameworks must implement)
void ai_framework_markers_init(const ai_framework_ctx_t* ctx);

// Common utility functions
void ai_marker_get_timestamp(uint64_t* timestamp_ns);
uint32_t ai_marker_get_thread_id(void);

#endif
```

### 3.2 Marker Function Pattern

All marker functions follow this pattern:

```c
// Marker implementation pattern
#define DEFINE_MARKER_FUNC(name, ...) \
    void __attribute__((noinline, used)) \
    framework_mark_##name(__VA_ARGS__) { \
        __asm__ __volatile__("" ::: "memory"); \
    }

// Example usage
DEFINE_MARKER_FUNC(request_start, uint64_t request_id)
DEFINE_MARKER_FUNC(batch_process, uint32_t batch_size, uint32_t tokens)
```

---

## 4. Framework Integration Steps

### 4.1 Step 1: Create Marker Library

#### 4.1.1 C/C++ Header File

```c
// ai-framework-markers/yourframework/yourframework_markers.h

#ifndef YOURFRAMEWORK_MARKERS_H
#define YOURFRAMEWORK_MARKERS_H

#include "../common/marker_common.h"

#ifdef __cplusplus
extern "C" {
#endif

// Initialize markers (call once at startup)
void yourframework_markers_init(const ai_framework_ctx_t* ctx);

// Request lifecycle markers
void yourframework_mark_request_arrive(uint64_t request_id, uint32_t input_size);
void yourframework_mark_request_complete(uint64_t request_id, uint32_t output_size, uint32_t status);

// Batch processing markers
void yourframework_mark_batch_start(uint32_t batch_size);
void yourframework_mark_batch_end(uint32_t batch_size, uint32_t processed_items);

// Inference markers
void yourframework_mark_inference_start(uint64_t request_id, uint32_t input_tokens);
void yourframework_mark_inference_end(uint64_t request_id, uint64_t duration_ns);

// Cache markers (if applicable)
void yourframework_mark_cache_alloc(uint64_t request_id, uint64_t bytes);
void yourframework_mark_cache_free(uint64_t request_id, uint64_t bytes);

#ifdef __cplusplus
}
#endif

#endif
```

#### 4.1.2 Implementation File

```c
// ai-framework-markers/yourframework/yourframework_markers.c

#include "yourframework_markers.h"
#include <string.h>

static __thread ai_framework_ctx_t g_ctx = {0};
static __thread int g_initialized = 0;

void yourframework_markers_init(const ai_framework_ctx_t* ctx) {
    if (ctx) {
        memcpy(&g_ctx, ctx, sizeof(ai_framework_ctx_t));
        g_initialized = 1;
    }
}

// Marker implementations (all are noops with noinline attribute)
void __attribute__((noinline, used))
yourframework_mark_request_arrive(uint64_t request_id, uint32_t input_size) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_request_complete(uint64_t request_id, uint32_t output_size, uint32_t status) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_batch_start(uint32_t batch_size) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_batch_end(uint32_t batch_size, uint32_t processed_items) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_inference_start(uint64_t request_id, uint32_t input_tokens) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_inference_end(uint64_t request_id, uint64_t duration_ns) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_cache_alloc(uint64_t request_id, uint64_t bytes) {
    __asm__ __volatile__("" ::: "memory");
}

void __attribute__((noinline, used))
yourframework_mark_cache_free(uint64_t request_id, uint64_t bytes) {
    __asm__ __volatile__("" ::: "memory");
}
```

#### 4.1.3 Makefile

```makefile
# ai-framework-markers/yourframework/Makefile

include ../common/Makefile.common

LIB_NAME = yourframework_markers
LIB_SO = lib$(LIB_NAME).so
SRCS = yourframework_markers.c
OBJS = $(SRCS:.c=.o)

CFLAGS += -I../common -fPIC -O2 -Wall
LDFLAGS += -shared

all: $(LIB_SO)

$(LIB_SO): $(OBJS)
	$(CC) $(LDFLAGS) -o $@ $^

%.o: %.c
	$(CC) $(CFLAGS) -c -o $@ $<

clean:
	rm -f $(OBJS) $(LIB_SO)

install:
	install -d $(DESTDIR)/usr/local/lib
	install -m 755 $(LIB_SO) $(DESTDIR)/usr/local/lib/
	ldconfig

.PHONY: all clean install
```

### 4.2 Step 2: Create Language Bindings

#### 4.2.1 Python Bindings

```python
# ai-framework-markers/yourframework/yourframework_markers.py

import ctypes
import os
from functools import lru_cache
from typing import Optional

@lru_cache(maxsize=1)
def _get_marker_lib() -> Optional[ctypes.CDLL]:
    """Load the marker library."""
    lib_paths = [
        "libyourframework_markers.so",
        "/usr/local/lib/libyourframework_markers.so",
        os.path.join(os.path.dirname(__file__), "libyourframework_markers.so"),
    ]
    
    for path in lib_paths:
        try:
            return ctypes.CDLL(path)
        except OSError:
            continue
    return None

def mark_request_arrive(request_id: int, input_size: int) -> bool:
    """Mark request arrival."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.yourframework_mark_request_arrive(
        ctypes.c_uint64(request_id),
        ctypes.c_uint32(input_size)
    )
    return True

def mark_batch_start(batch_size: int) -> bool:
    """Mark batch processing start."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.yourframework_mark_batch_start(ctypes.c_uint32(batch_size))
    return True

# Add more bindings...
```

### 4.3 Step 3: Create eBPF Programs

```c
// gpu-ebpf/programs/yourframework_trace.bpf.c

#include <linux/types.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include "ai_framework_common.bpf.h"

// Event structure
struct yourframework_event {
    u64 timestamp_ns;
    u32 pid;
    u32 tid;
    u8 event_type;
    
    union {
        struct {
            u64 request_id;
            u32 input_size;
        } request_arrive;
        
        struct {
            u32 batch_size;
        } batch_start;
        
        // Add more event types...
    } data;
};

// Ring buffer for events
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 20);  // 1MB
} yourframework_events SEC(".maps");

// Uprobe for request arrival
SEC("uprobe/yourframework_mark_request_arrive")
int BPF_UPROBE(trace_request_arrive, u64 request_id, u32 input_size)
{
    struct yourframework_event *event;
    
    event = bpf_ringbuf_reserve(&yourframework_events, sizeof(*event), 0);
    if (!event)
        return 0;
    
    event->timestamp_ns = bpf_ktime_get_ns();
    event->pid = bpf_get_current_pid_tgid() >> 32;
    event->tid = bpf_get_current_pid_tgid();
    event->event_type = AI_MARKER_REQUEST_ARRIVE;
    
    event->data.request_arrive.request_id = request_id;
    event->data.request_arrive.input_size = input_size;
    
    bpf_ringbuf_submit(event, 0);
    return 0;
}

// Uprobe for batch start
SEC("uprobe/yourframework_mark_batch_start")
int BPF_UPROBE(trace_batch_start, u32 batch_size)
{
    struct yourframework_event *event;
    
    event = bpf_ringbuf_reserve(&yourframework_events, sizeof(*event), 0);
    if (!event)
        return 0;
    
    event->timestamp_ns = bpf_ktime_get_ns();
    event->pid = bpf_get_current_pid_tgid() >> 32;
    event->tid = bpf_get_current_pid_tgid();
    event->event_type = AI_MARKER_BATCH_START;
    
    event->data.batch_start.batch_size = batch_size;
    
    bpf_ringbuf_submit(event, 0);
    return 0;
}

// Add more uprobes...

char LICENSE[] SEC("license") = "GPL";
```

### 4.4 Step 4: Implement Go Monitor

```go
// pkg/aimon/yourframework/yourframework_monitor.go

package yourframework

import (
    "github.com/prometheus/client_golang/prometheus"
    "loxilb-ebpf-agent/pkg/aimon/common"
)

type YourFrameworkMonitor struct {
    config *common.MonitorConfig
    
    // Prometheus metrics
    requestDuration *prometheus.HistogramVec
    batchSize       *prometheus.GaugeVec
    // Add more metrics...
}

func NewYourFrameworkMonitor(config *common.MonitorConfig) *YourFrameworkMonitor {
    return &YourFrameworkMonitor{
        config: config,
        requestDuration: prometheus.NewHistogramVec(
            prometheus.HistogramOpts{
                Name: "yourframework_request_duration_seconds",
                Help: "Request duration in seconds",
            },
            []string{"node", "device_id", "status"},
        ),
        batchSize: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "yourframework_batch_size",
                Help: "Current batch size",
            },
            []string{"node", "device_id"},
        ),
    }
}

func (m *YourFrameworkMonitor) GetFrameworkName() string {
    return "yourframework"
}

func (m *YourFrameworkMonitor) Initialize() error {
    // Register Prometheus metrics
    prometheus.MustRegister(m.requestDuration, m.batchSize)
    return nil
}

func (m *YourFrameworkMonitor) ProcessEvent(event *common.AIFrameworkEvent) error {
    switch event.EventType {
    case common.AI_MARKER_REQUEST_ARRIVE:
        // Handle request arrival
    case common.AI_MARKER_BATCH_START:
        // Handle batch start
        m.batchSize.WithLabelValues(event.NodeID, event.DeviceID).Set(float64(event.Data.BatchSize))
    // Add more cases...
    }
    return nil
}

func (m *YourFrameworkMonitor) LoadEBPFPrograms() error {
    // Load eBPF programs using libbpf-go
    // Attach uprobes to libyourframework_markers.so
    return nil
}

// Implement remaining FrameworkMonitor interface methods...
```

---

## 5. Framework-Specific Examples

### 5.1 vLLM (Python + ctypes)

See [VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md](./VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md) for complete implementation.

### 5.2 TensorFlow Serving (C++)

```cpp
// In TensorFlow Serving codebase
#include "tfserving_markers.h"

void ServableState::HandleRequest(const PredictRequest& request) {
    // Mark request arrival
    tfserving_mark_request_arrive(
        request.request_id(),
        request.inputs_size()
    );
    
    // Process request...
    auto status = predictor_->Predict(request, &response);
    
    // Mark completion
    tfserving_mark_request_complete(
        request.request_id(),
        response.outputs_size(),
        status.code()
    );
}
```

### 5.3 PyTorch Serve (Python + Java)

```python
# In TorchServe handler
from torchserve import markers

class MyModelHandler(BaseHandler):
    def handle(self, data, context):
        request_id = context.request_id
        
        # Mark inference start
        markers.mark_inference_start(request_id, len(data))
        
        # Run inference
        output = self.model(data)
        
        # Mark inference end
        markers.mark_inference_end(request_id, time.time_ns() - start)
        
        return output
```

---

## 6. Best Practices

### 6.1 Marker Placement

1. **Request Boundaries**: Always mark request arrival and completion
2. **Batch Operations**: Mark batch formation and execution
3. **Critical Sections**: Mark expensive operations (inference, cache ops)
4. **Error Paths**: Mark failures with appropriate status codes

### 6.2 Performance Considerations

1. **Minimize String Operations**: Use integer IDs instead of strings in hot paths
2. **Avoid Loops**: Prefer batch-level markers over per-item loops
3. **Cache Conversions**: Pre-compute marker arguments when possible
4. **Test Overhead**: Benchmark with/without eBPF attached

### 6.3 Naming Conventions

- **Functions**: `framework_mark_<action>_<phase>`
- **Libraries**: `libframework_markers.so`
- **eBPF Programs**: `framework_trace.bpf.c`
- **Go Packages**: `pkg/aimon/framework/`

---

## 7. Testing Checklist

- [ ] Marker library compiles without errors
- [ ] Library can be loaded dynamically
- [ ] Markers don't crash when library unavailable
- [ ] eBPF programs compile with clang
- [ ] Uprobes attach successfully
- [ ] Events appear in ring buffer
- [ ] Go monitor receives events
- [ ] Prometheus metrics exported
- [ ] Overhead is <5% with eBPF attached
- [ ] Overhead is <0.1% without eBPF attached

---

## 8. Troubleshooting

### 8.1 Library Loading Issues

```bash
# Check if library is in search path
ldconfig -p | grep yourframework_markers

# Set LD_LIBRARY_PATH
export LD_LIBRARY_PATH=/usr/local/lib:$LD_LIBRARY_PATH

# Verify library symbols
nm -D /usr/local/lib/libyourframework_markers.so
```

### 8.2 eBPF Attachment Issues

```bash
# List attached probes
sudo bpftool prog list | grep yourframework

# Check uprobe definitions
sudo cat /sys/kernel/debug/tracing/uprobe_events

# Manually attach for testing
sudo bpftrace -e 'uprobe:/usr/local/lib/libyourframework_markers.so:yourframework_mark_request_arrive { printf("Called!\n"); }'
```

---

## 9. References

- [vLLM Production Instrumentation Plan](./VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md)
- [eBPF Uprobe Documentation](https://docs.kernel.org/trace/uprobetracer.html)
- [libbpf Bootstrap Guide](https://nakryiko.com/posts/libbpf-bootstrap/)
- [Prometheus Go Client](https://github.com/prometheus/client_golang)

---

## Appendix A: Framework Support Matrix

| Framework | Status | Language | Complexity | Estimated Effort |
|-----------|--------|----------|------------|------------------|
| vLLM | ✅ In Progress | Python | Medium | 2-3 weeks |
| TensorFlow Serving | 🔜 Planned | C++ | High | 3-4 weeks |
| PyTorch Serve | 🔜 Planned | Python/Java | Medium | 2-3 weeks |
| NVIDIA Triton | 🔜 Planned | C++ | High | 3-4 weeks |
| Ray Serve | 🔜 Planned | Python | Medium | 2-3 weeks |
| Seldon Core | 🔴 Future | Python/Go | Medium | 2-3 weeks |
| KServe | 🔴 Future | Python/Go | Medium | 2-3 weeks |

---

**Document End**
