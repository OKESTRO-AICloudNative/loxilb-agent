# GPU Agent - Data Source Verification

Before starting implementation, verify that all data sources work on your hardware.

## Quick Start

```bash
# Run automated verification script (requires root)
sudo ./scripts/verify_gpu_data_sources.sh
```

This script will automatically check:
- ✅ Kernel eBPF (uprobe capability, CUDA symbols)
- ✅ NVML (device metrics access)
- ⚠️ bpftime (optional - for Phase 6)

## Expected Output

```
==========================================
  GPU Agent Data Source Verification
==========================================

==========================================
  Prerequisites Check
==========================================

[✓] Running as root
[✓] Kernel 5.15.0-91-generic (>= 5.4 required)
[✓] NVIDIA driver 525.147.05 installed
[✓] CUDA 12.0 installed
[✓] BPF filesystem mounted at /sys/fs/bpf
[✓] BTF supported (CO-RE available)
[✓] All development tools installed

[✓] All prerequisites met!

==========================================
  Test 1: Kernel eBPF (CUDA uprobes)
==========================================

[✓] Found CUDA runtime: /usr/local/cuda/lib64/libcudart.so
[✓] cudaMalloc symbol found
[✓] Uprobe support available
[✓] Found 142 NVIDIA kernel symbols

[✓] Kernel eBPF data source: READY ✓

==========================================
  Test 2: bpftime (GPU-internal metrics) [OPTIONAL]
==========================================

[!] bpftime not installed
    This is optional for Phase 1-5
    Install for Phase 6: see 3rdparty/bpftime/README.md

[✓] bpftime data source: AVAILABLE (optional) ✓

==========================================
  Test 3: NVML (Device metrics)
==========================================

[✓] Found NVML library: /usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1
[✓] Found NVML header: /usr/include/nvml.h
[✓] NVML working - detected 1 GPU(s)
    GPU 0: NVIDIA A100-SXM4-40GB
      Memory: 40960 MiB
      Temp: 32 C
      Power: 45.50 W

[✓] NVML data source: READY ✓

==========================================
  Verification Summary
==========================================

Data Source Status:

[✓] Kernel eBPF: READY for implementation
[✓] NVML: READY for implementation
[!] bpftime: Not available (optional)

✅ Ready to start GPU agent implementation!

Next steps:
  1. Review documentation: claudedocs/TASK_17_GPU_AGENT/
  2. See detailed test guide: 15_DATA_SOURCE_VERIFICATION_GUIDE.md
  3. Start Phase 1 implementation: 05_PHASED_IMPLEMENTATION.md
```

## Manual Verification

If you prefer to test each component manually, see the detailed guide:

📖 **[15_DATA_SOURCE_VERIFICATION_GUIDE.md](../claudedocs/TASK_17_GPU_AGENT/15_DATA_SOURCE_VERIFICATION_GUIDE.md)**

This guide includes:
- Step-by-step manual tests for each data source
- Sample test programs (eBPF, CUDA, NVML)
- Troubleshooting for common issues
- Expected outputs for each test
- Integration test procedures

## Requirements

### Minimum (Phase 1-5)
- ✅ Kernel >= 5.4 (recommended 5.10+)
- ✅ NVIDIA driver >= 450 (recommended 525+)
- ✅ CUDA toolkit (for development)
- ✅ eBPF tools (clang, bpftool, libbpf)

### Optional (Phase 6)
- ⚠️ bpftime with GPU support
- ⚠️ CUDA 11.0+ for bpftime

## Troubleshooting

### "BPF filesystem not mounted"
```bash
sudo mount -t bpf bpffs /sys/fs/bpf
```

### "NVML library not found"
```bash
# Install NVIDIA driver
sudo ubuntu-drivers autoinstall
# or
sudo apt-get install nvidia-driver-525
```

### "clang not found"
```bash
sudo apt-get install clang-14 llvm-14 libbpf-dev bpftool
```

### "Permission denied" for eBPF
```bash
# Must run as root
sudo ./scripts/verify_gpu_data_sources.sh
```

## What Gets Verified

### 1. Kernel eBPF
- [x] CUDA library symbols exist
- [x] Can attach uprobes to libcudart.so
- [x] BPF filesystem mounted
- [x] BTF support (for CO-RE)
- [x] Kernel symbols for NVIDIA driver

### 2. NVML
- [x] libnvidia-ml.so available
- [x] Can query GPU count
- [x] Can read device properties
- [x] Can read temperature, power, utilization
- [x] nvml.h header available (for compilation)

### 3. bpftime (Optional)
- [x] bpftime binary installed
- [x] bpftime runtime directory exists
- [x] Can run GPU examples
- [x] Maps accessible at /sys/fs/bpf/bpftime/

## Next Steps

Once verification passes:

1. ✅ **Proceed to Phase 1**: Start implementing basic GPU monitoring with Kernel eBPF + NVML
2. 📝 **Document your environment**: Note kernel version, driver version, any quirks
3. 🧪 **Save test results**: Keep verification output for reference
4. 🚀 **Begin implementation**: Follow [05_PHASED_IMPLEMENTATION.md](../claudedocs/TASK_17_GPU_AGENT/05_PHASED_IMPLEMENTATION.md)

## Support

For issues or questions:
- See [15_DATA_SOURCE_VERIFICATION_GUIDE.md](../claudedocs/TASK_17_GPU_AGENT/15_DATA_SOURCE_VERIFICATION_GUIDE.md) troubleshooting section
- Check kernel compatibility in [05_PHASED_IMPLEMENTATION.md](../claudedocs/TASK_17_GPU_AGENT/05_PHASED_IMPLEMENTATION.md#prerequisites--system-requirements)
- Review NVIDIA driver compatibility matrix
