# Metric Quality Validation Guide

## Overview

This guide provides comprehensive validation tools to ensure the **correctness and quality** of metrics collected by loxilb-ebpf-agent probes. Unlike basic existence checks, these tools validate that probes are accurately capturing low-level behavior.

> **⚠️ Important**: For PyTorch/TensorFlow workloads (like vLLM), zero CUDA probe activity is **EXPECTED BEHAVIOR**.  
> See [PyTorch CUDA Monitoring Guide](./PYTORCH_CUDA_MONITORING.md) for details.

## Validation Scripts

### 1. `validate_metrics_quality.sh` - Cross-Probe Correlation & Data Quality

**Purpose**: Validates metric accuracy through cross-validation, correlation analysis, and sanity checks.

**Usage**:
```bash
./scripts/validate_metrics_quality.sh [prometheus_url] [vllm_server_url]

# Example
./scripts/validate_metrics_quality.sh http://gpu.loxilb.io:9090 http://15.164.49.51:8000
```

**What It Checks**:

#### ✅ NVML vs CUDA Probe Correlation
- **Cross-validates** GPU memory reported by NVML against CUDA probe allocations
- **Detects drift** between hardware metrics and software tracking
- **Identifies** missing cudaMalloc/cudaFree events
- **🆕 PyTorch Detection**: Automatically detects PyTorch workloads and marks zero CUDA tracking as expected

#### ✅ Allocation/Free Balance
- **Verifies** cudaMalloc count - cudaFree count = active allocations
- **Detects memory leaks** through imbalanced counters
- **Validates** probe event completeness

#### ✅ GPU Utilization vs CUDA Activity
- **Correlates** GPU utilization with CUDA kernel launch rate
- **Detects** probe attachment issues (high GPU, no kernels = probe missing)
- **Validates** that busy GPU actually has CUDA activity

#### ✅ NVML Data Quality
- **Sanity checks** temperature (0-120°C), power (1-500W)
- **Verifies immutability** of total memory (should never change)
- **Detects** sensor errors or invalid readings

#### ✅ vLLM Request Lifecycle
- **Validates** request tracking (total, active, completed)
- **Checks** for request leaks (active count growing unbounded)
- **Verifies** prefill/decode phase tracking

#### ✅ Network Latency Quality
- **Validates percentile ordering** (P50 < P95 < P99)
- **Checks** for negative latencies (timing bugs)
- **Detects** unrealistic values (>1000ms)

#### ✅ Network Connection Accuracy
- **Cross-validates** with system state (`ss` command)
- **Checks connection lifecycle** (established - closed = active)
- **Detects** counter resets or bugs

#### ✅ Metric Consistency
- **Tests metric freshness** (updates every scrape interval)
- **Validates counter monotonicity** (never decreases)
- **Analyzes variance** over time windows

#### ✅ End-to-End Correlation
- **Traces requests** through all layers: HTTP → vLLM → CUDA → GPU
- **Validates** that activity in one layer triggers expected activity in others

**Example Output**:
```
🔬 Quality Check: NVML GPU Memory vs CUDA Probe Allocation Correlation
   NVML GPU Memory: 2.3 GiB
   CUDA Tracked Memory: 2.1 GiB
   Memory drift: 8.7%
✅ NVML and CUDA memory metrics are correlated (drift: 8.7%)

🔴 QUALITY ISSUE: GPU shows 45% utilization but no CUDA kernel launches detected
   Possible causes:
     - CUDA probe not attached (check --enable-cuda-monitoring)
     - Using different compute API (OpenCL, Vulkan, not CUDA)
```

---

### 2. `validate_vllm_workload.sh` - Workload-Specific E2E Testing

**Purpose**: Runs controlled workloads and validates that all probes correctly capture expected behavior.

**Usage**:
```bash
./scripts/validate_vllm_workload.sh [vllm_server] [prometheus_url] [duration]

# Example
./scripts/validate_vllm_workload.sh http://15.164.49.51:8000 http://gpu.loxilb.io:9090 60
```

**What It Tests**:

#### 🧪 Single Request E2E Tracking
1. **Captures baseline** metrics across all probes
2. **Sends single request** to vLLM
3. **Validates** metric changes at each layer:
   - Common Probe: Network connection created
   - vLLM Probe: Request counted, prefill/decode tracked
   - CUDA Probe: Kernel launches detected
   - NVML: GPU utilization increased

**Expected Flow**:
```
HTTP Request → vLLM processes → CUDA kernels launch → GPU executes
     ↓              ↓                   ↓                    ↓
Common Probe   vLLM Markers      CUDA Uprobes        NVML Polling
```

#### 🧪 Sustained Load Validation
- **Runs continuous requests** for 30-60 seconds
- **Validates proportional scaling**: More requests → more kernels
- **Checks kernel-to-request ratio** (should be consistent)
- **Detects request leaks** (active count not returning to baseline)

#### 🧪 Prefill vs Decode Phase Detection
- **Tests with short prompt** (minimal prefill)
- **Tests with long prompt** (significant prefill)
- **Validates** that prefill duration scales with prompt length
- **Confirms** vLLM phase markers are firing correctly

#### 🧪 Network Latency Accuracy
- **Measures actual RTT** using curl
- **Compares** with Common Probe reported latency
- **Validates** probe measurements are accurate (within 50%)

#### 🧪 Memory Leak Detection
- **Runs 20 requests**, waits for cleanup
- **Compares** GPU memory before/after
- **Detects** memory growth >10% (leak indicator)

**Example Output**:
```
🧪 Test: Single Request End-to-End Tracking
   Baseline: Capturing pre-request metrics...
   Sending single test request...
   Request completed in 0.234s
   Waiting 15s for all probes to process...

   Layer-by-Layer Validation:
   └─ Common Probe (Network):
      ✓ Network connections tracked: +1
   └─ vLLM Probe (Request Tracking):
   ✅ vLLM request correctly tracked: +1 requests
      ✓ Prefill duration: +0.045s
      ✓ Decode duration: +0.189s
   └─ CUDA Probe (Kernel Launches):
   ✅ CUDA kernels tracked: +127 launches
   └─ NVML (GPU Resources):
      ✓ GPU Utilization: 34%

✅ Full E2E tracking: HTTP → vLLM → CUDA → GPU confirmed
```

---

## Quick Start

### Scenario 1: Validate Probe Correctness

You want to ensure your probes are accurately capturing behavior:

```bash
# 1. Check data quality and correlations
cd /Users/gongseoghwan/go/src/loxilb-ebpf-agent/scripts
./validate_metrics_quality.sh http://gpu.loxilb.io:9090 http://15.164.49.51:8000

# 2. Run E2E workload validation
./validate_vllm_workload.sh http://15.164.49.51:8000 http://gpu.loxilb.io:9090
```

### Scenario 2: Debug Why Metrics Are Zero

If metrics exist but show zero values:

```bash
# 1. Check if probes are attached
sudo bpftool prog list | grep -E "cuda|vllm|network"

# 2. Verify vLLM marker library is loaded
ps aux | grep vllm
cat /proc/$(pgrep python3)/maps | grep vllm_markers

# 3. Generate known workload and validate response
./validate_vllm_workload.sh  # Will inject test traffic
```

### Scenario 3: Validate After Code Changes

After modifying probe code:

```bash
# Run full validation suite
./validate_metrics_quality.sh && \
./validate_vllm_workload.sh && \
./validate_common_probe_metrics.sh
```

---

## Understanding Validation Results

### Quality Assessment Levels

#### 🟢 EXCELLENT (0 issues, 0 failures)
- All metrics accurate and correlated
- Probes capturing complete low-level behavior
- Ready for production

#### 🟡 GOOD (1-2 issues)
- Most metrics reliable
- Minor tuning needed
- Safe for staging/testing

#### 🟡 FAIR (3-5 issues)
- Metrics usable but incomplete
- Investigation required
- Not recommended for production

#### 🔴 POOR (>5 issues)
- Significant probe implementation problems
- Metrics unreliable
- Requires debugging

---

## Common Issues and Solutions

### Issue: "GPU shows X% utilization but no CUDA kernel launches"

**Cause**: CUDA probe not attached or wrong CUDA Runtime version

**Solutions**:
1. Check uprobe attachment:
   ```bash
   sudo bpftool prog list | grep cuda
   ```

2. Verify CUDA Runtime path:
   ```bash
   ldd $(which python3) | grep cuda
   ls -la /usr/local/cuda/lib64/libcudart.so*
   ```

3. Check agent logs:
   ```bash
   # Look for "CUDA uprobe monitor started" or attachment errors
   ```

---

### Issue: "vLLM requests detected but no CUDA kernel launches"

**Cause**: Disconnect between vLLM framework and CUDA execution

**Solutions**:
1. Verify both probes enabled:
   ```bash
   # Agent must start with both flags
   --enable-vllm-monitoring --enable-cuda-monitoring
   ```

2. Check if vLLM is actually using GPU:
   ```bash
   nvidia-smi  # Should show python process using GPU
   ```

3. Validate marker library:
   ```bash
   LD_PRELOAD=/path/to/libvllm_markers.so python3 -m vllm...
   ```

---

### Issue: "Memory metrics divergence: 35%"

**Cause**: CUDA probe missing some allocations or NVML includes extra overhead

**Solutions**:
1. **Expected divergence** (5-15%): NVML includes driver overhead, framebuffer
2. **High divergence** (>20%): 
   - Check if using cudaMallocAsync (different API)
   - Verify all cudaMalloc variants are probed
   - Look for memory mapping operations (mmap, shmget)

3. Cross-validate:
   ```bash
   # Compare with nvidia-smi
   nvidia-smi --query-compute-apps=pid,used_memory --format=csv
   ```

---

### Issue: "Prefill duration does not scale with prompt length"

**Cause**: vLLM marker library not loaded or markers not firing

**Solutions**:
1. Verify LD_PRELOAD:
   ```bash
   # Must be set when starting vLLM
   LD_PRELOAD=/home/ubuntu/loxilb-ebpf-agent/ai-framework-markers/vllm/libvllm_markers.so
   ```

2. Check marker library build:
   ```bash
   cd ai-framework-markers/vllm
   make clean && make
   ldd libvllm_markers.so  # Should show no missing dependencies
   ```

3. Enable debug logging:
   ```bash
   export VLLM_MARKERS_DEBUG=1
   ```

---

## Advanced Validation Queries

### Manual PromQL Validation

Test these queries directly in Prometheus UI (`http://gpu.loxilb.io:9090`):

#### Cross-Probe Memory Validation
```promql
# NVML reported memory
sum(loxilb_agent_process_gpu_memory_bytes)

# CUDA tracked allocations
sum(loxilb_agent_cuda_active_alloc_bytes)

# Drift percentage
100 * abs(
  sum(loxilb_agent_process_gpu_memory_bytes) - 
  sum(loxilb_agent_cuda_active_alloc_bytes)
) / sum(loxilb_agent_process_gpu_memory_bytes)
```

#### Kernel Launch Rate vs GPU Utilization
```promql
# Kernel launches per second
rate(loxilb_agent_ebpf_kernel_launches[1m])

# Average GPU utilization
avg(loxilb_agent_gpu_utilization_percent)

# Correlation (higher GPU util = more kernels)
avg(loxilb_agent_gpu_utilization_percent) > 10
and
rate(loxilb_agent_ebpf_kernel_launches[1m]) > 1
```

#### vLLM Request Sanity
```promql
# Active requests should be small
loxilb_agent_requests_active < 100

# Total requests should only increase
increase(loxilb_agent_requests_total[5m]) >= 0

# Prefill should typically be > Decode
rate(loxilb_agent_prefill_duration_seconds_sum[5m]) > 
rate(loxilb_agent_decode_duration_seconds_sum[5m])
```

---

## Metrics Quality Checklist

Use this checklist to validate your deployment:

### ✅ Basic Existence
- [ ] Metrics endpoint accessible (`/metrics`)
- [ ] All probe families present (loxilb_agent_gpu_*, loxilb_agent_cuda_*, etc.)
- [ ] Non-zero values (workload running)

### ✅ Data Accuracy
- [ ] NVML GPU memory ≈ CUDA tracked memory (within 20%)
- [ ] cudaMalloc count - cudaFree count = active allocations
- [ ] GPU utilization correlates with kernel launches
- [ ] Temperature in valid range (0-120°C)
- [ ] Network P50 < P95 < P99

### ✅ E2E Correlation
- [ ] HTTP request → vLLM request counter increases
- [ ] vLLM request → CUDA kernels launch
- [ ] CUDA kernels → GPU utilization increases
- [ ] Network connections match requests

### ✅ Temporal Consistency
- [ ] Metrics update every scrape interval
- [ ] Counters never decrease
- [ ] Gauges show realistic variance

### ✅ Workload Response
- [ ] Single request triggers all probe layers
- [ ] Sustained load scales proportionally
- [ ] Memory returns to baseline after load
- [ ] No unbounded growth in active counters

---

## Integration with CI/CD

### Automated Validation in CI

```yaml
# .github/workflows/metric-validation.yml
name: Metric Quality Validation

on:
  push:
    paths:
      - 'pkg/**'
      - 'gpu-ebpf/**'

jobs:
  validate-metrics:
    runs-on: ubuntu-gpu
    steps:
      - name: Start agent
        run: ./loxilb-ebpf-agent --enable-cuda-monitoring --enable-vllm-monitoring
      
      - name: Wait for warmup
        run: sleep 30
      
      - name: Run quality validation
        run: |
          ./scripts/validate_metrics_quality.sh
          ./scripts/validate_vllm_workload.sh
      
      - name: Check for anomalies
        run: |
          if grep -q "QUALITY ISSUE" /tmp/validation.log; then
            echo "❌ Quality issues detected"
            exit 1
          fi
```

---

## Troubleshooting Decision Tree

```
Metric showing zero?
├─ Yes → Is workload running?
│   ├─ No → Start workload, re-test
│   └─ Yes → Is probe enabled (--enable-*)?
│       ├─ No → Enable probe, restart agent
│       └─ Yes → Check probe attachment (bpftool prog list)
│           ├─ Not attached → Check BTF, kernel version
│           └─ Attached → Check event processing (events_dropped_total)
│
└─ No → Is value reasonable?
    ├─ No (too high/low) → Run quality validation script
    │   └─ Shows divergence → Review probe implementation
    │
    └─ Yes → Does it correlate with other metrics?
        ├─ No → Run E2E workload validation
        │   └─ Layers disconnected → Check PID correlation
        │
        └─ Yes → ✅ Metrics are correct!
```

---

## References

- [CUDA Probe Implementation](../docs/CUDA_PROBE/01_PHASE1_CPU_RUNTIME_TRACING.md)
- [vLLM Probe Design](../docs/VLLM_PROBE/README.md)
- [Common Probe Design](../docs/COMMON_PROBE/TIER1_COMMON_PROBE_QUICKSTART.md)
- [E2E Analysis Architecture](../docs/AI_WORKLOAD_E2E_ANALYSIS.md)

---

## Support

For issues or questions:
1. Check agent logs: `--log-level=debug`
2. Review validation output carefully (look for "ANOMALY" or "QUALITY ISSUE")
3. Compare with system tools (nvidia-smi, ss, top)
4. File issue with validation script output attached
