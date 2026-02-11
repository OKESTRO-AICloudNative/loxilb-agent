# Metric Quality Validation - Quick Start

## What's New?

We've added **deep quality validation** tools that go beyond checking if metrics exist - they validate that your probes are **correctly capturing low-level behavior**.

## The Problem We're Solving

You have metrics, but you need to know:
- ✅ Are they **accurate**? (Does GPU memory match CUDA allocations?)
- ✅ Are probes **complete**? (Missing cudaMalloc events?)
- ✅ Do metrics **correlate**? (High GPU usage → Many kernel launches?)
- ✅ Are values **sane**? (Temperature 0-120°C, not 500°C?)
- ✅ Does E2E work? (HTTP request → vLLM → CUDA → GPU?)

## Quick Start

### Step 1: Run Quality Validation

This checks metric accuracy, correlations, and data quality:

```bash
cd /Users/gongseoghwan/go/src/loxilb-ebpf-agent/scripts

./validate_metrics_quality.sh http://gpu.loxilb.io:9090 http://15.164.49.51:8000
```

**What it checks:**
- NVML GPU memory ≈ CUDA tracked allocations (within 15%)
- GPU utilization correlates with CUDA kernel launches
- Network latency percentiles are ordered (P50 < P95 < P99)
- vLLM request counts are sane
- Temperature, power readings are valid

### Step 2: Run Workload Validation

This injects real workload and validates E2E tracking:

```bash
./validate_vllm_workload.sh http://15.164.49.51:8000 http://gpu.loxilb.io:9090
```

**What it does:**
1. Sends single request → validates all probes detect it
2. Runs sustained load → validates proportional scaling
3. Tests prefill vs decode → validates phase detection
4. Measures network latency → validates accuracy
5. Checks for memory leaks → validates cleanup

## Understanding the Output

### ✅ Good Output

```
🔬 Quality Check: NVML GPU Memory vs CUDA Probe Allocation Correlation
   NVML GPU Memory: 2.3 GiB
   CUDA Tracked Memory: 2.1 GiB
   Memory drift: 8.7%
✅ NVML and CUDA memory metrics are correlated (drift: 8.7%)

🔬 Quality Check: GPU Utilization vs CUDA Kernel Launch Correlation
   GPU Utilization (5m avg): 45.2%
   Kernel Launch Rate: 234 kernels/sec
✅ GPU utilization correlates with CUDA kernel activity
```

### 🔴 Problem Output

```
🔴 QUALITY ISSUE: GPU shows 45% utilization but no CUDA kernel launches detected
   Possible causes:
     - CUDA probe not attached (check --enable-cuda-monitoring)
     - Using different compute API (OpenCL, Vulkan, not CUDA)
     - Long-running kernels (low launch rate but high utilization)
```

## Common Issues & Fixes

### Issue 1: "No CUDA activity detected"

**Symptom**: `loxilb_agent_cuda_alloc_count = 0`

**Check**:
```bash
# 1. Is probe enabled?
grep "enable-cuda-monitoring" <agent-command>

# 2. Are uprobes attached?
sudo bpftool prog list | grep cuda

# 3. Is CUDA Runtime found?
ldd $(which python3) | grep cuda
```

**Fix**: Add `--enable-cuda-monitoring` to agent startup

---

### Issue 2: "vLLM requests not tracked"

**Symptom**: `loxilb_agent_requests_total = 0` even with traffic

**Check**:
```bash
# 1. Is marker library loaded?
ps aux | grep vllm
cat /proc/<pid>/maps | grep vllm_markers

# 2. Is LD_PRELOAD set?
cat /proc/<pid>/environ | tr '\0' '\n' | grep LD_PRELOAD
```

**Fix**: Start vLLM with:
```bash
LD_PRELOAD=/path/to/libvllm_markers.so python3 -m vllm.entrypoints.openai.api_server ...
```

---

### Issue 3: "Memory metrics divergence: 35%"

**Symptom**: NVML shows 2GB, CUDA probe shows 1.3GB

**Analysis**:
- **5-15% divergence**: Normal (NVML includes driver overhead)
- **>20% divergence**: Problem (missing allocations)

**Check**:
```bash
# Are all allocation types probed?
sudo bpftool prog list | grep -E "cudaMalloc|cudaMallocAsync|cudaMallocManaged"

# Cross-validate with nvidia-smi
nvidia-smi --query-compute-apps=pid,used_memory --format=csv
```

## Validation Workflow

```
┌─────────────────────────────────────────────┐
│ 1. Start vLLM with marker library           │
│    LD_PRELOAD=libvllm_markers.so python...  │
└─────────────────┬───────────────────────────┘
                  │
┌─────────────────▼───────────────────────────┐
│ 2. Start loxilb-ebpf-agent                  │
│    --enable-cuda-monitoring                 │
│    --enable-vllm-monitoring                 │
│    --enable-common-probe                    │
└─────────────────┬───────────────────────────┘
                  │
┌─────────────────▼───────────────────────────┐
│ 3. Wait 30s for warmup                      │
└─────────────────┬───────────────────────────┘
                  │
┌─────────────────▼───────────────────────────┐
│ 4. Run quality validation                   │
│    ./validate_metrics_quality.sh            │
└─────────────────┬───────────────────────────┘
                  │
    ┌─────────────┴─────────────┐
    │                           │
┌───▼────────┐          ┌───────▼──────┐
│ Issues? → │          │ All Good! →  │
│ Debug     │          │ Production   │
└───────────┘          └──────────────┘
```

## Interpreting Quality Scores

### 🟢 EXCELLENT (0 issues, 0 failures)
- All probes accurate
- Correlations validated
- **Ready for production**

### 🟡 GOOD (1-2 issues)
- Most metrics reliable
- Minor tuning needed
- **Safe for staging**

### 🟡 FAIR (3-5 issues)
- Metrics usable but incomplete
- **Investigation required**
- Not for production

### 🔴 POOR (>5 issues)
- **Probe implementation problems**
- Metrics unreliable
- Requires debugging

## Advanced: Manual Validation

### Query 1: Memory Correlation
```promql
# Should be within 15%
100 * abs(
  sum(loxilb_agent_process_gpu_memory_bytes) - 
  sum(loxilb_agent_cuda_active_alloc_bytes)
) / sum(loxilb_agent_process_gpu_memory_bytes)
```

### Query 2: Allocation Balance
```promql
# Should equal active_allocations
sum(loxilb_agent_cuda_alloc_count) - sum(loxilb_agent_cuda_free_count)
==
sum(loxilb_agent_cuda_active_allocations)
```

### Query 3: E2E Correlation
```promql
# All should increase together during load
increase(loxilb_agent_requests_total[5m]) > 0
and
increase(loxilb_agent_ebpf_kernel_launches[5m]) > 0
and
avg_over_time(loxilb_agent_gpu_utilization_percent[5m]) > 10
```

## Next Steps

1. **Run validation now**: See your current quality score
2. **Fix any issues**: Follow troubleshooting guides
3. **Re-run to confirm**: Ensure fixes worked
4. **Monitor in production**: Set up alerts on quality metrics

## Full Documentation

See [METRICS_QUALITY_VALIDATION.md](../docs/METRICS_QUALITY_VALIDATION.md) for:
- Complete validation checklist
- Detailed troubleshooting
- CI/CD integration
- All validation queries

## Support

If validation shows issues:
1. Check the specific error messages
2. Follow the "Possible causes" suggestions
3. Review [docs/METRICS_QUALITY_VALIDATION.md](../docs/METRICS_QUALITY_VALIDATION.md)
4. Check agent logs with `--log-level=debug`
