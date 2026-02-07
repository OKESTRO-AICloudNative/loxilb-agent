# GPU Troubleshooting Dashboard - Operator Guide

**Dashboard**: GPU Troubleshooting  
**UID**: `gpu-troubleshooting`  
**Target User**: AI Infrastructure Operators  
**Purpose**: Root cause analysis for GPU performance issues, OOM errors, and anomaly detection

---

## 📋 What This Dashboard Shows

This is your **diagnostic workbench** for when things go wrong. Unlike other dashboards that show "what's happening," this dashboard answers "**why** is it happening?" It's organized by common problem scenarios to guide your troubleshooting.

**When to use this dashboard**:
- ✅ vLLM latency suddenly spiked
- ✅ Out of memory (OOM) errors
- ✅ GPU throttling detected
- ✅ Performance degraded but unclear why
- ✅ Suspected resource abuse or rogue process
- ✅ ECC memory errors detected

**Don't start here**: Use this for deep investigations after identifying a problem in **GPU Overview** or **vLLM Inference** dashboards.

---

## 🎯 Dashboard Structure

This dashboard is organized by **troubleshooting scenarios**, not metrics:

### Scenario 1: **P99 Latency Spike Detection**
Investigating sudden performance degradation

### Scenario 2: **Out of Memory (OOM) Investigation**
Diagnosing memory exhaustion

### Scenario 3: **Thermal & Power Issues**
Troubleshooting throttling and overheating

### Scenario 4: **Resource Abuse Detection**
Finding rogue processes or inefficient usage

---

## 🎯 Scenario 1: P99 Latency Spike Detection

**Use this section when**: Users complain about slow responses, P99 latency graphs show spikes

### 1. **GPU Utilization Variance** (Graph)
**What it shows**: How much GPU utilization fluctuates (standard deviation)

**How to read it**:
- **Low variance (< 10%)**: Stable workload ✅
- **Medium variance (10-20%)**: Some fluctuation (normal)
- **High variance (> 20%)**: Unstable workload ⚠️

**Why variance matters**:
- High variance = unpredictable performance
- Indicates batch size changes, mixed workload, or preemption

**Problem indicators**:
- ⚠️ **Sudden increase in variance**: Workload became unstable
- ⚠️ **Correlates with latency spikes**: GPU contention or scheduling issues

**Action**: If high variance correlates with latency spikes:
1. ✅ Check **Process Count** (next panel) - Multiple processes competing?
2. ✅ Check **vLLM Inference Dashboard** - Queue building up?
3. ✅ Check if batch size changing dynamically

---

### 2. **Memory Allocation Churn** (Graph)
**What it shows**: Rate of memory allocation/deallocation activity

**How to read it**:
- Shows `cudaMalloc` + `cudaFree` operations per second
- Higher = More memory turnover
- Spiky = Bursty allocation patterns

**What's normal**:
- **Steady state**: 10-100 ops/sec
- **Startup/model load**: 1000+ ops/sec briefly
- **Batch processing**: Spikes aligned with requests

**Problem indicators**:
- 🚨 **Sustained high churn (> 1000 ops/sec)**: Allocation thrashing
- ⚠️ **Spikes correlate with latency**: Memory allocation becoming bottleneck
- ⚠️ **Increasing trend**: Growing inefficiency

**What causes allocation churn**:
- Dynamic batch sizes
- Inefficient memory management
- Memory fragmentation forcing new allocations
- Memory leaks causing frequent cache evictions

**Action if too high**:
1. ✅ Check **CUDA Monitoring Dashboard** - Allocation/Free balance
2. ✅ Look for memory leaks (growing active allocations)
3. ✅ Consider memory pooling optimizations
4. ✅ Check if batch size varies widely

---

### 3. **Throttling Events** (Time Series)
**What it shows**: When GPU throttling occurred (from annotations)

**How to read it**:
- Annotations show exact time of throttling
- Correlate with other metrics

**What throttling means**:
- GPU slowed down to protect itself
- Performance degraded during throttling

**Problem indicators**:
- 🚨 **Throttling during latency spike**: Throttling caused the slowdown
- ⚠️ **Frequent throttling**: Chronic thermal/power issues

**Action**: If throttling detected:
1. ✅ Go to **Scenario 3: Thermal & Power Issues** (below)
2. ✅ Check temperature and power graphs
3. ✅ Investigate cooling system

---

### 4. **Memory Bandwidth Saturation** (Graph)
**What it shows**: GPU memory bandwidth usage as percentage of maximum

**How to read it**:
- **< 60%**: Memory bandwidth plenty ✅
- **60-80%**: Moderate usage
- **80-95%**: High usage ⚠️
- **> 95%**: Saturated (bottleneck) 🚨

**What's normal**:
- Training: 70-90% (expected high usage)
- Inference: 40-70%
- Idle: < 10%

**Problem indicators**:
- 🚨 **> 90% during latency spikes**: Memory bandwidth is bottleneck
- ⚠️ **Sustained high usage**: Consider model optimization

**What causes high memory bandwidth**:
- Large batch sizes
- High-dimensional tensors
- Inefficient memory access patterns
- Too many concurrent requests

**Action if saturated**:
1. ✅ Reduce batch size to decrease memory pressure
2. ✅ Optimize data types (use FP16 instead of FP32)
3. ✅ Check if tensor sizes can be reduced
4. ✅ Consider GPU with higher memory bandwidth (e.g., A100 vs A10)

---

### 5. **ECC Memory Errors** (Time Series)
**What it shows**: GPU memory errors detected and corrected by ECC (Error Correcting Code)

**How to read it**:
- Should be flat at 0 ✅
- Any increase = Hardware issue 🚨

**What ECC errors mean**:
- GPU detected corrupted data in memory
- Single-bit errors: Corrected automatically (warning)
- Double-bit errors: Cannot correct (critical)

**Problem indicators**:
- 🚨 **Any ECC errors**: Hardware problem
- 🚨 **Increasing count**: GPU memory failing

**Immediate actions**:
1. ✅ Note which GPU (device_id)
2. ✅ Check if errors correlate with latency spikes (data corruption causing retries)
3. ✅ If errors persistent → **Hardware RMA required**
4. ✅ If errors sudden → May be cosmic ray (rare, one-time OK)

**Critical**: Multiple ECC errors = GPU hardware failure imminent. Schedule maintenance.

---

## 🎯 Scenario 2: Out of Memory (OOM) Investigation

**Use this section when**: Application crashes with OOM, memory exhaustion errors

### 6. **Memory Usage Timeline** (Graph)
**What it shows**: GPU memory usage over time leading up to OOM

**How to read it**:
- Shows path to OOM
- Look for sudden spikes vs gradual growth

**Patterns to identify**:

**Sudden OOM (spike)**:
- 📊 Memory flat, then sudden jump to max
- **Cause**: Large batch or sequence
- **Action**: Reduce max batch size or sequence length

**Gradual OOM (leak)**:
- 📊 Memory steadily climbing over hours
- **Cause**: Memory leak
- **Action**: Check **CUDA Monitoring Dashboard**, restart application

**Sawtooth OOM (fragmentation)**:
- 📊 Memory up/down cycles, peaks getting higher
- **Cause**: Fragmentation preventing allocation
- **Action**: Restart application, optimize allocation patterns

---

### 7. **Largest Memory Allocations** (Table)
**What it shows**: Top memory allocations by size

**How to read it**:
- Lists largest CUDA allocations
- Shows which allocations using most memory

**What's normal**:
- Model weights: Largest allocation (10-20 GB)
- KV cache: Second largest (5-10 GB)
- Temporary buffers: Smaller (< 1 GB)

**Problem indicators**:
- ⚠️ **Unexpected large allocation**: Memory hog identified
- ⚠️ **Many similar-sized allocations**: Batch size too high

**Action**:
1. ✅ Identify if allocation is expected (model vs cache vs temporary)
2. ✅ If unexpected → Check application code
3. ✅ If cache too large → Reduce max_num_seqs in vLLM
4. ✅ If temporary buffers large → Batch size too high

---

### 8. **Memory Leak Detector** (Graph)
**What it shows**: 10-minute delta in active allocations

**How to read it**:
- **Positive**: Memory growing (leak)
- **Negative**: Memory shrinking (freeing)
- **Near zero**: Stable (healthy)

**Thresholds**:
- **Green (< 500 MB)**: Normal
- **Yellow (500 MB - 1 GB)**: Watch closely
- **Red (> 1 GB)**: Leak confirmed 🚨

**Action if leak detected**:
1. ✅ Go to **CUDA Monitoring Dashboard** for detailed analysis
2. ✅ Use PID filter to identify leaking process
3. ✅ Check application logs for errors
4. ✅ Restart application and monitor
5. ✅ Report to development team if reproducible

---

### 9. **Memory Fragmentation Score** (Gauge)
**What it shows**: Estimated memory fragmentation level (0-100)

**How to read it**:
- **0-30 (Green)**: Low fragmentation ✅
- **30-60 (Yellow)**: Moderate fragmentation ⚠️
- **60-100 (Red)**: High fragmentation 🚨

**How it's calculated**:
- Based on allocation count vs total memory used
- High allocation count + high memory = fragmented

**What fragmentation means**:
- Memory scattered in small pieces
- Large allocations may fail even with "free" memory
- Causes OOM despite available space

**Problem indicators**:
- 🚨 **High fragmentation + OOM errors**: Fragmentation causing OOM
- ⚠️ **Increasing over time**: Allocation patterns causing fragmentation

**Immediate action if > 60**:
1. ✅ Restart application to defragment
2. ✅ Consider using memory pools (PyTorch caching allocator)
3. ✅ Check if allocation sizes vary widely
4. ✅ Optimize for fixed-size allocations where possible

---

## 🎯 Scenario 3: Thermal & Power Issues

**Use this section when**: GPU throttling, high temperatures, power alerts

### 10. **Temperature Over Time** (Graph with Threshold Lines)
**What it shows**: GPU temperature with critical thresholds marked

**How to read it**:
- Red line: Throttle threshold (~85°C)
- Orange line: Warning threshold (~75°C)
- Temperature should stay below thresholds

**Problem indicators**:
- 🚨 **Crossing red line**: Throttling occurred or imminent
- ⚠️ **Approaching red line**: Cooling insufficient
- ⚠️ **Rising trend**: Cooling degrading

**Action if too hot**:
1. ✅ Check datacenter HVAC
2. ✅ Verify server fans working
3. ✅ Check for dust/blockage
4. ✅ Reduce workload temporarily
5. ✅ If persistent → Hardware maintenance required

---

### 11. **Throttling Duration** (Graph)
**What it shows**: How long GPU has been throttled (cumulative)

**How to read it**:
- Shows total time spent throttling
- Increasing slope = Currently throttling

**What's normal**:
- **Should be flat at 0** ✅
- Any increase = Problem 🚨

**Problem indicators**:
- 🚨 **Any throttling**: Performance degraded
- 🚨 **Continuous throttling**: Serious thermal/power issue

**Action**: Investigate cause:
- Check **Temperature Over Time** (above)
- Check **Power Usage** (**GPU Overview Dashboard**)
- Follow thermal troubleshooting steps

---

### 12. **Power Usage vs Limit** (Graph, Two Lines)
**What it shows**: 
- Blue: Current power usage
- Red: Power limit

**How to read it**:
- Power should stay below limit
- If touching limit → Power throttling possible

**What's normal**:
- **Idle**: 50-100W
- **Active**: 200-350W (depends on GPU model)
- **Should have headroom**: 50-100W below limit

**Problem indicators**:
- ⚠️ **At power limit sustained**: Power-constrained
- ⚠️ **At limit + throttling**: Definitely power throttling

**Action if power-limited**:
1. ✅ Check if power limit configured too low
2. ✅ Verify power supply adequate
3. ✅ Consider workload distribution (spread across more GPUs)
4. ✅ Check if power limit can be increased (nvidia-smi -pl)

---

### 13. **Clock Speed During Throttling** (Graph)
**What it shows**: GPU clock speeds when throttling events occur

**How to read it**:
- Shows if clocks dropped during throttling
- Lower clocks = Performance reduced

**What's normal**:
- **No throttling**: Clocks at max (~1500-1800 MHz)
- **Throttling**: Clocks reduced (~800-1200 MHz)

**Use for**:
- Confirming throttling impact
- Understanding performance loss during throttling
- Correlating throttling with performance degradation

---

## 🎯 Scenario 4: Resource Abuse Detection

**Use this section when**: Suspecting rogue process, inefficient resource usage, or contention

### 14. **Process Count Over Time** (Graph)
**What it shows**: How many processes using GPUs

**How to read it**:
- Shows process count trend
- Spikes indicate new processes

**What's normal**:
- **Dedicated GPU**: 1 process (e.g., one vLLM instance)
- **Shared GPU**: 2-5 processes (multi-tenant)
- **Should be stable**: Count shouldn't fluctuate

**Problem indicators**:
- ⚠️ **Unexpected processes**: Unknown process using GPU
- ⚠️ **Count increasing**: Process leak (zombies?)
- ⚠️ **Count varies with performance**: Contention issue

**Action**:
1. ✅ Check **GPU Processes Dashboard** to identify processes
2. ✅ Use `nvidia-smi` to see all processes
3. ✅ Kill unknown/zombie processes
4. ✅ If multi-tenant, check if fair sharing working

---

### 15. **Top Memory Consumers** (Table)
**What it shows**: Processes using most GPU memory

**How to read it**:
- Ranked by memory usage
- Shows PID, command, and memory

**What's normal**:
- Expected processes (vLLM, training scripts) at top
- Memory usage matches workload

**Problem indicators**:
- 🚨 **Unknown process at top**: Rogue process identified
- ⚠️ **Unexpected high memory**: Process using more than expected
- ⚠️ **Many small processes**: Inefficient multi-tenancy

**Action**:
1. ✅ Identify process by PID (use `ps -p <PID>`)
2. ✅ If legitimate but too much memory → Optimize or limit
3. ✅ If rogue → Kill process
4. ✅ If zombie → Investigate why process not cleaning up

---

### 16. **CUDA Sync Rate by Process** (Graph)
**What it shows**: Synchronization calls per second for each process

**How to read it**:
- Shows which process doing excessive syncing
- High sync rate = Inefficient GPU usage

**What's normal**:
- **Good**: 10-100 syncs/sec per process
- **Acceptable**: 100-500 syncs/sec
- **Bad**: > 1000 syncs/sec

**Problem indicators**:
- 🚨 **One process much higher**: Inefficient process identified
- ⚠️ **High sync + low GPU util**: That process is bottleneck

**Action**:
1. ✅ Identify problematic process
2. ✅ Check if debug mode enabled (disable for production)
3. ✅ Consider process optimization
4. ✅ Report to development team

---

### 17. **GPU Utilization by Process** (Stacked Graph)
**What it shows**: GPU utilization breakdown by process

**How to read it**:
- Stacked area chart
- Each color = One process
- Shows which process using GPU

**What's normal**:
- **Single process**: One color fills chart
- **Multi-tenant**: Colors proportional to expected usage

**Problem indicators**:
- ⚠️ **Unexpected process using GPU**: Rogue process
- ⚠️ **One process dominating**: Unfair sharing
- ⚠️ **Many processes low usage**: Inefficient multi-tenancy

**Action**:
1. ✅ Identify unexpected processes
2. ✅ Check if multi-tenancy policy enforced
3. ✅ Consider GPU partitioning (MIG) for fair sharing
4. ✅ Optimize process scheduling

---

## 🚨 Troubleshooting Workflows

### Workflow 1: "Sudden Latency Spike Investigation"
**Symptoms**: Users report slow responses, P99 latency jumped

**Step-by-step**:
1. ✅ **Check Scenario 1 panels**:
   - GPU Utilization Variance → Stable or spiking?
   - Memory Allocation Churn → High during spike?
   - Throttling Events → Any throttling annotations?
   - ECC Errors → Any memory errors?

2. ✅ **Cross-reference with other dashboards**:
   - **vLLM Inference Dashboard** → Queue built up?
   - **GPU Overview Dashboard** → GPU saturated?
   - **CUDA Monitoring Dashboard** → Memory or sync issues?

3. ✅ **Identify root cause**:
   - If throttling → **Scenario 3: Thermal & Power**
   - If memory churn → **CUDA Monitoring Dashboard**
   - If GPU variance → **Scenario 4: Resource Abuse**
   - If none → Check application logs

4. ✅ **Take action based on root cause**

---

### Workflow 2: "Out of Memory Error Investigation"
**Symptoms**: Application crashes, CUDA OOM errors in logs

**Step-by-step**:
1. ✅ **Check Scenario 2 panels**:
   - Memory Usage Timeline → Sudden or gradual?
   - Memory Leak Detector → Positive delta?
   - Memory Fragmentation Score → High fragmentation?
   - Largest Memory Allocations → Any surprises?

2. ✅ **Determine OOM type**:
   - **Sudden spike** → Reduce batch size or sequence length
   - **Gradual growth** → Memory leak → Restart + investigate
   - **High fragmentation** → Restart to defragment

3. ✅ **Deep dive if leak**:
   - Go to **CUDA Monitoring Dashboard**
   - Use PID filter to identify leaking process
   - Check Alloc vs Free Balance
   - Collect logs and report

4. ✅ **Prevent recurrence**:
   - Set memory limits
   - Implement monitoring alerts
   - Optimize allocation patterns

---

### Workflow 3: "GPU Throttling Root Cause"
**Symptoms**: Performance degraded, GPU Overview shows throttling

**Step-by-step**:
1. ✅ **Check Scenario 3 panels**:
   - Temperature Over Time → Too hot?
   - Power Usage vs Limit → At limit?
   - Throttling Duration → How long?
   - Clock Speed During Throttling → Clocks dropped?

2. ✅ **Identify throttling cause**:
   - **Thermal** (temp > 85°C): Cooling issue
   - **Power** (at limit): Power-constrained
   - **Both**: Workload too intense

3. ✅ **Immediate mitigation**:
   - Reduce workload (lower batch size)
   - Check cooling system
   - Verify power delivery

4. ✅ **Long-term solution**:
   - Improve cooling
   - Increase power limit (if safe)
   - Distribute workload across more GPUs

---

### Workflow 4: "Resource Abuse Detection"
**Symptoms**: GPU busy but poor application performance, suspected contention

**Step-by-step**:
1. ✅ **Check Scenario 4 panels**:
   - Process Count → Expected number?
   - Top Memory Consumers → Known processes?
   - GPU Utilization by Process → Fair distribution?
   - CUDA Sync Rate by Process → Any inefficient processes?

2. ✅ **Identify problematic process**:
   - Unknown processes → Rogue process
   - High sync rate → Inefficient process
   - Unbalanced utilization → Contention

3. ✅ **Investigate process**:
   - Use **GPU Processes Dashboard** for details
   - Use `nvidia-smi` to see command line
   - Check if legitimate or rogue

4. ✅ **Take action**:
   - Kill rogue processes
   - Optimize inefficient processes
   - Implement fair sharing policies
   - Consider GPU partitioning (MIG)

---

## 💡 Pro Tips

1. **Time correlation is key**: Use time range selector to zoom into incident window

2. **Look for annotations**: Throttling and ECC error annotations mark important events

3. **Compare before/after**: Change time range to see "normal" vs "problem" periods

4. **Use scenario-based approach**: Don't get lost in all metrics - follow scenario sections

5. **Cross-reference dashboards**: This dashboard guides you - other dashboards provide details

6. **Set up annotations**: Add custom annotations for deployments, config changes

7. **Screenshot everything**: When escalating, provide timeline screenshots showing cause

---

## 🔍 Using Dashboard Effectively

### For Active Incidents
1. **Start with symptom**: Which scenario matches your problem?
2. **Use time selector**: Zoom into incident time window
3. **Follow scenario panels**: Top to bottom
4. **Cross-reference**: Jump to detailed dashboards when needed
5. **Document findings**: Take screenshots at each step

### For Post-Mortems
1. **Select incident time range**: e.g., "Last occurred 2 days ago"
2. **Review all scenarios**: Even if not obvious cause
3. **Look for correlations**: Multiple issues may be related
4. **Check annotations**: What events preceded incident?
5. **Document root cause**: Create incident report with findings

### For Proactive Monitoring
1. **Regular review**: Weekly scan of all scenarios
2. **Look for trends**: Degrading performance over time
3. **Identify risks**: Issues before they become critical
4. **Set up alerts**: Based on scenario thresholds

---

## 🆘 When to Escalate

**Escalate immediately if**:
- 🚨 ECC memory errors detected (hardware failure)
- 🚨 Continuous throttling (> 10 minutes)
- 🚨 Unknown processes consuming significant resources
- 🚨 Memory leak confirmed (> 2 GB growth in 10 minutes)

**Escalate within 1 hour if**:
- ⚠️ Memory fragmentation > 60%
- ⚠️ Excessive synchronization (> 1000 ops/sec sustained)
- ⚠️ Performance degraded with unclear root cause
- ⚠️ Multiple small issues (may be related)

**Gather before escalating**:
1. Screenshots from relevant scenario section
2. Time range of incident
3. Screenshots from related dashboards (GPU Overview, vLLM, CUDA)
4. Application logs (especially errors)
5. Recent changes (deployments, config, traffic)
6. Output from `nvidia-smi` during incident (if available)

---

## 📚 Related Dashboards

| For This Purpose | Use Dashboard |
|------------------|---------------|
| Identify problem initially | **GPU Fleet Overview** |
| vLLM performance details | **vLLM Inference Dashboard** |
| Memory deep dive | **CUDA Monitoring Dashboard** |
| Process identification | **GPU Processes Dashboard** |
| SLO compliance | **GPU SLO Dashboard** |
| Long-term trends | **GPU Capacity Planning** |

---

## 🎓 Glossary

- **P99 Latency**: 99th percentile latency (99% of requests faster than this)
- **ECC**: Error Correcting Code - detects/corrects GPU memory errors
- **Throttling**: GPU slowing down to prevent damage
- **OOM**: Out of Memory - allocation failed due to insufficient memory
- **Memory Churn**: Rate of memory allocation/deallocation
- **Fragmentation**: Memory scattered, preventing large allocations
- **Sync Rate**: Frequency of CPU waiting for GPU
- **Resource Abuse**: Process using more than fair share or inappropriately

---

**Remember**: This dashboard is for **diagnosis**, not monitoring. Start with overview dashboards, come here when you need to understand **why** something went wrong.
