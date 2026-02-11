# GPU Capacity Planning Dashboard - Operator Guide

**Dashboard**: GPU Capacity Planning  
**UID**: `gpu-capacity-planning`  
**Target User**: AI Infrastructure Operators & Capacity Planners  
**Purpose**: Forecast capacity needs, optimize costs, and plan GPU scaling

---

## 📋 What This Dashboard Shows

This dashboard is your **crystal ball for GPU infrastructure**. It helps you answer critical questions:
- "Do we have enough GPUs for next month?"
- "Are we wasting money on underutilized GPUs?"
- "When should we buy more hardware?"
- "Which teams are using the most resources?"

Think of it like financial planning for your home: you track spending (utilization), identify waste (underutilized GPUs), forecast future needs (capacity planning), and allocate budgets (resource allocation).

**Who should use this**:
- Infrastructure leads planning expansions
- FinOps teams optimizing cloud spend
- Capacity planners forecasting growth
- Team leads allocating resources

---

## 🎯 Key Concepts

### Capacity Planning 101

**Utilization**: How much you're using vs what you have
- **< 20%**: Wasted capacity (paying for GPUs not using)
- **20-60%**: Comfortable headroom (good for handling spikes)
- **60-80%**: Efficient utilization (sweet spot)
- **80-95%**: High utilization (may need more soon)
- **> 95%**: Oversubscribed (bottleneck, need more NOW)

**Forecasting**: Predicting future needs based on trends
- **Linear trend**: Usage growing steadily (easy to predict)
- **Exponential trend**: Rapid growth (act fast!)
- **Seasonal**: Patterns repeat (plan for peaks)
- **Flat**: Stable needs (optimize what you have)

**Cost Optimization**: Get same work done for less money
- Find underutilized GPUs (waste)
- Right-size workloads
- Consolidate when possible
- Decommission unused resources

---

## 📊 Dashboard Sections

### Section 1: **📊 Capacity Overview**
Current state of your GPU fleet

### Section 2: **💰 Cost Optimization - Underutilization Analysis**
Find waste and save money

### Section 3: **📈 Capacity Planning & Forecasting**
Predict when you'll need more GPUs

### Section 4: **🏢 Namespace/Tenant Resource Allocation**
Who's using what?

---

## 🎯 Section 1: Capacity Overview

This section shows your **current GPU inventory** - what you have and how it's being used.

### 1. **Total GPUs** (Big Number, Top Left)
**What it shows**: Total number of GPUs in your fleet

**How to read it**:
- Simple count of all GPUs being monitored
- Foundation for all other calculations

**What's normal**:
- **Small deployment**: 4-16 GPUs
- **Medium deployment**: 16-64 GPUs
- **Large deployment**: 64-256 GPUs
- **Enterprise**: 256+ GPUs

**Use this for**:
- Inventory tracking
- Quick sanity check
- Comparison with purchased hardware

**Problem indicators**:
- ⚠️ **Sudden decrease**: GPUs went offline
- ⚠️ **Doesn't match expected**: Monitoring issue or hardware missing

**Pro tip**: If this number changes unexpectedly, check **GPU Overview Dashboard** to see which GPUs are missing.

---

### 2. **Total Memory** (Big Number, Top Center-Left)
**What it shows**: Sum of all GPU memory across entire fleet

**How to read it**:
- Total capacity in bytes/GB
- Example: 8 × A100-80GB = 640GB total

**Calculation examples**:
- **8 × A10G (24GB each)**: 192GB total
- **16 × A100 (40GB each)**: 640GB total
- **32 × A100-80GB (80GB each)**: 2.56TB total

**Use this for**:
- Understanding total memory capacity
- Planning large model deployments
- Calculating memory per tenant/team

**Problem indicators**:
- ⚠️ **Less than expected**: Some GPUs offline or monitoring issue

---

### 3. **Available Memory** (Big Number with Thresholds, Top Center-Right)
**What it shows**: How much GPU memory is FREE right now across fleet

**How to read it**:
- Shows immediately available memory
- Green/Yellow/Red based on thresholds

**Thresholds**:
- **Green (> 40GB)**: Plenty of memory available ✅
- **Yellow (10-40GB)**: Running low ⚠️
- **Red (< 10GB)**: Critical - almost full 🚨

**What's normal**:
- **Light load**: 50-70% of total memory available
- **Moderate load**: 30-50% available
- **Heavy load**: 10-30% available

**Problem indicators**:
- 🚨 **< 10GB available**: Fleet nearly full, can't accept large jobs
- ⚠️ **Steadily decreasing**: Load increasing or memory leak
- ⚠️ **Less than 20% of total**: High utilization, consider scaling

**Immediate actions if < 10GB**:
1. ✅ Check **GPU Overview Dashboard** - Which GPUs are full?
2. ✅ Check **GPU Processes Dashboard** - What's using memory?
3. ✅ Review **CUDA Monitoring Dashboard** - Any memory leaks?
4. ✅ Consider scaling up immediately
5. ✅ Alert teams to potential job failures

**Business impact**: Insufficient available memory means new jobs will fail or be rejected.

---

### 4. **Avg Utilization** (Gauge, Top Right-Center)
**What it shows**: Average GPU utilization across entire fleet

**How to read it**:
- 0-100% scale
- Shows how "busy" your GPUs are on average

**Target ranges**:
- **< 20%**: Underutilized (wasting money) 💸
- **20-40%**: Light usage (room to grow) ✅
- **40-70%**: Good utilization (sweet spot) ✅✅
- **70-85%**: High utilization (efficient) ✅
- **85-95%**: Very high (plan expansion) ⚠️
- **> 95%**: Saturated (need more capacity NOW) 🚨

**What's normal depends on use case**:

**Inference workload**: 
- **Normal**: 40-70%
- **Why**: Need headroom for traffic spikes

**Training workload**:
- **Normal**: 80-95%
- **Why**: Want max utilization for batch jobs

**Mixed workload**:
- **Normal**: 50-80%
- **Why**: Balance between inference headroom and training efficiency

**Problem indicators**:
- 💸 **< 20%**: Wasting money, over-provisioned
- 🚨 **> 90% sustained**: Bottleneck, users experiencing delays
- ⚠️ **Trending upward to 90%+**: Need to plan expansion soon

**Actions by utilization**:

**< 20%** (Underutilized):
1. ✅ Check **Underutilized GPUs** panel (Section 2) - Which specific GPUs?
2. ✅ Consider consolidating workloads
3. ✅ Evaluate decommissioning some GPUs
4. ✅ Review if workloads are CPU-bound instead of GPU-bound

**70-85%** (Getting High):
1. ✅ Check **Utilization Trend** - Is it growing?
2. ✅ Review **Forecasting** section - When will you hit 90%?
3. ✅ Start planning for expansion (procurement takes time!)
4. ✅ Optimize workloads if possible

**> 90%** (Critical):
1. ✅ Check **GPU Overview Dashboard** - Are all GPUs maxed?
2. ✅ Check **vLLM Inference Dashboard** - Are queues building?
3. ✅ Immediate scaling needed or workload reduction
4. ✅ Emergency capacity planning meeting

---

### 5. **Total Power (W)** (Big Number, Top Right-Center)
**What it shows**: Current power consumption of entire GPU fleet

**How to read it**:
- Sum of all GPU power draw in Watts
- Useful for datacenter planning and cost estimation

**Typical values by GPU type**:
- **A10G**: 50-150W each (idle to full load)
- **A100-40GB**: 100-400W each
- **A100-80GB**: 100-400W each

**Example calculations**:
- **16 × A100 at 70% load**: ~16 × 280W = 4,480W = 4.48 kW
- **32 × A10G at 40% load**: ~32 × 80W = 2,560W = 2.56 kW

**Use this for**:
- **Datacenter power planning**: Ensure adequate power supply
- **Cost estimation**: Calculate electricity costs
- **Cooling requirements**: Power = Heat (roughly 1:1)
- **Efficiency metrics**: Power per unit of work

**Cost calculation**:
```
Power Cost = (Total Watts / 1000) × Hours × Rate per kWh
Example: 5000W for 24h at $0.10/kWh = 5 × 24 × $0.10 = $12/day = $360/month
```

**Problem indicators**:
- ⚠️ **Much higher than expected**: Cooling failure causing high temps (GPUs draw more power when hot)
- ⚠️ **Approaching facility limits**: May need electrical infrastructure upgrade

---

### 6. **Active Processes** (Big Number, Bottom Right)
**What it shows**: Total number of GPU processes running across fleet

**How to read it**:
- Count of all processes using GPUs
- Includes training jobs, inference servers, notebooks, etc.

**What's normal**:
- **Development environment**: 5-20 processes
- **Inference cluster**: 1-4 processes per GPU (16-64 for 16 GPUs)
- **Training cluster**: 1-2 processes per GPU (8-32 for 16 GPUs)
- **Multi-tenant**: Highly variable

**Problem indicators**:
- ⚠️ **Too many processes per GPU**: Oversubscription, inefficiency
- ⚠️ **Too few processes**: Underutilization
- ⚠️ **Sudden spike**: Process leak or runaway jobs

**Rule of thumb**:
- **Inference**: 1-4 processes per GPU typical (multi-worker serving)
- **Training**: 1 process per GPU ideal (exclusive access)

**Action if abnormal**:
- Go to **GPU Processes Dashboard** for detailed breakdown

---

## 🎯 Section 2: Cost Optimization - Underutilization Analysis

This section helps you **find wasted capacity** and save money. Every underutilized GPU is money you're paying but not using.

### 7. **💸 Underutilized GPUs (Cost Saving Opportunities)** (Table)
**What it shows**: List of GPUs with utilization below 20% over selected time period

**Columns**:
- **GPU**: Device identifier
- **Avg Utilization**: Average utilization %
- **Memory Used**: How much memory being used
- **Uptime**: How long GPU has been running

**How to read it**:
- Each row = One underutilized GPU (< 20% utilization)
- More rows = More waste
- Sort by utilization to find worst offenders

**Cost analysis**:

**Example cloud pricing** (approximate):
- **A10G**: $1.50/hour = $1,080/month
- **A100**: $4.00/hour = $2,880/month

**Wasted cost calculation**:
```
If GPU at 10% utilization = You're using 10%, wasting 90%
A100 at 10% = $2,880 × 0.9 = $2,592/month wasted per GPU
10 underutilized A100s = $25,920/month wasted!
```

**What to do with each GPU**:

**Utilization < 5%** (Nearly idle):
- ✅ **Check if needed**: May be truly idle, can be shutdown
- ✅ **Move workloads**: Consolidate onto other GPUs
- ✅ **Candidates for decommission**: Remove from fleet
- 💰 **Potential savings**: ~90% of GPU cost

**Utilization 5-10%** (Barely used):
- ✅ **Evaluate workload**: Is GPU actually needed?
- ✅ **Consolidate**: Combine with other light workloads
- ✅ **Right-size**: Maybe CPU instance sufficient?
- 💰 **Potential savings**: ~80% of GPU cost

**Utilization 10-20%** (Underutilized):
- ✅ **Optimize workload**: Can batch size be increased?
- ✅ **Combine workloads**: Share GPU with other jobs
- ✅ **Development vs Production**: Keep for dev, optimize prod
- 💰 **Potential savings**: ~60% of GPU cost

**Investigation workflow**:
1. ✅ Identify GPU from table
2. ✅ Go to **GPU Processes Dashboard** filtered to that GPU
3. ✅ Determine what's running: Training? Inference? Idle?
4. ✅ Contact workload owner: Is this expected?
5. ✅ Decide action:
   - If idle: Shutdown/remove
   - If light: Consolidate
   - If expected: Document (e.g., dev environment)

**Important caveat**: Some legitimate reasons for low utilization:
- **Development/testing environments**: Intermittent use expected
- **Standby capacity**: Reserved for peak loads
- **Canary deployments**: Small test traffic
- **Specific workload patterns**: Some ML workflows are bursty

**Action items by time period**:

**Daily check** (last 24h data):
- Identify GPUs idle today
- Quick wins for immediate savings

**Weekly review** (last 7d data):
- Identify chronically underutilized GPUs
- Plan consolidation projects

**Monthly analysis** (last 30d data):
- Strategic capacity decisions
- Budget optimization for next month

---

### 8. **📉 Utilization Trend (Below 20% = Underutilized)** (Timeline Graph)
**What it shows**: GPU utilization over time for underutilized GPUs

**How to read it**:
- Each line = One GPU
- Y-axis: Utilization percentage
- Red threshold line at 20% marks underutilization boundary
- Lines below 20% = Wasted capacity

**Patterns to identify**:

**"Flat at 0%"** (Line hugging bottom):
- **Meaning**: GPU completely idle
- **Action**: Immediate shutdown candidate
- 💰 **Savings**: ~95-100% of cost

**"Bouncing between 0-10%"** (Low spikes):
- **Meaning**: Occasional light use
- **Action**: Good consolidation candidate
- 💰 **Savings**: ~80-90% of cost

**"Steady at 15%"** (Flat low line):
- **Meaning**: Consistent light workload
- **Action**: Right-size or combine workloads
- 💰 **Savings**: ~70-80% of cost

**"Was high, now low"** (Declining line):
- **Meaning**: Workload ended or moved
- **Action**: Check what changed, reclaim capacity

**"Spiky"** (Intermittent peaks):
- **Meaning**: Bursty workload (dev work, scheduled jobs)
- **Action**: May need capacity but not continuously - consider spot instances or scheduled scaling

**Business hours pattern** (High 9-5, low at night):
- **Meaning**: Interactive use (developers, notebooks)
- **Action**: Consider automatic shutdown at night
- 💰 **Savings**: ~50% of cost (nights/weekends)

---

### 9. **GPU Utilization Distribution** (Histogram)
**What it shows**: How many GPUs fall into each utilization bucket

**How to read it**:
- X-axis: Utilization ranges (0-20%, 20-40%, etc.)
- Y-axis: Count of GPUs
- Shows distribution of your fleet

**Healthy distributions**:

**Inference workload** (Good):
```
0-20%:  ||||  (4 GPUs)  - Some headroom
20-40%: |||||||| (8 GPUs) - Ready for load
40-60%: ||||||||||||  (12 GPUs) - Active
60-80%: ||||||||  (8 GPUs) - Busy
80-100%: |||| (4 GPUs) - Peak handling
```
- Bell curve centered at 40-60% ✅

**Training workload** (Good):
```
0-20%:  || (2 GPUs) - Queue empty
20-40%: || (2 GPUs)
40-60%: |||| (4 GPUs)
60-80%: |||||||| (8 GPUs)
80-100%: |||||||||||||||| (16 GPUs) - Most GPUs working hard
```
- Right-skewed, most GPUs 80-100% ✅

**Problem distributions**:

**Left-heavy** (Most GPUs 0-40%):
```
0-20%:  |||||||||||||||| (16 GPUs) - TOO MANY IDLE
20-40%: |||||||| (8 GPUs)
40-60%: |||| (4 GPUs)
60-80%: || (2 GPUs)
80-100%: | (1 GPU)
```
- 💸 **Severe underutilization** - Wasting money
- **Action**: Consolidate or reduce fleet size

**Bimodal** (Split between idle and maxed):
```
0-20%:  |||||||||||| (12 GPUs) - Half idle
20-40%: || (2 GPUs)
40-60%: || (2 GPUs)
60-80%: || (2 GPUs)
80-100%: |||||||||||| (12 GPUs) - Half maxed
```
- ⚠️ **Poor load balancing** - Some GPUs idle while others saturated
- **Action**: Improve workload distribution

**Right-heavy** (Most GPUs 80-100%):
```
0-20%:  | (1 GPU)
20-40%: || (2 GPUs)
40-60%: |||| (4 GPUs)
60-80%: |||||||| (8 GPUs)
80-100%: ||||||||||||||||| (17 GPUs) - Nearly all maxed
```
- ⚠️ **Over-utilized** - Need more capacity
- **Action**: Scale up fleet

**Actionable insights**:

1. **Count GPUs < 20%**: That's your waste
2. **Count GPUs > 80%**: That's your bottleneck risk
3. **Ideal**: Most GPUs in middle ranges (40-70%)

---

### 10. **⚡ Power Efficiency (Util/Watt)** (Graph)
**What it shows**: How much useful work per watt of power consumed

**How to read it**:
- Higher = More efficient (more utilization per watt)
- Shows which GPUs are power-efficient vs wasteful

**Calculation**: `Utilization % / Power Draw (W)`

**Example**:
- **GPU A**: 80% utilization, 320W → Efficiency = 0.25
- **GPU B**: 20% utilization, 100W → Efficiency = 0.20
- GPU A is more efficient (more work per watt)

**Why this matters**:
- Idle GPUs still consume 50-80W (base power)
- Running at 20% util wastes energy
- Better to consolidate: 2 GPUs at 80% > 4 GPUs at 40% (for same work)

**Use cases**:
- **Compare GPU models**: Which hardware is more efficient?
- **Identify waste**: Low efficiency = Paying for power, not getting work
- **Optimize for green initiatives**: Reduce carbon footprint

---

## 🎯 Section 3: Capacity Planning & Forecasting

This section helps you **predict the future** and plan ahead. It's like weather forecasting for your infrastructure.

### 11. **📊 GPU Utilization Forecast** (Timeline with Projection)
**What it shows**: Historical utilization + projected future trend

**How to read it**:
- **Solid line**: Historical actual data
- **Dotted line**: Predicted future (forecast)
- **Shaded area**: Confidence interval (uncertainty range)

**Forecast types**:

**Linear growth** (Straight line up):
```
Now: 60% utilization
+1 month: 70% (predicted)
+2 months: 80% (predicted)
+3 months: 90% (predicted)
```
- **Meaning**: Steady, predictable growth
- **Action**: Plan expansion to arrive before hitting 90%

**Exponential growth** (Curve accelerating upward):
```
Now: 50%
+2 weeks: 65%
+4 weeks: 80%
+6 weeks: 95% (approaching limit fast!)
```
- **Meaning**: Rapid acceleration (viral product, successful launch)
- **Action**: Urgent scaling needed, expedite procurement

**Flat trend** (Horizontal):
```
Now: 45%
+1 month: 45%
+3 months: 45%
```
- **Meaning**: Stable usage, no growth
- **Action**: Optimize current capacity, no expansion needed

**Declining trend** (Line going down):
```
Now: 70%
+1 month: 60%
+3 months: 50%
```
- **Meaning**: Decreasing usage
- **Action**: Consider downsizing, cost optimization opportunity

**How to use forecasts**:

**Step 1: Identify when utilization will hit 90%**
- Look at where dotted line crosses 90% threshold
- This is your "deadline" for adding capacity

**Step 2: Calculate lead time**
- Cloud GPUs: 1-7 days to provision
- On-prem GPUs: 2-6 months (ordering, shipping, installation)

**Step 3: Plan action date**
```
If forecast shows 90% utilization in 4 months:
- On-prem: Start procurement NOW (needs 2-6 months)
- Cloud: Monitor, start provisioning in 3 months
```

**Step 4: Add buffer**
- Don't cut it close!
- Plan to have new capacity before you *need* it
- Recommendation: Add capacity at 80% forecast, not 90%

**Important caveats**:

⚠️ **Forecasts assume trend continues**: If growth accelerates, forecast is wrong
⚠️ **Check confidence interval**: Wide shaded area = More uncertainty
⚠️ **Consider seasonality**: Holidays, business cycles affect usage
⚠️ **External factors**: New product launches, team growth not in historical data

---

### 12. **📊 Memory Capacity Forecast** (Timeline with Projection)
**What it shows**: Memory usage trend and future prediction

**How to read it**:
- Same as utilization forecast but for memory
- Shows when you'll run out of memory capacity

**Why memory matters separately**:
- You might have low GPU utilization but high memory usage
- Example: LLM inference - Model loaded (high memory), but idle (low utilization)

**Critical thresholds**:
- **> 80% memory used**: Jobs may fail due to insufficient memory
- **> 90% memory used**: Critical - can't accept new jobs

**Forecast interpretation**:

**Memory growing faster than utilization**:
- **Meaning**: Workloads are memory-intensive (large models, large batches)
- **Action**: Add GPUs with more memory or reduce batch sizes

**Memory flat while utilization growing**:
- **Meaning**: Workloads are compute-intensive, not memory-intensive
- **Action**: Current memory capacity sufficient

**Both growing together**:
- **Meaning**: Balanced growth
- **Action**: Standard capacity expansion

**Decision workflow**:
```
If memory forecast hits 90% before utilization forecast:
  → Memory is the bottleneck
  → Options:
    1. Add GPUs with more memory (e.g., A100-80GB instead of A100-40GB)
    2. Optimize memory usage (reduce batch size, model quantization)
    3. Implement memory-aware scheduling

If utilization forecast hits 90% before memory:
  → Compute is the bottleneck
  → Options:
    1. Add more GPUs (any type)
    2. Optimize compute (kernel optimization, model optimization)
```

---

### 13. **👥 Process Count Forecast** (Timeline with Projection)
**What it shows**: Number of GPU processes over time + prediction

**How to read it**:
- Shows if you're running more concurrent processes
- Indicator of multi-tenancy and workload diversity

**Use cases**:

**Growing process count with flat utilization**:
- **Meaning**: More users, but each using less (good multi-tenancy)
- **Action**: May need better scheduling to pack efficiently

**Growing process count with growing utilization**:
- **Meaning**: More workload across the board
- **Action**: Standard scaling

**Declining process count with growing utilization**:
- **Meaning**: Fewer, larger workloads (consolidation happening)
- **Action**: Ensure you're not oversubscribing individual GPUs

---

## 🎯 Section 4: Namespace/Tenant Resource Allocation

This section shows **who is using what**. Essential for multi-tenant environments, chargeback, and resource governance.

### 14. **Memory by Namespace** (Bar Chart)
**What it shows**: GPU memory consumption by team/namespace

**How to read it**:
- Each bar = One namespace (team, project, etc.)
- Length = Amount of memory used
- Sorted by usage (highest first)

**Use cases**:

**Chargeback/Showback**:
- Calculate costs by team
- Example: Team A uses 320GB, Team B uses 160GB
- If memory costs $0.50/GB-month: Team A = $160/mo, Team B = $80/mo

**Fair resource allocation**:
- Ensure one team isn't hogging resources
- Identify teams that may need more allocation

**Capacity planning by team**:
- Which teams growing fastest?
- Allocate new GPUs based on team needs

**Quota enforcement**:
- Check if teams exceeding quotas
- Example: Team C has 200GB quota but using 250GB

**Example analysis**:
```
| Namespace       | Memory Used | % of Total | Status |
|-----------------|-------------|------------|--------|
| ml-training     | 480 GB      | 60%        | 🚨 Dominant |
| inference-prod  | 160 GB      | 20%        | ✅ Normal |
| research-team   | 80 GB       | 10%        | ✅ Normal |
| data-science    | 80 GB       | 10%        | ✅ Normal |
```

**Actions**:
- **One namespace > 50%**: Review if appropriate, may need dedicated GPUs
- **Many small namespaces**: Consider consolidation or better resource sharing

---

### 15. **Processes by Namespace** (Bar Chart)
**What it shows**: Number of GPU processes per team/namespace

**How to read it**:
- Each bar = One namespace
- Count = Number of active GPU processes

**What this reveals**:

**High process count, low memory**:
- Many small jobs (notebooks, experiments)
- Typical for research/development teams

**Low process count, high memory**:
- Few large jobs (training, serving)
- Typical for production teams

**Balanced**:
- Mixed workload (training + inference)

**Example interpretation**:
```
| Namespace     | Processes | Memory | Analysis |
|---------------|-----------|--------|----------|
| research      | 45        | 80 GB  | Many small experiments |
| ml-training   | 8         | 480 GB | Few large training jobs |
| inference     | 16        | 160 GB | Multiple serving replicas |
```

**Resource management insights**:
- **Research team**: Needs more GPUs for parallelism, not more memory
- **Training team**: Needs high-memory GPUs
- **Inference team**: Needs multiple GPUs for redundancy

---

### 16. **Kernel Activity by Namespace** (Bar Chart)
**What it shows**: GPU kernel execution count by namespace

**How to read it**:
- Measures actual GPU compute activity
- Higher = More compute-intensive workload

**What's the difference from processes**?

- **Processes**: How many programs running
- **Kernels**: How much work those programs are doing

**Examples**:
- **10 processes, 1000 kernels**: Active workloads
- **10 processes, 10 kernels**: Idle processes
- **2 processes, 10000 kernels**: Very compute-intensive jobs

**Use for**:
- Identifying active vs idle processes
- Finding teams with compute-heavy workloads
- Capacity planning based on actual work done

---

## 🎬 Common Scenarios & Workflows

### Scenario 1: "Should we buy more GPUs?"
**When**: Quarterly capacity planning meeting

**Decision workflow**:

**Step 1: Check current utilization**
1. ✅ Look at **Avg Utilization** gauge
   - If < 60%: **NO** - Optimize current capacity first
   - If 60-80%: **MAYBE** - Review forecasts
   - If > 80%: **PROBABLY** - Check forecasts for urgency

**Step 2: Review forecasts**
2. ✅ Check **GPU Utilization Forecast**
   - When will we hit 90%?
   - Linear or exponential growth?

3. ✅ Check **Memory Capacity Forecast**
   - Which hits 90% first: Compute or memory?

**Step 3: Calculate need**
4. ✅ Determine capacity gap:
```
Current: 16 GPUs at 75% utilization
Forecast: 90% in 3 months
Need to serve: [Expected workload]

Options:
A) Add 4 GPUs (25% increase) → Can handle up to ~95% of current + growth
B) Add 8 GPUs (50% increase) → Comfortable headroom
C) Optimize workloads → May avoid purchase
```

**Step 4: Consider costs**
5. ✅ Calculate purchase cost vs cloud cost
6. ✅ Factor in lead times (on-prem: 2-6 months)

**Step 5: Make decision**
- **Yes, buy**: If forecast shows need within lead time + growth buffer
- **No, optimize**: If underutilized GPUs exist (< 60% avg)
- **Defer**: If forecast shows need > 6 months out, revisit quarterly

**Documentation**:
```
Capacity Planning Decision - Q[X] 202[Y]

Current State:
- Total GPUs: [N]
- Avg Utilization: [X]%
- Available Memory: [Y] GB

Forecast:
- Utilization will reach 90% in [Z] months
- Linear/Exponential growth trend

Decision: [Buy / Optimize / Defer]
- If Buy: [Number] GPUs, [Type], Expected arrival [Date]
- If Optimize: [List optimization initiatives]
- If Defer: Revisit on [Date]
```

---

### Scenario 2: "Reducing cloud costs"
**When**: FinOps review, budget pressure

**Cost optimization workflow**:

**Step 1: Find underutilized GPUs**
1. ✅ Review **Underutilized GPUs** table
2. ✅ Calculate wasted cost:
```
Example:
- 5 GPUs under 10% utilization
- A100 at $4/hour
- Waste = 5 × $4 × 24h × 30d × 0.9 = $12,960/month
```

**Step 2: Investigate each GPU**
3. ✅ For each underutilized GPU:
   - Go to **GPU Processes Dashboard**
   - Identify workload owner
   - Ask: "Is this GPU necessary?"

**Step 3: Categorize**
4. ✅ Group GPUs into buckets:
   - **Shut down**: Truly idle (save 100%)
   - **Consolidate**: Light workloads (save 50-80%)
   - **Right-size**: Over-provisioned (save 30-50%)
   - **Keep**: Legitimate low utilization (save 0%)

**Step 4: Take action**
5. ✅ Quick wins (this week):
   - Shut down idle dev environments at night
   - Terminate forgotten experiments
   
6. ✅ Medium-term (this month):
   - Consolidate light workloads
   - Right-size instance types
   
7. ✅ Long-term (this quarter):
   - Implement auto-scaling
   - Scheduled shutdown/startup
   - Spot instance strategies

**Step 5: Monitor savings**
8. ✅ Track **Total GPUs** and **Avg Utilization**
9. ✅ Calculate actual savings realized

**Expected outcomes**:
- **Good cleanup**: 10-20% cost reduction
- **Aggressive cleanup**: 20-40% cost reduction
- **Severe over-provisioning**: 40-60% cost reduction

---

### Scenario 3: "Allocating resources to new team"
**When**: New team joining, needs GPU allocation

**Allocation workflow**:

**Step 1: Understand new team's needs**
1. ✅ Questions to ask:
   - Workload type? (Training, inference, research)
   - Expected utilization?
   - Memory requirements?
   - Number of concurrent jobs?

**Step 2: Check available capacity**
2. ✅ Review **Capacity Overview**:
   - Available Memory
   - Avg Utilization
3. ✅ Check **Namespace/Tenant Resource Allocation**:
   - Are other teams using full allocation?
   - Is there slack capacity?

**Step 3: Determine allocation strategy**

**If plenty of capacity (< 60% utilized)**:
- ✅ Allocate from existing pool
- ✅ No procurement needed

**If moderate capacity (60-80% utilized)**:
- ✅ Options:
  A) Share existing GPUs (multi-tenancy)
  B) Reprioritize from underutilized teams
  C) Add small capacity bump

**If tight capacity (> 80% utilized)**:
- ✅ Must add new GPUs or deprioritize existing workload

**Step 4: Implement allocation**
4. ✅ Set resource quotas (if using Kubernetes):
```yaml
resource-quota:
  new-team-gpu-quota:
    limits.nvidia.com/gpu: "4"  # 4 GPUs
    memory: "320Gi"               # 320GB RAM
```

5. ✅ Document allocation:
```
Team: new-team
Allocation: 4 × A100 (160GB GPU memory)
Start Date: [Date]
Review Date: [Date + 3 months]
Expected Utilization: 60-80%
```

**Step 5: Monitor and adjust**
6. ✅ After 1 month, check **Memory by Namespace** and **Processes by Namespace**
7. ✅ Adjust allocation if:
   - Underutilized: Reduce allocation
   - Overutilized: Increase allocation

---

### Scenario 4: "Forecasting for annual budget"
**When**: Annual planning cycle, need to estimate next year's GPU needs

**Annual planning workflow**:

**Step 1: Gather current state**
1. ✅ **Total GPUs**: [Current count]
2. ✅ **Total Memory**: [Current capacity]
3. ✅ **Current Cost**: Calculate current spend
4. ✅ **Utilization**: Current average

**Step 2: Analyze historical growth**
5. ✅ Review **Utilization Forecast**
   - What's the growth rate? (e.g., 5% per month = 60% per year)
6. ✅ Review **Memory Capacity Forecast**
   - Is memory growing faster than compute?

**Step 3: Factor in business plans**
7. ✅ Questions for stakeholders:
   - New products launching?
   - Expected team growth?
   - New ML initiatives?
   - Retiring old workloads?

**Step 4: Build forecast models**

**Conservative model** (Current trend continues):
```
Current: 32 GPUs at 70% avg utilization
Growth: 5% per month
After 12 months: 70% × 1.05^12 = 126% effective need
Need: 32 × 1.26 = 40 GPUs (+8 GPUs)
```

**Moderate model** (Accelerated growth):
```
Current: 32 GPUs
Business plans suggest 2x workload growth
Need: 32 × 2 = 64 GPUs (+32 GPUs)
```

**Aggressive model** (Major expansion):
```
Current: 32 GPUs
New product + team doubling + new use cases
Need: 32 × 3 = 96 GPUs (+64 GPUs)
```

**Step 5: Create budget request**
```
Annual GPU Capacity Budget Request

Current State:
- 32 GPUs (A100-80GB)
- $460,800 annual cost ($4/hr × 24h × 365d × 32)
- 70% avg utilization

Forecast:
- Conservative: +8 GPUs (+$115,200/yr)
- Moderate: +32 GPUs (+$460,800/yr)  ← RECOMMENDED
- Aggressive: +64 GPUs (+$921,600/yr)

Recommendation: Approve moderate model ($921,600 total budget)
- Covers expected growth
- Maintains 20-30% headroom
- Allows for opportunistic experiments

Quarterly checkpoints:
- Q1: Add 8 GPUs
- Q2: Add 8 GPUs
- Q3: Add 8 GPUs (reassess)
- Q4: Add 8 GPUs (if needed)
```

---

### Scenario 5: "Emergency - Out of capacity!"
**Symptoms**: 
- Avg Utilization > 95%
- Available Memory < 5GB
- Jobs failing due to insufficient resources

**Emergency response workflow**:

**Immediate (Next 1 hour)**:
1. 🚨 Check **Underutilized GPUs** table
   - Any GPUs < 20% that can be reclaimed?
2. 🚨 Check **GPU Processes Dashboard**
   - Any stuck/zombie processes to kill?
   - Any low-priority jobs to pause?
3. 🚨 Implement triage:
   - Kill non-essential jobs
   - Pause development workloads
   - Prioritize production/critical jobs

**Short-term (Next 24 hours)**:
4. ✅ Spin up cloud GPUs (if hybrid environment)
5. ✅ Implement job queuing (if not already)
6. ✅ Reduce batch sizes to free memory
7. ✅ Communication:
   - Alert teams: "Capacity constrained, only critical jobs"
   - Set expectations: "New GPU access restricted until capacity added"

**Medium-term (Next 1 week)**:
8. ✅ Emergency procurement:
   - Cloud: Provision additional instances
   - On-prem: Check if spare hardware available
9. ✅ Optimize existing workloads:
   - Review **Utilization Distribution**
   - Balance load across GPUs
10. ✅ Implement rationing:
    - Priority queues
    - Resource quotas per team
    - Schedule non-critical jobs for off-hours

**Long-term (Next 1 month)**:
11. ✅ Root cause analysis:
    - Why did we run out?
    - Was forecast accurate?
    - What changed?
12. ✅ Prevent recurrence:
    - Alerting at 80% utilization
    - Auto-scaling policies
    - Better capacity planning cadence
13. ✅ Scale up properly:
    - Order sufficient capacity
    - Build in 20-30% buffer

---

## 💡 Pro Tips

### 1. **Set Utilization Targets by Workload Type**
Don't use one-size-fits-all:
- **Production inference**: Target 50-70% (need headroom for spikes)
- **Batch training**: Target 80-95% (maximize utilization)
- **Research/dev**: Target 30-50% (need flexibility)

### 2. **Weekly Capacity Review Ritual**
Make it a habit - every Monday:
- Check **Avg Utilization**: Trending up or down?
- Review **Underutilized GPUs**: Any new waste?
- Glance at **Forecasts**: Still on track?
- 15 minutes prevents surprises!

### 3. **Cost Dashboard for Executives**
Create custom view showing:
- **Total monthly cost** (calculate from power + cloud costs)
- **Cost per GPU**
- **Cost per unit of work** (cost per inference, cost per training job)
- **Wasted cost** (underutilized GPUs)

### 4. **Seasonal Adjustments**
Be aware of patterns:
- **End of quarter**: Training jobs ramp up (paper deadlines)
- **Holidays**: Usage drops (team out of office)
- **New product launches**: Usage spikes
Factor into forecasts!

### 5. **Right-Size GPU Types**
Not all GPUs equal:
- **A10G (24GB)**: Great for inference, smaller models
- **A100-40GB**: Good for mid-size training
- **A100-80GB**: Necessary for large models
Match GPU type to workload!

### 6. **Implement Alerting**
Set up alerts:
- ⚠️ **Avg Utilization > 85%**: Start planning expansion
- 🚨 **Avg Utilization > 90%**: Urgent capacity need
- 💸 **GPU < 10% for 7 days**: Waste alert
- ⚠️ **Available Memory < 20GB**: Memory warning

### 7. **Chargeback Transparency**
Share **Namespace/Tenant** charts with teams:
- Shows each team their usage
- Encourages responsible resource use
- Justifies resource allocation decisions

### 8. **Procurement Pipeline**
Maintain pipeline visibility:
- **On order**: 16 GPUs arriving in 2 months
- **Approved**: 8 GPUs approved, order pending
- **Requested**: 32 GPUs in budget request
Include in capacity planning!

### 9. **Test Forecasts**
Once per quarter:
- Compare forecast from 3 months ago to actual
- Calculate forecast accuracy
- Tune models if needed

### 10. **Hybrid Cloud Strategy**
Use cloud as burst capacity:
- **On-prem**: Baseline capacity (owned, cheaper long-term)
- **Cloud**: Burst capacity (rented, expensive but flexible)
- Switch based on **Avg Utilization**:
  - < 70%: On-prem only
  - 70-85%: Start warming up cloud option
  - > 85%: Burst to cloud

---

## 🆘 When to Escalate

### Escalate Immediately If:
- 🚨 **Available Memory < 5GB** with active workloads
- 🚨 **Avg Utilization > 95%** sustained for > 1 hour
- 🚨 **Forecast shows capacity exhaustion within 2 weeks**
- 🚨 **Critical production jobs failing** due to insufficient capacity
- 🚨 **Multiple teams reporting** resource constraints

### Escalate Within 24 Hours If:
- ⚠️ **Avg Utilization > 85%** sustained
- ⚠️ **Available Memory < 20GB** 
- ⚠️ **Forecast shows capacity exhaustion within 1 month**
- ⚠️ **Wasted cost > $10K/month** from underutilization
- ⚠️ **Major capacity change** needed (> 25% increase)

### Escalate Within 1 Week If:
- ⚠️ **Utilization trending upward** toward 85%
- ⚠️ **Forecast shows need within 3 months** (on-prem lead time)
- ⚠️ **New team requesting significant allocation**
- ⚠️ **Significant cost optimization opportunities** identified

### Information to Provide:
1. **Current capacity** (Total GPUs, memory, utilization)
2. **Forecast** (when will we hit limits?)
3. **Business impact** (what will fail? when?)
4. **Options** (add capacity, optimize, rebalance)
5. **Recommendation** with cost estimate
6. **Urgency** (based on forecast and lead times)

---

## 📚 Related Dashboards

| Need | Dashboard | When to Use |
|------|-----------|-------------|
| **Real-time health** | GPU Overview | Check current GPU status |
| **Deep GPU diagnostics** | GPU Troubleshooting | Investigate specific GPU issues |
| **Workload analysis** | GPU Processes | See what's running on GPUs |
| **Memory investigation** | CUDA Monitoring | Memory leak detection |
| **Application performance** | vLLM Inference | Inference workload analysis |
| **SLO compliance** | GPU SLO | Reliability tracking |

---

## 🎓 Glossary

**Capacity**: Total amount of resources available (GPUs, memory)

**Utilization**: Percentage of capacity being used

**Underutilized**: Resource with < 20% utilization (wasting capacity)

**Forecast**: Prediction of future resource needs based on trends

**Lead Time**: Time from ordering to availability (on-prem: months, cloud: days)

**Headroom**: Unused capacity kept as buffer for spikes (e.g., 20% headroom = 80% utilization)

**Right-sizing**: Matching resource allocation to actual needs (not too much, not too little)

**Consolidation**: Combining multiple small workloads onto fewer GPUs

**Multi-tenancy**: Multiple teams/workloads sharing same GPU infrastructure

**Chargeback**: Billing teams based on their actual resource usage

**Namespace**: Logical grouping of workloads (often by team or project)

**Saturation**: Resource fully utilized (> 90%)

**Burn Rate**: How fast resources are being consumed

---

**Remember**: This dashboard is your capacity planning crystal ball. Check it weekly to avoid surprises. It's always cheaper to plan ahead than to have an emergency!
