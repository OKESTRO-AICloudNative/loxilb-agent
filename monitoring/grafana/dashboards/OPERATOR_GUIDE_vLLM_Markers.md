# vLLM Marker Monitoring Dashboard - Operator Guide

**Dashboard**: vLLM Marker Monitoring  
**UID**: `vllm-markers`  
**Target User**: AI Infrastructure Operators & ML Engineers  
**Purpose**: Deep lifecycle tracking of vLLM inference pipeline stages using marker-based instrumentation

---

## 📋 What This Dashboard Shows

This dashboard provides **microscopic visibility** into vLLM's internal inference pipeline using marker-based instrumentation. Think of it like an X-ray machine for your LLM serving - you can see exactly what's happening inside each request, from the moment it's scheduled to the final token being sampled.

**What makes this different from vLLM Inference Dashboard?**

| Feature | vLLM Inference Dashboard | vLLM Markers Dashboard |
|---------|--------------------------|------------------------|
| **Data source** | vLLM's built-in metrics | Custom eBPF markers |
| **Granularity** | Request-level (prefill, decode) | Stage-level (schedule, prefill, decode, forward, sample) |
| **Best for** | Production monitoring | Performance debugging |
| **Overhead** | Very low | Low to moderate |
| **Detail level** | 2 stages | 5 stages |

**Use vLLM Inference Dashboard when**: You need production monitoring, SLO tracking, operational overview

**Use vLLM Markers Dashboard when**: You need to debug performance issues, optimize pipeline stages, understand bottlenecks

---

## 🎯 Understanding vLLM Inference Pipeline

### The 5-Stage Lifecycle

Every LLM inference request goes through these stages:

```
User Question: "What is the capital of France?"

1. SCHEDULE (0.1-1ms)
   ↓ Scheduler decides when to process this request
   
2. PREFILL (100-500ms)  
   ↓ Process entire input prompt: "What is the capital of France?"
   ↓ Output: First token ready
   
3. DECODE (repeat for each token)
   ↓ Generate next token: "The"
   ↓ Generate next token: "capital" 
   ↓ Generate next token: "of"
   ↓ Generate next token: "France"
   ↓ Generate next token: "is"
   ↓ Generate next token: "Paris"
   
4. FORWARD (within each decode iteration)
   ↓ GPU computes: Run transformer layers
   
5. SAMPLE (within each decode iteration)
   ↓ CPU picks: Select next token from probabilities
```

**Total time**: Schedule + Prefill + (Decode × num_output_tokens)

**Example calculation**:
- Schedule: 0.5ms
- Prefill: 200ms (process input)
- Decode: 30ms × 10 tokens = 300ms
- **Total**: ~500ms

---

## 🔬 Marker-Based Instrumentation Explained

### What are markers?

**Markers** are lightweight instrumentation points inserted into vLLM's code using eBPF (extended Berkeley Packet Filter). They capture timing data at critical pipeline stages without modifying vLLM's source code.

**Analogy**: Like putting sensors on a race car to measure acceleration, speed, braking at different points on the track.

**How it works**:
```python
# Inside vLLM (conceptual)
@marker("schedule_start")
def schedule_request(request):
    # ... scheduling logic ...
    @marker("schedule_end")
    
@marker("prefill_start")
def prefill(request):
    # ... prefill logic ...
    @marker("prefill_end")
```

**Benefits**:
- ✅ **No vLLM modifications** needed
- ✅ **Low overhead** (< 1% performance impact)
- ✅ **Detailed timing** for each stage
- ✅ **Request-level tracking** (trace individual requests)

**Limitations**:
- ⚠️ Requires eBPF support (Linux kernel 4.18+)
- ⚠️ Slightly higher overhead than built-in metrics
- ⚠️ More complex to set up

---

## 📊 Dashboard Sections

### Section 1: **🎯 vLLM Request Overview**
High-level request statistics

### Section 2: **⏱️ Latency Metrics (Schedule → Prefill → Decode → Forward → Sample)**
Detailed timing for each pipeline stage

### Section 3: **📈 Request Rate**
Traffic patterns and throughput

---

## 🎯 Section 1: vLLM Request Overview

### 1. **Total Requests** (Big Number, Top Left)
**What it shows**: Total number of inference requests processed since markers were enabled

**How to read it**:
- Cumulative counter
- Resets when monitoring agent restarts
- Should continuously increase when serving traffic

**What's normal**:
- **Development**: 0-1000
- **Production (low traffic)**: 1,000-100,000
- **Production (high traffic)**: 100,000-1,000,000+

**Problem indicators**:
- ⚠️ **Not increasing**: No traffic or markers not working
- ⚠️ **Much lower than expected**: Missing requests (instrumentation issue)
- ⚠️ **Reset to 0**: Monitoring agent restarted

**Action if stuck at 0**:
1. ✅ Verify vLLM is receiving traffic
2. ✅ Check marker instrumentation is loaded
3. ✅ Review agent logs for errors
4. ✅ Validate Python environment has marker library

---

### 2. **Active Requests** (Big Number, Top Center-Left)
**What it shows**: Requests currently being processed (in-flight)

**How to read it**:
- Shows concurrent request processing
- Each request counted from schedule_start to final sample_end
- Higher value = More parallel processing

**What's normal**:
- **Batch size 16**: 5-20 active requests
- **Batch size 32**: 10-40 active requests
- **Batch size 64**: 20-80 active requests

**Relationship to batch size**:
```
If batch_size = 32:
- Active requests typically 0.5x to 1.5x batch size
- Below 16: Underutilized (not enough traffic)
- 16-48: Healthy (good batching)
- Above 48: Queueing (requests waiting)
```

**Problem indicators**:
- ⚠️ **Always 0**: No active processing
- ⚠️ **Continuously growing**: Requests not completing (leak or stuck)
- ⚠️ **Much higher than batch size**: Queue building up
- ⚠️ **Very low despite traffic**: Poor batching efficiency

**Action if continuously growing**:
1. ✅ Check **Schedule Waiting** metric - Are requests stuck in queue?
2. ✅ Review vLLM logs for errors
3. ✅ Check GPU health in **GPU Overview Dashboard**
4. ✅ Look for stuck requests in logs

---

### 3. **Schedule Running** (Big Number, Top Center-Right)
**What it shows**: Requests currently in the schedule phase

**How to read it**:
- Usually very small (0-5)
- Schedule phase is fast (< 1ms typically)
- Large numbers indicate scheduler bottleneck

**What's normal**:
- **0-2**: Healthy
- **2-5**: Slightly backed up
- **> 5**: Scheduler struggling

**Problem indicators**:
- 🚨 **> 10**: Scheduler bottleneck
- ⚠️ **Always > 5**: CPU-bound scheduling

**Why scheduling might be slow**:
- Complex scheduling policy
- Too many requests to schedule
- CPU bottleneck
- Inefficient scheduler implementation

**Action if > 10**:
1. ✅ Check **Schedule Latency Percentiles** - How long is scheduling taking?
2. ✅ Review vLLM scheduler configuration
3. ✅ Check CPU usage on vLLM process
4. ✅ Consider simpler scheduling policy

---

### 4. **Schedule Waiting** (Big Number, Bottom Left)
**What it shows**: Requests waiting to be scheduled (in queue before processing starts)

**How to read it**:
- **Most important metric** for queue health
- Shows backlog before processing even begins
- Similar to "Waiting Requests" in vLLM Inference dashboard

**What's normal**:
- **0**: Perfect - no queue ✅
- **1-10**: Small queue, handling bursts ✅
- **10-50**: Building queue ⚠️
- **> 50**: Severe backlog 🚨

**Problem indicators**:
- 🚨 **Continuously growing**: System can't keep up with request rate
- 🚨 **Always > 20**: Chronically undersized capacity
- ⚠️ **Spiky**: Traffic bursts (may be normal)

**What this means for users**:
```
If Schedule Waiting = 30:
- 30 requests in queue before processing
- Each takes ~0.5s to process (estimate)
- Last request waits: 30 × 0.5s = 15 seconds
- User sees 15s delay before even getting first token!
```

**Immediate actions if > 20**:
1. ✅ Check **Request Rate** - Is traffic unusually high?
2. ✅ Check **GPU Overview Dashboard** - Is GPU saturated?
3. ✅ Review **Decode Latency** - Is processing slow?
4. ✅ Consider:
   - Scale horizontally (add more GPU instances)
   - Reduce max_model_len (faster processing)
   - Increase batch size (if GPU underutilized)
   - Implement request prioritization

---

### 5. **Preemptions** (Big Number, Bottom Center-Left)
**What it shows**: Number of times vLLM had to preempt (pause) a request to make room for others

**How to read it**:
- **0**: No preemptions (ideal) ✅
- **> 0**: Memory pressure caused preemptions ⚠️

**What preemption means**:

When GPU memory is tight:
1. vLLM starts processing Request A
2. New Request B arrives (higher priority or different reason)
3. vLLM must pause Request A (save its state)
4. Process Request B
5. Resume Request A later

**Why preemptions are bad**:
- Increases latency (request paused and resumed)
- Wastes GPU cycles (swapping state)
- Indicates memory pressure
- Hurts user experience (unpredictable delays)

**What causes preemptions**:
- Insufficient GPU memory for configured batch size
- Long-context requests using lots of memory
- Mixed prompt lengths (short and long together)
- Aggressive batch sizing

**Problem indicators**:
- ⚠️ **> 10 per minute**: Frequent preemptions
- 🚨 **> 100 per minute**: Severe memory pressure
- ⚠️ **Increasing trend**: Memory situation worsening

**Immediate actions if > 0 sustained**:
1. ✅ Check **GPU Memory Utilization** in **GPU Overview Dashboard**
2. ✅ Review vLLM configuration:
   - Reduce `max_num_seqs` (batch size)
   - Reduce `max_model_len` (max sequence length)
   - Enable `swap_space` (but this is slow)
3. ✅ Check **KV Cache Blocks** - Is cache full?
4. ✅ Consider GPU with more memory
5. ✅ Implement prompt length limits

**Optimization strategies**:
- **Batch by length**: Group similar-length requests
- **Reserve memory**: Don't use 100% of GPU memory
- **Dynamic batching**: Adjust batch size based on request lengths

---

### 6. **KV Cache Blocks** (Big Number, Bottom Center-Right)
**What it shows**: Number of KV (Key-Value) cache blocks allocated

**What is KV cache?**:

During LLM inference, vLLM caches intermediate activations (keys and values from attention layers) to avoid recomputing them for each token. This cache is stored in GPU memory.

**Analogy**: Like browser cache - stores previous computations to speed up future work.

**How to read it**:
- Higher number = More memory used for caching
- Each block = Small chunk of cache (e.g., 16 tokens)
- Total cache size = blocks × block_size

**What's normal**:
- **Depends on**: max_num_seqs, max_model_len, GPU memory size
- **Example**: 
  - 32 sequences × 2048 max_len = 65,536 tokens
  - At 16 tokens/block = 4,096 blocks

**Problem indicators**:
- 🚨 **At maximum**: Out of cache space, will cause failures
- ⚠️ **Close to maximum**: Will cause preemptions
- ⚠️ **Fluctuating wildly**: Unstable workload

**Relationship to memory**:
```
KV Cache Memory = blocks × block_size × hidden_size × num_layers × 2

Example (LLaMA-7B):
- blocks: 4,096
- block_size: 16 tokens
- hidden_size: 4,096
- num_layers: 32
- 2 (for K and V)
= 4,096 × 16 × 4,096 × 32 × 2 bytes = ~17 GB
```

**Actions if high**:
1. ✅ Check GPU memory utilization
2. ✅ Reduce max_num_seqs or max_model_len
3. ✅ Monitor for preemptions

---

## 🎯 Section 2: Latency Metrics (Pipeline Stages)

This section breaks down latency for each stage of the inference pipeline. Use this to identify bottlenecks.

### 7-11. **Latency Percentile Graphs** (5 Graphs)

Each graph shows P50 (median), P95, and P99 latency over time for one pipeline stage.

#### **📅 Schedule Latency Percentiles**

**What it measures**: Time from request arrival to scheduling decision

**How to read it**:
- **P50 (median)**: Half of requests faster, half slower
- **P95**: 95% of requests faster than this
- **P99**: 99% of requests faster than this (tail latency)

**What's normal**:
- **P50**: 0.1-1ms
- **P95**: 0.5-2ms
- **P99**: 1-5ms

**Why schedule latency matters**:
- Adds to total latency before processing starts
- High values indicate scheduler bottleneck
- Should be negligible compared to prefill/decode

**Problem patterns**:

**All percentiles > 10ms**:
```
P50: 15ms
P95: 25ms
P99: 50ms
```
- **Meaning**: Scheduler is CPU-bound
- **Action**: 
  - Check CPU usage of vLLM process
  - Simplify scheduling policy
  - Reduce scheduling frequency

**P99 >> P95 (long tail)**:
```
P50: 0.5ms
P95: 2ms
P99: 100ms  ← Very high tail!
```
- **Meaning**: Occasional scheduler stalls
- **Action**:
  - Check for CPU contention
  - Review scheduler logs for slow paths
  - May be GC pauses or other interference

**Increasing trend**:
- **Meaning**: Scheduler degrading over time
- **Action**:
  - Check for memory leaks
  - Review request queue size trends
  - Consider restart if severe

---

#### **🔵 Prefill Latency Percentiles (TTFT)**

**What it measures**: Time to process input prompt and generate first token

**This is TTFT (Time To First Token)** - most critical user-facing metric!

**How to read it**:
- Directly impacts user's perception of responsiveness
- Varies significantly with prompt length
- GPU-intensive operation

**What's normal (depends on prompt length)**:

**Short prompts (< 100 tokens)**:
- **P50**: 50-150ms
- **P95**: 100-300ms
- **P99**: 150-500ms

**Medium prompts (100-500 tokens)**:
- **P50**: 150-400ms
- **P95**: 300-600ms
- **P99**: 500-1000ms

**Long prompts (> 500 tokens)**:
- **P50**: 400-1000ms
- **P95**: 800-2000ms
- **P99**: 1500-5000ms

**Why prefill latency matters**:
- **User's first impression**: Time until they see anything
- **Dominates total latency** for short generations
- **Most GPU-intensive stage**: Processes all input tokens at once

**Problem patterns**:

**All percentiles too high**:
```
Short prompts but:
P50: 500ms  ← Should be ~100ms
P95: 800ms
P99: 1200ms
```
- **Possible causes**:
  - GPU saturated (check utilization)
  - Large batch size (reduces per-request performance)
  - Model too large for GPU
  - Memory bandwidth bottleneck
- **Actions**:
  1. ✅ Check **GPU Utilization** - If > 90%, reduce batch size
  2. ✅ Check **GPU Memory** - If > 90%, reduce max_model_len
  3. ✅ Review **Forward Duration** - Is GPU compute slow?
  4. ✅ Consider model optimization (quantization, pruning)

**High P99 tail latency**:
```
P50: 100ms ✅
P95: 200ms ✅
P99: 2000ms ← 10x worse!
```
- **Meaning**: Most requests fast, but some very slow
- **Causes**:
  - Mixed prompt lengths (some very long)
  - Occasional preemptions
  - GPU interference from other processes
- **Actions**:
  1. ✅ Check prompt length distribution
  2. ✅ Check **Preemptions** metric
  3. ✅ Review **GPU Processes Dashboard** - Other processes interfering?
  4. ✅ Consider separate handling for long-context requests

**Increasing trend over time**:
- **Meaning**: Prefill getting slower
- **Causes**:
  - GPU temperature increasing (thermal throttling)
  - Memory fragmentation
  - KV cache filling up
- **Actions**:
  1. ✅ Check **GPU Temperature** and **Throttling**
  2. ✅ Check **KV Cache Blocks** utilization
  3. ✅ Consider periodic restart to clear memory

**Correlation with traffic**:
- If latency increases with **Request Rate** → Capacity issue
- If latency high even with low traffic → Configuration or hardware issue

---

#### **🟡 Decode Latency Percentiles (ITL)**

**What it measures**: Time to generate each output token (Inter-Token Latency)

**This is ITL (Inter-Token Latency)** - determines streaming smoothness!

**How to read it**:
- Lower = Faster streaming, better UX
- More consistent than prefill (each token is similar work)
- Multiplied by number of output tokens

**What's normal**:
- **P50**: 10-30ms per token
- **P95**: 20-50ms per token
- **P99**: 30-80ms per token

**Why decode latency matters**:
- **Streaming experience**: How fast words appear
- **Total generation time**: decode_latency × num_tokens
- **Efficiency**: Good GPU utilization here = efficient serving

**Example user impact**:
```
Generating 100 tokens:
- At 20ms/token: 2 seconds total (smooth, fast)
- At 50ms/token: 5 seconds total (noticeable delay)
- At 100ms/token: 10 seconds total (frustratingly slow)
```

**Target by use case**:
- **Chatbot**: < 30ms (feels responsive)
- **Content generation**: < 50ms (acceptable)
- **Batch processing**: < 100ms (efficiency focus)

**Problem patterns**:

**All percentiles too high**:
```
P50: 80ms ← Should be ~20ms
P95: 120ms
P99: 200ms
```
- **Possible causes**:
  - Large batch size (more concurrent requests = slower per-request)
  - GPU saturated
  - Memory bandwidth bottleneck
  - Too many concurrent decode steps
- **Actions**:
  1. ✅ Check **Active Requests** - Too many concurrent?
  2. ✅ Check **GPU Utilization** - Maxed out?
  3. ✅ Reduce batch size if GPU saturated
  4. ✅ Check **Forward Duration** - Is GPU compute slow?

**High variability (P99 >> P50)**:
```
P50: 20ms ✅
P95: 40ms ✅
P99: 200ms ← 10x worse!
```
- **Meaning**: Most tokens fast, some very slow
- **Causes**:
  - Occasional preemptions
  - Mixed batch (different sequence lengths finishing)
  - GPU scheduling jitter
  - Interference from other processes
- **Actions**:
  1. ✅ Check **Preemptions** - Frequent?
  2. ✅ Check **GPU Processes Dashboard** - Interference?
  3. ✅ Review vLLM logs for anomalies

**Increasing over time within request**:
- **Meaning**: Decode getting slower as generation continues
- **Causes**:
  - GPU temperature rising (throttling)
  - KV cache getting full
  - Memory fragmentation
- **Actions**:
  1. ✅ Check **GPU Temperature**
  2. ✅ Check **KV Cache Blocks** trend
  3. ✅ Consider lower max_model_len

**Correlation with batch size**:
```
Batch=8:  P50=15ms
Batch=16: P50=25ms
Batch=32: P50=40ms
Batch=64: P50=70ms
```
- **Trade-off**: Larger batch = Higher throughput but higher latency
- **Optimization**: Find sweet spot for your use case

---

#### **⚡ Forward Pass Latency Percentiles**

**What it measures**: Time for GPU to compute transformer forward pass for one token

**How to read it**:
- Core GPU computation time
- Occurs within each decode iteration
- Should be very consistent (same computation each time)

**What's normal**:
- **P50**: 5-20ms
- **P95**: 10-30ms
- **P99**: 15-40ms

**Why forward pass latency matters**:
- **GPU efficiency**: Shows actual compute performance
- **Bottleneck identification**: If this is slow, GPU is the bottleneck
- **Optimization target**: Improve this → Improve overall performance

**Problem patterns**:

**All percentiles high**:
```
P50: 50ms ← Should be ~15ms
P95: 70ms
P99: 100ms
```
- **Possible causes**:
  - GPU underperforming (thermal throttling, old drivers)
  - Model too large for GPU
  - Inefficient kernels
  - Memory bandwidth bottleneck
- **Actions**:
  1. ✅ Check **GPU Temperature** and **Throttling**
  2. ✅ Check **GPU Memory Bandwidth** utilization
  3. ✅ Update GPU drivers
  4. ✅ Consider model optimization:
     - Quantization (FP16 → INT8)
     - Flash Attention
     - Paged Attention optimization
  5. ✅ Check if GPU is appropriate for model size

**High P99 tail**:
```
P50: 15ms ✅
P95: 20ms ✅
P99: 100ms ← Much worse
```
- **Meaning**: Occasional slow forward passes
- **Causes**:
  - GPU kernel launch overhead
  - CUDA stream synchronization
  - Other processes interfering
- **Actions**:
  1. ✅ Check **GPU Processes Dashboard** - Interference?
  2. ✅ Review CUDA profiling for kernel efficiency

**Forward >> Sample**:
- **Expected**: Forward should be 5-10x slower than Sample
- **If closer**: GPU underutilized, CPU may be bottleneck

---

#### **🎲 Sample Latency Percentiles**

**What it measures**: Time to select next token from probability distribution

**How to read it**:
- Usually CPU operation (not GPU)
- Should be very fast (< 5ms)
- Large values indicate CPU bottleneck or complex sampling

**What's normal**:
- **P50**: 0.5-2ms
- **P95**: 1-5ms
- **P99**: 2-10ms

**Why sample latency matters**:
- Usually negligible, but can become bottleneck
- Higher for complex sampling (beam search, top-k with large k)
- CPU-bound operation

**Problem patterns**:

**All percentiles high**:
```
P50: 20ms ← Should be ~1ms
P95: 40ms
P99: 80ms
```
- **Possible causes**:
  - Complex sampling strategy (beam search, nucleus sampling with large parameter)
  - CPU bottleneck
  - Large vocabulary size
  - Inefficient sampling implementation
- **Actions**:
  1. ✅ Check vLLM sampling parameters:
     - `temperature`
     - `top_k` (lower = faster)
     - `top_p`
     - `beam_width` (1 = greedy, fastest)
  2. ✅ Check CPU usage of vLLM process
  3. ✅ Consider simpler sampling (greedy or simple top-k)

**Sample > Forward**:
- **Problem**: Sampling taking longer than GPU compute!
- **Meaning**: CPU is the bottleneck, GPU waiting for CPU
- **Action**: Optimize sampling or upgrade CPU

**High P99 tail**:
```
P50: 1ms ✅
P95: 3ms ✅
P99: 50ms ← Very high
```
- **Meaning**: Occasional slow samples
- **Causes**:
  - CPU contention
  - GC pauses
  - Complex tokens (rare in vocabulary)

---

### Understanding Latency Relationships

**Healthy ratios**:
```
Schedule:  0.5ms    (negligible)
Prefill:   200ms    (largest, one-time)
Decode:    25ms     (per token)
Forward:   15ms     (within decode)
Sample:    2ms      (within decode)
```

**Breakdown check**:
- Forward + Sample ≈ Decode ✅
- Schedule << Prefill ✅
- Sample << Forward ✅

**If ratios are off**:
- **Schedule >> 10ms**: Scheduler bottleneck
- **Sample > Forward**: CPU bottleneck
- **Decode >> (Forward + Sample)**: Overhead in decode loop
- **Prefill >> expected for prompt length**: GPU slow or saturated

---

## 🎯 Section 3: Request Rate

### 12. **📈 Request Rate** (Timeline Graph)
**What it shows**: Requests per second entering vLLM over time

**How to read it**:
- X-axis: Time
- Y-axis: Requests/second
- Shows traffic patterns

**Use cases**:

**Identify traffic patterns**:
- **Daily cycles**: Higher during business hours
- **Spike patterns**: Sudden traffic bursts
- **Steady state**: Consistent background load

**Correlate with latency**:
- Compare with latency graphs
- If latency increases with request rate → Capacity issue
- If latency high even with low rate → Configuration issue

**Capacity planning**:
- Peak request rate = Sizing requirement
- Average rate = Utilization target

**Example interpretations**:

**Pattern: Morning spike**:
```
8am-9am: 2 req/s → 20 req/s
```
- **Meaning**: Business hours starting
- **Action**: Ensure capacity for peak (or auto-scale)

**Pattern: Sudden spike then crash**:
```
3pm: 10 req/s → 100 req/s → 0 req/s
```
- **Meaning**: Traffic spike caused service failure
- **Action**: Investigate logs, implement rate limiting

**Pattern: Gradual increase**:
```
Week 1: 5 req/s
Week 2: 7 req/s
Week 3: 10 req/s
```
- **Meaning**: Organic growth
- **Action**: Plan capacity expansion

---

## 🎬 Common Scenarios & Workflows

### Scenario 1: "Users complaining chatbot is slow"
**Symptom**: User reports "chatbot takes forever to respond"

**Diagnostic workflow**:

**Step 1: Check overall latency**
1. ✅ Look at **Prefill Latency P95** - Is TTFT high?
2. ✅ Look at **Decode Latency P95** - Is streaming slow?

**Step 2: Identify bottleneck stage**
3. ✅ Compare all 5 latency metrics:
   - If **Prefill** dominates: Prefill optimization needed
   - If **Decode** dominates: Decode optimization needed
   - If **Schedule** high: Scheduler issue
   - If **Sample** high: CPU bottleneck

**Step 3: Check capacity**
4. ✅ Check **Schedule Waiting** - Is there a queue?
5. ✅ Check **Active Requests** - How many concurrent?
6. ✅ Check **GPU Utilization** in **GPU Overview Dashboard**

**Step 4: Determine root cause**

**If Schedule Waiting > 20**:
- **Problem**: Queue backlog
- **Fix**: Scale horizontally (add GPUs) or reduce batch size

**If GPU Utilization > 90%**:
- **Problem**: GPU saturated
- **Fix**: Add more GPUs or optimize workload

**If Prefill P95 > 500ms for short prompts**:
- **Problem**: Slow prefill processing
- **Fix**: 
  - Reduce batch size (fewer concurrent prefills)
  - Check GPU health (temperature, throttling)
  - Consider model optimization

**If Decode P95 > 50ms**:
- **Problem**: Slow token generation
- **Fix**:
  - Reduce batch size
  - Check GPU utilization
  - Optimize forward pass

**If Forward > 30ms**:
- **Problem**: GPU compute slow
- **Fix**:
  - Check thermal throttling
  - Update drivers
  - Enable optimizations (Flash Attention, etc.)

**If Sample > 10ms**:
- **Problem**: CPU bottleneck
- **Fix**: Simplify sampling parameters or upgrade CPU

---

### Scenario 2: "Optimizing for throughput vs latency"
**Goal**: Find optimal configuration for your use case

**Trade-off understanding**:
```
Latency vs Throughput Trade-off:

Small batch (8):
  - Lower latency (~20ms/token)
  - Lower throughput (100 tokens/sec)
  - Better user experience
  
Large batch (64):
  - Higher latency (~60ms/token)
  - Higher throughput (500 tokens/sec)
  - Better resource efficiency
```

**Optimization workflow**:

**Step 1: Define your priority**
- **Latency-sensitive** (chatbots): Target P95 latency < 50ms decode
- **Throughput-focused** (batch processing): Maximize tokens/sec
- **Balanced** (mixed workload): Balance both

**Step 2: Baseline current performance**
1. ✅ Record current batch size
2. ✅ Record **Decode Latency P95**
3. ✅ Calculate throughput: `Active Requests × (1000ms / Decode Latency)`
4. ✅ Check **GPU Utilization**

**Step 3: Experiment with batch size**

**For latency optimization**:
```
Current: batch_size=32, Decode P95=40ms, GPU Util=85%

Try: batch_size=16
Check: 
  - Decode P95 should decrease (target < 30ms)
  - GPU Util should decrease (50-70%)
  - Throughput will decrease (acceptable trade-off)
```

**For throughput optimization**:
```
Current: batch_size=32, Decode P95=40ms, GPU Util=60%

Try: batch_size=48
Check:
  - Decode P95 will increase (< 60ms acceptable)
  - GPU Util should increase (80-90%)
  - Throughput should increase significantly
```

**Step 4: Monitor impact**
1. ✅ Let run for 30+ minutes (stabilize)
2. ✅ Check all latency percentiles
3. ✅ Check **Preemptions** (shouldn't increase)
4. ✅ Check **KV Cache Blocks** (shouldn't max out)
5. ✅ Validate user experience

**Step 5: Find sweet spot**
```
Batch Size | P95 Latency | GPU Util | Throughput | Score
-----------|-------------|----------|------------|-------
8          | 15ms ✅     | 40% ⚠️   | 200 t/s    | Underutilized
16         | 22ms ✅     | 65% ✅   | 350 t/s    | Good balance
32         | 38ms ✅     | 85% ✅   | 550 t/s    | High efficiency
48         | 55ms ⚠️     | 95% ⚠️   | 650 t/s    | At limit
64         | 75ms ❌     | 98% 🚨   | 680 t/s    | Too high

Recommendation: batch_size=32 (best efficiency while meeting latency SLO)
```

---

### Scenario 3: "Debugging high tail latency (P99)"
**Symptom**: P50 is good but P99 is 10x worse

**Example**:
```
Decode Latency:
P50: 20ms ✅
P95: 30ms ✅
P99: 250ms 🚨 ← Why so high?
```

**Investigation workflow**:

**Step 1: Determine frequency**
1. ✅ Check timeline graphs - Is P99 spike constant or occasional?
2. ✅ Calculate impact: 1% of requests = How many users affected?

**Step 2: Check for preemptions**
3. ✅ Look at **Preemptions** metric
4. ✅ If > 0: Memory pressure causing pauses
   - **Fix**: Reduce batch size or max_model_len

**Step 3: Check for mixed workloads**
5. ✅ Review prompt/generation length distribution
6. ✅ If some requests much longer: They slow down entire batch
   - **Fix**: Separate long-context requests to different instance

**Step 4: Check for interference**
7. ✅ Go to **GPU Processes Dashboard**
8. ✅ If other processes running: They're stealing GPU time
   - **Fix**: Dedicate GPUs exclusively to vLLM

**Step 5: Check GPU health**
9. ✅ Check **GPU Temperature** and **Throttling**
10. ✅ If temperature spikes: Thermal throttling causing slowdowns
    - **Fix**: Improve cooling

**Step 6: Check sampling complexity**
11. ✅ Look at **Sample Latency P99**
12. ✅ If high: Complex sampling for some requests
    - **Fix**: Standardize sampling parameters

**Step 7: Enable detailed logging**
13. ✅ Log slow requests (> P99 threshold)
14. ✅ Analyze patterns: Specific users? Times? Prompt types?

**Mitigation strategies**:

**Timeout slow requests**:
```python
request_timeout = P95 × 5  # Allow 5x P95 before timeout
```

**Separate fast/slow paths**:
- Route short requests → Low-latency instance (small batch)
- Route long requests → High-throughput instance (large batch)

**Implement retries**:
- If P99 event detected, retry on different instance

---

### Scenario 4: "Comparing marker data vs built-in metrics"
**Goal**: Understand why marker-based metrics differ from vLLM's native metrics

**Comparison workflow**:

**Step 1: Open both dashboards**
1. ✅ Open **vLLM Inference Dashboard** (built-in metrics)
2. ✅ Open **vLLM Markers Dashboard** (this dashboard)

**Step 2: Compare request counts**
3. ✅ Compare **Total Requests** between dashboards
   - Should be very close (within 1-2%)
   - If different: Marker instrumentation might be missing some requests

**Step 3: Compare latency metrics**
4. ✅ Compare TTFT (Prefill):
   - vLLM Inference: "Time to First Token P95"
   - vLLM Markers: "Prefill Latency P95"
   - Should be similar (within 10-20%)
   
5. ✅ Compare ITL (Decode):
   - vLLM Inference: "Inter-Token Latency P95"
   - vLLM Markers: "Decode Latency P95"
   - Should be similar

**Step 4: Understand differences**

**If marker latency HIGHER**:
- **Cause**: Marker overhead (instrumentation adds ~1-5ms)
- **Assessment**: Acceptable for debugging, not for production SLO tracking

**If marker latency LOWER**:
- **Cause**: Different measurement points (markers measure internal stages, vLLM metrics measure end-to-end)
- **Assessment**: Markers show "pure" stage time, vLLM shows total including overhead

**If significant differences (> 20%)**:
- **Cause**: Instrumentation issue or measurement methodology difference
- **Action**: Validate marker instrumentation, check logs for errors

**When to use each**:

**vLLM Inference Dashboard**:
- ✅ Production monitoring
- ✅ SLO tracking
- ✅ User-facing metrics
- ✅ Lower overhead

**vLLM Markers Dashboard**:
- ✅ Performance debugging
- ✅ Bottleneck identification
- ✅ Stage-level optimization
- ✅ Development/testing

---

### Scenario 5: "Memory pressure causing issues"
**Symptom**: Preemptions increasing, requests failing, unstable performance

**Diagnostic workflow**:

**Step 1: Confirm memory pressure**
1. ✅ Check **Preemptions** - Is it > 0 and increasing?
2. ✅ Check **KV Cache Blocks** - Is it at max?
3. ✅ Go to **GPU Overview Dashboard** → Check **Memory Utilization**
   - If > 95%: Confirmed memory pressure 🚨

**Step 2: Identify memory consumers**
4. ✅ Check **Active Requests** - How many concurrent?
5. ✅ Calculate memory per request:
   ```
   GPU Memory Used / Active Requests = Memory per request
   
   Example:
   70GB used / 20 requests = 3.5GB per request
   
   If this is high → Long sequences or large model
   ```

**Step 3: Quick mitigation**
6. ✅ **Immediate** (< 5 min):
   - Reduce `max_num_seqs` in vLLM config (e.g., 32 → 16)
   - Restart vLLM service
   - Monitors **Preemptions** should drop to 0

**Step 4: Long-term optimization**
7. ✅ **Configuration tuning**:
   ```yaml
   # vLLM config changes
   max_num_seqs: 16  # Reduce from 32 (fewer concurrent requests)
   max_model_len: 2048  # Reduce from 4096 (shorter sequences)
   gpu_memory_utilization: 0.85  # Reduce from 0.90 (more headroom)
   ```

8. ✅ **Model optimization**:
   - Enable quantization (FP16 → INT8)
   - Use model with smaller hidden size
   - Implement prompt compression

9. ✅ **Hardware upgrade**:
   - A100-40GB → A100-80GB (2x memory)
   - Add more GPUs for horizontal scaling

**Step 5: Monitor improvement**
10. ✅ Watch **Preemptions** - Should stay at 0
11. ✅ Watch **KV Cache Blocks** - Should have 20%+ headroom
12. ✅ Watch **Active Requests** - Should be stable
13. ✅ Check latency - Should improve (no preemption overhead)

**Prevention strategies**:
- Set memory limits conservatively (85% instead of 95%)
- Implement request prioritization (drop low-priority if memory tight)
- Monitor trend: Alert if memory > 85% sustained

---

## 💡 Pro Tips

### 1. **Use Markers for Debugging, Built-in for Monitoring**
- **Development/testing**: Use markers for detailed insights
- **Production**: Use vLLM Inference dashboard (lower overhead)
- **Incident investigation**: Switch to markers for root cause analysis

### 2. **Set Up Stage-Specific Alerts**
Different stages need different thresholds:
```
Schedule:
  - Alert if P95 > 10ms (scheduler bottleneck)

Prefill (TTFT):
  - Alert if P95 > 500ms (user impact)
  - Critical if P95 > 1000ms

Decode (ITL):
  - Alert if P95 > 50ms (streaming degraded)
  - Critical if P95 > 100ms

Forward:
  - Alert if P95 > 30ms (GPU slow)

Sample:
  - Alert if P95 > 10ms (CPU bottleneck)
```

### 3. **Correlate Multiple Stages**
Don't look at metrics in isolation:
```
If Prefill slow:
  → Check Forward latency (GPU slow?)
  → Check Schedule Waiting (queue causing delays?)
  → Check Preemptions (memory pressure?)
```

### 4. **Profile Before and After Changes**
When making configuration changes:
1. ✅ Baseline: Record all 5 latency percentiles
2. ✅ Change one thing (e.g., batch size)
3. ✅ Wait 30 minutes for stabilization
4. ✅ Compare: Document improvement/regression
5. ✅ Repeat for next change

### 5. **Calculate Total Request Latency**
```
Total Latency = Schedule + Prefill + (Decode × Output Tokens)

Example:
  Schedule: 0.5ms
  Prefill: 200ms
  Decode: 25ms/token × 50 tokens = 1250ms
  Total: 0.5 + 200 + 1250 = 1450ms ≈ 1.5 seconds
```

Use this to validate end-to-end measurements.

### 6. **Optimize the Slowest Stage First**
Use the bottleneck principle:
```
Schedule: 0.5ms   (0.03% of total) → Skip
Prefill: 200ms    (13% of total)   → Medium priority
Decode: 1300ms    (87% of total)   → HIGH PRIORITY
Forward: 20ms     (within decode)  → Focus here
Sample: 3ms       (negligible)     → Skip
```

### 7. **Monitor Preemptions as Early Warning**
```
Preemptions:
  0: ✅ Healthy
  1-10/min: ⚠️ Watch closely
  > 10/min: 🚨 Take action immediately
```

Even 1 preemption indicates memory getting tight.

### 8. **Use Timeline Graphs for Incident Correlation**
When investigating an incident:
1. ✅ Note exact time of user report
2. ✅ Look at all 5 latency timelines at that time
3. ✅ Correlate with **Request Rate**
4. ✅ Check **Schedule Waiting** and **Preemptions**
5. ✅ Cross-reference with **GPU Overview Dashboard**

### 9. **Understand Your Workload Profile**
Different workloads have different characteristics:
```
Chatbot (short prompts, medium generation):
  - Prefill: 100-200ms
  - Decode: 20-30ms × 50 tokens
  - Total: ~1.5s
  - Optimize: Decode latency

Summarization (long prompts, short generation):
  - Prefill: 500-1000ms
  - Decode: 25ms × 20 tokens
  - Total: ~1.5s
  - Optimize: Prefill latency

Code generation (medium prompt, long generation):
  - Prefill: 200ms
  - Decode: 30ms × 200 tokens
  - Total: ~6s
  - Optimize: Decode latency + throughput
```

### 10. **Export Marker Data for Deep Analysis**
For complex performance issues:
1. ✅ Export raw marker data from Prometheus
2. ✅ Analyze per-request traces
3. ✅ Identify outliers and patterns
4. ✅ Build custom visualizations for specific investigation

---

## 🆘 When to Escalate

### Escalate Immediately If:
- 🚨 **Preemptions > 100/min** sustained
- 🚨 **Schedule Waiting > 100** sustained
- 🚨 **Prefill P95 > 2 seconds** for short prompts
- 🚨 **Decode P95 > 150ms** 
- 🚨 **Forward P95 > 100ms**
- 🚨 **Service failing to process requests**

### Escalate Within 1 Hour If:
- ⚠️ **Preemptions > 10/min** sustained
- ⚠️ **Schedule Waiting > 50**
- ⚠️ **Prefill P95 > 1 second** for short prompts
- ⚠️ **Decode P95 > 75ms**
- ⚠️ **Sample P95 > 20ms** (CPU bottleneck)
- ⚠️ **Any latency 2x worse than baseline**

### Escalate Within 24 Hours If:
- ⚠️ **Latency trending upward** over days
- ⚠️ **Preemptions starting to occur** (was 0)
- ⚠️ **P99 tail latency** significantly worse than P95
- ⚠️ **Marker data diverging** from built-in metrics (> 30% difference)

### Information to Provide:
1. **All 5 latency metrics** (P50, P95, P99 for each stage)
2. **Request rate** at time of issue
3. **Schedule Waiting** and **Active Requests**
4. **Preemptions** count
5. **KV Cache Blocks** utilization
6. **vLLM configuration** (batch size, max_model_len, etc.)
7. **GPU metrics** from GPU Overview Dashboard
8. **Timeline screenshots** showing when issue started

---

## 📚 Related Dashboards

| Need | Dashboard | When to Use |
|------|-----------|-------------|
| **Production SLO tracking** | vLLM Inference | Daily monitoring, SLO compliance |
| **GPU health** | GPU Overview | Check GPU hardware status |
| **Memory deep dive** | CUDA Monitoring | Memory leak investigation |
| **Process analysis** | GPU Processes | See what's running on GPUs |
| **Overall diagnostics** | GPU Troubleshooting | Unknown issues |
| **Capacity planning** | GPU Capacity Planning | Long-term scaling |

---

## 🎓 Glossary

**Marker**: Instrumentation point in code that captures timing data using eBPF

**Schedule**: First stage - vLLM scheduler decides when to process a request

**Prefill**: Processing entire input prompt at once to generate first token (TTFT)

**Decode**: Generating output tokens one by one (ITL)

**Forward Pass**: GPU computing transformer layers for one token

**Sample**: Selecting next token from probability distribution

**TTFT (Time To First Token)**: Latency from request arrival to first output token (= Schedule + Prefill)

**ITL (Inter-Token Latency)**: Time between consecutive output tokens (= Decode)

**Preemption**: Pausing a request to free memory for others (indicates memory pressure)

**KV Cache**: Key-Value cache storing attention layer activations to speed up generation

**Batch Size**: Number of requests processed concurrently (higher = more throughput, higher latency)

**eBPF (Extended Berkeley Packet Filter)**: Linux kernel technology for safe, efficient instrumentation

**P50/P95/P99**: 50th/95th/99th percentile (e.g., P95 = 95% of requests faster than this value)

**Tail Latency**: Worst-case latency (P99, P99.9) affecting small percentage of requests

---

**Remember**: This dashboard is your microscope for vLLM performance. Use it when you need to understand exactly where time is being spent in your inference pipeline. For daily monitoring, stick with the vLLM Inference Dashboard!
