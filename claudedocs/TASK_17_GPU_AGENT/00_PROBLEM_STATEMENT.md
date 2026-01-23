# **Customer Pain Points in LLM Observability**

### **1. The Correlation Gap (BIGGEST PAIN POINT)**

**Problem:** vLLM metrics and GPU metrics live in separate worlds.

```
vLLM Prometheus Metrics:          NVIDIA DCGM Metrics:
├─ vllm:num_requests_running      ├─ gpu_utilization: 85%
├─ vllm:num_requests_waiting      ├─ gpu_memory_used: 32GB
├─ vllm:time_to_first_token       ├─ gpu_temperature: 78°C
└─ vllm:time_per_output_token     └─ gpu_power_usage: 320W

❓ Which vLLM request is using which GPU?
❓ Why is request #12345 slow - queueing, GPU, or CPU?
❓ Which conversation is consuming 10GB of KV cache?
❓ GPU utilization is 85% but queue is growing - why?
```

**Customer Impact:**
- **Can't troubleshoot:** "Request is slow" → no way to correlate with GPU throttling
- **Can't optimize routing:** Don't know which GPU has capacity for new request
- **Can't bill accurately:** Multiple tenants share vLLM, but can't track per-tenant GPU usage

---

### **2. Intelligent Load Balancing is Blind**

**Scenario:** You have 4 GPU nodes running vLLM, and loxilb needs to route incoming requests.

**What vLLM metrics tell you:**
```
Node 1: vllm:num_requests_waiting = 5
Node 2: vllm:num_requests_waiting = 3  ← Route here?
Node 3: vllm:num_requests_waiting = 4
Node 4: vllm:num_requests_waiting = 2  ← Or here?
```

**What vLLM metrics DON'T tell you:**
```
Node 2: 
  ✅ Queue=3 (looks good)
  ❌ GPU memory: 78GB/80GB (about to OOM!)
  ❌ KV cache: 95% full (will evict soon)
  ❌ GPU throttling: 60% due to temperature

Node 4:
  ✅ Queue=2 (looks best)
  ✅ GPU memory: 45GB/80GB (plenty of space)
  ✅ KV cache: 60% full
  ❌ But: Wrong model loaded (Llama-70B, not Llama-13B)
```

**Pain Point:** vLLM queue depth is a **terrible proxy** for routing decisions. You need:
- **Real-time GPU memory availability** (not current usage)
- **KV cache capacity** (for request with long context)
- **GPU health state** (throttling, ECC errors)
- **Model identity** (which model is loaded on which GPU)

---

### **3. Heterogeneous Hardware Chaos**

**Customer Setup:**
```
Production Cluster:
├─ 2x H100 (80GB) - for large context requests
├─ 4x A100 (40GB) - for normal inference
├─ 2x L40S (48GB) - overflow capacity
└─ 8x AWS Trainium (NPU) - cost optimization
```

**Pain Points:**

**a) No Unified Monitoring:**
- NVIDIA: Use DCGM, NVML
- AWS Trainium: Use custom CloudWatch metrics
- Intel Gaudi: Use Synapse profiler
- **Customer has 3+ different monitoring stacks**

**b) Can't Compare Performance:**
```
Request latency = 150ms

Is this good or bad?
├─ On H100: Bad (should be 80ms)
├─ On A100: Normal
├─ On Trainium: Good (usually 200ms)
└─ ❓ How to set SLO across hardware types?
```

**c) Routing Decisions:**
```
Request arrives with 32K context:
├─ H100: Can handle, but expensive ($$$)
├─ A100 40GB: Will OOM
├─ Trainium: No model loaded
└─ ❓ Which hardware should handle this?
```

**Customer Need:** Hardware-agnostic metrics that enable **intelligent routing** based on:
- Request characteristics (context length, model, tenant)
- Hardware capabilities (memory, performance profile)
- Real-time availability (not just "is GPU alive?")

---

### **4. The "Black Box" Problem**

**Customer:** "Our p99 latency is 500ms, but p50 is only 100ms. What's wrong?"

**vLLM metrics show:**
```
vllm:request_prompt_tokens = 2000
vllm:request_generation_tokens = 150
vllm:time_to_first_token (p99) = 450ms  ← High!
```

**What vLLM CAN'T tell you:**
```
❓ Was request waiting in queue? (450ms * 100% queue time?)
❓ Was GPU busy with other request? (GPU contention?)
❓ Was GPU throttling due to temperature? (Hardware issue?)
❓ Was PCIe bus saturated? (Data transfer bottleneck?)
❓ Was CPU busy tokenizing? (CPU bottleneck?)
❓ Was KV cache evicted and reloaded? (Cache thrashing?)
```

**Customer Need:** Request-level tracing across **entire stack**:
```
Request #12345:
├─ HTTP arrival: 0ms
├─ Queue wait: 50ms  ← Normal
├─ GPU memory alloc: 5ms
├─ Prefill on GPU: 150ms  ← Too high!
│   └─ GPU throttling detected: 80°C → 70% power limit
├─ Decode: 80ms
└─ Total: 285ms
```

---

### **5. Multi-Tenancy & Cost Allocation Nightmare**

**Scenario:** SaaS LLM platform with 100 customers sharing GPU cluster.

**Pain Points:**

**a) No Per-Tenant GPU Tracking:**
```
vLLM shows:
├─ Total requests: 1000/sec
├─ Total GPU usage: 7 x A100 @ 80%
└─ ❓ How much GPU did Customer X consume?

For billing, need:
├─ Customer A: 2000 GPU-seconds, $50
├─ Customer B: 5000 GPU-seconds, $125
└─ ❓ vLLM has no concept of "tenant"
```

**b) No Quota Enforcement:**
```
Customer C sends huge context (100K tokens):
├─ Consumes 20GB of KV cache
├─ Starves other customers
└─ ❓ How to prevent one tenant from hogging GPU memory?
```

**c) No Fairness Visibility:**
```
Customer D complains: "My requests are slow!"

Need to prove:
├─ Your fair share: 10% of GPU cluster
├─ Your actual usage: 12% (over quota)
├─ Other customers: Within quota
└─ ❓ vLLM metrics can't show per-tenant breakdown
```

---

### **6. Capacity Planning Guesswork**

**Customer:** "Should we add more GPUs?"

**Current Approach (BAD):**
```
Check vLLM metrics:
├─ Queue length growing: ✅ Need more capacity
└─ Scale up GPU cluster

Result: Spend $50K on 2x H100
Outcome: Queue still growing! 😱

Root cause: CPU bottleneck, not GPU!
```

**What They Needed to Know:**
```
Bottleneck Analysis:
├─ GPU utilization: 60% (NOT bottleneck)
├─ CPU utilization: 95% (BOTTLENECK!)
├─ Queue wait time: 200ms average
├─ GPU execution time: 80ms average
└─ Decision: Add CPU cores, not GPUs
```

**Customer Need:** **Bottleneck attribution** to make smart scaling decisions:
- Scale GPU if: GPU execution time is high
- Scale CPU if: GPU utilization is low but queue is full
- Scale memory if: OOM events or KV cache evictions
- Optimize model if: GPU utilization is high but throughput is low

---

### **7. Troubleshooting Latency Regressions**

**Scenario:** "Latency was 100ms yesterday, now it's 300ms. What changed?"

**vLLM metrics only show symptoms:**
```
Yesterday:
├─ p50 latency: 100ms
├─ Queue depth: 2-5
└─ Throughput: 500 req/s

Today:
├─ p50 latency: 300ms  ← WORSE!
├─ Queue depth: 15-20  ← WORSE!
└─ Throughput: 200 req/s  ← WORSE!
```

**Root cause possibilities (CAN'T see in vLLM):**
```
1. GPU-level:
   ├─ GPU throttling (temperature, power limit)
   ├─ ECC errors causing retries
   ├─ PCIe link degradation
   └─ GPU memory fragmentation

2. System-level:
   ├─ Another process using GPU (model training job)
   ├─ NVLink bandwidth contention
   ├─ NUMA issues (CPU-GPU affinity)
   └─ Driver bug or firmware issue

3. Workload-level:
   ├─ Larger average context length
   ├─ More concurrent requests per GPU
   └─ Different request mix (more prefill vs decode)
```

**Customer Need:** **Time-series correlation** of vLLM metrics + GPU metrics to identify regressions.

---

## **Summary: Why Existing Solutions Don't Work**

| Solution | What It Provides | What It's Missing |
|----------|------------------|-------------------|
| **vLLM Prometheus** | Application-level queue, throughput, latency | ❌ GPU-level correlation<br>❌ Per-request GPU tracking<br>❌ Hardware health<br>❌ Multi-tenant attribution |
| **NVIDIA DCGM** | Device-level utilization, memory, temperature | ❌ Process/request correlation<br>❌ vLLM awareness<br>❌ Per-tenant tracking<br>❌ Real-time routing data |
| **Combining Both** | Both datasets available | ❌ No correlation key<br>❌ High latency (polling)<br>❌ Manual analysis required<br>❌ Can't use for routing |

---

## **The Real Value Proposition**

Your eBPF-based agent solves the **correlation gap** by tracking:

```
Request ID (from loxilb) 
    ↓
vLLM Conversation ID (from sockproxy)
    ↓  
PID/TID (vLLM worker process)
    ↓
GPU Memory Allocation (eBPF kprobe)
    ↓
CUDA Kernel Execution (eBPF kprobe)
    ↓
GPU Device State (NVML)
```

**This enables:**

1. **Intelligent Load Balancing**
   - Route to GPU with actual capacity (not just low queue)
   - Consider KV cache availability for long-context requests
   - Avoid GPUs that are throttling or about to OOM

2. **Request-Level Troubleshooting**
   - Trace single request from HTTP → vLLM → GPU → response
   - Identify bottleneck: queue vs GPU vs CPU vs memory
   - Per-request latency breakdown with GPU-level detail

3. **Multi-Tenant Fairness**
   - Track GPU usage per conversation/tenant
   - Enforce quotas on GPU memory consumption
   - Accurate billing based on actual GPU usage

4. **Hardware-Agnostic Routing**
   - Unified metrics across NVIDIA, AMD, NPU
   - Route based on capabilities + availability
   - Performance normalization across hardware types

5. **Proactive Optimization**
   - Detect GPU throttling before SLO breach
   - Predict OOM and preemptively reroute
   - Identify capacity bottlenecks (GPU vs CPU vs memory)

**This is your differentiation: You're not just collecting metrics, you're enabling intelligent, real-time decisions that vLLM + DCGM alone cannot support.**