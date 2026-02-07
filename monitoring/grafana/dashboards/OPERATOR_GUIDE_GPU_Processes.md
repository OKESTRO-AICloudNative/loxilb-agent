# GPU Processes Dashboard - Operator Guide

**Dashboard**: GPU Process Metrics  
**UID**: `gpu-processes`  
**Target User**: AI Infrastructure Operators  
**Purpose**: Per-process GPU monitoring and multi-tenant resource tracking

---

## 📋 What This Dashboard Shows

This dashboard shows **which processes are using your GPUs** and **how much resources each one consumes**. Think of it as a Task Manager specifically for GPU processes - you can see every application using the GPU, how much memory and compute each uses, and identify problematic processes.

**When to use this dashboard**:
- ✅ Multiple applications sharing GPUs (multi-tenant environment)
- ✅ Need to identify which process is causing problems
- ✅ Want to verify resource fair-sharing
- ✅ Investigating memory usage per application
- ✅ Tracking down zombie or rogue processes

---

## 🎯 Key Panels Explained

### Section 1: Process Overview

### 1. **Active Processes** (Top Left, Big Number)
**What it shows**: Total number of processes currently using GPUs

**How to read it**:
- Shows count of active GPU processes across all monitored GPUs

**What's normal**:
- **Single-tenant (1 app per GPU)**: 1 process per GPU
- **Multi-tenant**: 2-5 processes per GPU
- **Development environment**: May vary widely

**Problem indicators**:
- ⚠️ **Higher than expected**: Unknown processes may be running
- 🚨 **Continuously growing**: Process leak (zombies not cleaning up)
- ⚠️ **Lower than expected**: Expected processes not running

**Action if unexpected**:
1. ✅ Check **Process List** table (below) to see all processes
2. ✅ Compare with expected workload
3. ✅ Use `nvidia-smi` to verify
4. ✅ Investigate and kill unknown/zombie processes

---

### 2. **Total GPU Memory Used by Processes** (Top Center, GB)
**What it shows**: Sum of memory used by all processes

**How to read it**:
- Should match "Memory Used" from **GPU Overview Dashboard** (approximately)
- Shows total GPU memory consumed

**What's normal**:
- Depends on your applications and GPU model
- **A10G (24 GB)**: 15-22 GB typical with vLLM
- **A100 (40/80 GB)**: Varies by workload

**Problem indicators**:
- ⚠️ **Much less than GPU Overview shows**: Tracking mismatch or system memory usage
- ⚠️ **Approaching total capacity**: Risk of OOM

**Use for**: Capacity check and memory accounting

---

### 3. **Process Count Timeline** (Graph)
**What it shows**: Number of processes over time

**How to read it**:
- X-axis: Time
- Y-axis: Process count
- Shows when processes start/stop

**Patterns**:
- 📊 **Flat line**: Stable process count (good)
- 📊 **Steps up/down**: Processes starting/stopping (normal)
- ⚠️ **Gradual increase**: Process leak (zombies)
- ⚠️ **Spiky**: Processes frequently starting/dying (unstable)

**Use for**:
- Detecting process leaks
- Understanding workload patterns
- Correlating process changes with performance issues

---

### Section 2: Per-Process Resource Usage

### 4. **Process List** (Table)
**What it shows**: Detailed list of all GPU processes

**Columns**:
- **PID**: Process ID (unique identifier)
- **Process Name**: Command/application name
- **Device ID**: Which GPU (0, 1, 2, etc.)
- **Memory (MB)**: GPU memory used
- **Active Allocations**: Current CUDA allocations
- **Alloc Rate**: cudaMalloc calls per second
- **Sync Rate**: cudaDeviceSynchronize calls per second

**How to read it**:
- Sortable by any column (click header)
- Shows real-time process information

**What's normal**:
- Expected processes (vllm, python, training scripts)
- Memory usage matches workload
- Sync rate < 500 ops/sec

**Problem indicators**:
- 🚨 **Unknown process**: Rogue process using GPU
- ⚠️ **High memory unexpected**: Process using more than it should
- ⚠️ **High sync rate (> 1000)**: Inefficient process
- ⚠️ **Zombie process**: Process shown but shouldn't be running

**How to use this table**:
1. **Sort by Memory**: Find memory hogs
2. **Sort by Sync Rate**: Find inefficient processes
3. **Sort by Alloc Rate**: Find allocation-heavy processes
4. **Identify by PID**: Cross-reference with system tools

**Action when problem found**:
1. ✅ Note PID and process name
2. ✅ Use `ps -p <PID> -f` on node to see full command
3. ✅ Use `kill <PID>` to stop rogue process (if safe)
4. ✅ Investigate why unexpected process running

---

### 5. **Memory Usage by Process** (Stacked Area Graph)
**What it shows**: GPU memory breakdown by process over time

**How to read it**:
- Each color = One process
- Stacked = Total adds up to GPU memory used
- Legend shows PID and process name

**Patterns**:
- 📊 **Stable colors**: Processes with constant memory (good)
- 📊 **One color dominates**: One process using most memory (normal for dedicated GPU)
- ⚠️ **Growing colors**: Process memory leak
- ⚠️ **Appearance of new colors**: New processes starting

**Use for**:
- Visual understanding of memory distribution
- Detecting memory leaks (growing process area)
- Identifying which process using most memory
- Tracking memory usage trends

**Investigating memory issues**:
1. Identify which color/process growing
2. Note PID from legend
3. Use PID filter (if available) to isolate
4. Go to **CUDA Monitoring Dashboard** with PID filter

---

### 6. **GPU Utilization by Process** (Stacked Area Graph)
**What it shows**: GPU compute utilization breakdown by process

**How to read it**:
- Similar to memory graph but for compute usage
- Shows which process keeping GPU busy

**What's normal**:
- **Single process**: One color fills chart (normal)
- **Multi-tenant**: Colors proportional to expected usage

**Problem indicators**:
- ⚠️ **Unexpected process using GPU**: Rogue workload
- ⚠️ **Unbalanced distribution**: One process hogging GPU
- ⚠️ **Total not reaching 100%**: GPU underutilized

**Use for**:
- Fair sharing verification
- Identifying compute hogs
- Understanding workload distribution

---

### 7. **CUDA Operations by Process** (Grouped Bar or Line Graph)
**What it shows**: CUDA activity per process (allocations, frees, syncs)

**Metrics shown**:
- **Alloc Rate**: cudaMalloc calls/sec
- **Free Rate**: cudaFree calls/sec
- **Sync Rate**: cudaDeviceSynchronize calls/sec

**What's normal**:
- Alloc and Free rates roughly balanced
- Sync rate < 500 ops/sec per process

**Problem indicators**:
- ⚠️ **Alloc >> Free for one process**: That process has memory leak
- 🚨 **High sync rate (> 1000)**: Inefficient process (see which one)
- ⚠️ **One process much higher than others**: Unbalanced workload

**Use for**:
- Identifying which process has memory leak
- Finding inefficient processes (high sync)
- Comparing process behavior

---

### Section 3: Process Health & Anomalies

### 8. **Top Memory Consuming Processes** (Bar Chart, Top 5)
**What it shows**: Processes using most GPU memory (ranked)

**How to read it**:
- Bars sorted by memory usage (highest first)
- Shows process name and memory in GB

**What's normal**:
- Known processes at top (vLLM, training job)
- Memory usage matches expectations

**Problem indicators**:
- 🚨 **Unknown process at top**: Rogue process
- ⚠️ **Unexpected ranking**: Process using more than expected
- ⚠️ **All processes high**: Insufficient GPU memory

**Action**:
1. ✅ Verify top processes are expected
2. ✅ If unexpected, investigate with process name/PID
3. ✅ If legitimate but too high, optimize or limit
4. ✅ If rogue, kill process

---

### 9. **Processes with Memory Leaks** (Alert/List Panel)
**What it shows**: Processes with growing memory (leak detection)

**How leak detection works**:
- Compares current memory to memory 10 minutes ago
- If growth > threshold (e.g., 500 MB), flags as leak

**What's normal**:
- **Empty list**: No leaks ✅

**Problem indicators**:
- 🚨 **Any process listed**: That process has memory leak

**Action if leak detected**:
1. ✅ Note PID and process name
2. ✅ Go to **CUDA Monitoring Dashboard**
3. ✅ Use PID filter to see detailed allocation behavior
4. ✅ Check application logs
5. ✅ Restart process if critical
6. ✅ Report to development team

---

### 10. **Zombie Processes** (Alert/List Panel)
**What it shows**: Processes that appear stuck or dead but still holding GPU resources

**How zombie detection works**:
- Process has GPU memory allocated
- But no CUDA activity (no allocations, frees, or syncs)
- For > 5 minutes

**What's normal**:
- **Empty list**: No zombies ✅

**Problem indicators**:
- ⚠️ **Any process listed**: Zombie process holding resources

**What causes zombies**:
- Process crashed but didn't clean up GPU memory
- Process waiting indefinitely (deadlock)
- Process finished but parent didn't reap it

**Action if zombie found**:
1. ✅ Note PID
2. ✅ Check if process actually running: `ps -p <PID>`
3. ✅ If running but stuck: `kill <PID>`
4. ✅ If not running: GPU memory will be freed eventually
5. ✅ Investigate why process didn't clean up

---

### 11. **Process Sync Rate Comparison** (Bar Chart)
**What it shows**: Synchronization rate per process (ranked)

**How to read it**:
- Shows which processes doing most synchronization
- Higher sync rate = More blocking/waiting

**What's normal**:
- All processes < 500 syncs/sec ✅

**Problem indicators**:
- 🚨 **One process >> others**: That process is inefficient
- ⚠️ **All processes high**: General inefficiency or debug mode

**Action if high**:
1. ✅ Identify process with high sync rate
2. ✅ Check if debug/profiling mode enabled (disable)
3. ✅ Consider application optimization
4. ✅ Report to development team

---

## 🚨 Common Scenarios & What To Do

### Scenario 1: "Which process is using all the memory?"
**Symptoms**: GPU memory full, OOM errors, unclear which app responsible

**Diagnosis steps**:
1. ✅ Look at **Total GPU Memory Used by Processes** - Confirm memory full
2. ✅ Check **Process List** table - Sort by Memory column
3. ✅ Check **Top Memory Consuming Processes** - Visual ranking
4. ✅ Look at **Memory Usage by Process** graph - See trends

**Identify culprit**:
- Note PID and process name from Process List
- Check if memory usage expected for that application
- Check if memory growing (leak) or stable

**Actions**:
- If expected: Optimize configuration (reduce batch size)
- If leak: Restart process and investigate
- If rogue: Kill process
- If legitimate but needs more memory: Allocate larger GPU

---

### Scenario 2: "Is there a memory leak, and which process?"
**Symptoms**: GPU memory growing over time, performance degrading

**Diagnosis steps**:
1. ✅ Check **Processes with Memory Leaks** panel - Any listed?
2. ✅ Look at **Memory Usage by Process** graph - Which color growing?
3. ✅ Check **Process List** - Sort by Active Allocations
4. ✅ Look at **CUDA Operations** - Which process has Alloc > Free?

**Confirm leak**:
- Memory growing for > 10 minutes
- Alloc rate > Free rate for that process
- Process listed in leak detector

**Actions**:
1. ✅ Note PID and process name
2. ✅ Go to **CUDA Monitoring Dashboard** with PID filter
3. ✅ Confirm with "Alloc vs Free Balance" graph
4. ✅ Check application logs
5. ✅ Restart process
6. ✅ Document and report if reproducible

---

### Scenario 3: "Multi-tenant GPU: Is fair sharing working?"
**Symptoms**: Multiple applications per GPU, suspecting resource contention

**Diagnosis steps**:
1. ✅ Check **Active Processes** - How many processes?
2. ✅ Look at **GPU Utilization by Process** - Is distribution fair?
3. ✅ Look at **Memory Usage by Process** - Is distribution fair?
4. ✅ Check **Process List** - Compare resource usage

**Evaluate fairness**:
- **Expected**: 2 processes, each using ~50% GPU
- **Problem**: One process using 90%, other using 10%

**Actions if unfair**:
1. ✅ Identify dominant process
2. ✅ Check if dominance is legitimate (priority workload?)
3. ✅ If not, consider:
   - MIG (Multi-Instance GPU) for hard isolation
   - MPS (Multi-Process Service) for better sharing
   - Batch size adjustment
   - Time-slicing configuration

---

### Scenario 4: "Unknown process using GPU"
**Symptoms**: Process in list that shouldn't be there

**Diagnosis steps**:
1. ✅ Check **Process List** - Identify unknown process
2. ✅ Note PID and process name
3. ✅ On GPU node, run: `ps -p <PID> -f` (see full command)
4. ✅ Check: `lsof -p <PID>` (see open files)
5. ✅ Check: `pwdx <PID>` (see working directory)

**Determine if legitimate**:
- **Known application**: OK, just wasn't aware
- **System utility**: Monitoring tool, profiler (usually OK)
- **Unknown binary**: Possible rogue process or malware
- **Test script**: Developer forgot to stop it

**Actions**:
- If legitimate: Document for future reference
- If test script: Notify developer, kill if not needed
- If rogue/malware: Kill immediately, investigate security
- If zombie: Kill and investigate cleanup issue

---

### Scenario 5: "Process stuck, not making progress"
**Symptoms**: Process running but not doing work, GPU idle or low utilization

**Diagnosis steps**:
1. ✅ Check **Zombie Processes** panel - Is it listed?
2. ✅ Look at **CUDA Operations by Process** - Any activity?
3. ✅ Check **GPU Utilization by Process** - Is that process showing utilization?
4. ✅ Check application logs for errors

**Determine stuck state**:
- **No CUDA activity**: Stuck in CPU code or deadlock
- **No GPU utilization**: Waiting for something (I/O, network, lock)
- **Some activity but low**: Slow progress or inefficiency

**Actions**:
1. ✅ Check application logs for error messages
2. ✅ Check if waiting for input (network, disk)
3. ✅ Check for deadlocks (application-specific debugging)
4. ✅ If completely stuck: Kill and restart
5. ✅ If slow: Investigate bottleneck (see other dashboards)

---

## 💡 Pro Tips

1. **Use Process List table extensively**: Sort by different columns to find issues quickly

2. **Cross-reference PIDs**: Use PID from this dashboard to filter other dashboards

3. **Know your baseline**: Know which processes should be running normally

4. **Set up alerts**:
   - Unknown process detected
   - Process memory leak
   - Zombie process > 5 minutes
   - Excessive sync rate > 1000

5. **Automate zombie cleanup**: Script to kill processes with no activity

6. **Document expected processes**: Keep list of legitimate processes and their typical resource usage

7. **Use with CUDA dashboard**: This shows *which* process, CUDA dashboard shows *what* it's doing

---

## 🔍 How to Use Dashboard Effectively

### Daily Health Check (3 minutes)
1. Check **Active Processes**: Expected count?
2. Scan **Process List**: All processes known?
3. Check **Processes with Memory Leaks**: Empty?
4. Check **Zombie Processes**: Empty?
5. Quick look at graphs: Patterns normal?

---

### Investigating Performance Issue
1. **Identify symptom** (from GPU Overview or vLLM Dashboard)
2. **Come here to find which process**:
   - High memory → Sort Process List by Memory
   - Low performance → Check GPU Utilization by Process
   - High sync → Check Process Sync Rate Comparison
3. **Note PID and process name**
4. **Go to detailed dashboard with PID filter**:
   - **CUDA Monitoring** (with PID filter) for CUDA details
   - **GPU Troubleshooting** for diagnostics

---

### Multi-Tenant Monitoring
1. **Check fair sharing**:
   - GPU Utilization by Process (visual distribution)
   - Memory Usage by Process (memory distribution)
2. **Identify imbalances**:
   - One process dominating?
   - Some processes starved?
3. **Take action**:
   - Adjust priorities
   - Implement hard limits
   - Consider GPU partitioning

---

## 🆘 When to Escalate

**Escalate immediately if**:
- 🚨 Unknown process consuming significant resources (possible security breach)
- 🚨 Memory leak confirmed (> 1 GB growth in process)
- 🚨 All processes showing high sync rates (system-wide issue)

**Escalate within 1 hour if**:
- ⚠️ Zombie process holding resources > 30 minutes
- ⚠️ Process using much more than expected (> 2x normal)
- ⚠️ Unfair resource sharing causing application issues

**Gather before escalating**:
1. Screenshot of **Process List** table
2. Screenshot of **Memory Usage by Process** graph
3. PID and process name
4. Output from `ps -p <PID> -f` and `nvidia-smi`
5. Application logs if available
6. Time when issue started

---

## 📚 Related Dashboards

| To Investigate | Use Dashboard |
|----------------|---------------|
| Overall GPU health | **GPU Fleet Overview** |
| CUDA-level details per process | **CUDA Monitoring** (use PID filter) |
| Performance issue diagnostics | **GPU Troubleshooting** |
| vLLM application performance | **vLLM Inference Dashboard** |
| SLO compliance | **GPU SLO Dashboard** |

---

## 🔧 Integration with System Tools

### nvidia-smi
```bash
# See all GPU processes
nvidia-smi pmon -c 1

# See specific GPU's processes
nvidia-smi pmon -i 0 -c 1

# Kill process using GPU
sudo kill <PID>

# Force kill if needed
sudo kill -9 <PID>
```

### ps commands
```bash
# See full process command
ps -p <PID> -f

# See process tree
ps -p <PID> --forest

# See process working directory
pwdx <PID>

# See process environment
sudo cat /proc/<PID>/environ | tr '\0' '\n'
```

### lsof
```bash
# See files opened by process
lsof -p <PID>

# See which processes using CUDA libraries
lsof /usr/lib/x86_64-linux-gnu/libcuda.so.*
```

---

## 🎓 Glossary

- **PID**: Process ID - unique number identifying a running process
- **Process**: Running instance of an application
- **Zombie Process**: Dead process that didn't clean up resources
- **Rogue Process**: Unexpected/unauthorized process using resources
- **Multi-tenant**: Multiple applications sharing one GPU
- **Fair Sharing**: Resources distributed proportionally among processes
- **CUDA Operations**: GPU-related function calls (malloc, free, sync)
- **Alloc/Free**: Memory allocation and deallocation operations
- **Sync Rate**: How often process waits for GPU to finish

---

**Remember**: This dashboard answers "WHO is using the GPU?" Once you identify the process, use other dashboards to understand "WHAT is it doing?" and "WHY is it problematic?"
