# GPU SLO Dashboard - Operator Guide

**Dashboard**: GPU SLO Dashboard  
**UID**: `gpu-slo`  
**Target User**: AI Infrastructure Operators & Management  
**Purpose**: Track GPU service level objectives, error budgets, and compliance

---

## 📋 What This Dashboard Shows

This dashboard is your **SLO report card** for GPU infrastructure. Think of it like a school report: instead of letter grades, you get percentages showing how well your GPUs are meeting their service level objectives (promises about availability and performance). This dashboard answers the question: "Are our GPUs reliable enough for production use?"

**Key Concepts**:
- **SLO** (Service Level Objective): Your target (e.g., "GPUs should be available 99.9% of the time")
- **SLI** (Service Level Indicator): Actual measurement (e.g., "GPUs were available 99.8% this week")
- **Error Budget**: How much "failure" you can afford before breaking your SLO

**Who should use this**:
- Operations managers checking monthly performance
- SRE teams tracking reliability
- Executives needing executive summaries
- Teams preparing for SLO reviews

---

## 🎯 Understanding SLOs vs SLIs

**Simple Analogy**: Running a restaurant

- **SLO**: "We promise to serve meals within 30 minutes" (the promise)
- **SLI**: "Today, 95% of meals were served within 30 minutes" (the measurement)
- **Error Budget**: "We can have 1% of meals be late (72 late meals per week)"

**For GPUs**:
- **SLO**: "GPU availability should be > 99.9%"
- **SLI**: "GPU availability was 99.85% this week"
- **Error Budget**: 0.1% downtime allowed = ~43 minutes per month

---

## 📊 Dashboard Sections

### Section 1: **SLO Overview - Executive Summary**
Quick status - Are we meeting our promises?

### Section 2: **SLI Trends - 24 Hour View**
How have metrics been trending?

### Section 3: **Resource Availability SLIs**
Detailed breakdown of GPU health metrics

### Section 4: **Error Budget Tracking**
How much "failure budget" have we used?

### Section 5: **Per-GPU SLI Breakdown**
Which specific GPUs are problematic?

### Section 6: **SLO Compliance Reports**
Historical compliance tracking

### Section 7: **Latency and Performance SLIs**
Are GPUs performing fast enough?

### Section 8: **SLO Burn Rate Analysis**
How fast are we consuming our error budget?

---

## 🎯 Section 1: SLO Overview - Executive Summary

This section is designed for **quick status checks** - perfect for daily standups or executive reports.

### 1. **GPU Availability SLI** (Gauge, Top Left)
**What it shows**: What percentage of time GPUs are healthy and available

**How to read it**:
- **100%**: Perfect - all GPUs healthy all the time
- **99.9%**: Target SLO (3 nines)
- **99%**: Missing target by 0.9%

**Gauge colors**:
- **Green (≥ 99.9%)**: Meeting SLO ✅
- **Yellow (95-99.9%)**: Below target but not critical ⚠️
- **Orange (90-95%)**: Significant issues ⚠️
- **Red (< 90%)**: Major reliability problems 🚨

**What's normal**:
- **Production systems**: Should be ≥ 99.9%
- **Development systems**: 95-99% acceptable
- **New deployments**: 95-98% during stabilization

**Problem indicators**:
- 🚨 **< 99%**: Not meeting production SLO
- ⚠️ **Trending downward**: Reliability degrading over time
- 🚨 **Sudden drop**: Recent incident

**What affects this metric**:
- GPU hardware failures
- Driver crashes
- Thermal throttling
- Out of memory errors
- System maintenance

**Immediate actions if < 99.9%**:
1. ✅ Check **Per-GPU SLI Breakdown** section - Which GPUs are failing?
2. ✅ Check **GPU Health State Distribution** - What types of failures?
3. ✅ Go to **GPU Troubleshooting Dashboard** for detailed diagnostics
4. ✅ Review recent changes or maintenance windows

**Business impact**: Each 0.1% = ~43 minutes of downtime per month

---

### 2. **Memory Availability SLI** (Gauge, Top Center-Left)
**What it shows**: Percentage of time GPU memory is available and healthy

**How to read it**:
- Measures if GPUs have sufficient free memory
- Considers OOM (Out of Memory) events
- Threshold: Memory usage < 95%

**Gauge colors**:
- **Green (≥ 99%)**: Healthy memory availability ✅
- **Yellow (95-99%)**: Occasional memory pressure ⚠️
- **Red (< 95%)**: Frequent memory issues 🚨

**What's normal**:
- **Should be ≥ 99%** for stable systems
- Brief dips during large batch processing are OK

**Problem indicators**:
- 🚨 **< 99%**: Memory consistently too full
- ⚠️ **Decreasing trend**: Possible memory leak
- 🚨 **Correlates with availability drop**: OOM causing crashes

**What affects this metric**:
- Batch sizes too large
- Memory leaks
- Too many concurrent processes
- Model size vs available memory
- Inadequate GPU memory capacity

**Immediate actions if < 99%**:
1. ✅ Go to **CUDA Monitoring Dashboard** - Check for memory leaks
2. ✅ Check **GPU Overview Dashboard** - Look at memory utilization
3. ✅ Check **GPU Processes Dashboard** - Which processes using memory?
4. ✅ Review vLLM configuration: `max_num_seqs`, `max_model_len`

**Configuration fixes**:
- Reduce `max_num_seqs` (batch size)
- Reduce `max_model_len` (sequence length)
- Enable GPU memory fraction limits
- Upgrade to GPUs with more memory

---

### 3. **Thermal Headroom SLI** (Gauge, Top Center-Right)
**What it shows**: How much thermal capacity remains before throttling

**How to read it**:
- **100%**: GPUs running cool, no thermal concerns
- **Lower**: Less thermal margin, closer to throttling
- Calculated as: `100 - (current_temp / throttle_temp) * 100`

**Gauge colors**:
- **Green (> 80%)**: Excellent thermal headroom ✅
- **Yellow (60-80%)**: Adequate cooling ⚠️
- **Orange (40-60%)**: Approaching thermal limits ⚠️
- **Red (< 40%)**: Critical thermal situation 🚨

**What's normal**:
- **Idle systems**: 90-100%
- **Active inference**: 70-85%
- **Heavy training**: 60-75%

**Problem indicators**:
- 🚨 **< 60%**: GPUs running too hot
- ⚠️ **Decreasing trend**: Cooling degrading
- 🚨 **Sudden drop**: Cooling system failure

**What affects this metric**:
- Datacenter temperature
- Airflow and ventilation
- Fan operation
- Dust accumulation
- GPU workload intensity

**Immediate actions if < 60%**:
1. ✅ Check **GPU Overview Dashboard** - Look at GPU temperatures
2. ✅ Check **GPU Throttling** metric - Are GPUs already throttling?
3. ✅ Verify datacenter HVAC system operational
4. ✅ Check fan status on servers
5. ✅ Consider reducing workload temporarily

**Why this matters**: Thermal throttling reduces GPU performance by 20-50%, directly impacting user experience.

---

### 4. **Error Budget Status** (Big Number, Top Right)
**What it shows**: How much of your monthly error budget remains

**How to read it**:
- **100%**: Perfect month, no failures
- **> 80%**: Healthy, plenty of budget ✅
- **50-80%**: Budget being consumed ⚠️
- **< 50%**: Running out of budget 🚨
- **0%**: Budget exhausted - SLO violated

**What's normal**:
- **Start of month**: 100%
- **Mid-month**: 80-95%
- **End of month**: 70-90%

**Error Budget explained**:
If your SLO is 99.9%, you have a 0.1% error budget.

**For 30 days**:
- Total time: 43,200 minutes
- Error budget: 0.1% = 43.2 minutes of downtime allowed
- If you've used 21.6 minutes → 50% budget remaining

**Problem indicators**:
- 🚨 **< 50% and it's early in the month**: Burning budget too fast
- 🚨 **< 20%**: Critical - one more incident violates SLO
- ⚠️ **Dropping faster than days passing**: Accelerating failure rate

**Immediate actions if < 50%**:
1. ✅ Check **SLO Burn Rate Analysis** section - How fast are we burning?
2. ✅ Check **Error Budget Consumption** timeline - When did it drop?
3. ✅ Review recent incidents in **SLO Compliance Reports**
4. ✅ Implement extra caution: No risky changes until budget recovers
5. ✅ Consider declaring "error budget exhausted" freeze on non-critical changes

**Business impact**: Running out of error budget means your SLO is at risk. This is when you pause feature deployments and focus on stability.

---

## 🎯 Section 2: SLI Trends - 24 Hour View

This section shows **how metrics have been changing** over the past day. Use this to spot trends and patterns.

### 5. **GPU Availability SLI Trend** (Timeline Graph)
**What it shows**: GPU availability percentage over last 24 hours

**How to read the timeline**:
- X-axis: Time (24 hours)
- Y-axis: Availability percentage (0-100%)
- Red line: 99.9% SLO target

**Healthy patterns**:
- 📊 **Flat line at 100%**: Perfect day, no issues ✅
- 📊 **Flat line at 99.9%+**: Meeting SLO consistently ✅
- 📊 **Small dips recovering quickly**: Brief incidents, self-healing ✅

**Problem patterns**:
- 🚨 **Below red line sustained**: Missing SLO for extended period
- ⚠️ **Sawtooth pattern**: Repeated failures and recoveries
- 🚨 **Sudden drop staying low**: Major incident ongoing
- ⚠️ **Gradual decline**: Degrading reliability over time

**Investigation steps for problems**:
1. **Identify time of drop**: When did availability decrease?
2. **Check duration**: How long did it last?
3. **Correlate with other metrics**: Did memory or thermal metrics also drop?
4. **Review logs**: What happened at that time?
5. **Check deployments**: Any changes deployed at that time?

**Example scenarios**:

**Scenario A**: Line drops from 100% to 99.5% for 2 hours, then recovers
- **Meaning**: Brief GPU issue, approximately 5 minutes of downtime
- **Action**: Review what happened, document incident

**Scenario B**: Line gradually decreasing from 100% to 99% over 12 hours
- **Meaning**: Progressive failure, possibly memory leak or thermal buildup
- **Action**: Immediate investigation, likely restart needed

**Scenario C**: Line drops to 90% suddenly, stays there
- **Meaning**: Major failure, multiple GPUs offline or severe throttling
- **Action**: Emergency response, escalate immediately

---

### 6. **Memory Availability SLI Trend** (Timeline Graph)
**What it shows**: Memory health over last 24 hours

**Healthy patterns**:
- 📊 **Flat at 100%**: No memory pressure ✅
- 📊 **Slight dips at batch processing times**: Normal workload variation ✅

**Problem patterns**:
- ⚠️ **Gradual decrease**: Memory leak likely
- 🚨 **Frequent dips below 95%**: Undersized memory for workload
- ⚠️ **Sudden drop to low value**: OOM event or large batch

**Action for gradual decrease**:
1. Check **CUDA Monitoring Dashboard** for leak detection
2. Plan restart during maintenance window
3. Review application for memory leaks

---

### 7. **Thermal Headroom SLI Trend** (Timeline Graph)
**What it shows**: Thermal capacity over last 24 hours

**Healthy patterns**:
- 📊 **Stable between 70-85%**: Normal operation ✅
- 📊 **Cycles with workload**: Temperature varies with load ✅

**Problem patterns**:
- ⚠️ **Gradual decrease**: Cooling system degrading
- 🚨 **Sudden drop**: Cooling failure or heat spike
- ⚠️ **Low values at night**: Even idle temps high → Cooling problem

**Daily patterns to expect**:
- **Higher temps during business hours**: More workload
- **Lower temps at night**: Less workload
- **Weekly cycles**: Weekend vs weekday patterns

---

## 🎯 Section 3: Resource Availability SLIs

### 8. **GPU Health State Distribution** (Pie Chart)
**What it shows**: Breakdown of GPU health states across fleet

**Health states**:
- **🟢 Healthy (Green)**: Everything normal, no issues
- **🟡 Warning (Yellow)**: Minor issues, still functional
- **🟠 Degraded (Orange)**: Significant issues, reduced performance
- **🔴 Critical (Red)**: Major issues, may be unusable

**How to read it**:
- Pie chart shows percentage of time in each state
- Larger green slice = Better health
- Any red slice = Problems occurred

**Target distribution**:
- **Healthy**: ≥ 99%
- **Warning**: < 1%
- **Degraded**: < 0.1%
- **Critical**: 0%

**Problem indicators**:
- ⚠️ **Warning > 5%**: Frequent minor issues
- 🚨 **Degraded > 1%**: Reliability concerns
- 🚨 **Any Critical slice**: Major problems occurred

**What causes each state**:

**Healthy → Warning** (Yellow):
- Memory usage 80-90%
- Temperature 75-85°C
- Utilization slightly high

**Warning → Degraded** (Orange):
- Memory usage 90-95%
- Temperature 85-90°C
- Minor throttling events

**Degraded → Critical** (Red):
- Memory usage > 95% (OOM risk)
- Temperature > 90°C (active throttling)
- GPU errors detected
- Driver instability

**Action by state**:
- **> 5% Warning**: Review capacity planning
- **> 1% Degraded**: Investigate root causes
- **Any Critical**: Emergency review of all incidents

---

## 🎯 Section 4: Error Budget Tracking

### 9. **Error Budget Consumption** (Timeline Graph)
**What it shows**: How your error budget is being spent over time

**How to read it**:
- Starts at 100% (full budget) at beginning of period
- Decreases when SLO violations occur
- Ideally decreases slowly and evenly

**Healthy patterns**:
- 📊 **Slow, steady decline**: Small incidents distributed over time ✅
- 📊 **Staircase pattern**: Discrete incidents with recovery ✅
- 📊 **Flat line at 100%**: Perfect period (rare but possible) ✅

**Problem patterns**:
- 🚨 **Rapid drops**: Major incidents consuming budget fast
- 🚨 **Below 50% early in month**: Burning too fast
- 🚨 **Multiple steep drops**: Repeated major incidents
- ⚠️ **Accelerating decline**: Stability getting worse

**Understanding the graph**:

**Example 1**: Smooth decline from 100% to 80% over 30 days
- **Meaning**: Minor issues throughout month, well distributed
- **Assessment**: Healthy, acceptable SLO performance ✅

**Example 2**: Drop from 100% to 60% on Day 5, then flat
- **Meaning**: One major incident, then perfect performance
- **Assessment**: Incident investigation needed, but recovery good ⚠️

**Example 3**: Drop to 80% on Day 10, 60% on Day 15, 40% on Day 20
- **Meaning**: Recurring incidents, accelerating failure rate
- **Assessment**: Critical situation, emergency stability focus 🚨

**Actions based on budget level**:

**Budget > 80%**: 
- ✅ Normal operations
- ✅ Deploy features as planned
- ✅ Continue experimentation

**Budget 50-80%**:
- ⚠️ Exercise caution on deployments
- ⚠️ Increase testing rigor
- ⚠️ Review change management process

**Budget 20-50%**:
- 🚨 Freeze non-critical changes
- 🚨 Focus on stability
- 🚨 Daily error budget reviews
- 🚨 Escalate to management

**Budget < 20%**:
- 🚨🚨 FREEZE all changes except critical fixes
- 🚨🚨 Emergency stability sprint
- 🚨🚨 Executive escalation
- 🚨🚨 Incident review for all past issues

---

### 10. **Error Budget Burn Rate** (Gauge)
**What it shows**: How fast you're consuming error budget relative to time passing

**How to read it**:
- **1.0x**: Burning budget at exactly the expected rate (normal)
- **< 1.0x**: Burning slower than expected (good!)
- **> 1.0x**: Burning faster than expected (problem!)

**Calculation example**:
- 10 days into 30-day month = 33% of time passed
- If you've used 33% of budget → Burn rate = 1.0x ✅
- If you've used 50% of budget → Burn rate = 1.5x ⚠️
- If you've used 15% of budget → Burn rate = 0.45x ✅

**Gauge colors**:
- **Green (≤ 1.0x)**: On track or better ✅
- **Yellow (1.0-2.0x)**: Burning faster than ideal ⚠️
- **Orange (2.0-5.0x)**: Significant over-consumption ⚠️
- **Red (> 5.0x)**: Critical burn rate 🚨

**Problem indicators**:
- 🚨 **> 2.0x**: Will exhaust budget early
- 🚨 **> 5.0x**: Emergency situation
- ⚠️ **Increasing burn rate**: Acceleration toward budget exhaustion

**Immediate actions if > 2.0x**:
1. ✅ Identify what's causing failures (check Health State Distribution)
2. ✅ Implement immediate fixes for recurring issues
3. ✅ Freeze non-critical changes
4. ✅ Daily burn rate monitoring
5. ✅ Prepare SLO miss communication if trend continues

**Why burn rate matters**: It's an early warning system. Better to know on Day 10 that you're burning 3x too fast than to discover on Day 25 you've violated your SLO.

---

## 🎯 Section 5: Per-GPU SLI Breakdown

### 11. **Per-GPU SLI Status** (Table)
**What it shows**: Individual SLI scores for each GPU in your fleet

**Columns explained**:
- **GPU**: Device identifier (e.g., gpu-node-1:0)
- **Availability**: GPU health percentage
- **Memory**: Memory availability percentage
- **Thermal**: Thermal headroom percentage
- **Overall**: Combined health score

**How to read it**:
- Each row = One GPU
- Green values = Meeting SLO
- Yellow/Red values = Problem GPUs

**Use cases**:

**Scenario 1: Identifying problematic GPUs**
- Sort by "Overall" column (ascending)
- Bottom rows = GPUs needing attention
- Focus maintenance efforts on lowest performers

**Scenario 2: Capacity planning**
- Find GPUs consistently at high utilization
- Identify candidates for workload rebalancing
- Spot over-provisioned vs under-provisioned nodes

**Scenario 3: Failure pattern detection**
- GPUs on same node with issues → Node problem (networking, cooling)
- Single GPU across all metrics → Hardware failure
- All GPUs with memory issues → Configuration problem

**Problem indicators**:
- ⚠️ **One GPU much worse than others**: Hardware failure likely
- ⚠️ **All GPUs on one node bad**: Node-level problem
- ⚠️ **All GPUs similar problem**: Configuration or systemic issue

**Actions by pattern**:

**Single GPU bad (e.g., gpu-node-2:3 at 85% while others 99%+)**:
1. ✅ Isolate GPU from workload scheduling
2. ✅ Run hardware diagnostics
3. ✅ Check for GPU-specific errors in logs
4. ✅ Consider RMA if hardware failure

**Entire node bad (e.g., all gpu-node-4:* GPUs at 90%)**:
1. ✅ Check node-level metrics (CPU, network, storage)
2. ✅ Verify cooling and power at node level
3. ✅ Review node configuration
4. ✅ Consider node restart or maintenance

**All GPUs show same issue (e.g., all thermal at 60%)**:
1. ✅ Check datacenter HVAC
2. ✅ Review global configuration changes
3. ✅ Verify workload distribution
4. ✅ Consider cluster-wide adjustment

---

## 🎯 Section 6: SLO Compliance Reports

### 12. **Health Score Trend by GPU** (Multi-line Graph)
**What it shows**: Individual GPU health scores over time (0-100 scale)

**How to read it**:
- Each colored line = One GPU
- Y-axis: Health score (100 = perfect)
- X-axis: Time

**Healthy patterns**:
- 📊 **All lines near 100**: Fleet-wide health ✅
- 📊 **Lines close together**: Consistent performance ✅
- 📊 **Smooth lines**: Stable operation ✅

**Problem patterns**:
- ⚠️ **One line dropping**: Specific GPU degrading
- ⚠️ **All lines dropping together**: Systemic problem
- ⚠️ **Spiky lines**: Instability
- 🚨 **Line drops below 70**: Critical GPU health

**Visual indicators to look for**:

**"Divergence"**: One line separates from pack
- **Meaning**: That GPU behaving differently
- **Action**: Investigate that specific GPU

**"Parallel decline"**: All lines dropping together
- **Meaning**: Fleet-wide issue (cooling, workload spike, etc.)
- **Action**: Check systemic causes

**"Sawtooth"**: Line drops and recovers repeatedly
- **Meaning**: Recurring issue with that GPU
- **Action**: Deeper diagnostics needed

---

### 13. **SLO Compliance - Hourly Breakdown** (Heatmap)
**What it shows**: SLO compliance by hour of day

**How to read it**:
- Rows: Hours of the day (0-23)
- Columns: Days
- Colors: Green (meeting SLO) to Red (violation)

**Patterns to identify**:

**Time-of-day patterns**:
- Worse during business hours → Capacity issue
- Worse at night → Background job problem
- Consistent time each day → Scheduled process impact

**Day-of-week patterns**:
- Worse on weekdays → Business hour load
- Worse on weekends → Different workload characteristics
- Worse on specific days → Deployment/maintenance schedule

**Example interpretations**:

**Red blocks 9AM-5PM weekdays**:
- **Meaning**: Peak load exceeds capacity
- **Action**: Scale up or optimize for business hours

**Red blocks 2AM-4AM daily**:
- **Meaning**: Backup or batch job causing issues
- **Action**: Reschedule or optimize batch processes

**Random red blocks**:
- **Meaning**: Unpredictable failures
- **Action**: Deep dive into each incident

---

## 🎯 Section 7: Latency and Performance SLIs

### 14. **Agent Collection Latency SLI** (Gauge)
**What it shows**: How quickly metrics are collected from GPUs

**How to read it**:
- Measures monitoring system health
- Target: < 100ms
- Impacts alerting responsiveness

**Gauge colors**:
- **Green (< 100ms)**: Healthy monitoring ✅
- **Yellow (100-200ms)**: Slight delay ⚠️
- **Red (> 200ms)**: Monitoring lag 🚨

**Why this matters**:
- High latency means delayed alerts
- Impacts troubleshooting effectiveness
- Indicates monitoring system overload

**Problem indicators**:
- 🚨 **> 200ms**: Alerts will be delayed
- ⚠️ **Increasing trend**: Monitoring system degrading

**Actions if > 200ms**:
1. ✅ Check monitoring agent resource usage
2. ✅ Verify network connectivity
3. ✅ Check Prometheus scrape intervals
4. ✅ Consider agent optimization or scaling

---

### 15. **GPU Throughput SLI** (Gauge)
**What it shows**: GPU compute throughput meeting target levels

**How to read it**:
- Measures if GPUs are performing at expected speed
- Based on operations per second or tokens per second
- Target varies by workload type

**Problem indicators**:
- 🚨 **< 90%**: GPUs not reaching expected performance
- ⚠️ **Declining trend**: Performance degrading

**What affects throughput**:
- Thermal throttling
- Memory bottlenecks
- Driver issues
- Suboptimal batch sizes

**Actions if < 90%**:
1. ✅ Check for thermal throttling
2. ✅ Verify no memory constraints
3. ✅ Check **vLLM Inference Dashboard** for application-level bottlenecks
4. ✅ Review batch size configuration

---

## 🎯 Section 8: SLO Burn Rate Analysis

### 16. **Burn Rate Tracking** (Multi-gauge Panel)
**What it shows**: Error budget consumption at different time windows

**Three time windows**:
- **1-hour burn rate**: Immediate health
- **6-hour burn rate**: Short-term trend
- **24-hour burn rate**: Daily average

**How to read them**:

**1-hour burn rate** (Immediate)
- **1.0x**: Normal ✅
- **> 10x**: Active incident 🚨
- **Use for**: Real-time incident detection

**6-hour burn rate** (Short-term)
- **1.0x**: On track ✅
- **> 3x**: Recent problems ⚠️
- **Use for**: Trend detection

**24-hour burn rate** (Daily)
- **1.0x**: Healthy day ✅
- **> 2x**: Bad day ⚠️
- **Use for**: Daily health assessment

**Multi-window strategy**:

**All three high**: Active major incident 🚨
- **Action**: Immediate response, all hands on deck

**1-hour high, 6-hour and 24-hour normal**: Brief spike
- **Action**: Monitor, likely self-resolved

**1-hour normal, 6-hour and 24-hour high**: Persistent issue
- **Action**: Investigation needed, issue may be ongoing

**All three normal**: Healthy operation ✅
- **Action**: Business as usual

**Alerting strategy**:

**Page immediately if**:
- 1-hour burn rate > 14.4x (will exhaust monthly budget in 2 hours)
- 6-hour burn rate > 6x (will exhaust in 5 days)

**Alert during business hours if**:
- 1-hour burn rate > 10x
- 6-hour burn rate > 3x
- 24-hour burn rate > 2x

---

## 🎬 Common Scenarios & Workflows

### Scenario 1: "Monthly SLO Review"
**When**: Beginning of each month, reviewing previous month

**Steps**:
1. ✅ Check **GPU Availability SLI** gauge - Did we meet 99.9%?
2. ✅ Review **Error Budget Status** - How much budget did we use?
3. ✅ Check **SLO Compliance - Hourly Breakdown** - Any patterns?
4. ✅ Review **Per-GPU SLI Status** table - Any problematic GPUs?
5. ✅ Document findings and improvement actions

**Report template**:
```
Monthly SLO Report - [Month/Year]
- GPU Availability: [X]% (Target: 99.9%)
- Error Budget Used: [Y]%
- Top Issues:
  1. [Issue description]
  2. [Issue description]
- Actions for Next Month:
  1. [Action item]
  2. [Action item]
```

---

### Scenario 2: "Error Budget Running Low"
**Symptom**: Error Budget Status < 50% with 2+ weeks left in month

**Immediate actions**:
1. ✅ Check **Error Budget Consumption** timeline - When did drops occur?
2. ✅ Check **Burn Rate Tracking** - Current burn rate?
3. ✅ Review **GPU Health State Distribution** - What's causing failures?
4. ✅ Implement change freeze for non-critical updates
5. ✅ Daily error budget reviews with team
6. ✅ Escalate to management if < 20%

**Communication template**:
```
ALERT: Error Budget Status
- Current Budget: [X]%
- Days Remaining: [Y]
- Burn Rate: [Z]x
- If trend continues: SLO miss projected on [Date]
- Actions Taken:
  - Change freeze implemented
  - Root cause investigation in progress
  - Daily monitoring established
```

---

### Scenario 3: "Investigating SLO Violation"
**Symptom**: SLI dropped below 99.9% target

**Investigation steps**:
1. ✅ Identify timeframe: Check **SLI Trends** graphs for when it happened
2. ✅ Determine scope: Check **Per-GPU SLI Status** - Specific GPUs or fleet-wide?
3. ✅ Find root cause type: Check **GPU Health State Distribution** - Why did health degrade?
4. ✅ Correlate with events:
   - Recent deployments?
   - Configuration changes?
   - Traffic spikes?
   - Infrastructure maintenance?
5. ✅ Detailed diagnostics: Go to **GPU Troubleshooting Dashboard**
6. ✅ Document incident and root cause
7. ✅ Implement prevention measures

**Incident report template**:
```
SLO Violation Incident Report

Incident Time: [Start] to [End]
Duration: [X] minutes
SLI During Incident: [Y]%
Error Budget Consumed: [Z]%

Root Cause:
[Description]

GPUs Affected:
[List]

Timeline:
- [Time]: [Event]
- [Time]: [Event]

Resolution:
[What fixed it]

Prevention:
- [Action 1]
- [Action 2]
```

---

### Scenario 4: "Single GPU Underperforming"
**Symptom**: One GPU has low SLI while others are healthy

**Diagnostic workflow**:
1. ✅ Identify GPU: Note from **Per-GPU SLI Status** table
2. ✅ Check which metrics bad: Availability? Memory? Thermal?
3. ✅ Review timeline: Check **Health Score Trend by GPU** - When did it start?
4. ✅ Deep dive diagnostics:
   - Go to **GPU Overview Dashboard**, filter to that GPU
   - Check **GPU Troubleshooting Dashboard**
   - Review **GPU Processes Dashboard**
5. ✅ Determine action:
   - If hardware issue → Schedule replacement/RMA
   - If software issue → Restart or reconfigure
   - If workload issue → Rebalance load

---

### Scenario 5: "Planning for SLO Changes"
**When**: Considering changing SLO target (e.g., from 99.9% to 99.95%)

**Analysis steps**:
1. ✅ Review current performance: What's our historical SLI?
2. ✅ Check error budget usage patterns: Do we consistently have budget left?
3. ✅ Calculate new error budget:
   - 99.9% → 0.1% budget → 43 minutes/month
   - 99.95% → 0.05% budget → 22 minutes/month
4. ✅ Review incident history: Would we have met new SLO?
5. ✅ Assess required improvements:
   - Better monitoring?
   - More redundancy?
   - Faster incident response?
6. ✅ Document decision and rationale

---

## 💡 Pro Tips

### 1. **Set Up Alerts Based on Burn Rate**
Don't wait for SLO violation - alert on burn rate:
- **Critical alert**: 1-hour burn rate > 14x
- **Warning alert**: 6-hour burn rate > 6x
- **Info alert**: 24-hour burn rate > 2x

### 2. **Weekly SLO Check-ins**
Make it a habit:
- Monday: Review past week
- Friday: Check error budget status for weekend planning

### 3. **Use Error Budget for Decision-Making**
- **Budget > 80%**: Safe to deploy, experiment
- **Budget 50-80%**: Deploy carefully, thorough testing
- **Budget < 50%**: Freeze and focus on stability

### 4. **Track Seasonal Patterns**
Document monthly trends:
- Which months have more issues?
- Holiday impact?
- Maintenance windows?

### 5. **Correlate with Business Metrics**
- Compare SLI trends with user satisfaction scores
- Validate SLO targets with actual user impact
- Use for stakeholder communication

### 6. **Create SLO Dashboards for Different Audiences**
- **Executive**: Just Overview section (Section 1)
- **Operations**: Overview + Trends (Sections 1-2)
- **Engineers**: Full dashboard with deep dives

### 7. **Document Your SLO Policy**
Create a document that defines:
- What each SLI measures
- Why those targets were chosen
- What actions to take at different budget levels
- Escalation paths

---

## 🆘 When to Escalate

### Escalate Immediately If:
- 🚨 **Error Budget < 20%** with significant time left in period
- 🚨 **GPU Availability SLI < 95%** sustained
- 🚨 **1-hour burn rate > 20x**
- 🚨 **Multiple SLIs violated simultaneously**
- 🚨 **Projected SLO miss within days**

### Escalate Within 1 Hour If:
- ⚠️ **Error Budget < 50%** before mid-period
- ⚠️ **24-hour burn rate > 3x**
- ⚠️ **GPU Availability SLI < 99%** sustained
- ⚠️ **Trend indicates SLO miss within week**

### Escalate by End of Day If:
- ⚠️ **Any SLI below target** but stable
- ⚠️ **Error Budget consumption faster than expected**
- ⚠️ **New pattern detected** in compliance heatmap
- ⚠️ **Multiple GPUs showing degraded performance**

### Information to Provide:
1. **Current SLI values** (screenshot Section 1)
2. **Error Budget status** and burn rate
3. **Timeline** of when issues started (Section 2 graphs)
4. **Affected GPUs** (from Per-GPU table)
5. **Root cause hypothesis** (from Health State Distribution)
6. **Actions already taken**

---

## 📚 Related Dashboards

| Need | Dashboard | When to Use |
|------|-----------|-------------|
| **GPU hardware health** | GPU Overview | Check physical GPU status |
| **Memory issues** | CUDA Monitoring | Memory leak investigation |
| **Performance problems** | vLLM Inference | Application-level latency |
| **Process analysis** | GPU Processes | Identify resource hogs |
| **Deep diagnostics** | GPU Troubleshooting | Unknown problems |
| **Future planning** | GPU Capacity Planning | Long-term resource needs |

---

## 🎓 Glossary

**SLO (Service Level Objective)**: Your reliability target/promise (e.g., "99.9% availability")

**SLI (Service Level Indicator)**: Actual measured performance (e.g., "99.8% achieved")

**Error Budget**: Amount of unreliability allowed (100% - SLO). With 99.9% SLO, you have 0.1% error budget.

**Burn Rate**: Speed at which error budget is consumed. 1.0x = on track, 2.0x = consuming twice as fast as expected.

**Availability**: Percentage of time GPU is healthy and usable.

**Thermal Headroom**: How much temperature margin exists before throttling.

**Throttling**: GPU reducing performance to prevent overheating.

**SLO Violation**: When SLI drops below SLO target.

**Error Budget Exhaustion**: Using 100% of error budget = SLO violated.

**Nines**: Shorthand for availability (e.g., "three nines" = 99.9%, "four nines" = 99.99%)

---

**Remember**: This dashboard is your SLO report card. Green gauges mean you're meeting promises. Yellow/red means it's time to investigate and take action. Don't wait until error budget is exhausted!
