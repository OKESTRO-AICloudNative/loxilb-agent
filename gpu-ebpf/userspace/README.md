# GPU Device Monitor - Phase 0 Implementation

**Standalone bpftime server for GPU device-internal monitoring**

## Overview

This directory contains the **Phase 0** implementation of GPU device monitoring using bpftime. It's a standalone program that:

1. Loads `gpu_device_trace.bpf.c` via bpftime
2. Creates `/dev/shm/bpftime_maps_shm` (shared memory)
3. Monitors GPU kernels running inside CUDA applications
4. Exposes metrics that `loxilb-ebpf-agent` reads

## Architecture

```
┌────────────────────────────────────┐
│ gpu_device_monitor (this program)  │
│ LD_PRELOAD=libbpftime-syscall-     │
│   server.so ./gpu_device_monitor   │
├────────────────────────────────────┤
│ - Loads gpu_device_trace.bpf.c     │
│ - Creates /dev/shm/bpftime_maps_shm│
│ - Prints stats every 1 second      │
└────────────────────────────────────┘
          ↓ shared memory
┌────────────────────────────────────┐
│ loxilb-ebpf-agent                  │
│ Reads /dev/shm/bpftime_maps_shm    │
└────────────────────────────────────┘
          ↓ instruments
┌────────────────────────────────────┐
│ CUDA Application                   │
│ LD_PRELOAD=libbpftime-agent.so app │
└────────────────────────────────────┘
```

## Building

### Prerequisites

1. **bpftime installed**:
   ```bash
   cd ../../3rdparty/bpftime
   mkdir build && cd build
   cmake .. -DBPFTIME_ENABLE_CUDA_ATTACH=1
   make -j$(nproc)
   ```

2. **CUDA Toolkit** (12.0+)

3. **Build tools**: clang, llvm, bpftool

### Build gpu_device_monitor

```bash
cd gpu-ebpf/userspace
make
```

**Output**: `./gpu_device_monitor` binary

## Running

### Terminal 1: Start GPU Device Monitor

```bash
LD_PRELOAD=../../3rdparty/bpftime/build/runtime/syscall-server/libbpftime-syscall-server.so \
  ./gpu_device_monitor
```

**Expected output**:
```
[INFO] GPU Device Monitor starting...
[INFO] Phase 0: CUDA counter adaptation
[INFO] Press Ctrl-C to exit

[INFO] Opening eBPF skeleton...
[INFO] Loading eBPF programs...
[INFO] Attaching eBPF probes to GPU kernels...
[INFO] ✅ GPU device monitor ready!
[INFO] ✅ Shared memory: /dev/shm/bpftime_maps_shm
[INFO] ✅ Waiting for CUDA applications...
```

### Terminal 2: Start loxilb-ebpf-agent

```bash
cd ../..
./loxilb-ebpf-agent --config=configs/gpu-monitor.yaml
```

**Expected logs**:
```
[GPU-DEVICE] Checking for bpftime shared memory at /dev/shm
[GPU-DEVICE] ✅ bpftime shared memory detected
[GPU-DEVICE] ✅ Reader initialized
```

### Terminal 3: Run CUDA Application

```bash
LD_PRELOAD=../../3rdparty/bpftime/build/runtime/agent-transformer/libbpftime-agent.so \
  python3 -c "import torch; x=torch.randn(100,100,device='cuda'); print('OK')"
```

**Back in Terminal 1**, you should see:
```
=== 2026-01-26 12:34:56 ===
GPU Kernel Execution Stats:
PID         Total Time (ns)
----------------------------------------
12345       1234567890

GPU Kernel Call Counts:
PID         Calls
----------------------------------------
12345       42
```

## Verification

### 1. Check shared memory exists
```bash
ls -lh /dev/shm/bpftime_maps_shm
```

### 2. Check loxilb-ebpf-agent logs
```bash
# Should show:
# [GPU-DEVICE] ✅ bpftime shared memory detected
# [GPU-DEVICE] ✅ Reader initialized
```

### 3. Run test CUDA app
```bash
# Build test workload
cd ../../test-workloads
make simple_gpu_load

# Run with bpftime (from bpftime directory)
cd ../3rdparty/bpftime
LD_PRELOAD=build/runtime/agent-transformer/libbpftime-agent.so \
  ../../test-workloads/simple_gpu_load
```

## Files

| File | Purpose |
|------|---------|
| `gpu_device_monitor.c` | Main standalone server (based on cuda_probe.c) |
| `Makefile` | Build system for gpu_device_monitor |
| `README.md` | This file |

## Phase 0 Limitations

✅ **What works:**
- GPU device monitor runs as separate process
- Creates shared memory at `/dev/shm/bpftime_maps_shm`
- Prints kernel execution stats
- loxilb-ebpf-agent detects availability

⏳ **TODO (Phase 0.5):**
- Implement full map reading in `bpftime_reader.go`
- Parse `kernel_exec_time` map from shared memory
- Expose metrics in Prometheus format

❌ **Not yet:**
- Dynamic kernel attachment (Phase 1)
- Per-thread analysis (Phase 2)
- Jaeger tracing (Phase 3)

## Troubleshooting

### "Failed to open eBPF skeleton"
- Check if `gpu_device_trace.bpf.c` is compiled: `ls ../programs/gpu_device_trace.bpf.o`
- Rebuild: `cd ../programs && make`

### "Shared memory not found"
- Is `gpu_device_monitor` running?
- Check: `ps aux | grep gpu_device_monitor`
- Check: `ls /dev/shm/bpftime*`

### "Failed to attach eBPF skeleton"
- Is bpftime built with CUDA support?
- Check: `~/.bpftime/bin/bpftime --version`
- Rebuild bpftime with `-DBPFTIME_ENABLE_CUDA_ATTACH=1`

### No stats appearing
- Is CUDA application running with bpftime agent?
- Must use: `LD_PRELOAD=~/.bpftime/lib/libbpftime-agent.so <app>`
- Check bpftime logs in Terminal 1

## Next Steps

After Phase 0 validation:

1. **Phase 0.5**: Implement full map reading
   - Open `/dev/shm/bpftime_maps_shm` using libbpf
   - Read `kernel_exec_time` and `call_count` maps
   - Return metrics in `bpftime_reader.go`

2. **Phase 1**: Dynamic kernel discovery
   - Attach to any CUDA kernel (not just vectorAdd)
   - Wildcard matching (`*attention*`, `*matmul*`)
   - Per-kernel metrics

3. **Phase 2**: Per-thread analysis
   - Warp divergence detection
   - Workload balance metrics

4. **Phase 3**: Distributed tracing
   - Jaeger integration
   - GPU span correlation

## References

- Architecture: `../../dev-docs/BPFTIME_ARCHITECTURE.md`
- eBPF program: `../programs/gpu_device_trace.bpf.c`
- bpftime example: `../../3rdparty/bpftime/example/gpu/cuda-counter/`
- Reader implementation: `../../pkg/gpumon/bpftime_reader.go`
