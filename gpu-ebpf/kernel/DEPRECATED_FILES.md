# Deprecated Files - Old bpftime Integration Approach

**Date:** 2026-01-26  
**Reason:** Architecture changed to separate-process model

## Files Marked for Removal

### 1. `gpu_device_loader.c`
**Old Purpose:** Direct integration of bpftime into libgpudp  
**Why Deprecated:** Wrong approach - assumed direct linking to bpftime  
**Replaced By:** `gpu-ebpf/userspace/gpu_device_monitor.c` (standalone program)

**What it did wrong:**
- Tried to call bpftime APIs directly from libgpudp
- Required ENABLE_GPU_DEVICE=1 compile flag
- Created tight coupling between agent and bpftime version
- Made backward compatibility difficult

### 2. `bpftime_cuda_wrapper.cpp`
**Old Purpose:** C++ wrapper for bpftime nv_attach_impl  
**Why Deprecated:** No direct linking needed in new architecture  
**Replaced By:** gpu_device_monitor uses bpftime via LD_PRELOAD

**What it did wrong:**
- Required C++ compilation and linking
- Added complex dependencies (spdlog, etc.)
- Made build process fragile

### 3. `gpu_device_trace.c` (in kernel/)
**Old Purpose:** GPU kernel eBPF program (bpftime)  
**Location Issue:** Should be in gpu-ebpf/programs/, not kernel/  
**Kept As:** `gpu-ebpf/programs/gpu_device_trace.bpf.c` (correct location)

## New Architecture

```
OLD (WRONG):
  loxilb-ebpf-agent (Go)
    └─ libgpudp.a (C/C++)
        ├─ gpu_libdp.c
        ├─ gpu_device_loader.c ❌
        └─ bpftime_cuda_wrapper.cpp ❌
            └─ links to libbpftime ❌

NEW (CORRECT):
  Process 1: gpu_device_monitor (standalone C)
    └─ Loads gpu_device_trace.bpf.c via LD_PRELOAD
    └─ Creates /dev/shm/bpftime_maps_shm
  
  Process 2: loxilb-ebpf-agent (Go)
    └─ libgpudp.a (C only)
        ├─ gpu_libdp.c ✅
        └─ reads /dev/shm/bpftime_maps_shm ✅
```

## Migration Status

- [x] Removed function declarations from gpu_libdp.h
- [x] Removed integration code from gpuebpf_linux.go
- [x] Simplified Makefile (removed ENABLE_GPU_DEVICE)
- [ ] Delete gpu_device_loader.c (after Phase 0 validation)
- [ ] Delete bpftime_cuda_wrapper.cpp (after Phase 0 validation)
- [ ] Move gpu_device_trace.c → programs/ (cleanup)

## When to Delete

**DO NOT DELETE YET** - Keep until Phase 0 is complete and validated:
1. gpu_device_monitor.c is working
2. loxilb-ebpf-agent reads from /dev/shm successfully
3. Integration tests pass

**Delete after:** Phase 0 validation (estimated: 1-2 weeks)

## References

- New architecture: `dev-docs/BPFTIME_ARCHITECTURE.md`
- Phase 0 implementation: TBD in `gpu-ebpf/userspace/`
- bpftime example: `3rdparty/bpftime/example/gpu/cuda-counter/`
