# loxilb-ebpf-agent: Troubleshooting Guide

**Version:** 1.0  
**Date:** January 28, 2026

## Quick Diagnostics

### Health Check Script

```bash
#!/bin/bash
# Run this first when experiencing issues

echo "=== Agent Status ==="
systemctl status loxilb-ebpf-agent 2>/dev/null || echo "Not running as systemd service"
ps aux | grep loxilb-ebpf-agent | grep -v grep

echo -e "\n=== eBPF Programs Loaded ==="
sudo bpftool prog show | grep -c cuda
echo "Expected: 26+ programs"

echo -e "\n=== Uprobes Attached ==="
sudo cat /sys/kernel/debug/tracing/uprobe_events 2>/dev/null | grep -c cuda
echo "Expected: 26 entries"

echo -e "\n=== CUDA Library ==="
ls -la /usr/local/cuda/lib64/libcudart.so* | head -3

echo -e "\n=== Metrics Endpoint ==="
curl -s http://localhost:9090/metrics | grep -c gpu_agent
echo "Expected: 10+ metric families"

echo -e "\n=== Sample CUDA Metrics ==="
curl -s http://localhost:9090/metrics | grep cuda_alloc_count | head -3
```

---

## Issue Categories

- [No Metrics Appearing](#no-metrics-appearing)
- [Metrics Show Zero](#metrics-show-zero)
- [Agent Won't Start](#agent-wont-start)
- [High CPU/Memory Usage](#high-cpumemory-usage)
- [Incomplete Process Tracking](#incomplete-process-tracking)
- [Kubernetes-Specific Issues](#kubernetes-specific-issues)

---

## No Metrics Appearing

### Symptom

```bash
curl -s http://localhost:9090/metrics | grep cuda
# No output or empty result
```

### Root Causes & Solutions

#### 1. Agent Not Running

**Check:**
```bash
ps aux | grep loxilb-ebpf-agent
```

**Fix:**
```bash
sudo ./loxilb-ebpf-agent --log-level=debug
# Check logs for startup errors
```

#### 2. CUDA Library Not Found

**Check:**
```bash
ls -la /usr/local/cuda/lib64/libcudart.so
# Error: No such file or directory
```

**Fix:**
```bash
# Find CUDA installation
find /usr -name "libcudart.so*" 2>/dev/null

# If found elsewhere, create symlink
sudo ln -s /opt/cuda/lib64/libcudart.so /usr/local/cuda/lib64/libcudart.so

# Or set environment variable
export CUDA_HOME=/opt/cuda
```

**Check agent logs:**
```bash
journalctl -u loxilb-ebpf-agent | grep "CUDA runtime"
# Should see: "[CUDA-UPROBE] Found CUDA runtime at..."
```

#### 3. eBPF Programs Failed to Load

**Check:**
```bash
sudo bpftool prog show | grep cuda
# Empty = programs not loaded
```

**Possible causes:**
- Missing BPF file: `gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o`
- Kernel version too old (<5.8)
- BTF not available

**Fix:**
```bash
# Rebuild eBPF programs
cd gpu-ebpf/programs
make clean && make

# Check kernel version
uname -r
# Must be 5.8+

# Check BTF support
ls -la /sys/kernel/btf/vmlinux
# If missing, kernel not compiled with CONFIG_DEBUG_INFO_BTF=y
```

#### 4. Uprobes Not Attached

**Check:**
```bash
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep cuda
# Empty = uprobes not attached
```

**Check agent logs:**
```bash
journalctl -u loxilb-ebpf-agent | grep "Attached.*uprobe"
# Should see 26 "✅ Attached entry uprobe" messages
```

**Common failures:**
```
[CUDA-UPROBE] Entry program not found in eBPF object program=uprobe/cudaMalloc
```

**Fix:**
- Ensure eBPF programs loaded correctly (see #3)
- Check for name matching issues (see "Synchronization Metrics Zero" section)
- Verify symlink resolution:
  ```bash
  readlink -f /usr/local/cuda/lib64/libcudart.so
  # Should resolve to versioned library: libcudart.so.12.6.77
  ```

#### 5. No GPU Workload Running

**Check:**
```bash
nvidia-smi
# Check "Processes:" section - should list PIDs using GPU
```

**Fix:**
Run a test CUDA application:
```bash
cd test-workloads
make
./vec_add
# Should allocate GPU memory and run kernel
```

**Then check metrics:**
```bash
curl -s http://localhost:9090/metrics | grep cuda_alloc_count
# Should show non-zero for vec_add PID
```

---

## Metrics Show Zero

### Symptom

```bash
curl -s http://localhost:9090/metrics | grep cuda_alloc_count
gpu_agent_cuda_alloc_count{pid="12345",...} 0
```

Metrics exist but values are zero.

### Root Causes & Solutions

#### 1. Timing Issue (Most Common)

**Cause:** Application allocated memory **before** agent started

**Verification:**
```bash
# Check when application started
ps -p <PID> -o lstart=

# Check when agent started
journalctl -u loxilb-ebpf-agent | head -5

# If app start time < agent start time → timing issue
```

**Fix:**
```bash
# Restart application AFTER agent is running
killall vec_add
sleep 2
./vec_add &

# Wait 5 seconds for metrics update
sleep 5
curl -s http://localhost:9090/metrics | grep cuda_alloc_count
# Should show non-zero now
```

**Production Fix:**
Use Kubernetes init containers to ensure agent starts first:
```yaml
spec:
  initContainers:
  - name: wait-for-agent
    image: busybox
    command: ['sh', '-c', 'until nc -z localhost 9090; do sleep 1; done']
  containers:
  - name: vllm
    # ... CUDA workload
```

#### 2. Application Not Calling CUDA APIs

**Verification:**
```bash
# Attach strace to check syscalls
sudo strace -p <PID> -e trace=open,openat 2>&1 | grep libcudart
# Should see: openat(..., "libcudart.so.12", ...) = N
```

**If no libcudart calls:**
- Application may be using different CUDA library (libcuda.so directly)
- Application may not be GPU-accelerated
- Check application documentation

#### 3. Synchronization Metrics Zero (Specific Issue)

**Symptom:**
```bash
gpu_agent_cuda_sync_count{...} 0
# But allocation/transfer metrics work fine
```

**Cause:** bpf2go name abbreviation not handled (fixed in v1.0+)

**Verification:**
```bash
journalctl -u loxilb-ebpf-agent | grep "abbreviated"
# Should see: "[CUDA-UPROBE] Found sync program with abbreviated name"

# If not found, check version
./loxilb-ebpf-agent --version
# Upgrade to v1.0+ if needed
```

**Check uprobe attachment:**
```bash
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i sync
# Should show entries like:
# p:uprobes/cuda_device_sync .../libcudart.so...:0xABCD
```

**Fix if missing:**
Update to latest version with abbreviated name handling:
```bash
git pull origin main
make clean && make
sudo systemctl restart loxilb-ebpf-agent
```

---

## Agent Won't Start

### Symptom

```bash
sudo ./loxilb-ebpf-agent
# Exits immediately or hangs
```

### Root Causes & Solutions

#### 1. Permission Denied (eBPF)

**Error in logs:**
```
failed to load eBPF collection: permission denied
```

**Cause:** Not running with sufficient privileges

**Fix:**
```bash
# Check capabilities
getcap ./loxilb-ebpf-agent

# Run with sudo
sudo ./loxilb-ebpf-agent

# Or add capabilities (persistent)
sudo setcap cap_sys_admin,cap_sys_resource+ep ./loxilb-ebpf-agent
./loxilb-ebpf-agent  # Now works without sudo
```

**For systemd:**
```ini
[Service]
User=root
# OR
User=loxilb
AmbientCapabilities=CAP_SYS_ADMIN CAP_SYS_RESOURCE
```

#### 2. Port Already in Use

**Error:**
```
listen tcp :9090: bind: address already in use
```

**Check:**
```bash
sudo lsof -i :9090
# Shows process using port
```

**Fix:**
```bash
# Option 1: Kill conflicting process
sudo kill <PID>

# Option 2: Change agent port
./loxilb-ebpf-agent --metrics-port=9091
```

#### 3. Missing Dependencies

**Error:**
```
error while loading shared libraries: libnvidia-ml.so.1
```

**Fix:**
```bash
# Install NVIDIA driver/libraries
sudo apt-get install -y nvidia-utils

# Or set LD_LIBRARY_PATH
export LD_LIBRARY_PATH=/usr/local/nvidia/lib64:$LD_LIBRARY_PATH
```

#### 4. BPF Filesystem Not Mounted

**Error:**
```
failed to pin map: no such file or directory
```

**Check:**
```bash
mount | grep bpf
# Should show: bpffs on /sys/fs/bpf type bpf
```

**Fix:**
```bash
sudo mount -t bpf bpffs /sys/fs/bpf
# Make persistent:
echo "bpffs /sys/fs/bpf bpf defaults 0 0" | sudo tee -a /etc/fstab
```

---

## High CPU/Memory Usage

### Symptom

```bash
top
# loxilb-ebpf-agent using >50% CPU or >1GB memory
```

### Root Causes & Solutions

#### 1. Too Many Processes Being Tracked

**Check:**
```bash
curl -s http://localhost:9090/metrics | grep cuda_alloc_count | wc -l
# >100 = tracking many processes
```

**Fix:**
Implement process filtering in configuration:
```yaml
monitoring:
  process_filter:
    include_namespaces: ["ai-workloads", "ml-inference"]
    exclude_processes: ["bash", "sh", "python"]
  max_tracked_processes: 50
```

#### 2. Ring Buffer Overrun

**Check logs:**
```bash
journalctl -u loxilb-ebpf-agent | grep "ring buffer"
# Look for: "ring buffer full" or "events dropped"
```

**Fix:**
Increase ring buffer size:
```go
// In cuda_runtime_trace.bpf.c
#define GPU_TRACE_RINGBUF_SIZE (16 * 1024 * 1024)  // 16MB instead of 4MB
```

Rebuild and redeploy:
```bash
cd gpu-ebpf/programs
make clean && make
sudo systemctl restart loxilb-ebpf-agent
```

#### 3. Event Processing Bottleneck

**Check:**
```bash
# Compare event generation vs. processing rate
curl -s http://localhost:9090/metrics | grep events_processed
curl -s http://localhost:9090/metrics | grep events_generated

# If generated >> processed → backlog
```

**Fix:**
Reduce polling interval (trade latency for throughput):
```go
// In cuda_uprobe.go
func (m *CUDAUprobeMonitor) ringBufferPollLoop() {
    // Change from 10ms to 5ms
    ticker := time.NewTicker(5 * time.Millisecond)
}
```

#### 4. Memory Leak (Old Processes Not Cleaned)

**Check:**
```bash
# List all tracked PIDs
curl -s http://localhost:9090/metrics | grep cuda_alloc_count | \
  awk -F'pid="' '{print $2}' | awk -F'"' '{print $1}' | sort -u

# Check if PIDs still exist
for pid in $(above_output); do
  ps -p $pid >/dev/null || echo "Dead PID: $pid"
done
```

**Fix:**
Implement process cleanup in monitor:
```go
func (m *Monitor) cleanupDeadProcesses() {
    for pid := range m.processStats {
        if !processExists(pid) {
            delete(m.processStats, pid)
            logrus.Infof("Cleaned up dead process %d", pid)
        }
    }
}

// Call every 60 seconds
```

---

## Incomplete Process Tracking

### Symptom

Some GPU processes not appearing in metrics.

### Root Causes & Solutions

#### 1. Non-Standard CUDA Library Path

**Check:**
```bash
# For each GPU process:
sudo cat /proc/<PID>/maps | grep libcudart
# Shows: /custom/path/cuda/lib64/libcudart.so.12.6.77

# Agent may be monitoring different path:
/usr/local/cuda/lib64/libcudart.so.12.6.77
```

**Fix:**
Multi-path uprobe attachment:
```go
// In cuda_uprobe.go
func findAllCUDALibraries() []string {
    paths := []string{}
    
    // Scan all GPU processes
    for _, pid := range getGPUProcesses() {
        maps := readProcessMaps(pid)
        for _, entry := range maps {
            if strings.Contains(entry, "libcudart") {
                paths = append(paths, entry)
            }
        }
    }
    
    return unique(paths)
}

// Attach to all found libraries
for _, path := range findAllCUDALibraries() {
    attachUprobes(path)
}
```

#### 2. Static CUDA Linking

**Check:**
```bash
ldd /path/to/application | grep libcudart
# Shows: not a dynamic executable (if statically linked)
```

**Issue:** Uprobes don't work with statically linked libraries.

**Workaround:**
- Attach to kernel driver (nvidia.ko) - requires kernel symbols
- Use CUPTI callbacks (application-side instrumentation)
- Not solvable with current eBPF uprobe approach

#### 3. Container with Different Mount Namespace

**Symptom:** Application in container not tracked

**Check:**
```bash
# Check if running in container
docker ps | grep <APP_NAME>

# Check mount namespace
sudo ls -la /proc/<PID>/ns/mnt
# lrwxrwxrwx ... mnt:[4026532451]
```

**Fix:**
Agent must run in host namespace (not in container):
```yaml
# DaemonSet spec
spec:
  hostPID: true
  hostNetwork: true
  containers:
  - name: agent
    securityContext:
      privileged: true
```

---

## Kubernetes-Specific Issues

### Pod Metrics Missing `pod_name` Label

**Symptom:**
```bash
gpu_agent_cuda_alloc_count{pod_name="unknown",...}
```

**Cause:** Agent can't resolve PID to pod

**Check:**
```bash
# Inside agent pod
cat /proc/<PID>/cgroup
# Should show: 0::/kubepods/.../<pod_id>/...
```

**Fix:**
Mount cgroup filesystem:
```yaml
volumeMounts:
- name: cgroup
  mountPath: /sys/fs/cgroup
  readOnly: true
volumes:
- name: cgroup
  hostPath:
    path: /sys/fs/cgroup
```

### Agent Pod CrashLoopBackOff

**Check logs:**
```bash
kubectl logs -l app=loxilb-ebpf-agent --previous
# Shows error from previous crash
```

**Common causes:**

1. **Missing GPU node label:**
   ```bash
   kubectl describe node <NODE> | grep nvidia
   # If empty, add label:
   kubectl label node <NODE> accelerator=nvidia-gpu
   ```

2. **Missing volumes:**
   ```bash
   kubectl describe pod <AGENT_POD> | grep -A5 "Mounts:"
   # Check: /sys/fs/bpf, /sys/kernel/debug mounted
   ```

3. **Insufficient permissions:**
   ```yaml
   # Add to manifest:
   securityContext:
     privileged: true
     capabilities:
       add: ["SYS_ADMIN", "SYS_RESOURCE", "SYS_PTRACE"]
   ```

---

## Advanced Debugging

### Enable Verbose eBPF Logging

```bash
# Kernel eBPF verifier logs
sudo sysctl -w kernel.printk="7 7 1 7"
sudo dmesg -wH | grep bpf

# Run agent
sudo ./loxilb-ebpf-agent --log-level=trace 2>&1 | tee debug.log
```

### Inspect Ring Buffer Directly

```bash
# Find ring buffer map
sudo bpftool map show | grep events
# 123: ringbuf  name events  flags 0x0

# Dump events (raw binary)
sudo bpftool map event 123
# ^C to stop

# Parse with custom tool
sudo bpftool map event 123 | xxd | less
```

### Manual Uprobe Testing

```bash
# Attach uprobe manually (bypass agent)
sudo bpftrace -e '
  uprobe:/usr/local/cuda/lib64/libcudart.so.12.6.77:cudaMalloc {
    printf("cudaMalloc called by PID %d\n", pid);
  }
'

# Run CUDA app in another terminal
./vec_add

# Should see: cudaMalloc called by PID 12345
```

### Trace Event Flow

```bash
# Enable all CUDA uprobe tracepoints
echo 1 | sudo tee /sys/kernel/debug/tracing/events/uprobes/enable

# Monitor events
sudo cat /sys/kernel/debug/tracing/trace_pipe | grep cuda

# Disable after testing
echo 0 | sudo tee /sys/kernel/debug/tracing/events/uprobes/enable
```

---

## Getting Help

### Information to Collect

When reporting issues, include:

1. **Environment:**
   ```bash
   uname -a
   cat /etc/os-release
   nvidia-smi --query-gpu=driver_version --format=csv,noheader
   ```

2. **Agent version:**
   ```bash
   ./loxilb-ebpf-agent --version
   git rev-parse HEAD  # For dev builds
   ```

3. **eBPF state:**
   ```bash
   sudo bpftool prog show | grep cuda > ebpf_progs.txt
   sudo cat /sys/kernel/debug/tracing/uprobe_events | grep cuda > uprobes.txt
   ```

4. **Logs:**
   ```bash
   journalctl -u loxilb-ebpf-agent --since "1 hour ago" > agent.log
   dmesg | grep -i bpf > kernel.log
   ```

5. **Metrics snapshot:**
   ```bash
   curl -s http://localhost:9090/metrics > metrics.txt
   ```

### Community Support

- GitHub Issues: https://github.com/netlox-dev/loxilb-agent/issues
- Slack: #loxilb-gpu-monitoring
- Email: support@loxilb.io

---

## Diagnostic Checklist

```
☐ Agent process running (ps aux | grep loxilb)
☐ Prometheus endpoint accessible (curl localhost:9090/metrics)
☐ eBPF programs loaded (bpftool prog show)
☐ Uprobes attached (cat /sys/kernel/debug/tracing/uprobe_events)
☐ CUDA library found (ls /usr/local/cuda/lib64/libcudart.so)
☐ GPU workload running (nvidia-smi)
☐ Metrics non-zero (curl | grep cuda_alloc_count)
☐ No errors in logs (journalctl -u loxilb-ebpf-agent)
☐ Ring buffer not full (check agent metrics)
☐ CPU/memory usage normal (<5% CPU, <256MB RAM)
```

---

**Last Updated:** 2026-01-28  
**Maintainer:** loxilb-ebpf-agent team
