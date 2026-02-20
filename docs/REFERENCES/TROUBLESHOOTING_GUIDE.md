# Troubleshooting and Debugging Guide

**Version:** 1.0  
**Date:** January 27, 2026  
**Target Audience:** DevOps engineers, SREs, and developers debugging loxilb-ebpf-agent issues

## Table of Contents

1. [Common Issues and Solutions](#common-issues-and-solutions)
2. [Debugging Tools](#debugging-tools)
3. [Performance Issues](#performance-issues)
4. [Integration Problems](#integration-problems)
5. [eBPF-Specific Issues](#ebpf-specific-issues)
6. [Layer 3 (bpftime) Issues](#layer-3-bpftime-issues)
7. [Monitoring Health](#monitoring-health)
8. [Advanced Debugging](#advanced-debugging)

---

## Common Issues and Solutions

### Issue 1: Agent Fails to Start

**Symptoms:**
```
FATA[0000] failed to create GPU monitor: failed to create eBPF monitor: permission denied
```

**Root Causes:**
1. Insufficient permissions to load eBPF programs
2. Missing BPF filesystem mount
3. Kernel version too old

**Solutions:**

#### Solution 1A: Grant CAP_BPF and CAP_SYS_ADMIN capabilities

```bash
# For systemd service
echo '[Service]
AmbientCapabilities=CAP_BPF CAP_SYS_ADMIN CAP_NET_ADMIN
CapabilityBoundingSet=CAP_BPF CAP_SYS_ADMIN CAP_NET_ADMIN' | sudo tee /etc/systemd/system/loxilb-agent.service.d/capabilities.conf

sudo systemctl daemon-reload
sudo systemctl restart loxilb-agent
```

#### Solution 1B: Run with sudo (development only)

```bash
sudo ./loxilb-agent --config=/etc/loxilb-agent/config.yaml
```

#### Solution 1C: Verify BPF filesystem

```bash
# Check if /sys/fs/bpf is mounted
mount | grep bpf

# If not mounted:
sudo mount -t bpf bpf /sys/fs/bpf
```

#### Solution 1D: Check kernel version

```bash
uname -r
# Required: 5.8+ for BPF ringbuffer support

# If kernel too old, upgrade:
sudo apt update && sudo apt install linux-generic-hwe-20.04
```

---

### Issue 2: No GPU Metrics Collected

**Symptoms:**
```
INFO[0010] GPU agent started successfully
# ... but Prometheus metrics show zero values:
gpu_device_memory_used_bytes{device="0"} 0
gpu_kernel_launches_total{device="0"} 0
```

**Root Causes:**
1. NVML library not found or not initialized
2. No GPU processes running
3. eBPF probes not attaching correctly
4. CUDA applications not using monitored APIs

**Solutions:**

#### Solution 2A: Verify NVML installation

```bash
# Check if NVML library is present
ldconfig -p | grep nvidia-ml

# If missing, install NVIDIA drivers:
sudo apt install nvidia-driver-525  # Or latest version

# Verify NVML works:
nvidia-smi
```

#### Solution 2B: Enable debug logging

```bash
./loxilb-agent --log-level=debug --dev-mode

# Look for:
# [DEBUG] NVML initialized successfully
# [DEBUG] Found 4 GPU devices
# [DEBUG] eBPF probes attached: 8 uprobes
```

#### Solution 2C: Check probe attachment

```bash
# List attached BPF programs
sudo bpftool prog list | grep gpu

# List attached kprobes/uprobes
sudo bpftool perf list

# Expected output:
# pid 12345  uprobe  filename /usr/lib/x86_64-linux-gnu/libcudart.so.11.0
#                    offset 0x12345  func cudaMalloc
```

#### Solution 2D: Verify CUDA application is running

```bash
# List GPU processes
nvidia-smi pmon -c 1

# Expected output:
# # gpu        pid  type    sm   mem   enc   dec   command
# # Idx          #   C/G     %     %     %     %   name
#     0      12345     C    87    45     -     -   python
```

If no processes shown, run a test CUDA application:

```bash
cd test-workloads
make
./simple_gpu_load
```

---

### Issue 3: High CPU Usage by Agent

**Symptoms:**
```bash
top
# PID  USER    PR  NI  VIRT    RES   SHR S %CPU %MEM     TIME+ COMMAND
# 1234 root    20   0  512M    150M  8M  R 45.0  1.0   0:30.12 loxilb-agent
```

**Root Causes:**
1. Polling interval too aggressive
2. Too many BPF map iterations
3. Memory leak in Go runtime
4. Ringbuffer processing backlog

**Solutions:**

#### Solution 3A: Increase metrics interval

```yaml
# config.yaml
metrics_interval: 10s  # Default is 5s; try 10s or 15s
```

#### Solution 3B: Reduce BPF map sizes

```yaml
# config.yaml
ebpf:
  map_size_proc_stats: 1024  # Default is 4096
  ringbuf_size_mb: 2         # Default is 4
```

#### Solution 3C: Enable pprof profiling

```bash
# Start agent with pprof
./loxilb-agent --pprof-addr=:6060

# In another terminal, profile CPU usage
go tool pprof http://localhost:6060/debug/pprof/profile?seconds=30

# Top functions:
(pprof) top10
```

#### Solution 3D: Check for memory leaks

```bash
# Monitor memory over time
watch -n 5 'ps aux | grep loxilb-agent | grep -v grep'

# Profile heap
go tool pprof http://localhost:6060/debug/pprof/heap
(pprof) top10
```

---

### Issue 4: Prometheus Metrics Not Updating

**Symptoms:**
```bash
curl http://localhost:9090/metrics | grep gpu_
# ... metrics shown, but values don't change over time
```

**Root Causes:**
1. Monitoring loop stuck or crashed
2. eBPF maps not being read
3. Stale cache not invalidated

**Solutions:**

#### Solution 4A: Check agent logs for errors

```bash
journalctl -u loxilb-agent -f
# Look for:
# [ERROR] failed to read BPF map: ...
# [WARN] GPU monitor loop exited unexpectedly
```

#### Solution 4B: Verify eBPF programs still loaded

```bash
sudo bpftool prog show | grep gpu
# If no output, programs were unloaded (likely due to error)

# Restart agent:
sudo systemctl restart loxilb-agent
```

#### Solution 4C: Force metrics refresh

```bash
# Send SIGUSR1 to trigger immediate collection
kill -SIGUSR1 $(pidof loxilb-agent)

# Check metrics again
curl http://localhost:9090/metrics | grep gpu_device_memory_used_bytes
```

---

### Issue 5: Missing Kernel Execution Events

**Symptoms:**
```
=== GPU Kernel Execution Stats ===
# (empty - no kernels detected)
```

**Root Causes (Layer 3 / bpftime specific):**
1. Application not launched with bpftime preload
2. Hardcoded kernel name doesn't match actual kernel
3. bpftime maps not created or accessible

**Solutions:**

#### Solution 5A: Verify bpftime preload

```bash
# Correct launch:
LD_PRELOAD=/path/to/libbpftime-agent.so ./cuda_app

# Check if bpftime is active:
lsof -p $(pidof cuda_app) | grep bpftime
# Should show: libbpftime-agent.so loaded
```

#### Solution 5B: Discover actual kernel names

```bash
# Use cuobjdump to list kernels
cuobjdump -symbols ./cuda_app | grep " T "

# Example output:
# _Z9vectorAddPKfS0_Pf  # ← This is the mangled name
# _Z10matMulKernelPfS_S_ii
```

Update BPF program with correct name:
```c
// gpu_device_monitor.bpf.c
SEC("kprobe/_Z9vectorAddPKfS0_Pf")  // ← Change this
int kp_gpu__cuda() { ... }
```

#### Solution 5C: Check bpftime shared memory

```bash
# List shared memory segments
ls -lh /dev/shm/

# Expected:
# /dev/shm/bpftime_maps_shm
# /dev/shm/gpu_events_pubsub

# If missing, bpftime monitor not running:
cd 3rdparty/bpftime/example/gpu/loxilb-gpu-monitor
make
LD_PRELOAD=../../../build/runtime/syscall-server/libbpftime-syscall-server.so \
  ./gpu_device_monitor
```

---

## Debugging Tools

### 1. bpftool

**Purpose:** Inspect loaded BPF programs and maps

```bash
# List all BPF programs
sudo bpftool prog show

# Show specific program details
sudo bpftool prog show id <id>

# Dump BPF map contents
sudo bpftool map dump name process_gpu_stats

# Example output:
# key: 12 34 00 00  # PID = 12345
# value:
#   memory_allocated: 1073741824  # 1 GB
#   kernel_launches:  512
#   last_activity:    1706342400000000000
```

### 2. BPF Trace (bpftrace)

**Purpose:** Ad-hoc tracing for debugging

```bash
# Trace all CUDA malloc calls (Layer 1)
sudo bpftrace -e 'uprobe:/usr/lib/x86_64-linux-gnu/libcudart.so.11.0:cudaMalloc {
    printf("cudaMalloc called by PID %d, size=%lu\n", pid, arg1);
}'

# Trace GPU kernel launches
sudo bpftrace -e 'uprobe:/usr/lib/x86_64-linux-gnu/libcudart.so.11.0:cudaLaunchKernel {
    printf("cudaLaunchKernel: pid=%d, gridDim=(%d,%d,%d)\n", 
           pid, *arg1, *arg2, *arg3);
}'
```

### 3. NVIDIA Profiling Tools

```bash
# Nsight Systems: System-wide timeline
nsys profile -o report.nsys-rep ./cuda_app
nsys-ui report.nsys-rep

# Nsight Compute: Kernel-level profiling
ncu --set full -o report.ncu-rep ./cuda_app
ncu-ui report.ncu-rep

# nvidia-smi: Real-time monitoring
nvidia-smi dmon -i 0 -c 10
# Outputs:
# # gpu   pwr  temp    sm   mem   enc   dec  mclk  pclk
# # Idx     W     C     %     %     %     %   MHz   MHz
#     0    45    65    87    45     0     0  1215  1500
```

### 4. Agent Internal Diagnostics

```bash
# Enable verbose debug logging
./loxilb-agent --log-level=debug --dev-mode 2>&1 | tee debug.log

# Key log messages to look for:
# [DEBUG] eBPF program loaded: gpu_trace.bpf.o
# [DEBUG] Attached uprobe: cudaMalloc @ 0x12345
# [DEBUG] Ringbuffer created: size=4MB
# [DEBUG] Poll iteration: read 15 events
# [DEBUG] Process 12345: memory=1GB, kernels=512
```

### 5. Shared Memory Inspector

**Tool:** `scripts/inspect_shared_memory.sh`

```bash
#!/bin/bash
# Inspect shared memory event bus

SHM_PATH="/dev/shm/gpu_events_pubsub"

if [ ! -e "$SHM_PATH" ]; then
    echo "ERROR: Shared memory not found"
    exit 1
fi

# Dump header (first 256 bytes)
echo "=== Shared Memory Header ==="
hexdump -C -n 256 "$SHM_PATH"

# Parse header fields (simplified)
echo ""
echo "=== Parsed Header ==="
dd if="$SHM_PATH" bs=1 count=4 skip=0 2>/dev/null | od -An -tu4 | xargs echo "Magic:"
dd if="$SHM_PATH" bs=1 count=4 skip=4 2>/dev/null | od -An -tu4 | xargs echo "Version:"
dd if="$SHM_PATH" bs=1 count=8 skip=16 2>/dev/null | od -An -tu8 | xargs echo "Producer Pos:"
dd if="$SHM_PATH" bs=1 count=8 skip=24 2>/dev/null | od -An -tu8 | xargs echo "Consumer Pos:"

# Check if producer is active (heartbeat)
HEARTBEAT=$(dd if="$SHM_PATH" bs=1 count=8 skip=80 2>/dev/null | od -An -tu8)
NOW=$(date +%s)
HEARTBEAT_AGE=$((NOW - HEARTBEAT / 1000000000))

echo "Heartbeat Age: ${HEARTBEAT_AGE}s"
if [ $HEARTBEAT_AGE -gt 60 ]; then
    echo "WARNING: Producer may be dead (heartbeat > 60s old)"
fi
```

---

## Performance Issues

### Issue: Agent Using > 10% CPU

**Diagnosis Steps:**

1. **Profile Go runtime:**
   ```bash
   go tool pprof http://localhost:6060/debug/pprof/profile?seconds=30
   (pprof) web  # Generates flamegraph
   ```

2. **Check BPF map iteration frequency:**
   ```bash
   sudo bpftrace -e 'kprobe:bpf_map_get_next_key /comm == "loxilb-agent"/ {
       @iterations = count();
   }' -c 10
   ```

3. **Monitor ringbuffer processing:**
   ```bash
   # Add instrumentation to monitor.go
   logrus.WithFields(logrus.Fields{
       "events_read": eventsRead,
       "duration_ms": time.Since(start).Milliseconds(),
   }).Debug("Ringbuffer poll completed")
   ```

**Optimizations:**

```go
// pkg/gpumon/monitor.go

// Optimization 1: Batch process events
func (g *GPUMonitor) processEventsBatch(events []*GPUEvent) {
    // Group events by PID to reduce map lookups
    byPID := make(map[uint32][]*GPUEvent)
    for _, evt := range events {
        byPID[evt.PID] = append(byPID[evt.PID], evt)
    }
    
    for pid, pidEvents := range byPID {
        procMetrics := g.getOrCreateProcessMetrics(pid)
        for _, evt := range pidEvents {
            procMetrics.ApplyEvent(evt)
        }
    }
}

// Optimization 2: Cache BPF map file descriptors
var (
    mapFDCache     = make(map[string]int)
    mapFDCacheLock sync.RWMutex
)

func getCachedMapFD(mapName string) int {
    mapFDCacheLock.RLock()
    defer mapFDCacheLock.RUnlock()
    return mapFDCache[mapName]
}
```

---

## Integration Problems

### Issue: loxilb Not Receiving Health Updates

**Symptoms:**
```bash
# loxilb logs show:
WARN[0120] No health updates from loxilb-agent for endpoint 10.0.1.5
```

**Solutions:**

#### Solution 1: Verify gRPC connectivity

```bash
# Test gRPC endpoint
grpcurl -plaintext localhost:50051 list
# Expected: gpumon.GPUMonitorService

# Call GetGPUStats RPC
grpcurl -plaintext -d '{"device_ids": [0]}' \
  localhost:50051 gpumon.GPUMonitorService/GetGPUStats
```

#### Solution 2: Check firewall rules

```bash
# Kubernetes: Verify service is exposed
kubectl get svc -n loxilb-system

# Allow gRPC port in firewall
sudo ufw allow 50051/tcp
```

---

## eBPF-Specific Issues

### Issue: Verifier Errors

**Symptoms:**
```
libbpf: load bpf program failed: Permission denied
libbpf: -- BEGIN DUMP LOG --
invalid indirect read from stack off -8+0 size 8
...
```

**Solutions:**

1. **Enable more verbose logging:**
   ```bash
   echo 1 | sudo tee /proc/sys/kernel/printk
   sudo dmesg -w  # Watch kernel logs
   ```

2. **Simplify BPF program:**
   - Remove variable-length loops
   - Use bounded iterations: `#pragma unroll`
   - Limit stack usage to < 512 bytes

3. **Use BPF CO-RE (Compile Once, Run Everywhere):**
   ```c
   // Instead of:
   struct task_struct *task = (struct task_struct *)bpf_get_current_task();
   
   // Use:
   struct task_struct *task = (struct task_struct *)bpf_get_current_task_btf();
   ```

---

## Layer 3 (bpftime) Issues

### Issue: bpftime Agent Not Attaching

**Symptoms:**
```bash
LD_PRELOAD=/path/to/libbpftime-agent.so ./cuda_app
# Application runs, but no events in /dev/shm/bpftime_maps_shm
```

**Solutions:**

#### Solution 1: Verify bpftime build

```bash
cd 3rdparty/bpftime
git submodule update --init --recursive
cmake -Bbuild -DBPFTIME_ENABLE_GPU_SUPPORT=ON
cmake --build build -j$(nproc)

# Test:
ldd build/runtime/agent-transformer/libbpftime-agent.so
# Should show CUDA libraries linked
```

#### Solution 2: Check GPU kernel symbols

```bash
# Ensure CUDA kernel has debug symbols
nvcc -G -g -o vec_add vec_add.cu

# Or compile with line info:
nvcc --generate-line-info -o vec_add vec_add.cu
```

---

## Monitoring Health

### Agent Health Metrics

```prometheus
# CPU usage
rate(process_cpu_seconds_total{job="loxilb-agent"}[1m])

# Memory usage
process_resident_memory_bytes{job="loxilb-agent"}

# Event processing rate
rate(gpu_events_processed_total[1m])

# Event processing latency
histogram_quantile(0.95, rate(gpu_event_processing_duration_seconds_bucket[5m]))

# eBPF program errors
rate(gpu_ebpf_errors_total[1m])
```

### Alerts

```yaml
# alerting_rules.yml
groups:
- name: gpu_agent
  rules:
  - alert: GPUAgentHighCPU
    expr: rate(process_cpu_seconds_total{job="loxilb-agent"}[5m]) > 0.1
    for: 5m
    annotations:
      summary: "GPU agent using > 10% CPU"
  
  - alert: GPUAgentMemoryLeak
    expr: rate(process_resident_memory_bytes{job="loxilb-agent"}[1h]) > 1e6
    for: 30m
    annotations:
      summary: "GPU agent memory growing by > 1MB/hour"
  
  - alert: NoGPUMetrics
    expr: rate(gpu_kernel_launches_total[5m]) == 0
    for: 10m
    annotations:
      summary: "No GPU activity detected for 10 minutes"
```

---

## Advanced Debugging

### Kernel Tracing with ftrace

```bash
# Enable function tracing for eBPF subsystem
echo 'bpf_*' | sudo tee /sys/kernel/debug/tracing/set_ftrace_filter
echo function | sudo tee /sys/kernel/debug/tracing/current_tracer

# Run agent
./loxilb-agent &

# View trace
sudo cat /sys/kernel/debug/tracing/trace_pipe
```

### Memory Corruption Detection

```bash
# Build with race detector
go build -race -o loxilb-agent-race main.go

# Run with GOMAXPROCS=1 to increase race detection sensitivity
GOMAXPROCS=1 ./loxilb-agent-race
```

### Network Packet Capture (gRPC)

```bash
# Capture gRPC traffic
sudo tcpdump -i lo -w grpc_capture.pcap 'port 50051'

# Analyze with Wireshark
wireshark grpc_capture.pcap
# Filter: grpc
```

---

## Summary

This guide covers the most common issues encountered when deploying and debugging loxilb-ebpf-agent:

1. **Permission issues:** Grant CAP_BPF, mount BPF filesystem
2. **No metrics:** Verify NVML, check probe attachment, run test workload
3. **High CPU:** Increase polling interval, reduce map sizes, profile with pprof
4. **Stale metrics:** Check logs, verify eBPF programs loaded, force refresh
5. **Layer 3 issues:** Verify bpftime preload, check kernel names, inspect shared memory

**Best Practices:**
- Always start with `--log-level=debug --dev-mode` when troubleshooting
- Use `bpftool` and `bpftrace` for eBPF inspection
- Monitor agent health with Prometheus alerts
- Consult [GPU_MONITOR_DEEP_DIVE.md](./GPU_MONITOR_DEEP_DIVE.md) for architecture details

**Getting Help:**
- GitHub Issues: https://github.com/loxilb-io/loxilb-agent/issues
- Slack: #loxilb-ebpf-agent
- Documentation: [docs/](./README.md)

---

**Next Steps:**
- Review [DEVELOPER_EXTENSION_GUIDE.md](./DEVELOPER_EXTENSION_GUIDE.md) for contributing fixes
- See [ARCHITECTURE_OVERVIEW.md](./ARCHITECTURE_OVERVIEW.md) for system design
- Consult [CUDA_PROBING_EXTENSION_GUIDE.md](./CUDA_PROBING_EXTENSION_GUIDE.md) for advanced features
