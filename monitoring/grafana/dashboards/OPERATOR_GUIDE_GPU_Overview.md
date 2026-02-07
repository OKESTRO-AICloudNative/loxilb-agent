# GPU Fleet Overview Dashboard - Operator Guide

**Dashboard**: GPU Fleet Overview  
**UID**: `gpu-overview`  
**Target User**: AI Infrastructure Operators  
**Purpose**: High-level health monitoring of your GPU fleet

---

## 📋 What This Dashboard Shows

This is your **main control panel** for GPU health. Think of it like a car's dashboard - it shows you the most important information at a glance: temperature, speed (utilization), fuel level (memory), and warning lights (health scores).

---

## 🎯 Key Panels Explained

### 1. **GPU Utilization** (Top Left)
**What it shows**: How busy your GPU is (0-100%)

**How to read it**:
- **Green (0-60%)**: GPU is idle or lightly used - **Normal for standby**
- **Yellow (60-85%)**: GPU is working hard - **Normal during inference**
- **Red (85-100%)**: GPU is maxed out - **Good for training, may indicate bottleneck for inference**

**What's normal**:
- **Idle system**: 0-10%
- **Active vLLM server**: 40-80%
- **Training job**: 90-100%

**Problem indicators**:
- ⚠️ **Stuck at 0%**: GPU not being used despite workload running → Check if workload is actually using GPU
- ⚠️ **Always 100%**: Possible bottleneck → Check if adding more GPUs would help
- ⚠️ **Fluctuating wildly**: Unstable workload → Investigate request patterns

**Action**: If utilization is too high or too low, use the **vLLM Inference Dashboard** to see what's happening at the application level.

---

### 2. **GPU Temperature** (Top Center)
**What it shows**: GPU chip temperature in Celsius

**How to read it**:
- **Green (< 75°C)**: Cool and happy - **Safe**
- **Yellow (75-85°C)**: Getting warm - **Normal under load**
- **Red (> 85°C)**: Hot - **Check cooling**

**What's normal**:
- **Idle**: 30-45°C
- **Active inference**: 60-75°C
- **Heavy training**: 75-85°C

**Problem indicators**:
- 🚨 **> 90°C**: Overheating risk → GPU may throttle performance
- ⚠️ **Rapidly rising**: Cooling failure → Check fans/airflow
- ⚠️ **Always hot when idle**: Possible stuck process → Check **GPU Processes Dashboard**

**Immediate action if > 85°C**:
1. Check if cooling fans are working
2. Verify datacenter HVAC is operational
3. Look for dust buildup in server
4. Check **GPU Throttling** panel (next section)

---

### 3. **GPU Throttling** (Top Right)
**What it shows**: Is the GPU slowing itself down to prevent damage?

**How to read it**:
- **0 (Green)**: No throttling - **Perfect**
- **1 (Red)**: GPU is throttling - **Problem!**

**What throttling means**:
The GPU is protecting itself by reducing performance because:
- 🔥 **Temperature too high** (> 90°C)
- ⚡ **Power limit reached**
- 🔌 **Voltage issue**

**Problem indicators**:
- 🚨 **Any non-zero value**: Performance degradation in progress

**Immediate action if throttling**:
1. Check **GPU Temperature** panel
2. Check **Power Usage** panel
3. Reduce workload temporarily
4. Investigate cooling system
5. If persistent, open support ticket

---

### 4. **Memory Utilization** (Second Row, Left)
**What it shows**: How much GPU memory is being used (percentage)

**How to read it**:
- **Green (0-70%)**: Plenty of memory available
- **Yellow (70-90%)**: Getting full - **Monitor closely**
- **Red (> 90%)**: Almost full - **Risk of OOM errors**

**What's normal**:
- **Idle vLLM**: 20-40% (model loaded)
- **Active inference**: 50-80%
- **Training**: 80-95%

**Problem indicators**:
- 🚨 **> 95%**: Out of memory (OOM) risk → Requests may fail
- ⚠️ **Steadily increasing**: Memory leak → Check **CUDA Monitoring Dashboard**
- ⚠️ **Sudden spike**: Large batch request → Normal if occasional

**Action if > 85%**:
1. Check **GPU Memory Used/Free** panels to see absolute values
2. Go to **GPU Processes Dashboard** to see which process is using memory
3. Go to **CUDA Monitoring Dashboard** to check for memory leaks
4. Consider reducing batch size or max sequence length

---

### 5. **Memory Used** / **Memory Free** (Second Row, Center/Right)
**What it shows**: Actual GB of memory used and available

**How to read it**:
- Shows exact numbers instead of percentages
- Total = Used + Free (usually 24GB for A10G, 40GB for A100, 80GB for A100-80GB)

**Example**:
- **Used: 18 GB, Free: 6 GB** → Total 24GB GPU (A10G), 75% full
- **Used: 60 GB, Free: 20 GB** → Total 80GB GPU (A100-80GB), 75% full

**Problem indicators**:
- ⚠️ **Free < 2 GB**: Very tight on memory
- ⚠️ **Used keeps growing**: Potential memory leak

**What to check**:
- Compare "Used" value to "Active Allocations" in **CUDA Monitoring Dashboard**
- If they don't match closely, there might be fragmentation

---

### 6. **Power Usage** (Third Row, Left)
**What it shows**: How much power the GPU is consuming (Watts)

**How to read it**:
- Each GPU model has a maximum power limit
- **A10G**: Max ~150W
- **A100**: Max ~300-400W

**What's normal**:
- **Idle**: 50-80W
- **Active inference**: 150-250W
- **Training**: 250-400W

**Problem indicators**:
- ⚠️ **At max power + throttling = 1**: Power-limited performance
- ⚠️ **High power but low utilization**: Inefficient workload
- ⚠️ **Unusually low when busy**: Hardware issue

**Action if power = max AND throttling**:
- Workload is limited by power delivery
- Consider spreading work across more GPUs
- Check if power capping is configured

---

### 7. **SM Clock** / **Memory Clock** (Third Row, Center/Right)
**What it shows**: GPU processor and memory speeds (MHz)

**How to read it**:
- Higher = faster
- GPU automatically adjusts clock speeds based on workload
- **Idle**: Low clocks to save power
- **Busy**: High clocks for performance

**What's normal**:
- **Idle clocks**: 500-800 MHz
- **Active clocks**: 1200-1800 MHz
- Varies by GPU model

**Problem indicators**:
- ⚠️ **Low clocks when busy**: GPU is throttling → Check temperature and power
- ⚠️ **Clocks stuck at minimum**: Driver issue or power management problem

**When to worry**: If utilization is high (>80%) but clocks are low (<1000 MHz), something is wrong.

---

### 8. **Overall Health Score** (Bottom Row, Left - Gauge)
**What it shows**: Combined health rating (0-100)

**How to read it**:
- **90-100 (Green)**: Excellent health
- **70-89 (Yellow)**: Some concerns
- **< 70 (Red)**: Significant issues

**Health is calculated from**:
- Temperature (30%)
- Memory utilization (25%)
- GPU utilization (25%)
- Error rate (20%)

**Problem indicators**:
- 🚨 **< 70**: Multiple problems detected
- ⚠️ **Sudden drop**: Recent degradation

**Action if health < 80**:
1. Check individual health scores (temperature, memory, utilization)
2. Look for red/yellow panels
3. Check **GPU Troubleshooting Dashboard** for details

---

### 9. **Temperature Health** (Bottom Row, Gauge 1)
**What it shows**: How well the GPU is managing heat (0-100)

**Scoring**:
- **100**: < 65°C (Cool)
- **80**: 65-75°C (Warm)
- **50**: 75-85°C (Hot)
- **< 30**: > 85°C (Critical)

**Problem indicators**:
- 🚨 **< 50**: Temperature issues

---

### 10. **Memory Health** (Bottom Row, Gauge 2)
**What it shows**: How healthy memory usage is (0-100)

**Scoring**:
- **100**: < 70% used (Plenty of space)
- **80**: 70-85% used (Getting full)
- **50**: 85-95% used (Tight)
- **< 30**: > 95% used (Critical)

**Problem indicators**:
- 🚨 **< 50**: Memory pressure

---

### 11. **Utilization Health** (Bottom Row, Gauge 3)
**What it shows**: Whether utilization level is healthy (0-100)

**Scoring**:
- **100**: 40-80% (Efficient usage)
- **80**: 20-40% or 80-95% (Acceptable)
- **50**: < 20% or > 95% (Sub-optimal)
- **< 30**: 0% (Unused) or 100% (Saturated)

**Problem indicators**:
- ⚠️ **Low score + low utilization**: GPU underutilized → Wasting resources
- ⚠️ **Low score + high utilization**: GPU saturated → Need more capacity

---

### 12. **GPU Utilization Timeline** (Large Graph, Bottom)
**What it shows**: GPU utilization percentage over time

**How to read it**:
- X-axis: Time (last 15 minutes by default)
- Y-axis: Utilization % (0-100%)
- Multiple lines if multiple GPUs

**Patterns to recognize**:

**Healthy patterns**:
- 📊 **Steady medium level (40-80%)**: Consistent workload - Good
- 📊 **Regular spikes**: Batch processing - Normal
- 📊 **Low with occasional peaks**: On-demand inference - Normal

**Problem patterns**:
- ⚠️ **Flatline at 0%**: GPU not used - Check workload
- ⚠️ **Flatline at 100%**: GPU bottleneck - Need more capacity
- ⚠️ **Wild oscillations**: Unstable workload - Investigate application
- ⚠️ **Sudden drop to 0**: Process crash - Check logs

**How to investigate patterns**:
1. Hover over timeline to see exact values
2. Zoom in to see detail (click and drag)
3. Check if pattern correlates with request rate in **vLLM Dashboard**

---

## 🚨 Common Scenarios & What To Do

### Scenario 1: "GPU is hot (>85°C) and throttling"
**Symptoms**:
- Temperature panel = Red (>85°C)
- Throttling panel = 1 (Red)
- Overall Health < 70

**What's happening**: GPU is overheating and protecting itself by slowing down

**Immediate actions**:
1. ✅ Check datacenter cooling - Is HVAC working?
2. ✅ Check server fans - Are they spinning?
3. ✅ Reduce workload temporarily - Scale down requests
4. ✅ Check for dust buildup - Clean if accessible
5. ✅ Verify thermal paste hasn't dried out (if older hardware)

**Long-term fix**: Improve cooling or reduce power limit

---

### Scenario 2: "Memory is almost full (>90%)"
**Symptoms**:
- Memory Utilization = Red (>90%)
- Memory Free < 2 GB
- Memory Health < 50

**What's happening**: GPU memory is nearly exhausted, OOM errors likely

**Immediate actions**:
1. ✅ Go to **GPU Processes Dashboard** → See which process is using memory
2. ✅ Go to **CUDA Monitoring Dashboard** → Check for memory leaks (growing allocations)
3. ✅ Reduce batch size in vLLM configuration
4. ✅ Reduce max_num_seqs or max_seq_len in vLLM
5. ✅ If memory leak detected → Restart vLLM service

**Long-term fix**: 
- Use GPU with more memory (e.g., A100-80GB)
- Optimize model quantization (int8, int4)
- Enable tensor parallelism across multiple GPUs

---

### Scenario 3: "GPU utilization is 0% but workload is running"
**Symptoms**:
- Utilization = 0% (Green but wrong)
- Process is running (ps aux shows vllm)
- Requests are failing or slow

**What's happening**: Application isn't using GPU correctly

**Immediate actions**:
1. ✅ Check vLLM logs - Look for CUDA errors
2. ✅ Verify CUDA_VISIBLE_DEVICES is set correctly
3. ✅ Check if model loaded to CPU instead of GPU
4. ✅ Restart vLLM service
5. ✅ Check **GPU Processes Dashboard** - Is vLLM process listed?

**Common causes**:
- CUDA driver issue
- Model loaded to CPU by mistake
- GPU not visible to container (Docker/K8s)

---

### Scenario 4: "Utilization is 100% constantly"
**Symptoms**:
- Utilization = 100% (Red)
- Utilization Health < 50
- Timeline shows flatline at 100%

**What's happening**: GPU is saturated - performance bottleneck

**Is this a problem?**
- ✅ **Training**: Expected and good - You want 100%
- ⚠️ **Inference**: Indicates capacity limit - Requests queuing

**Actions for inference workload**:
1. ✅ Check **vLLM Inference Dashboard** → Look at "Waiting Requests" panel
2. ✅ Check **vLLM Inference Dashboard** → Check if latency (TTFT/ITL) is increasing
3. ✅ If queue is growing → Add more GPU capacity
4. ✅ If latency is acceptable → Monitor but no immediate action needed

**Long-term fix**: Horizontal scaling (add more GPUs/nodes)

---

### Scenario 5: "Health score dropped suddenly"
**Symptoms**:
- Overall Health was 95, now 60
- Multiple health gauges yellow/red
- Timeline shows sudden change

**What's happening**: Something changed recently

**Immediate actions**:
1. ✅ Check what changed:
   - New deployment?
   - Configuration change?
   - Increased traffic?
2. ✅ Look at individual health scores:
   - If Temperature Health low → Cooling issue
   - If Memory Health low → Memory leak or increased batch size
   - If Utilization Health low → Workload pattern changed
3. ✅ Check **GPU Troubleshooting Dashboard** for detailed diagnostics
4. ✅ Review recent changes and consider rollback

---

## 🔍 How to Use Dashboard Filters

### Instance Filter (Top of dashboard)
**What it does**: Select which GPU node(s) to monitor

**When to use**:
- **"All"**: Fleet-wide overview (default)
- **Single instance**: Deep dive on one node
- **Multiple instances**: Compare specific nodes

**Example**: If you have 3 GPU nodes and one is showing problems, select just that instance to focus.

---

### Device ID Filter
**What it does**: Select which GPU(s) on selected node(s)

**When to use**:
- **"All"**: See all GPUs (default)
- **"0"**: Just GPU 0 on each node
- **"0,1"**: Compare first two GPUs

**Example**: If node has 4 GPUs and GPU 2 is hot, select "device_id=2" to isolate it.

---

### Time Range (Top Right)
**Default**: Last 15 minutes  
**Change to**: 1h, 6h, 24h for historical analysis

**When to change**:
- Investigating past incidents
- Looking for patterns over time
- Capacity planning

---

## 📊 Dashboard Workflow

### Daily Health Check (5 minutes)
1. Open dashboard with "All" instances
2. Quick scan:
   - ✅ All temperatures green/yellow? 
   - ✅ No throttling?
   - ✅ Memory not red?
   - ✅ Overall health > 80?
3. If all green → You're good!
4. If any red → Follow scenario guides above

---

### Investigating an Alert
1. Check which panel triggered alert
2. Use filters to isolate problem node/GPU
3. Check related panels (e.g., if temp high, check throttling and power)
4. Go to specialized dashboard:
   - High memory → **CUDA Monitoring Dashboard**
   - Performance issue → **vLLM Inference Dashboard**
   - Unknown problem → **GPU Troubleshooting Dashboard**

---

### Capacity Planning
1. Change time range to 24h or 7d
2. Look at utilization timeline
3. Questions to ask:
   - Are we consistently > 80%? → Need more capacity
   - Are we consistently < 30%? → Over-provisioned
   - Are there daily patterns? → Schedule scaling

---

## 💡 Pro Tips

1. **Set up bookmarks**: Save filtered views for each node
2. **Use refresh interval**: Set to 5s for live monitoring, 30s for normal use
3. **Take screenshots**: When reporting issues, screenshot shows full context
4. **Learn your baseline**: Know what "normal" looks like for your workload
5. **Check related dashboards**: Don't rely on just one dashboard - cross-reference

---

## 🆘 When to Escalate

**Escalate immediately if**:
- 🚨 Temperature > 90°C
- 🚨 Throttling = 1 for > 5 minutes
- 🚨 Memory utilization > 95% sustained
- 🚨 Overall health < 50
- 🚨 Utilization = 0% when workload should be running

**Escalate within 1 hour if**:
- ⚠️ Temperature > 85°C sustained
- ⚠️ Memory utilization > 90% sustained
- ⚠️ Health score dropped >20 points suddenly
- ⚠️ Utilization patterns changed unexpectedly

**Gather before escalating**:
1. Screenshot of this dashboard
2. Time range when issue started
3. Instance and device_id affected
4. Any recent changes (deployment, config, traffic)
5. Relevant logs from application

---

## 📚 Related Dashboards

| Issue | Go To Dashboard |
|-------|----------------|
| Memory problems | **CUDA Monitoring Dashboard** |
| Performance/latency issues | **vLLM Inference Dashboard** |
| Per-process analysis | **GPU Processes Dashboard** |
| Detailed diagnostics | **GPU Troubleshooting Dashboard** |
| SLO violations | **GPU SLO Dashboard** |
| Future planning | **GPU Capacity Planning Dashboard** |

---

## 🎓 Glossary

- **Utilization**: How busy the GPU is (% of time doing work)
- **Memory Utilization**: How full GPU memory is (% of capacity used)
- **Throttling**: GPU slowing itself down to prevent damage
- **SM Clock**: Speed of GPU processors (higher = faster)
- **OOM**: Out of Memory error (ran out of GPU memory)
- **Health Score**: Combined metric of GPU wellness (0-100)

---

**Remember**: This dashboard is your first stop for GPU health. If something looks wrong here, use the specialized dashboards to dig deeper!
