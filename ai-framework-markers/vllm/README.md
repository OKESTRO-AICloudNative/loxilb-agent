# vLLM Marker Library

Lightweight marker functions for eBPF-based observability of vLLM inference workloads.

## Overview

This library provides noop marker functions that serve as uprobe attachment points for eBPF programs. When eBPF probes are not attached, the overhead is approximately 5 nanoseconds per call.

## Building

```bash
make
```

## Installing

```bash
sudo make install
```

This installs:
- `/usr/local/lib/libvllm_markers.so`
- `/usr/local/include/ai-framework-markers/vllm/vllm_markers.h`

## Usage

### From Python (vLLM)

```python
from vllm import markers

# Initialize once at startup
markers.init_markers()

# Use throughout code
markers.mark_schedule_start(running_requests=10, waiting_requests=5)
markers.mark_prefill_start(request_id="uuid-string", num_tokens=100)
```

### From C/C++

```c
#include <ai-framework-markers/vllm/vllm_markers.h>

// Initialize
vllm_markers_init(NULL);

// Use markers
vllm_mark_hello(0xDEADBEEF, 0);
vllm_mark_schedule_start(10, 5);
```

## Marker Functions

| Category | Functions |
|----------|-----------|
| Hello/Debug | `vllm_mark_hello` |
| Request Lifecycle | `vllm_mark_request_arrive`, `vllm_mark_request_complete`, `vllm_mark_request_preempt` |
| Scheduling | `vllm_mark_schedule_start`, `vllm_mark_schedule_end` |
| Execution | `vllm_mark_prefill_start/end`, `vllm_mark_decode_start/end` |
| Model Forward | `vllm_mark_forward_start/end`, `vllm_mark_attention_start/end` |
| KV Cache | `vllm_mark_kv_cache_alloc`, `vllm_mark_kv_cache_free`, `vllm_mark_kv_cache_hit` |
| Sampling | `vllm_mark_sample_start`, `vllm_mark_sample_end` |
| Speculative | `vllm_mark_draft_start`, `vllm_mark_draft_end` |

## Testing

```bash
make test
```

## Version History

- **v1.1.0**: Updated `schedule_start` signature, added `preempted_requests` to `schedule_end`
- **v1.0.0**: Initial release with 27 marker functions
