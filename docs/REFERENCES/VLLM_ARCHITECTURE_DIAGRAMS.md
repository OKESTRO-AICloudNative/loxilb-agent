# vLLM Monitoring Architecture Diagrams

This document provides visual representations of the enhanced loxilb-ebpf-agent architecture for vLLM monitoring.

---

## 1. System Overview - High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────────────────────┐
│                              AI/ML Infrastructure                                   │
│                                                                                     │
│  ┌─────────────────────────────────────────────────────────────────────────────┐   │
│  │                         Client Applications                                 │   │
│  │  (Python scripts, Web apps, Jupyter notebooks)                              │   │
│  └──────────────────────────────┬──────────────────────────────────────────────┘   │
│                                 │ HTTP/REST                                        │
│                                 ▼                                                   │
│  ┌─────────────────────────────────────────────────────────────────────────────┐   │
│  │                    vLLM OpenAI API Server                                   │   │
│  │  • FastAPI endpoints                                                        │   │
│  │  • Request validation                                                       │   │
│  │  • Token streaming                                                          │   │
│  └──────────────────────────────┬──────────────────────────────────────────────┘   │
│                                 │                                                   │
│                ┌────────────────┴────────────────┐                                 │
│                │ VLLM_OBSERVABILITY_ENABLE=1     │                                 │
│                │ (Lightweight instrumentation)    │                                 │
│                └────────────────┬────────────────┘                                 │
│                                 ▼                                                   │
│  ┌─────────────────────────────────────────────────────────────────────────────┐   │
│  │                         vLLM LLMEngine                                      │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  InputProcessor                                                      │  │   │
│  │  │  • Tokenization                                                      │  │   │
│  │  │  • Prompt formatting                                                 │  │   │
│  │  │  🔍 TRACE: request_arrival                                           │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  Scheduler                                                           │  │   │
│  │  │  • Request queuing (FCFS, priority)                                 │  │   │
│  │  │  • Batch formation (continuous batching)                            │  │   │
│  │  │  • Preemption logic                                                 │  │   │
│  │  │  🔍 TRACE: batch_formed, request_preempted                          │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  KVCacheManager                                                      │  │   │
│  │  │  • Block allocation/deallocation                                    │  │   │
│  │  │  • Prefix cache lookup                                              │  │   │
│  │  │  • Memory pressure handling                                         │  │   │
│  │  │  🔍 TRACE: kv_alloc, kv_free, prefix_cache_hit                      │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  Worker (GPU Execution)                                              │  │   │
│  │  │  • Model runner                                                      │  │   │
│  │  │  • CUDAGraph dispatcher                                             │  │   │
│  │  │  • Output sampling                                                   │  │   │
│  │  │  🔍 TRACE: prefill_start, decode_step                               │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  └──────────────────────────────┬──────────────────────────────────────────────┘   │
│                                 │                                                   │
│                                 │ Shared Memory IPC                                │
│                                 │ /dev/shm/vllm_events_<pid>                       │
│                                 ▼                                                   │
│  ┌─────────────────────────────────────────────────────────────────────────────┐   │
│  │                     vLLM Event Ring Buffer                                  │   │
│  │  [Header: magic, version, write_offset, read_offset]                       │   │
│  │  [Events: request_arrival, batch_formed, kv_alloc, ...]                    │   │
│  └──────────────────────────────┬──────────────────────────────────────────────┘   │
│                                 │ Memory-mapped read                               │
│                                 ▼                                                   │
└─────────────────────────────────┼───────────────────────────────────────────────────┘
                                  │
                                  │
┌─────────────────────────────────┼───────────────────────────────────────────────────┐
│                                 │                                                   │
│                                 ▼                                                   │
│  ┌─────────────────────────────────────────────────────────────────────────────┐   │
│  │                   loxilb-ebpf-agent (Go)                                    │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  VLLMMonitor                                                         │  │   │
│  │  │  • Shared memory reader                                             │  │   │
│  │  │  • Request state tracker (map[request_id]*RequestState)            │  │   │
│  │  │  • Event correlation                                                 │  │   │
│  │  │  • Metrics aggregation                                              │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  CUDAUprobeMonitor (Enhanced)                                        │  │   │
│  │  │  • Kernel launch interception                                       │  │   │
│  │  │  • Request context correlation                                      │  │   │
│  │  │  • Kernel name resolution                                           │  │   │
│  │  │  • Per-request GPU metrics                                          │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  NVMLMonitor                                                         │  │   │
│  │  │  • Device metrics (util, temp, power)                               │  │   │
│  │  │  • Health scoring                                                    │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  AnomalyDetector                                                     │  │   │
│  │  │  • Baseline calculation (p95 over 7d)                               │  │   │
│  │  │  • Multi-signal analysis                                            │  │   │
│  │  │  • Root cause diagnosis                                             │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  │                                                                             │   │
│  │  ┌──────────────────────────────────────────────────────────────────────┐  │   │
│  │  │  Exporters                                                           │  │   │
│  │  │  • PrometheusExporter (30+ metrics)                                │  │   │
│  │  │  • gRPCExporter (health API)                                        │  │   │
│  │  │  • OpenTelemetryExporter (distributed traces)                      │  │   │
│  │  └──────────────────────────────────────────────────────────────────────┘  │   │
│  └──────────────────────────────┬──────────────────────────────────────────────┘   │
│                                 │                                                   │
└─────────────────────────────────┼───────────────────────────────────────────────────┘
                                  │
                    ┌─────────────┴─────────────┐
                    │                           │
                    ▼                           ▼
    ┌───────────────────────┐       ┌─────────────────────┐
    │  Prometheus           │       │  Jaeger             │
    │  • Scrape :9090       │       │  • OTLP traces      │
    │  • Alert manager      │       │  • Span correlation │
    └───────────┬───────────┘       └─────────────────────┘
                │
                ▼
    ┌───────────────────────┐
    │  Grafana              │
    │  • vLLM dashboard     │
    │  • Real-time alerts   │
    └───────────────────────┘
```

---

## 2. Request Flow - Detailed Trace

```
Time    Component           Event                       Data Captured
─────────────────────────────────────────────────────────────────────────────
0ms     API Server         HTTP POST /v1/completions
                           ↓
5ms     LLMEngine          🔍 request_arrival          • request_id: "abc-123"
                           • Tokenization              • num_prompt_tokens: 128
                           • Create Request object     • max_tokens: 100
                                                       • sampling_params: {...}
                           ↓
15ms    Scheduler          Check KV cache availability
                           • Queue state: waiting=5, running=8
                           • Available blocks: 250/1000
                           ↓
20ms    KVCacheManager     🔍 kv_alloc                 • request_id: "abc-123"
                           • Prefix cache lookup       • num_blocks_requested: 16
                           • Allocate new blocks       • prefix_blocks_reused: 4
                                                       • cache_hit_rate: 25%
                           ↓
25ms    Scheduler          🔍 batch_formed             • request_ids: ["abc-123", "def-456"]
                           • Batch composition         • batch_size: 2
                           • Dispatch to Worker        • phase: "prefill"
                           ↓
30ms    Worker             🔍 prefill_start            • request_id: "abc-123"
                           • Prepare input_ids         • num_tokens: 128
                           • Set request context       • device_id: 0
                           ↓
32ms    CUDA Runtime       cudaMalloc(size=2MB)        🔍 CUDA_EVENT_MALLOC
        (eBPF Uprobe)      • Allocate input buffer     • allocation_addr: 0x7f8c...
                                                       • size_bytes: 2097152
                                                       • request_id: "abc-123" (from TLS)
                           ↓
35ms    CUDA Runtime       cudaMemcpy(H→D, 512KB)      🔍 CUDA_EVENT_MEMCPY_H2D
        (eBPF Uprobe)      • Transfer input tokens     • bytes_transferred: 524288
                                                       • duration_ns: 250000
                           ↓
40ms    CUDA Runtime       cudaLaunchKernel()          🔍 CUDA_EVENT_KERNEL_LAUNCH
        (eBPF Uprobe)      • Kernel: flash_fwd_kernel  • kernel_addr: 0x7f9a...
                           • Grid: (8,1,1)             • kernel_name: "flash_fwd_kernel<128,8>"
                           • Block: (128,1,1)          • request_id: "abc-123"
                                                       • grid_dim: {8,1,1}
                                                       • block_dim: {128,1,1}
                           ↓
42ms    GPU Kernel         Attention computation       (85ms execution)
        (hardware)         • 128 tokens × 128 tokens
                           • 32 attention heads
                           ↓
127ms   CUDA Runtime       cudaDeviceSynchronize()     🔍 CUDA_EVENT_DEVICE_SYNC
        (eBPF Uprobe)      • Wait for kernel           • duration_ns: 85000000
                                                       • request_id: "abc-123"
                           ↓
135ms   CUDA Runtime       cudaLaunchKernel()          🔍 CUDA_EVENT_KERNEL_LAUNCH
        (eBPF Uprobe)      • Kernel: fused_mlp_kernel  • kernel_name: "fused_mlp_kernel"
                           • Feed-forward network      • duration_ns: 42000000
                           ↓
180ms   Worker             🔍 prefill_end              • request_id: "abc-123"
                           • First token generated     • prefill_latency_ms: 150
                           • Update KV cache           • first_token_id: 2563
                           ↓
185ms   Scheduler          🔍 batch_formed             • request_ids: ["abc-123", ...]
                           • Switch to decode phase    • batch_size: 8
                                                       • phase: "decode"
                           ↓
190ms   Worker             🔍 decode_step              • request_id: "abc-123"
                           • Generate token #2         • token_id: 1045
                                                       • is_stop: false
                           ↓
195ms   CUDA Runtime       cudaLaunchKernel()          🔍 CUDA_EVENT_KERNEL_LAUNCH
        (eBPF Uprobe)      • Kernel: flash_fwd_kernel  • kernel_name: "flash_fwd_kernel<128,1>"
                           • Single token attention    • duration_ns: 35000000
                           ↓
230ms   Worker             🔍 decode_step              • request_id: "abc-123"
                           • Generate token #3         • token_id: 1678
                           ↓
... (repeat decode steps until max_tokens or stop token)
                           ↓
1200ms  Worker             Stop condition met
                           • Generated 25 tokens
                           ↓
1205ms  KVCacheManager     🔍 kv_free                  • request_id: "abc-123"
                           • Release blocks            • num_blocks_freed: 16
                           ↓
1210ms  LLMEngine          🔍 request_complete         • request_id: "abc-123"
                           • Detokenization            • total_tokens: 153 (128+25)
                           • Prepare response          • total_latency_ms: 1205
                                                       • prefill_latency_ms: 150
                                                       • decode_latency_avg_ms: 42
                           ↓
1215ms  API Server         HTTP 200 OK
                           • Streaming response complete
```

---

## 3. Data Flow - Metric Generation

```
┌─────────────────────────────────────────────────────────────────────────┐
│                        vLLM Process (PID 12345)                         │
│                                                                         │
│  Python Thread                          CUDA Context Thread            │
│  ────────────────                       ───────────────────            │
│  │                                      │                              │
│  │ 1. Request arrives                  │                              │
│  │    request_id = "abc-123"           │                              │
│  │    ↓                                 │                              │
│  │ 2. Emit to shared memory            │                              │
│  │    event_exporter.emit({            │                              │
│  │      "event_type": "request_arrival"│                              │
│  │      "request_id": "abc-123"        │                              │
│  │      "timestamp_ns": 1234567890     │                              │
│  │    })                                │                              │
│  │    ↓                                 │                              │
│  │    Write to /dev/shm/vllm_events    │                              │
│  │    [Ring buffer append]             │                              │
│  │                                      │                              │
│  │ 3. Set thread-local context         │                              │
│  │    libvllm_context.set_request_id(  │                              │
│  │      "abc-123"                       │                              │
│  │    )                                 │ 4. cudaLaunchKernel()        │
│  │    ↓                                 │    ↓                         │
│  │    [TLS variable updated]           │    eBPF Uprobe intercepts    │
│  │                                      │    ↓                         │
│  │                                      │    Read TLS: request_id      │
│  │                                      │    ↓                         │
│  │                                      │    Submit to ring buffer     │
│  │                                      │    {                         │
│  │                                      │      event_type: KERNEL_LAUNCH
│  │                                      │      request_id: "abc-123"  │
│  │                                      │      kernel_addr: 0x7f9a... │
│  │                                      │    }                         │
└──┼──────────────────────────────────────┼─────────────────────────────┘
   │                                      │
   │ Shared Memory IPC                    │ eBPF Ring Buffer
   │                                      │
   ▼                                      ▼
┌──────────────────────────────────────────────────────────────────────────┐
│                      loxilb-ebpf-agent (Go)                              │
│                                                                          │
│  VLLMMonitor Thread             CUDAUprobeMonitor Thread                │
│  ───────────────────            ────────────────────────                │
│  │                              │                                        │
│  │ 5. Poll shared memory        │ 6. Poll eBPF ring buffer              │
│  │    events = reader.Read()    │    events = ringbuf.Read()            │
│  │    ↓                          │    ↓                                  │
│  │ 7. Process events             │ 8. Process events                    │
│  │    for event in events:       │    for event in events:               │
│  │      state = getRequestState( │      if event.request_id != "":      │
│  │        event.request_id       │        state = getRequestState(      │
│  │      )                         │          event.request_id           │
│  │      ↓                          │        )                            │
│  │      switch event.type:        │        state.kernels.append(event)  │
│  │        case REQUEST_ARRIVAL:   │      ↓                               │
│  │          state.arrival_time    │    Calculate kernel stats           │
│  │        case PREFILL_START:     │    • Total duration                 │
│  │          state.prefill_start   │    • Per-kernel breakdown           │
│  │        ...                      │                                     │
│  │                                │                                      │
│  │ 9. Aggregate metrics (5s)      │ 10. Update kernel metrics           │
│  │    ↓                            │     ↓                               │
│  │    vllmMetrics.Update()        │     cudaMetrics.Update()            │
│  └──┬─────────────────────────────┴─┬───────────────────────────────────┘
│     │                               │
│     └─────────────┬─────────────────┘
│                   │
│                   ▼
│  ┌─────────────────────────────────────────────────────────────────┐
│  │  PrometheusExporter                                             │
│  │  • vllm_request_count{...}                                      │
│  │  • vllm_request_latency_ms{...}                                 │
│  │  • vllm_cuda_kernel_duration_ms{kernel="flash_fwd",...}         │
│  │  • gpu_agent_cuda_alloc_count{...}                              │
│  └──┬──────────────────────────────────────────────────────────────┘
│     │ HTTP :9090/metrics
└─────┼──────────────────────────────────────────────────────────────┘
      │
      ▼
┌─────────────────────────────────────────────────────────────────────────┐
│  Prometheus Server (scrapes every 5s)                                  │
│                                                                         │
│  11. Scrape metrics                                                     │
│      GET http://agent:9090/metrics                                     │
│      ↓                                                                  │
│  12. Store in TSDB                                                      │
│      • Time-series data                                                │
│      • Retention: 15 days                                              │
│      ↓                                                                  │
│  13. Evaluate alert rules                                              │
│      IF vllm_kv_cache_usage_percent > 95                               │
│        THEN alert(VLLMKVCacheExhausted)                                │
└──────────────────────────────┬──────────────────────────────────────────┘
                               │
                               ▼
                  ┌────────────────────────┐
                  │  Grafana Dashboard     │
                  │  • Request throughput  │
                  │  • Latency breakdown   │
                  │  • KV cache status     │
                  │  • Per-kernel metrics  │
                  └────────────────────────┘
```

---

## 4. Troubleshooting Workflow

```
┌─────────────────────────────────────────────────────────────────────────┐
│                    Operator Observes Issue                              │
│                  "vLLM requests are slow"                               │
└──────────────────────────────┬──────────────────────────────────────────┘
                               │
                               ▼
              ┌────────────────────────────────┐
              │ Step 1: Check Grafana Dashboard│
              └────────────────┬───────────────┘
                               │
                ┌──────────────┴───────────────┐
                │                              │
                ▼                              ▼
  ┌─────────────────────────┐    ┌──────────────────────────┐
  │ Metrics Look Normal     │    │ Metrics Show Anomaly     │
  │ • p50 latency: 85ms     │    │ • p50 latency: 250ms ⚠️  │
  │ • Throughput: 120 req/s │    │ • Throughput: 45 req/s ⚠️│
  │ • GPU util: 92%         │    │ • GPU util: 65%          │
  └─────────────────────────┘    └──────────────┬───────────┘
                                                │
                                                ▼
                              ┌──────────────────────────────┐
                              │ Step 2: Identify Slow Request│
                              │ • Sort by latency            │
                              │ • Top offender: "abc-123"    │
                              │   Latency: 2500ms            │
                              └──────────────┬───────────────┘
                                             │
                                             ▼
                              ┌──────────────────────────────┐
                              │ Step 3: Drill Down           │
                              │ • Click request_id "abc-123" │
                              │ • View phase breakdown:      │
                              │   - Prefill: 2100ms ⚠️       │
                              │   - Decode avg: 45ms ✓       │
                              └──────────────┬───────────────┘
                                             │
                                             ▼
                              ┌──────────────────────────────┐
                              │ Step 4: Analyze Kernels      │
                              │ • flash_fwd_kernel: 1950ms ⚠️│
                              │ • fused_mlp_kernel: 120ms ✓  │
                              │                              │
                              │ Diagnosis:                   │
                              │ • Sequence length: 8192 tok  │
                              │ • Expected: 512 tok          │
                              │ • Attention O(n²) complexity │
                              └──────────────┬───────────────┘
                                             │
                                             ▼
                              ┌──────────────────────────────┐
                              │ Step 5: Check Correlated Data│
                              │ • GPU memory: 22GB/24GB      │
                              │ • KV cache: 87% used         │
                              │ • GPU temp: 78°C ✓           │
                              │ • PCIe throughput: Normal ✓  │
                              └──────────────┬───────────────┘
                                             │
                                             ▼
                              ┌──────────────────────────────┐
                              │ Step 6: Root Cause           │
                              │                              │
                              │ User sent extremely long     │
                              │ prompt (8192 tokens).        │
                              │                              │
                              │ Recommendation:              │
                              │ 1. Set max_model_len=2048    │
                              │ 2. Add input validation      │
                              │ 3. Consider chunking long    │
                              │    prompts                   │
                              └──────────────┬───────────────┘
                                             │
                                             ▼
                              ┌──────────────────────────────┐
                              │ Step 7: Implement Fix        │
                              │ • Update vLLM config         │
                              │ • Deploy & monitor           │
                              │ • Validate improvement       │
                              └──────────────────────────────┘

Total Time: 5 minutes
(vs. hours without monitoring)
```

---

## 5. Deployment Topology - Kubernetes

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         Kubernetes Cluster                              │
│                                                                         │
│  ┌────────────────────────────────────────────────────────────────┐    │
│  │  Namespace: vllm-production                                    │    │
│  │                                                                 │    │
│  │  ┌──────────────────────────────────────────────────────────┐  │    │
│  │  │  Deployment: vllm-llama-7b                               │  │    │
│  │  │  replicas: 3                                             │  │    │
│  │  │                                                           │  │    │
│  │  │  ┌─────────────────────┐  ┌─────────────────────┐       │  │    │
│  │  │  │  Pod: vllm-1        │  │  Pod: vllm-2        │  ...  │  │    │
│  │  │  │                     │  │                     │       │  │    │
│  │  │  │  ┌───────────────┐ │  │  ┌───────────────┐ │       │  │    │
│  │  │  │  │ vllm-container│ │  │  │ vllm-container│ │       │  │    │
│  │  │  │  │ • GPU: 1      │ │  │  │ • GPU: 1      │ │       │  │    │
│  │  │  │  │ • Env:        │ │  │  │ • Env:        │ │       │  │    │
│  │  │  │  │   VLLM_OBS=1  │ │  │  │   VLLM_OBS=1  │ │       │  │    │
│  │  │  │  │ • Volume:     │ │  │  │ • Volume:     │ │       │  │    │
│  │  │  │  │   /dev/shm    │ │  │  │   /dev/shm    │ │       │  │    │
│  │  │  │  └───────┬───────┘ │  │  └───────┬───────┘ │       │  │    │
│  │  │  │          │ Shared  │  │          │ Shared  │       │  │    │
│  │  │  │          │ Memory  │  │          │ Memory  │       │  │    │
│  │  │  │          ↓         │  │          ↓         │       │  │    │
│  │  │  │    /dev/shm/       │  │    /dev/shm/       │       │  │    │
│  │  │  │    vllm_events_*   │  │    vllm_events_*   │       │  │    │
│  │  │  └─────────────────────┘  └─────────────────────┘       │  │    │
│  │  └──────────────────────────────────────────────────────────┘  │    │
│  └─────────────────────────────────────────────────────────────────┘    │
│                                                                         │
│  ┌─────────────────────────────────────────────────────────────────┐    │
│  │  DaemonSet: loxilb-ebpf-agent                                  │    │
│  │  • Runs on every GPU node                                      │    │
│  │                                                                 │    │
│  │  ┌────────────────────────┐  ┌────────────────────────┐        │    │
│  │  │  Node: gpu-node-1      │  │  Node: gpu-node-2      │   ...  │    │
│  │  │                        │  │                        │        │    │
│  │  │  ┌──────────────────┐  │  │  ┌──────────────────┐  │        │    │
│  │  │  │ agent-pod        │  │  │  │ agent-pod        │  │        │    │
│  │  │  │ • hostNetwork    │  │  │  │ • hostNetwork    │  │        │    │
│  │  │  │ • hostPID        │  │  │  │ • hostPID        │  │        │    │
│  │  │  │ • privileged     │  │  │  │ • privileged     │  │        │    │
│  │  │  │                  │  │  │  │                  │  │        │    │
│  │  │  │ Monitors:        │  │  │  │ Monitors:        │  │        │    │
│  │  │  │ • vllm-1 PID     │  │  │  │ • vllm-2 PID     │  │        │    │
│  │  │  │ • /host/dev/shm  │  │  │  │ • /host/dev/shm  │  │        │    │
│  │  │  │ • eBPF uprobes   │  │  │  │ • eBPF uprobes   │  │        │    │
│  │  │  │                  │  │  │  │                  │  │        │    │
│  │  │  │ Exports:         │  │  │  │ Exports:         │  │        │    │
│  │  │  │ • :9090/metrics  │  │  │  │ • :9090/metrics  │  │        │    │
│  │  │  │ • :50051 (gRPC)  │  │  │  │ • :50051 (gRPC)  │  │        │    │
│  │  │  └──────────────────┘  │  │  └──────────────────┘  │        │    │
│  │  └────────────────────────┘  └────────────────────────┘        │    │
│  └─────────────────────────────────────────────────────────────────┘    │
│                                                                         │
│  ┌─────────────────────────────────────────────────────────────────┐    │
│  │  Namespace: monitoring                                          │    │
│  │                                                                 │    │
│  │  ┌──────────────────┐  ┌──────────────────┐  ┌──────────────┐  │    │
│  │  │  Prometheus      │  │  Grafana         │  │  Alertmanager│  │    │
│  │  │  • Scrape agents │  │  • Dashboards    │  │  • Alerts    │  │    │
│  │  │  • Store metrics │  │  • Visualize     │  │  • Notify    │  │    │
│  │  │  • Eval alerts   │  │  • Query         │  │  • Escalate  │  │    │
│  │  └──────────────────┘  └──────────────────┘  └──────────────┘  │    │
│  └─────────────────────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## Legend

```
🔍  = Observability event (traced by loxilb-ebpf-agent)
⚠️  = Anomaly/Alert condition
✓   = Normal/Expected value
→   = Data flow direction
├─  = Component relationship
```

---

**Document Version:** 1.0  
**Last Updated:** January 28, 2026  
**Related Docs:** 
- [VLLM_MONITORING_ENHANCEMENT_PLAN.md](./VLLM_MONITORING_ENHANCEMENT_PLAN.md)
- [VLLM_MONITORING_SUMMARY.md](./VLLM_MONITORING_SUMMARY.md)
