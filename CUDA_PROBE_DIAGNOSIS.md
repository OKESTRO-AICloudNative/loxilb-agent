# CUDA Probe Issue - Root Cause Analysis

## Discovery

The `--enable-cuda-monitoring` flag **does not exist** in loxilb-agent!

### Available Flags (from agent --help)
```bash
--cuda-lib-paths strings      Additional CUDA library paths (e.g., PyTorch bundled libcudart.so)
--enable-common-probe         Enable Tier 1 Common Probe monitoring
--enable-vllm-hello-tracing   Enable vLLM hello world marker tracing
--enable-vllm-monitoring      Enable full vLLM production monitoring
--enable-vllm-phase-tracing   Enable vLLM prefill/decode phase detection
```

**CUDA monitoring is always enabled** when `--cuda-lib-paths` is provided.

## Current Status

Your agent is running with:
```bash
sudo ./loxilb-agent \
  --enable-vllm-monitoring \
  --enable-common-probe \
  --prometheus-addr=0.0.0.0:11111 \
  --log-level=debug \
  --cuda-lib-paths="..." # Two paths provided
```

✅ CUDA probe is **ENABLED**  
❌ CUDA probe is **NOT TRACKING** the 20.7GB GPU usage

## Why CUDA Probe Shows 0?

### Theory 1: vLLM Uses PyTorch, Not CUDA Runtime API (Most Likely)

vLLM is built on PyTorch, which:
- Uses its own internal CUDA operations
- Doesn't call `cudaMalloc`, `cudaLaunchKernel` directly
- CUDA Runtime API calls happen inside PyTorch's C++ code
- Your uprobes might not be attached to the right library

**The CUDA Runtime calls are happening in PyTorch's bundled libcudart.so, not the system one!**

### Your --cuda-lib-paths
```bash
/home/ubuntu/.../vllm-env/lib/python3.10/site-packages/nvidia/cuda_runtime/lib/libcudart.so.12
/home/ubuntu/.../vllm-env/lib/python3.10/site-packages/torchvision.libs/libcudart.e8e8b82a.so.12
```

But vLLM might actually be loading:
```bash
/home/ubuntu/.../torch/lib/libcudart.so.12.1.105  ← Missing from your paths!
```

## Diagnostic Steps (Run on GPU Server)

### 1. Find What vLLM Actually Loads

```bash
# Find vLLM PID
ps aux | grep vllm

# Check loaded CUDA libraries
cat /proc/<vllm-pid>/maps | grep libcudart
```

Expected output:
```
7f1234000000-7f1235000000 r-xp ... /path/to/actual/libcudart.so.12.x
```

### 2. Use the Diagnostic Script

I created a comprehensive diagnostic tool:

```bash
./scripts/diagnose_cuda_probe.sh
```

This will:
- Find vLLM process
- List all loaded CUDA libraries
- Check if agent's --cuda-lib-paths matches
- Verify eBPF program attachment
- Compare GPU memory vs CUDA tracking
- Provide specific recommendations

### 3. Check eBPF Attachment

```bash
# Should show cuda_runtime_trace programs
sudo bpftool prog list | grep -i cuda

# Should show attached uprobes
sudo bpftool perf list | grep cuda
```

### 4. Check Agent Logs

```bash
tail -f loxilb-agent.log | grep -i cuda
```

Look for:
- "CUDA uprobe monitor started"
- "Attached uprobe to: /path/to/libcudart.so"
- Any error messages about uprobe attachment

## Expected Findings

Most likely, you'll find that:

1. **vLLM loads a different libcudart.so** than what's in --cuda-lib-paths
2. **PyTorch has its own bundled CUDA** (e.g., `torch/lib/libcudart.so.12.1.105`)
3. **Uprobes not attached** to the library vLLM actually uses

## Solution

### Option 1: Find the Correct Path (Recommended)

```bash
# Run on GPU server
cat /proc/$(pgrep -f vllm)/maps | grep libcudart | awk '{print $6}' | sort -u

# Example output:
# /home/ubuntu/.../torch/lib/libcudart.so.12.1.105
```

Then restart agent with ALL paths:
```bash
sudo ./loxilb-agent \
  --enable-vllm-monitoring \
  --enable-common-probe \
  --prometheus-addr=0.0.0.0:11111 \
  --log-level=debug \
  --cuda-lib-paths="/home/ubuntu/.../torch/lib/libcudart.so.12.1.105,\
/home/ubuntu/.../nvidia/cuda_runtime/lib/libcudart.so.12,\
/home/ubuntu/.../torchvision.libs/libcudart.e8e8b82a.so.12"
```

### Option 2: Use Wildcard/Auto-discovery (if supported)

Check if agent supports auto-discovery:
```bash
--cuda-lib-paths="auto"  # or
--cuda-lib-paths="/home/ubuntu/.../vllm-env/**/*.so"  # glob pattern
```

### Option 3: Accept PyTorch Limitation

If PyTorch internals don't use cudaMalloc/cudaLaunchKernel in a traceable way:

**Rely on NVML metrics instead:**
- GPU memory usage: ✅ 20.7GB (accurate)
- GPU utilization: ✅ Working
- Temperature, power: ✅ Working

**CUDA probe limitations with PyTorch:**
- May not capture internal allocations
- PyTorch manages its own memory pool
- CUDA calls hidden in C++ backend

## Validation After Fix

After updating --cuda-lib-paths:

1. **Restart agent**
2. **Wait 30 seconds** for warmup
3. **Run validation:**
   ```bash
   ./scripts/diagnose_cuda_probe.sh
   ./scripts/validate_metrics_quality.sh http://gpu.loxilb.io:9090
   ```

Expected improvement:
```diff
- CUDA Tracked Memory: 0B
+ CUDA Tracked Memory: ~20GB

- Total Kernel Launches: 0
+ Total Kernel Launches: 1000+

- Quality Score: 65/100
+ Quality Score: 85+/100
```

## Quick Test

Send a single request and check metrics:
```bash
# Before request
curl -s http://gpu.loxilb.io:11111/metrics | grep cuda_alloc_count

# Send request
curl -X POST http://15.164.49.51:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"facebook/opt-125m","prompt":"test","max_tokens":10}'

# After request (wait 5s)
curl -s http://gpu.loxilb.io:11111/metrics | grep cuda_alloc_count
```

If count increases → CUDA probe working!  
If still 0 → Path issue or PyTorch limitation

## Updated Validation Scripts

I've updated all validation scripts to:
- ✅ Remove references to non-existent `--enable-cuda-monitoring`
- ✅ Focus on `--cuda-lib-paths` configuration
- ✅ Provide correct diagnostic commands
- ✅ Better PyTorch/CUDA Runtime API guidance

Scripts updated:
- `validate_metrics_quality.sh`
- `validate_vllm_workload.sh`
- `diagnose_cuda_probe.sh` (NEW!)

## Next Steps

1. **Run diagnostic**: `./scripts/diagnose_cuda_probe.sh` on GPU server
2. **Find actual libcudart.so**: Check /proc/<pid>/maps
3. **Update --cuda-lib-paths**: Add the correct path
4. **Restart agent**: With updated paths
5. **Re-validate**: Run quality validation scripts
6. **Report back**: Share diagnostic output if still showing 0

---

**Bottom Line**: The CUDA probe IS enabled, but it's probably attached to the wrong libcudart.so. vLLM loads PyTorch's bundled CUDA library, not the system one. Find the exact path and add it to --cuda-lib-paths.
