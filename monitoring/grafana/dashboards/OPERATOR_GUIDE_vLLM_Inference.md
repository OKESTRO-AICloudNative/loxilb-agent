# vLLM Inference Monitoring Dashboard - Operator Guide

**Dashboard**: vLLM Inference Monitoring  
**UID**: `vllm-inference`  
**Target User**: AI Infrastructure Operators  
**Purpose**: Monitor vLLM inference performance and SLO compliance

---

## 📋 What This Dashboard Shows

This dashboard monitors your **vLLM inference service** - the application that serves LLM (Large Language Model) requests. Think of vLLM as a restaurant kitchen: requests come in, get queued, prepared (prefill), and served piece by piece (decode). This dashboard shows you if your kitchen is keeping up or falling behind.

---

## 🎯 Key Concepts First

### Understanding LLM Inference Pipeline

When someone asks a question to your LLM:

1. **Schedule** (0.1-1ms): Request enters the queue, vLLM decides when to process it
2. **Prefill** (100-500ms): vLLM processes the entire input prompt at once (slow, GPU-intensive)
3. **Decode** (10-50ms per token): vLLM generates output tokens one by one (fast, many iterations)
4. **Forward** (5-20ms): GPU computes each token
5. **Sample** (1-5ms): Picks which token to generate next

**Total time** = Schedule + Prefill + (Decode × number of output tokens)

---

## 📊 Dashboard Sections

The dashboard is organized into 5 sections:

### Section 1: **Service Health** (Top)
Quick health check - Is the service working?

### Section 2: **Queue Management** 
Are requests waiting too long?

### Section 3: **Latency Analysis**
How fast are we responding?

### Section 4: **Throughput Analysis**
How much work are we doing?

### Section 5: **SLO Tracking**
Are we meeting our performance targets?

---

## 🎯 Section 1: Service Health

### 1. **Total Requests** (Top Left, Big Number)
**What it shows**: Total number of requests processed since service started

**How to read it**:
- Number keeps growing = Service is working
- Number stuck = Service not processing requests

**What's normal**:
- **Idle system**: 0-100
- **Active system**: Growing continuously
- **Busy system**: Hundreds to thousands per hour

**Problem indicators**:
- ⚠️ **Not increasing**: No requests coming in OR service stuck
- ⚠️ **Decreasing**: Service restarted (counter reset)

**Action**: If stuck, check if:
- Application is receiving traffic
- vLLM process is running
- Network connectivity is OK

---

### 2. **Request Rate** (Top Center, Rate)
**What it shows**: Requests per second coming into vLLM

**How to read it**:
- Higher = More traffic
- Shows current load on the system

**What's normal**:
- **Development**: 0.1-1 req/s
- **Production**: 1-50 req/s
- **Peak hours**: 10-100+ req/s

**Problem indicators**:
- 🚨 **Suddenly drops to 0**: Service stopped receiving traffic
- ⚠️ **Unexpectedly high**: Traffic spike or DDoS
- ⚠️ **Unexpectedly low**: Upstream problem or users experiencing issues

**Action**: Compare with expected traffic patterns. If abnormal, check upstream load balancer/gateway.

---

### 3. **Active Requests** (Top Right)
**What it shows**: How many requests vLLM is processing RIGHT NOW

**How to read it**:
- Shows concurrent processing
- Each request stays "active" from schedule to final token

**What's normal**:
- **Depends on batch size**: Usually 8-64 concurrent requests
- **Higher batch size** = More concurrent requests
- Should be relatively stable

**Problem indicators**:
- ⚠️ **Always 0**: No traffic or service not processing
- 🚨 **Growing without bound**: Requests not completing → Memory leak or stuck requests
- ⚠️ **Fluctuating wildly**: Unstable load

**Action**: If growing continuously, check **Waiting Requests** panel next.

---

## 🎯 Section 2: Queue Management

### 4. **Waiting Requests** (Big Number, Left)
**What it shows**: How many requests are QUEUED, waiting to be processed

**How to read it**:
- **0**: No queue - vLLM keeping up perfectly ✅
- **1-10**: Small queue - normal during bursts ✅
- **10-50**: Building queue - vLLM struggling ⚠️
- **> 50**: Large queue - vLLM overloaded 🚨

**What's normal**:
- **Light load**: 0
- **Moderate load**: 0-5
- **Burst traffic**: Temporarily spikes to 10-20, then drops

**Problem indicators**:
- 🚨 **Continuously growing**: vLLM can't keep up with request rate
- 🚨 **Always > 20**: System undersized for load
- ⚠️ **Stuck at same number**: Requests might be stuck

**Immediate actions if > 20**:
1. ✅ Check **GPU Utilization** in **GPU Overview Dashboard** - Is GPU maxed out?
2. ✅ Check **Request Rate** - Is traffic unusually high?
3. ✅ Consider scaling: Add more GPUs or reduce batch size
4. ✅ Check if any requests are stuck (check vLLM logs)

**Why queues form**:
- Traffic burst (temporary - OK)
- GPU saturated (need more capacity)
- Long-running requests (large outputs)
- Configuration too conservative (increase batch size if GPU underutilized)

---

### 5. **Running Requests** (Number, Center)
**What it shows**: Requests currently being processed by GPU

**How to read it**:
- Should be close to your configured batch size
- If batch size = 32, this should be ~32 during load

**What's normal**:
- **Equal to batch size** during steady load
- **Lower than batch size** during light load or between batches

**Problem indicators**:
- ⚠️ **Always much lower than batch size**: Possible inefficiency
- ⚠️ **Higher than batch size**: Configuration mismatch

**Action**: Compare to `max_num_seqs` in vLLM config.

---

### 6. **Swapped Requests** (Number, Right)
**What it shows**: Requests temporarily moved to CPU memory due to GPU memory pressure

**How to read it**:
- **0**: Plenty of GPU memory ✅
- **> 0**: GPU memory tight, requests being swapped to CPU ⚠️

**What's normal**:
- **Should be 0** most of the time

**Problem indicators**:
- 🚨 **Consistently > 0**: Not enough GPU memory for workload
- 🚨 **Growing number**: Memory pressure increasing

**What swapping means**:
- Performance degrades (swapping to/from CPU is slow)
- Indicates GPU memory is full
- vLLM is trying to handle more requests than GPU memory allows

**Immediate actions if > 0**:
1. ✅ Check **GPU Memory Utilization** in **GPU Overview Dashboard**
2. ✅ Reduce `max_num_seqs` in vLLM config
3. ✅ Reduce `max_model_len` (max sequence length)
4. ✅ Consider using GPU with more memory
5. ✅ Check **CUDA Monitoring Dashboard** for memory leaks

---

### 7. **Queue Depth Over Time** (Graph)
**What it shows**: Timeline of waiting requests

**How to read it**:
- X-axis: Time
- Y-axis: Number of waiting requests
- Shows queue buildup patterns

**Healthy patterns**:
- 📊 **Flat at 0**: Perfect capacity, no queuing
- 📊 **Small spikes**: Traffic bursts, quickly resolved
- 📊 **Waves**: Daily traffic patterns (normal)

**Problem patterns**:
- ⚠️ **Steadily increasing**: Load exceeds capacity → Need to scale
- ⚠️ **High plateau**: Sustained overload
- 🚨 **Vertical spike then flat**: Requests got stuck

**Action**: 
- If steadily increasing → Scale horizontally (add more GPUs)
- If spiky → Increase batch size (if GPU not fully utilized)
- If stuck → Check vLLM logs for errors

---

## 🎯 Section 3: Latency Analysis

### 8. **Time to First Token (TTFT) - P95** (Gauge, Left)
**What it shows**: How long until user sees the FIRST word of response (95th percentile)

**How to read it**:
- P95 means: 95% of requests are faster than this
- This is user's perceived "responsiveness"
- Lower = Better

**What's normal**:
- **Good**: < 300ms (feels instant)
- **Acceptable**: 300-500ms (noticeable but OK)
- **Slow**: 500-1000ms (user feels delay)
- **Bad**: > 1000ms (frustrating)

**Target SLO**: **< 500ms** (shown on gauge)

**Gauge colors**:
- **Green (< 500ms)**: Meeting SLO ✅
- **Yellow (500-800ms)**: Approaching limit ⚠️
- **Red (> 800ms)**: SLO violation 🚨

**Problem indicators**:
- 🚨 **> 500ms sustained**: Poor user experience
- ⚠️ **Increasing trend**: Performance degrading

**What affects TTFT**:
- Prefill time (processing input prompt)
- Queue wait time
- GPU utilization

**Immediate actions if > 500ms**:
1. ✅ Check **Waiting Requests** - Is queue building up?
2. ✅ Check **Prefill Latency P95** - Is prefill slow?
3. ✅ Check **GPU Utilization** - Is GPU maxed out?
4. ✅ Consider: Reduce batch size (faster prefill) or add more GPUs

**Why users care**: This is when chatbot starts "typing" - first impression of speed.

---

### 9. **Inter-Token Latency (ITL) - P95** (Gauge, Center)
**What it shows**: Time between each word appearing (95th percentile)

**How to read it**:
- ITL is "streaming speed" - how fast words appear
- Lower = Smoother streaming experience
- User sees this as "typing speed"

**What's normal**:
- **Excellent**: < 30ms (smooth, natural typing)
- **Good**: 30-50ms (acceptable streaming)
- **Noticeable**: 50-80ms (slightly choppy)
- **Bad**: > 80ms (stuttering effect)

**Target SLO**: **< 50ms** (shown on gauge)

**Gauge colors**:
- **Green (< 50ms)**: Meeting SLO ✅
- **Yellow (50-80ms)**: Degraded ⚠️
- **Red (> 80ms)**: SLO violation 🚨

**Problem indicators**:
- 🚨 **> 50ms sustained**: Choppy streaming experience
- ⚠️ **Spiky timeline**: Inconsistent performance

**What affects ITL**:
- Decode batch size (more concurrent = slower per-request)
- GPU utilization
- Memory bandwidth

**Immediate actions if > 50ms**:
1. ✅ Check **GPU Utilization** - If maxed out, reduce batch size
2. ✅ Check **Decode Duration Timeline** - Look for patterns
3. ✅ Check if too many concurrent requests
4. ✅ Consider: Add more GPUs to distribute load

**Why users care**: This determines if streaming feels smooth or stuttery.

---

### 10. **Schedule Duration P95** (Number, Right)
**What it shows**: How long requests wait in queue before processing starts (95th percentile)

**How to read it**:
- Should be very low (< 10ms) if no queue
- Increases if queue is building

**What's normal**:
- **No queue**: 0.1-1ms
- **Small queue**: 1-10ms
- **Moderate queue**: 10-50ms
- **Large queue**: > 50ms

**Problem indicators**:
- ⚠️ **> 50ms**: Queue is backed up
- 🚨 **> 100ms**: Significant queue delay

**Action**: If high, this directly adds to TTFT. Reduce queue by scaling or optimizing.

---

### 11-14. **Latency Timelines** (4 Graphs)
**What they show**: Latency over time for different pipeline stages

#### **Prefill Duration Timeline**
- Shows how long it takes to process input prompts
- Longer prompts = Longer prefill
- P50 (median), P95 (95th percentile), P99 (99th percentile)

**What's normal**:
- **Short prompts (< 100 tokens)**: 50-200ms
- **Medium prompts (100-500 tokens)**: 200-500ms
- **Long prompts (> 500 tokens)**: 500ms-2s

**Problem patterns**:
- ⚠️ **P95/P99 diverging from P50**: High variability in prompt lengths
- ⚠️ **All percentiles increasing**: GPU slowing down or more traffic

#### **Decode Duration Timeline**
- Shows time to generate each token
- Should be consistent (each token is similar work)

**What's normal**:
- **P50**: 10-30ms per token
- **P95**: 20-50ms per token
- **P99**: 30-80ms per token

**Problem patterns**:
- ⚠️ **Increasing trend**: GPU saturating
- ⚠️ **Spiky**: Batch size fluctuating

#### **Forward Duration Timeline**
- Shows GPU computation time per token
- Core GPU work happening here

**What's normal**:
- **P50**: 5-20ms
- **P95**: 10-30ms

**Problem patterns**:
- ⚠️ **High values**: GPU compute bottleneck

#### **Sample Duration Timeline**
- Shows token selection time
- Usually very fast (CPU operation)

**What's normal**:
- **P50**: 0.5-2ms
- **P95**: 1-5ms

**Problem patterns**:
- ⚠️ **> 5ms**: CPU bottleneck or complex sampling (beam search)

---

## 🎯 Section 4: Throughput Analysis

### 15. **Request Rate Timeline** (Graph)
**What it shows**: Requests per second over time

**How to read it**:
- Shows traffic patterns
- Helps identify peak hours

**Patterns to recognize**:
- 📊 **Daily cycle**: Traffic higher during business hours (normal)
- 📊 **Steady rate**: Consistent load
- 📊 **Spikes**: Traffic bursts

**Use for**:
- Capacity planning (identify peak load)
- Anomaly detection (unexpected spikes/drops)
- Correlation with latency (does high traffic = high latency?)

---

### 16. **Request Throughput (tokens/sec)** (Graph)
**What it shows**: Total tokens generated per second across all requests

**How to read it**:
- Higher = More productive
- Shows actual work done, not just request count

**What's normal**:
- **Light load**: 100-500 tokens/sec
- **Moderate load**: 500-2000 tokens/sec
- **Heavy load**: 2000-5000+ tokens/sec

**Why this matters**:
- 10 short requests (10 tokens each) = 100 tokens/sec
- 1 long request (100 tokens) = 100 tokens/sec
- Same throughput but different user experience

**Use for**: Understanding actual GPU workload.

---

### 17. **Active vs Waiting Requests** (Graph)
**What it shows**: Two lines:
- **Blue**: Requests being processed
- **Orange**: Requests waiting in queue

**How to read it**:
- Blue should be stable (batch size)
- Orange should be near 0

**Healthy pattern**:
- 📊 Blue steady, Orange at 0 or low

**Problem patterns**:
- ⚠️ Orange line growing: Queue building up
- ⚠️ Blue line dropping while Orange grows: Processing slowed down

---

## 🎯 Section 5: SLO Tracking

### 18. **TTFT SLO Compliance** (Gauge)
**What it shows**: What percentage of requests meet TTFT < 500ms target

**How to read it**:
- **Target**: > 95% (shown on gauge)
- **Green (> 95%)**: Meeting SLO ✅
- **Yellow (90-95%)**: Marginal ⚠️
- **Red (< 90%)**: SLO violation 🚨

**What's normal**:
- **Good system**: 98-100%
- **Acceptable**: 95-98%
- **Problem**: < 95%

**Problem indicators**:
- 🚨 **< 95%**: Too many slow requests
- ⚠️ **Dropping trend**: Performance degrading

**Action**: If < 95%, investigate:
1. Check **TTFT P95** gauge
2. Check **Queue Depth** 
3. Check **GPU Utilization**

---

### 19. **ITL SLO Compliance** (Gauge)
**What it shows**: What percentage of tokens meet ITL < 50ms target

**How to read it**:
- **Target**: > 95%
- **Green (> 95%)**: Meeting SLO ✅
- **Yellow (90-95%)**: Marginal ⚠️
- **Red (< 90%)**: SLO violation 🚨

**Action**: If < 95%, check decode performance and GPU load.

---

### 20. **SLO Compliance Timeline** (Graph)
**What it shows**: TTFT and ITL compliance over time

**How to read it**:
- Should be > 95% most of the time
- Shows trends and incidents

**Patterns**:
- 📊 **Flat at 100%**: Perfect performance
- ⚠️ **Dips during peaks**: Capacity issues during high load
- ⚠️ **Gradual decline**: Progressive degradation

---

## 🚨 Common Scenarios & What To Do

### Scenario 1: "Users complaining about slow responses"
**Symptoms**:
- TTFT P95 > 500ms (Red)
- TTFT SLO Compliance < 95%
- Waiting Requests > 10

**What's happening**: Queue is backed up, requests waiting too long

**Diagnosis steps**:
1. ✅ Check **Waiting Requests** - If > 20, queue is problem
2. ✅ Check **Request Rate** - Is traffic unusually high?
3. ✅ Check **GPU Utilization** (GPU Overview Dashboard) - If 100%, GPU is bottleneck
4. ✅ Check **Queue Depth Timeline** - Is it growing?

**Immediate actions**:
- If GPU at 100%: Add more GPUs or scale horizontally
- If GPU < 80%: Increase batch size to process more requests
- If sudden traffic spike: Temporary - monitor and scale if persistent
- If configuration issue: Adjust `max_num_seqs` in vLLM config

---

### Scenario 2: "Streaming feels choppy"
**Symptoms**:
- ITL P95 > 50ms (Yellow/Red)
- ITL SLO Compliance < 95%
- Decode Duration timeline elevated

**What's happening**: Token generation is slow

**Diagnosis steps**:
1. ✅ Check **Active Requests** - Too many concurrent?
2. ✅ Check **GPU Utilization** - Maxed out?
3. ✅ Check **GPU Memory** (GPU Overview Dashboard) - Any swapping?

**Immediate actions**:
- If too many concurrent requests: Reduce `max_num_seqs`
- If GPU maxed: Add more GPUs
- If memory pressure: Check **CUDA Monitoring Dashboard** for leaks

---

### Scenario 3: "Queue keeps growing"
**Symptoms**:
- Waiting Requests > 50 and growing
- Queue Depth Timeline shows steady increase
- TTFT getting worse over time

**What's happening**: vLLM cannot process requests fast enough

**Root causes**:
1. **Sustained overload**: Traffic rate > capacity
2. **Stuck requests**: Some requests never completing
3. **Resource exhaustion**: GPU/memory issues

**Diagnosis steps**:
1. ✅ Calculate: Request Rate (req/s) × Average Request Duration (s) = Required Capacity
2. ✅ Check if any requests are stuck (check vLLM logs)
3. ✅ Check **GPU Overview Dashboard** for resource issues
4. ✅ Check **Active Requests** - Should be processing, not stuck at 0

**Immediate actions**:
- Short-term: Reduce incoming traffic (rate limiting)
- Medium-term: Scale out (add more GPU nodes)
- Long-term: Optimize model (quantization) or increase batch size

---

### Scenario 4: "Memory swapping happening"
**Symptoms**:
- Swapped Requests > 0
- GPU Memory Utilization > 90% (GPU Overview Dashboard)
- Performance degraded

**What's happening**: Not enough GPU memory for current batch size + sequence lengths

**Immediate actions**:
1. ✅ Reduce `max_num_seqs` (fewer concurrent requests)
2. ✅ Reduce `max_model_len` (shorter sequences)
3. ✅ Check **CUDA Monitoring Dashboard** for memory leaks
4. ✅ Consider using GPU with more memory (e.g., A100-80GB)

---

### Scenario 5: "High variability in latency"
**Symptoms**:
- P99 >> P95 >> P50 (big gaps)
- Latency timelines show spikes
- Inconsistent user experience

**What's happening**: Some requests are much slower than others

**Root causes**:
- Variable prompt lengths (some very long)
- Variable output lengths (some generating hundreds of tokens)
- Batch scheduling variance
- Occasional GPU hiccups

**Diagnosis steps**:
1. ✅ Check if prompt lengths vary widely
2. ✅ Check if some users requesting very long outputs
3. ✅ Look at **Forward Duration Timeline** - GPU consistent?

**Actions**:
- Set max prompt length limits
- Set max output token limits
- Consider separate queues for short/long requests
- Monitor GPU health (**GPU Troubleshooting Dashboard**)

---

## 🔍 How to Use Dashboard Filters

### Instance Filter
**What it does**: Select which vLLM instance(s) to monitor

**When to use**:
- **"All"**: Fleet-wide performance (default)
- **Single instance**: Debug specific node
- **Compare instances**: Load balancing analysis

---

### Device ID Filter
**What it does**: Select which GPU(s)

**When to use**:
- Usually keep as "All" for vLLM (typically 1 vLLM per GPU)
- Use specific device if running multiple vLLM instances per node

---

### Node Filter
**What it does**: Select which physical/virtual nodes

**When to use**:
- Kubernetes deployments with multiple nodes
- Compare nodes for load balancing issues

---

## 📊 Daily Monitoring Workflow

### Morning Health Check (5 minutes)
1. Open dashboard with "All" instances
2. Check SLO gauges:
   - ✅ TTFT Compliance > 95%?
   - ✅ ITL Compliance > 95%?
3. Check queue:
   - ✅ Waiting Requests < 10?
4. Quick scan of timelines:
   - ✅ No sustained spikes?
   - ✅ Patterns look normal?

---

### Investigating Performance Issue
1. Start with SLO gauges (which SLO is violated?)
2. If TTFT problem:
   - Check Waiting Requests
   - Check Prefill Duration
   - Check Schedule Duration
3. If ITL problem:
   - Check Active Requests
   - Check Decode Duration
   - Check GPU Utilization
4. Use timelines to see when problem started
5. Cross-reference with **GPU Overview Dashboard**

---

### Capacity Planning Review (Weekly)
1. Change time range to 7d
2. Look at Request Rate Timeline:
   - Identify peak hours
   - Calculate average and peak req/s
3. Look at Queue Depth Timeline:
   - Any sustained queuing?
   - Growing over time?
4. Check SLO Compliance Timeline:
   - Consistent > 95%?
   - Degrading trend?
5. Calculate capacity needs:
   - Current: X req/s at peak
   - Target: 2X safety margin
   - Required: Add Y GPUs

---

## 💡 Pro Tips

1. **Understand your workload**: 
   - Average prompt length
   - Average output length
   - Peak req/s
   - This helps set realistic SLO targets

2. **Monitor trends, not just values**:
   - Slow degradation is often missed
   - Use 7d view weekly to spot trends

3. **Correlate with GPU dashboards**:
   - High latency + low GPU util = configuration issue
   - High latency + high GPU util = capacity issue

4. **Set up alerts**:
   - TTFT P95 > 500ms for 5 min
   - ITL P95 > 50ms for 5 min
   - Waiting Requests > 20
   - SLO Compliance < 95%

5. **Benchmark your system**:
   - Run load test to know maximum capacity
   - Document "normal" values for comparison

---

## 🆘 When to Escalate

**Escalate immediately if**:
- 🚨 SLO Compliance < 90% for > 5 minutes
- 🚨 Waiting Requests > 100
- 🚨 TTFT > 1000ms sustained
- 🚨 Queue growing without bound
- 🚨 Service not processing requests (stuck counters)

**Escalate within 1 hour if**:
- ⚠️ SLO Compliance 90-95% sustained
- ⚠️ Waiting Requests 20-50 sustained
- ⚠️ Swapped Requests > 0 sustained
- ⚠️ Latency increasing trend

**Gather before escalating**:
1. Screenshot of this dashboard
2. Screenshots from **GPU Overview Dashboard**
3. Time when issue started
4. Recent changes (deployment, config, traffic)
5. vLLM logs (especially errors)
6. Example slow requests (request IDs if available)

---

## 📚 Related Dashboards

| When to Use | Dashboard |
|-------------|-----------|
| Check GPU health | **GPU Fleet Overview** |
| Memory issues | **CUDA Monitoring Dashboard** |
| Per-process debugging | **GPU Processes Dashboard** |
| Alternative vLLM view | **vLLM Marker Monitoring** |
| Detailed GPU diagnostics | **GPU Troubleshooting Dashboard** |
| Long-term capacity planning | **GPU Capacity Planning Dashboard** |

---

## 🎓 Glossary

- **TTFT**: Time to First Token - How long until response starts
- **ITL**: Inter-Token Latency - Time between each word
- **Prefill**: Processing the input prompt (GPU-intensive)
- **Decode**: Generating output tokens one by one
- **Forward Pass**: GPU computation for each token
- **Sampling**: Selecting which token to generate next
- **Batch Size**: How many requests processed concurrently
- **Queue**: Requests waiting to be processed
- **Swapping**: Moving requests to CPU memory when GPU memory full
- **SLO**: Service Level Objective - Performance target
- **P50/P95/P99**: 50th/95th/99th percentile (50%/95%/99% of requests faster than this)

---

**Remember**: This dashboard shows vLLM application performance. If vLLM is slow, check GPU health next. If GPU is healthy but vLLM is slow, it's a capacity or configuration issue.
