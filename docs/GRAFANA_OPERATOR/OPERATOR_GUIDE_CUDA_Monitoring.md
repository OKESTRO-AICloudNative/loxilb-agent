# CUDA Runtime Monitoring Dashboard - Operator Guide

**Dashboard**: CUDA Runtime Monitoring  
**UID**: `cuda-monitoring`  
**Target User**: AI Infrastructure Operators  
**Purpose**: Monitor CUDA library usage and detect memory issues

---

## 📋 What This Dashboard Shows

This dashboard monitors **CUDA library calls** made by your AI applications (like vLLM). CUDA is the low-level library that talks to NVIDIA GPUs. Think of it like monitoring the plumbing in a building - you're watching water (memory) flow in and out, checking for leaks, and making sure pipes aren't clogged (synchronization delays).

**Key capabilities**:
- Track memory allocations and leaks
- Monitor data transfer speeds (CPU ↔ GPU)
- Detect synchronization bottlenecks
- Per-process analysis (isolate which application is causing issues)

---

## 🎯 When to Use This Dashboard

Use CUDA Monitoring when:
- ✅ GPU memory keeps growing → **Check for memory leaks**
- ✅ Performance degrading over time → **Look for excessive synchronization**
- ✅ Slow inference → **Check data transfer bottlenecks**
- ✅ Multiple applications per GPU → **Identify which process is problematic**
- ✅ Memory errors (OOM) → **Track allocation patterns**

**Don't start here**: Start with **GPU Fleet Overview** or **vLLM Inference Dashboard**. Come here when you need deep diagnostics.

---

## 🧠 CUDA Concepts Simplified

### What is CUDA?
CUDA is NVIDIA's library for GPU programming. When vLLM (or any AI app) uses the GPU:

1. **Allocate memory**: `cudaMalloc()` - Ask GPU for memory (like `malloc` for CPU)
2. **Transfer data**: `cudaMemcpy()` - Move data between CPU and GPU
3. **Run computation**: Kernels execute on GPU
4. **Synchronize**: `cudaDeviceSynchronize()` - Wait for GPU to finish
5. **Free memory**: `cudaFree()` - Release memory back to GPU

This dashboard tracks these operations using **eBPF** (a Linux kernel technology that intercepts function calls without modifying the application).

---

## 📊 Dashboard Sections

### Section 1: **Memory Management** (8 panels)
Track GPU memory allocations and detect leaks

### Section 2: **Memory Transfers** (4 panels)
Monitor data movement speed between CPU and GPU

### Section 3: **Synchronization** (6 panels)
Detect blocking operations and pipeline stalls

### Section 4: **Activity Analysis** (2 panels)
High-level health checks and leak detection

---

## 🎯 Section 1: Memory Management

### 1. **Active Allocations** (Top Left, Big Number in MB)
**What it shows**: Total GPU memory currently allocated and NOT freed

**How to read it**:
- Shows memory in use via CUDA allocations
- Converts bytes to MB for readability (1024 MB = 1 GB)
- Should match (roughly) "Memory Used" in **GPU Overview Dashboard**

**What's normal**:
- **vLLM idle**: 10-20 GB (model loaded)
- **vLLM active**: 15-22 GB (model + KV cache)
- **Training**: 20-40+ GB depending on batch size

**Problem indicators**:
- 🚨 **Continuously growing**: Memory leak - allocations without frees
- ⚠️ **Much higher than GPU Memory Used**: Fragmentation or tracking mismatch
- ⚠️ **Sudden jump**: Large allocation (batch size increased?)

**Action if growing continuously**:
1. ✅ Check **Memory Growth 5m Delta** panel (bottom right) - confirms leak
2. ✅ Use **PID filter** to identify which process
3. ✅ Check vLLM logs for errors
4. ✅ Consider restarting application to reclaim memory
5. ✅ Report to development team if reproducible

---

### 2. **Active Allocation Objects** (Top Row, Number)
**What it shows**: Count of CUDA allocations that haven't been freed

**How to read it**:
- Each `cudaMalloc()` call creates an allocation object
- Each `cudaFree()` removes one
- Number = Total mallocs - Total frees

**What's normal**:
- **Stable application**: 100-500 objects (steady state)
- **Growing slightly over time**: Normal for some apps
- **Changes with activity**: More requests = more allocations temporarily

**Problem indicators**:
- 🚨 **Growing continuously**: Memory leak
- ⚠️ **Very high (> 10,000)**: Too many small allocations (inefficient)

**Action**: Usually correlates with Active Allocations. If objects growing but bytes stable, many small leaks.

---

### 3. **Total Allocated (Lifetime)** (Top Row, Number in MB)
**What it shows**: Total memory allocated since monitoring started (cumulative)

**How to read it**:
- Counter that only goes up
- Shows total `cudaMalloc()` activity over time

**What's normal**:
- Continuously growing (expected)
- Rate depends on application behavior

**Use for**:
- Understanding allocation patterns
- Calculating allocation rate (see next panel)

**Not useful for**: Detecting current issues (use Active Allocations instead)

---

### 4. **Total Freed (Lifetime)** (Top Row, Number in MB)
**What it shows**: Total memory freed since monitoring started (cumulative)

**How to read it**:
- Counter that only goes up
- Shows total `cudaFree()` activity

**What's normal**:
- Should be close to "Total Allocated"
- Gap = Active Allocations

**Problem indicators**:
- ⚠️ **Much less than Total Allocated**: Large active allocations (normal for long-running apps)
- 🚨 **Gap growing over time**: Memory leak

**Check**: Total Allocated - Total Freed ≈ Active Allocations (should be true)

---

### 5. **Allocation Rate** (Middle Row, Left)
**What it shows**: `cudaMalloc()` calls per second

**How to read it**:
- Higher = More memory allocation activity
- Spiky = Batch processing or request handling

**What's normal**:
- **Idle**: 0-1 alloc/s
- **Light load**: 1-10 alloc/s
- **Heavy load**: 10-100+ alloc/s
- **Startup**: 100-1000 alloc/s (model loading)

**Problem indicators**:
- 🚨 **Extremely high (> 1000 alloc/s) sustained**: Possible allocation thrashing
- ⚠️ **High rate + growing active memory**: Leak in progress

**Use for**:
- Understanding allocation patterns
- Detecting abnormal behavior

---

### 6. **Free Rate** (Middle Row, Left)
**What it shows**: `cudaFree()` calls per second

**How to read it**:
- Should roughly match allocation rate over time
- Lag is normal (allocate → use → free takes time)

**What's normal**:
- Similar to allocation rate
- Slightly delayed (allocate first, free later)

**Problem indicators**:
- 🚨 **Much lower than allocation rate sustained**: Memory leak
- ⚠️ **Always 0**: Nothing being freed (leak or long-running allocations)

**Check**: Compare with Allocation Rate in timeline.

---

### 7. **Memory Timeline** (Large Graph)
**What it shows**: Active allocations over time (by device and process)

**How to read it**:
- X-axis: Time
- Y-axis: Memory in MB
- Multiple lines if multiple GPUs or processes
- Legend shows device_id and PID

**Healthy patterns**:
- 📊 **Flat line**: Stable memory usage (ideal for inference)
- 📊 **Small waves**: Normal allocation/free cycles
- 📊 **Step increases**: Batch size increases or model changes (normal if expected)

**Problem patterns**:
- ⚠️ **Steady upward slope**: Memory leak 🚨
- ⚠️ **Sawtooth**: Allocate/free cycles (normal but check if too frequent)
- ⚠️ **Sudden jump no return**: Large allocation not freed

**How to investigate**:
1. Identify which line is problematic
2. Note device_id and PID from legend
3. Use filters to isolate that process
4. Check **Alloc vs Free Balance** panel

---

### 8. **Allocation Objects Timeline** (Graph)
**What it shows**: Count of active allocations over time

**How to read it**:
- Similar to Memory Timeline but shows object count
- Useful for detecting "many small leaks" vs "few large leaks"

**Patterns**:
- If this grows but Memory Timeline flat → Many small allocations
- If both grow proportionally → Normal leak pattern
- If Memory Timeline grows but this flat → Few large allocations

---

## 🎯 Section 2: Memory Transfers

Memory transfers move data between CPU (host) and GPU (device). Slow transfers = performance bottleneck.

### 9. **Host to Device (H2D) Bandwidth** (Stat Panel, MB/s)
**What it shows**: Data transfer speed from CPU to GPU

**How to read it**:
- Shows MB/s (megabytes per second)
- Higher = More data being copied to GPU

**What's normal**:
- **PCIe Gen3 x16**: Up to ~12 GB/s theoretical, 8-10 GB/s practical
- **PCIe Gen4 x16**: Up to ~24 GB/s theoretical, 16-20 GB/s practical
- **Typical inference**: 100-500 MB/s (input tokens)
- **Typical training**: 1-5 GB/s (data loading)

**Problem indicators**:
- ⚠️ **Very low (< 100 MB/s) during active load**: Possible bottleneck
- ⚠️ **Much lower than expected**: Check PCIe version and lanes

**What causes H2D transfers**:
- Input data (prompts, images, etc.)
- Model loading (startup)
- Batch data

**Action if suspiciously low**: Check if data is already on GPU or being cached.

---

### 10. **Device to Host (D2H) Bandwidth** (Stat Panel, MB/s)
**What it shows**: Data transfer speed from GPU to CPU

**How to read it**:
- Shows results being copied back to CPU
- Usually lower than H2D (less data out than in)

**What's normal**:
- **Typical inference**: 10-100 MB/s (output tokens)
- **Typical training**: 100 MB-1 GB/s (gradients, checkpoints)

**Problem indicators**:
- ⚠️ **Unexpectedly high**: Copying too much data back (inefficient)

**What causes D2H transfers**:
- Output results
- Metrics/logging
- Debugging/profiling

---

### 11. **Device to Device (D2D) Bandwidth** (Stat Panel, MB/s)
**What it shows**: Data transfers between GPUs (multi-GPU setups only)

**How to read it**:
- Only relevant for multi-GPU systems
- Shows NVLink or PCIe transfers between GPUs

**What's normal**:
- **NVLink**: 50-300 GB/s possible
- **PCIe**: 5-20 GB/s
- **Tensor Parallelism**: High D2D traffic expected

**Problem indicators**:
- ⚠️ **High D2D with performance issues**: Communication bottleneck in multi-GPU setup

**When this matters**: Multi-GPU training or tensor parallel inference.

---

### 12. **Bandwidth Timeline** (Large Graph, All Directions)
**What it shows**: H2D, D2H, and D2D bandwidth over time

**How to read it**:
- Three lines (H2D, D2H, D2D)
- Shows data transfer patterns

**Patterns**:
- 📊 **Spiky H2D at request time**: Normal (input loading)
- 📊 **Steady D2H during inference**: Normal (streaming outputs)
- 📊 **High D2D**: Multi-GPU communication

**Use for**:
- Identifying transfer bottlenecks
- Understanding data flow patterns
- Correlating with performance issues

---

## 🎯 Section 3: Synchronization

Synchronization = "GPU, wait until you're done before I do next thing". Too much = performance killer.

### 13. **Sync Rate** (Stat Panel, ops/sec)
**What it shows**: `cudaDeviceSynchronize()` calls per second

**How to read it**:
- How often application waits for GPU to finish
- Lower is usually better (less blocking)

**What's normal**:
- **Good inference**: 10-100 syncs/sec
- **Acceptable**: 100-500 syncs/sec
- **Too high**: > 1000 syncs/sec

**Problem indicators**:
- 🚨 **> 1000 syncs/sec sustained**: Excessive synchronization → Pipeline stalls
- ⚠️ **High sync rate + low GPU utilization**: CPU waiting for GPU too often

**What causes syncs**:
- Copying data (cudaMemcpy often syncs)
- Debugging code (explicit syncs)
- Poorly optimized kernels
- Host-device dependencies

**Action if too high**:
1. ✅ Check if this correlates with performance issues
2. ✅ Profile application to find sync sources
3. ✅ Consider async operations where possible
4. ✅ Report to development team

---

### 14. **Total Sync Duration** (Stat Panel, Seconds)
**What it shows**: Total time spent in `cudaDeviceSynchronize()` since monitoring started

**How to read it**:
- Cumulative time
- Grows continuously

**What's normal**:
- Depends on application uptime
- Rate of growth matters more than absolute value

**Use for**:
- Calculating average sync duration
- Understanding total blocking time

---

### 15. **Average Sync Duration** (Stat Panel, Nanoseconds)
**What it shows**: Mean time spent in each `cudaDeviceSynchronize()` call

**How to read it**:
- Calculated as: Total Duration / Sync Count
- Shows typical sync latency

**What's normal**:
- **Fast GPU work**: 1,000-10,000 ns (1-10 microseconds)
- **Moderate**: 10,000-100,000 ns (10-100 microseconds)
- **Heavy kernels**: 100,000-1,000,000 ns (0.1-1 milliseconds)
- **Very long**: > 1,000,000 ns (> 1 ms)

**Problem indicators**:
- ⚠️ **Very long average (> 1 ms)**: Heavy kernel work or GPU slow
- ⚠️ **Increasing over time**: GPU performance degrading

**What affects this**:
- Kernel complexity
- GPU utilization
- Data transfer size

---

### 16. **Kernel Launch Rate** (Stat Panel, launches/sec)
**What it shows**: How many CUDA kernels (GPU functions) are launched per second

**How to read it**:
- Each AI operation (matrix multiply, etc.) launches kernels
- Higher = More GPU activity

**What's normal**:
- **Idle**: 0-10 launches/sec
- **Active inference**: 100-1000 launches/sec
- **Training**: 1000-10000+ launches/sec

**Problem indicators**:
- ⚠️ **Very low when busy**: GPU not being used effectively
- ⚠️ **Extremely high (> 10000)**: Too many small kernels (inefficient)

**Use for**:
- Understanding GPU activity level
- Detecting kernel launch overhead

---

### 17. **Sync Rate Timeline** (Graph)
**What it shows**: Sync operations per second over time

**How to read it**:
- Shows synchronization patterns

**Healthy patterns**:
- 📊 **Low steady rate**: Minimal blocking
- 📊 **Spikes with requests**: Normal

**Problem patterns**:
- ⚠️ **High sustained rate**: Excessive blocking
- ⚠️ **Increasing trend**: Degrading efficiency

---

### 18. **Kernel Launch Timeline** (Graph)
**What it shows**: Kernel launches over time

**How to read it**:
- Correlates with GPU workload

**Patterns**:
- 📊 **Spikes with inference requests**: Normal
- 📊 **Steady rate during training**: Expected
- ⚠️ **Low rate when should be busy**: GPU underutilized

---

## 🎯 Section 4: Activity Analysis

### 19. **Alloc vs Free Balance** (Graph with Two Lines)
**What it shows**: Allocation rate (blue) vs Free rate (orange) over time

**How to read it**:
- **Blue line**: cudaMalloc() rate
- **Orange line**: cudaFree() rate
- Lines should track each other (balanced)

**Healthy patterns**:
- 📊 **Lines overlap**: Balanced allocation/free (good)
- 📊 **Blue spikes followed by orange spikes**: Allocate → use → free cycle (normal)

**Problem patterns**:
- 🚨 **Blue consistently above orange**: Memory leak in progress
- ⚠️ **Large gap sustained**: Growing active allocations

**This is your leak detector**: If blue > orange for > 10 minutes, investigate.

---

### 20. **Memory Growth 5m Delta** (Graph)
**What it shows**: Change in active allocations over last 5 minutes

**How to read it**:
- **Positive value**: Memory growing (possible leak)
- **Negative value**: Memory decreasing (freeing memory)
- **Near zero**: Stable memory usage (ideal)

**Thresholds**:
- **Green (< 500 MB delta)**: Normal fluctuations
- **Yellow (500 MB - 1 GB)**: Watch closely
- **Red (> 1 GB delta)**: Likely leak 🚨

**What's normal**:
- Fluctuations around 0
- Occasional positive spikes (batch size increase, then stable)

**Problem indicators**:
- 🚨 **Consistently positive (> 1 GB)**: Active memory leak
- ⚠️ **Positive trend over hours**: Slow leak

**Immediate action if > 1 GB positive**:
1. ✅ Use PID filter to identify process
2. ✅ Check vLLM logs for errors
3. ✅ Consider restarting application
4. ✅ Monitor to see if leak resumes
5. ✅ Collect diagnostics for development team

**This is your primary leak alert**: Set up monitoring alert on this panel.

---

## 🚨 Common Scenarios & What To Do

### Scenario 1: "GPU Memory keeps growing - Suspected leak"
**Symptoms**:
- Active Allocations continuously increasing
- Memory Growth 5m Delta > 1 GB (Red)
- Alloc vs Free Balance shows blue > orange
- Memory Timeline shows upward slope

**Diagnosis steps**:
1. ✅ **Confirm leak**: Check if Active Allocations growing steadily (not just batch change)
2. ✅ **Identify process**: Use PID filter to find which process
3. ✅ **Check rate**: Look at Allocation Rate vs Free Rate
4. ✅ **Timeline analysis**: When did leak start? (correlate with deployments/changes)

**Immediate actions**:
1. ✅ Check vLLM logs for errors or warnings
2. ✅ Check if recent code deployment or config change
3. ✅ If critical, restart affected process to reclaim memory
4. ✅ Monitor after restart to see if leak resumes

**Long-term actions**:
1. ✅ Collect diagnostics:
   - Screenshots of this dashboard
   - vLLM logs
   - Process ID and node
   - When leak started
2. ✅ Report to development team with reproduction steps
3. ✅ Implement monitoring alert (Active Allocations growth)

**Prevention**:
- Set up alerts on "Memory Growth 5m Delta > 1 GB"
- Regular memory health checks
- Automated restarts if memory exceeds threshold

---

### Scenario 2: "Inference is slow - Checking for bottlenecks"
**Symptoms**:
- vLLM latency high (from **vLLM Inference Dashboard**)
- GPU utilization not maxed (from **GPU Overview**)
- Suspecting CPU-GPU transfer bottleneck

**Diagnosis steps**:
1. ✅ Check **H2D Bandwidth**: Is it low (< 100 MB/s) during active load?
2. ✅ Check **Sync Rate**: Is it high (> 1000/sec)?
3. ✅ Check **Average Sync Duration**: Is it long (> 1 ms)?
4. ✅ Compare with **GPU Utilization**: If utilization < 80% but syncs high, synchronization is bottleneck

**Immediate actions**:
- If H2D bandwidth low: Check PCIe connectivity, ensure GPU getting data
- If sync rate high: Application may need optimization (async operations)
- If both normal: Bottleneck is elsewhere (check **vLLM Dashboard** and **GPU Dashboard**)

**When CUDA is NOT the problem**:
- If all CUDA metrics look normal, bottleneck is likely:
  - GPU compute bound (GPU at 100%)
  - Application logic (CPU processing)
  - Network (request arrival)

---

### Scenario 3: "Multiple processes, which one has issues?"
**Symptoms**:
- Multiple vLLM instances or applications per GPU
- One causing problems but unclear which

**Diagnosis steps**:
1. ✅ Open PID filter dropdown (top of dashboard)
2. ✅ See list of all process IDs using GPU
3. ✅ Select each PID one at a time
4. ✅ Check:
   - Active Allocations (which PID has growing memory?)
   - Allocation Rate (which PID is most active?)
   - Memory Timeline (which line is problematic?)

**Process identification**:
- PID visible in dashboard filter
- Cross-reference with `nvidia-smi` or **GPU Processes Dashboard**
- Use `ps -p <PID> -o comm=` on node to see process name

**Action**: Once identified, investigate/restart that specific process.

---

### Scenario 4: "Excessive synchronization - Performance impact"
**Symptoms**:
- Sync Rate > 1000 ops/sec sustained
- GPU Utilization (GPU Overview) < 80%
- Inference latency higher than expected

**What's happening**: Application is blocking on GPU too often, preventing GPU from staying busy

**Diagnosis steps**:
1. ✅ Check **Sync Rate Timeline**: Is it consistently high?
2. ✅ Check **Average Sync Duration**: Are syncs fast or slow?
3. ✅ Correlate with **GPU Utilization Timeline**: Does high sync = low GPU util?

**Root causes**:
- Too many `cudaDeviceSynchronize()` calls in code
- Many small kernels with syncs between them
- CPU-bound pipeline waiting for GPU constantly
- Debugging code left in production

**Actions**:
1. ✅ Profile application to find sync sources
2. ✅ Check if debug mode enabled (disable for production)
3. ✅ Consider application optimization (async operations)
4. ✅ Report to development team with metrics

**Why this matters**: Excessive syncs prevent GPU pipeline from staying full, reducing throughput.

---

### Scenario 5: "Memory fragmentation suspected"
**Symptoms**:
- Active Allocations (CUDA) != Memory Used (GPU Overview)
- Large number of Active Allocation Objects but moderate memory
- Allocation/Free cycles frequent

**What's happening**: GPU memory fragmented - many small allocations scattered

**Diagnosis steps**:
1. ✅ Compare **Active Allocations** (this dashboard) with **Memory Used** (**GPU Overview**)
2. ✅ Check **Active Allocation Objects**: High count (> 5000)?
3. ✅ Look at **Allocation Rate**: Many small allocations (> 1000/sec)?

**Impacts**:
- Wasted memory (gaps between allocations)
- Slower allocation performance
- May hit "out of memory" despite available memory

**Actions**:
1. ✅ Consider memory pool usage (PyTorch caching allocator)
2. ✅ Restart application to defragment
3. ✅ Check if batch size or sequence length very variable
4. ✅ Consider fixed-size allocations where possible

---

## 🔍 How to Use Dashboard Filters

### Instance Filter
**What it does**: Select which GPU node(s) to monitor

**When to use**:
- **"All"**: Fleet-wide CUDA activity
- **Single instance**: Focus on one node
- Multi-node troubleshooting

---

### Device ID Filter
**What it does**: Select which GPU(s)

**When to use**:
- **"All"**: All GPUs on selected nodes
- **Specific device**: Isolate one GPU

---

### PID Filter (Process ID)
**What it does**: Select which process(es) to monitor

**When to use**:
- **"All"**: All processes combined (default)
- **Specific PID**: Isolate one application (most useful!)

**How to use PID filter**:
1. Note all PIDs in dropdown
2. Select one PID
3. View its CUDA behavior
4. Compare with other PIDs
5. Identify problematic process

**Pro tip**: Use with **GPU Processes Dashboard** to map PID to application name.

---

## 📊 Daily Monitoring Workflow

### Quick Health Check (2 minutes)
1. Open dashboard with "All" filters
2. Check **Memory Growth 5m Delta**:
   - ✅ Near 0? → Good
   - 🚨 > 1 GB? → Investigate leak
3. Check **Active Allocations**:
   - ✅ Stable? → Good
   - ⚠️ Growing? → Check timeline
4. Check **Sync Rate**:
   - ✅ < 500/sec? → Good
   - ⚠️ > 1000/sec? → Check performance impact

---

### Weekly Memory Health Review
1. Change time range to 7d
2. Look at **Memory Timeline**:
   - Any upward trends?
   - Patterns correlating with deployments?
3. Review **Alloc vs Free Balance**:
   - Balanced over week?
   - Any sustained imbalances?
4. Check **Sync Rate Timeline**:
   - Increasing over time?
   - Spikes correlating with issues?

---

### Investigating Memory Leak
1. Confirm leak:
   - **Memory Timeline**: Upward slope
   - **Memory Growth 5m Delta**: Positive
   - **Alloc vs Free**: Blue > Orange
2. Identify culprit:
   - Use **PID filter** to isolate process
   - Note when leak started (timeline)
3. Gather evidence:
   - Screenshot dashboard
   - Note PID and process name
   - Document reproduction steps
4. Take action:
   - Restart process if critical
   - Report to dev team
   - Monitor for recurrence

---

## 💡 Pro Tips

1. **Learn your baseline**: Know typical Active Allocations for your workload
2. **PID filter is your friend**: Use it to isolate problems in multi-process environments
3. **Correlate with other dashboards**: CUDA issues often show up as GPU/vLLM issues first
4. **Set up alerts**:
   - Memory Growth 5m Delta > 1 GB
   - Sync Rate > 1000/sec for 5 min
   - Active Allocations > 80% of GPU memory
5. **Use for postmortems**: Timeline shows what happened before crash/OOM

---

## 🆘 When to Escalate

**Escalate immediately if**:
- 🚨 Memory Growth > 2 GB in 5 minutes (rapid leak)
- 🚨 Active Allocations approaching total GPU memory (OOM imminent)
- 🚨 Process consuming abnormal memory (compared to baseline)

**Escalate within 1 hour if**:
- ⚠️ Memory Growth > 1 GB sustained (slow leak)
- ⚠️ Sync Rate > 1000/sec with performance issues
- ⚠️ Allocation patterns changed unexpectedly

**Gather before escalating**:
1. Screenshot of this dashboard (full time range)
2. Screenshot of **Memory Timeline** showing leak
3. PID of problematic process
4. Process name (from `ps` or **GPU Processes Dashboard**)
5. vLLM/application logs
6. When issue started (correlate with deployments)
7. Any error messages or OOM events

---

## 📚 Related Dashboards

| Issue | Dashboard |
|-------|-----------|
| Memory usage at GPU level | **GPU Fleet Overview** |
| Which process is problematic | **GPU Processes Dashboard** |
| vLLM performance issues | **vLLM Inference Dashboard** |
| Overall GPU health | **GPU Troubleshooting Dashboard** |
| Memory SLO violations | **GPU SLO Dashboard** |

---

## 🎓 Glossary

- **cudaMalloc**: CUDA function to allocate GPU memory
- **cudaFree**: CUDA function to free GPU memory
- **cudaMemcpy**: CUDA function to copy data between CPU and GPU
- **cudaDeviceSynchronize**: CUDA function that blocks until GPU finishes all work
- **H2D**: Host to Device (CPU to GPU transfer)
- **D2H**: Device to Host (GPU to CPU transfer)
- **D2D**: Device to Device (GPU to GPU transfer)
- **PID**: Process ID - unique identifier for each running process
- **eBPF**: Linux technology used to intercept CUDA calls without modifying apps
- **Memory Leak**: Memory allocated but never freed, causing growth over time
- **Fragmentation**: Memory scattered in small pieces, wasting space
- **Kernel**: GPU function/program that executes on GPU
- **Synchronization**: Waiting for GPU to finish before continuing

---

**Remember**: This is a deep diagnostic tool. Start with high-level dashboards (GPU Overview, vLLM Inference) and come here when you need to understand CUDA-level behavior or investigate memory issues.
