# Project Structure and Implementation Guide

## Repository Structure: loxilb-gpu-mon

```
loxilb-gpu-mon/
│
├── README.md
├── LICENSE
├── Makefile                    # Top-level build (calls gpu-ebpf/Makefile)
├── Dockerfile
├── .dockerignore
├── go.mod
├── go.sum
├── main.go                     # Entry point
│
├── gpu-ebpf/                   # eBPF data plane (C)
│   ├── Makefile
│   ├── README.md
│   │
│   ├── common/
│   │   ├── common.mk           # Reused from loxilb (eBPF build rules)
│   │   ├── gpu_common.h        # Shared kernel-userspace structures
│   │   ├── gpu_events.h        # Event definitions
│   │   └── parsing_helpers.h   # BPF helpers (minimal, reused from loxilb)
│   │
│   ├── kernel/
│   │   ├── gpu_kern_cdefs.h    # eBPF map definitions
│   │   ├── gpu_mon.c           # Main eBPF program (kprobes)
│   │   ├── gpu_mon.h           # eBPF program headers
│   │   ├── gpu_libdp.c         # C library for Go-eBPF bridge
│   │   ├── gpu_libdp.h         # C library header
│   │   └── Makefile
│   │
│   ├── libbpf/                 # Git submodule (from libbpf/libbpf)
│   │   └── ...
│   │
│   └── utils/
│       └── mkbpffs.sh          # BPF filesystem setup script
│
├── pkg/
│   ├── gpumon/                 # GPU monitoring core logic (Go)
│   │   ├── gpuebpf_linux.go    # eBPF map interaction (CGO) - kernel eBPF
│   │   ├── gpuebpf_windows.go  # Stub for Windows (unsupported)
│   │   ├── bpftime_reader.go   # bpftime map reader (NEW)
│   │   ├── collector.go        # Metric collection orchestration (3 sources)
│   │   ├── nvml.go             # NVIDIA NVML integration
│   │   ├── rocm.go             # AMD ROCm support (future)
│   │   ├── exporter.go         # Prometheus exporter
│   │   ├── otlp.go             # OpenTelemetry OTLP exporter
│   │   ├── types.go            # Go type definitions
│   │   ├── pod_correlator.go   # Pod-GPU mapping logic (NEW)
│   │   └── endpoint_tracker.go # Endpoint health tracking (NEW)
│   │
│   ├── k8s/                    # Kubernetes integration (NEW)
│   │   ├── pod_resources.go    # Kubelet Pod Resources API client
│   │   ├── client.go           # K8s API client
│   │   └── watcher.go          # Pod/endpoint event watcher
│   │
│   └── api/                    # REST API handlers (minimal from loxilb)
│       ├── handler.go
│       ├── types.go
│       └── endpoint.go         # Endpoint health API (NEW)
│
├── api/                        # API specifications
│   ├── swagger.yml             # NEW: GPU metrics API
│   └── build_api.sh            # Generate Go API code
│
├── options/
│   └── options.go              # CLI flags
│
├── manifests/                  # Kubernetes deployment
│   ├── daemonset.yaml
│   ├── configmap.yaml
│   ├── service.yaml
│   └── servicemonitor.yaml     # Prometheus ServiceMonitor
│
├── charts/                     # Helm chart
│   └── loxilb-gpu-mon/
│       ├── Chart.yaml
│       ├── values.yaml
│       └── templates/
│
├── docs/
│   ├── ARCHITECTURE.md
│   ├── API.md
│   ├── DEPLOYMENT.md
│   └── DEVELOPMENT.md
│
└── scripts/
    ├── build.sh
    └── test.sh
```

## File-by-File Implementation Plan

### Phase 1: eBPF Foundation

#### 1.1 gpu-ebpf/common/gpu_common.h
```c
// Shared structures between kernel (eBPF) and userspace (Go)
#ifndef __GPU_COMMON_H__
#define __GPU_COMMON_H__

#define GPU_MAX_PROCESSES   10000
#define GPU_MAX_DEVICES     16
#define GPU_COMM_LEN        16

// Kernel-userspace shared structures
struct gpu_proc_key {
    __u32 pid;
    __u32 tid;
    __u32 gpu_id;
    __u32 _pad;
};

struct gpu_proc_stats {
    __u64 gpu_mem_allocated;
    __u64 gpu_mem_freed;
    __u64 gpu_mem_peak;
    __u64 cuda_kernel_count;
    __u64 cuda_kernel_duration;
    __u64 sm_active_cycles;
    __u32 gpu_utilization_pct;
    __u32 mem_utilization_pct;
    __u64 first_seen_ts;
    __u64 last_update_ts;
    __u32 sample_count;
    __u32 _pad;
    char comm[GPU_COMM_LEN];
};

// ... rest of shared structures

#endif
```

#### 1.2 gpu-ebpf/kernel/gpu_kern_cdefs.h
```c
// eBPF map definitions
#ifndef __GPU_KERN_CDEFS_H__
#define __GPU_KERN_CDEFS_H__

#include <linux/bpf.h>
#include <bpf/bpf_helpers.h>
#include "../common/gpu_common.h"

// Per-process GPU statistics (per-CPU for lock-free)
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
    __type(key, struct gpu_proc_key);
    __type(value, struct gpu_proc_stats);
    __uint(max_entries, GPU_MAX_PROCESSES);
} gpu_proc_stats_map SEC(".maps");

// Per-GPU device statistics
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __type(key, __u32);
    __type(value, struct gpu_device_stats);
    __uint(max_entries, GPU_MAX_DEVICES);
} gpu_device_stats_map SEC(".maps");

// GPU events ring buffer
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 24);  // 16MB
} gpu_events_ringbuf SEC(".maps");

// Configuration
struct {
    __uint(type, BPF_MAP_TYPE_ARRAY);
    __type(key, __u32);
    __type(value, struct gpu_config);
    __uint(max_entries, 1);
} gpu_config_map SEC(".maps");

#endif
```

#### 1.3 gpu-ebpf/kernel/gpu_mon.c
```c
// Main eBPF program
#include "gpu_kern_cdefs.h"

// Hook: NVIDIA GPU memory allocation
SEC("kprobe/nv_mem_alloc")
int BPF_KPROBE(trace_gpu_mem_alloc, void *dev, size_t size)
{
    __u64 pid_tgid = bpf_get_current_pid_tgid();
    struct gpu_proc_key key = {
        .pid = pid_tgid >> 32,
        .tid = (__u32)pid_tgid,
        .gpu_id = 0,  // TODO: extract from dev
    };
    
    struct gpu_proc_stats *stats;
    stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    
    if (!stats) {
        struct gpu_proc_stats new_stats = {0};
        bpf_get_current_comm(&new_stats.comm, sizeof(new_stats.comm));
        new_stats.first_seen_ts = bpf_ktime_get_ns();
        bpf_map_update_elem(&gpu_proc_stats_map, &key, &new_stats, BPF_NOEXIST);
        stats = bpf_map_lookup_elem(&gpu_proc_stats_map, &key);
    }
    
    if (stats) {
        stats->gpu_mem_allocated += size;
        if (stats->gpu_mem_allocated > stats->gpu_mem_peak) {
            stats->gpu_mem_peak = stats->gpu_mem_allocated;
        }
        stats->last_update_ts = bpf_ktime_get_ns();
        stats->sample_count++;
    }
    
    return 0;
}

// More kprobes...
SEC("kprobe/nv_mem_free")
int BPF_KPROBE(trace_gpu_mem_free, void *dev, size_t size) { /* ... */ }

SEC("kprobe/nv_kernel_launch")
int BPF_KPROBE(trace_cuda_kernel_launch) { /* ... */ }

char LICENSE[] SEC("license") = "Dual BSD/GPL";
```

#### 1.4 gpu-ebpf/kernel/gpu_libdp.c
```c
// C library for Go-eBPF bridge (pattern from loxilb_libdp.c)
#include <bpf/libbpf.h>
#include "gpu_mon.skel.h"
#include "gpu_libdp.h"

static struct gpu_mon *skel = NULL;
static int map_fds[GPU_DP_MAX_MAP];

int gpu_dp_init(struct gpu_config *cfg) {
    // Open and load BPF object
    skel = gpu_mon__open();
    if (!skel) {
        return -1;
    }
    
    // Load into kernel
    if (gpu_mon__load(skel)) {
        gpu_mon__destroy(skel);
        return -1;
    }
    
    // Attach kprobes
    if (gpu_mon__attach(skel)) {
        gpu_mon__destroy(skel);
        return -1;
    }
    
    // Store map FDs
    map_fds[GPU_DP_PROC_STATS_MAP] = bpf_map__fd(skel->maps.gpu_proc_stats_map);
    map_fds[GPU_DP_DEVICE_STATS_MAP] = bpf_map__fd(skel->maps.gpu_device_stats_map);
    map_fds[GPU_DP_EVENTS_RINGBUF] = bpf_map__fd(skel->maps.gpu_events_ringbuf);
    
    return 0;
}

int gpu_map2fd(int map_id) {
    if (map_id < 0 || map_id >= GPU_DP_MAX_MAP) {
        return -1;
    }
    return map_fds[map_id];
}

// Wrappers for bpf_map_* functions (exposed to Go via CGO)
```

#### 1.5 gpu-ebpf/kernel/Makefile
```makefile
# Adapted from loxilb-ebpf/kernel/Makefile
COMMON_DIR = ../common
include $(COMMON_DIR)/common.mk

MON_TARGETS = gpu_mon
USER_TARGETS = gpu_libdp

GPU_CFLAGS = -DHAVE_GPU_MON=1

BPF_CFLAGS += $(GPU_CFLAGS)
CFLAGS += $(GPU_CFLAGS)

all: $(MON_OBJ) $(USER_TARGETS)

clean:
	rm -f *.o *.skel.h $(USER_TARGETS)
```

### Phase 2: Go Control Plane

#### 2.1 main.go
```go
package main

import (
    "fmt"
    "os"
    
    "github.com/jessevdk/go-flags"
    "github.com/netlox-dev/loxilb-gpu-mon/options"
    "github.com/netlox-dev/loxilb-gpu-mon/pkg/gpumon"
)

func main() {
    fmt.Println("loxilb-gpu-mon starting...")
    
    _, err := flags.Parse(&options.Opts)
    if err != nil {
        os.Exit(1)
    }
    
    gpumon.Main()
}
```

#### 2.2 pkg/gpumon/gpuebpf_linux.go
```go
package gpumon

/*
#cgo CFLAGS: -I../../gpu-ebpf/kernel -I../../gpu-ebpf/common
#cgo LDFLAGS: -L../../gpu-ebpf/kernel -lgpudp -lelf -lz

#include "gpu_libdp.h"
#include "gpu_common.h"

int bpf_map_get_next_key(int fd, const void *key, void *next_key);
int bpf_map_lookup_elem(int fd, const void *key, void *value);
*/
import "C"
import (
    "runtime"
    "unsafe"
)

type DpGpuMonH struct {
    procStatsMapFD   int
    deviceStatsMapFD int
    ringBufMapFD     int
    configMapFD      int
}

func DpGpuMonInit() *DpGpuMonH {
    var cfg C.struct_gpu_config
    
    ret := C.gpu_dp_init(&cfg)
    if ret != 0 {
        return nil
    }
    
    h := &DpGpuMonH{
        procStatsMapFD:   int(C.gpu_map2fd(C.GPU_DP_PROC_STATS_MAP)),
        deviceStatsMapFD: int(C.gpu_map2fd(C.GPU_DP_DEVICE_STATS_MAP)),
        ringBufMapFD:     int(C.gpu_map2fd(C.GPU_DP_EVENTS_RINGBUF)),
        configMapFD:      int(C.gpu_map2fd(C.GPU_DP_CONFIG_MAP)),
    }
    
    return h
}

func (h *DpGpuMonH) GetProcessStats() map[uint32]*GPUProcessStats {
    results := make(map[uint32]*GPUProcessStats)
    numCPUs := runtime.NumCPU()
    
    var key C.struct_gpu_proc_key
    var nextKey C.struct_gpu_proc_key
    
    // Iterate map
    for {
        ret := C.bpf_map_get_next_key(C.int(h.procStatsMapFD),
                                      unsafe.Pointer(&key),
                                      unsafe.Pointer(&nextKey))
        if ret != 0 {
            break
        }
        
        // Read per-CPU values
        values := make([]C.struct_gpu_proc_stats, numCPUs)
        C.bpf_map_lookup_elem(C.int(h.procStatsMapFD),
                              unsafe.Pointer(&nextKey),
                              unsafe.Pointer(&values[0]))
        
        // Aggregate
        aggregated := aggregateProcessStats(values)
        results[uint32(nextKey.pid)] = aggregated
        
        key = nextKey
    }
    
    return results
}
```

#### 2.3 pkg/gpumon/collector.go
```go
package gpumon

import (
    "time"
    "github.com/NVIDIA/go-nvml/pkg/nvml"
)

type Collector struct {
    ebpf    *DpGpuMonH
    nvml    nvml.Interface
    ticker  *time.Ticker
}

func NewCollector() *Collector {
    // Initialize eBPF
    ebpf := DpGpuMonInit()
    
    // Initialize NVML
    ret := nvml.Init()
    if ret != nvml.SUCCESS {
        panic("NVML init failed")
    }
    
    return &Collector{
        ebpf:   ebpf,
        ticker: time.NewTicker(5 * time.Second),
    }
}

func (c *Collector) Start() {
    go func() {
        for range c.ticker.C {
            c.collectMetrics()
        }
    }()
}

func (c *Collector) collectMetrics() {
    // 1. Get per-process stats from eBPF
    procStats := c.ebpf.GetProcessStats()
    
    // 2. Get device stats from NVML
    deviceCount, _ := nvml.DeviceGetCount()
    for i := 0; i < deviceCount; i++ {
        device, _ := nvml.DeviceGetHandleByIndex(i)
        
        // Get temperature
        temp, _ := device.GetTemperature(nvml.TEMPERATURE_GPU)
        
        // Get utilization
        util, _ := device.GetUtilizationRates()
        
        // Store in metrics
        // ...
    }
    
    // 3. Combine eBPF + NVML data
    // 4. Export to Prometheus/OTLP
}
```

#### 2.4 pkg/gpumon/exporter.go
```go
package gpumon

import (
    "github.com/prometheus/client_golang/prometheus"
)

type PrometheusExporter struct {
    // Prometheus metrics
    gpuMemAllocated *prometheus.GaugeVec
    gpuKernelCount  *prometheus.CounterVec
    // ...
}

func NewPrometheusExporter() *PrometheusExporter {
    return &PrometheusExporter{
        gpuMemAllocated: prometheus.NewGaugeVec(
            prometheus.GaugeOpts{
                Name: "gpu_memory_allocated_bytes",
                Help: "GPU memory allocated per process",
            },
            []string{"pid", "process", "gpu_id"},
        ),
        // ...
    }
}

func (e *PrometheusExporter) Update(stats map[uint32]*GPUProcessStats) {
    for pid, stat := range stats {
        e.gpuMemAllocated.WithLabelValues(
            fmt.Sprintf("%d", pid),
            stat.Comm,
            fmt.Sprintf("%d", stat.GPUID),
        ).Set(float64(stat.MemAllocated))
    }
}
```

### Phase 3: API & Deployment

#### 3.1 pkg/k8s/pod_resources.go
```go
// Kubelet Pod Resources API client for pod-GPU mapping
package k8s

import (
    "context"
    "fmt"
    "google.golang.org/grpc"
    podresourcesapi "k8s.io/kubelet/pkg/apis/podresources/v1"
)

const (
    kubeletSocket = "/var/lib/kubelet/pod-resources/kubelet.sock"
)

type PodResourcesClient struct {
    conn   *grpc.ClientConn
    client podresourcesapi.PodResourcesListerClient
}

func NewPodResourcesClient() (*PodResourcesClient, error) {
    conn, err := grpc.Dial(
        fmt.Sprintf("unix://%s", kubeletSocket),
        grpc.WithInsecure(),
    )
    if err != nil {
        return nil, err
    }
    
    client := podresourcesapi.NewPodResourcesListerClient(conn)
    return &PodResourcesClient{
        conn:   conn,
        client: client,
    }, nil
}

func (c *PodResourcesClient) ListPodGPUs() ([]*PodGPUInfo, error) {
    resp, err := c.client.List(context.Background(), 
        &podresourcesapi.ListPodResourcesRequest{})
    if err != nil {
        return nil, err
    }
    
    var result []*PodGPUInfo
    for _, podResource := range resp.GetPodResources() {
        for _, container := range podResource.GetContainers() {
            for _, device := range container.GetDevices() {
                if device.ResourceName == "nvidia.com/gpu" {
                    info := &PodGPUInfo{
                        PodName:      podResource.Name,
                        PodNamespace: podResource.Namespace,
                        PodUID:       podResource.Uid,
                        ContainerName: container.Name,
                        GPUDeviceIDs: device.DeviceIds,
                    }
                    result = append(result, info)
                }
            }
        }
    }
    return result, nil
}

type PodGPUInfo struct {
    PodName       string
    PodNamespace  string
    PodUID        string
    ContainerName string
    GPUDeviceIDs  []string  // e.g., ["0", "1"] for 2 GPUs
}
```

#### 3.2 pkg/gpumon/pod_correlator.go
```go
// Pod-GPU mapping and correlation logic
package gpumon

import (
    "fmt"
    "sync"
    "time"
    
    "github.com/netlox-dev/loxilb-gpu-mon/pkg/k8s"
    metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
    "k8s.io/client-go/kubernetes"
)

type PodGPUMapping struct {
    PodIP       string
    PodName     string
    PodUID      string
    Namespace   string
    GPUDevices  []int      // GPU device IDs (e.g., [0, 1])
    CgroupPath  string
    LastUpdate  time.Time
}

type PodCorrelator struct {
    k8sClient          kubernetes.Interface
    podResourcesClient *k8s.PodResourcesClient
    nodeName           string
    
    // podIP -> mapping
    mappings map[string]*PodGPUMapping
    mutex    sync.RWMutex
}

func NewPodCorrelator(k8sClient kubernetes.Interface, nodeName string) (*PodCorrelator, error) {
    prClient, err := k8s.NewPodResourcesClient()
    if err != nil {
        return nil, err
    }
    
    return &PodCorrelator{
        k8sClient:          k8sClient,
        podResourcesClient: prClient,
        nodeName:           nodeName,
        mappings:           make(map[string]*PodGPUMapping),
    }, nil
}

func (pc *PodCorrelator) Start(ctx context.Context) error {
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()
    
    // Initial discovery
    if err := pc.discoverMappings(); err != nil {
        return err
    }
    
    // Periodic refresh
    for {
        select {
        case <-ctx.Done():
            return nil
        case <-ticker.C:
            if err := pc.discoverMappings(); err != nil {
                tk.LogIt(tk.LogError, "[PodCorrelator] Discovery error: %v\n", err)
            }
        }
    }
}

func (pc *PodCorrelator) discoverMappings() error {
    // Get GPU assignments from Kubelet
    podGPUs, err := pc.podResourcesClient.ListPodGPUs()
    if err != nil {
        return err
    }
    
    // Build mapping
    newMappings := make(map[string]*PodGPUMapping)
    
    for _, podGPU := range podGPUs {
        // Get pod IP from K8s API
        pod, err := pc.k8sClient.CoreV1().Pods(podGPU.PodNamespace).Get(
            context.Background(), podGPU.PodName, metav1.GetOptions{})
        if err != nil {
            tk.LogIt(tk.LogError, "[PodCorrelator] Pod lookup failed: %v\n", err)
            continue
        }
        
        podIP := pod.Status.PodIP
        if podIP == "" {
            continue
        }
        
        // Convert device IDs to integers
        gpuDevices := make([]int, 0, len(podGPU.GPUDeviceIDs))
        for _, devID := range podGPU.GPUDeviceIDs {
            gpuDevices = append(gpuDevices, atoi(devID))
        }
        
        mapping := &PodGPUMapping{
            PodIP:      podIP,
            PodName:    podGPU.PodName,
            PodUID:     podGPU.PodUID,
            Namespace:  podGPU.PodNamespace,
            GPUDevices: gpuDevices,
            CgroupPath: fmt.Sprintf("/kubepods/pod%s", podGPU.PodUID),
            LastUpdate: time.Now(),
        }
        
        newMappings[podIP] = mapping
        tk.LogIt(tk.LogDebug, "[PodCorrelator] Mapped %s (%s) -> GPUs %v\n",
                 podIP, podGPU.PodName, gpuDevices)
    }
    
    // Atomic update
    pc.mutex.Lock()
    pc.mappings = newMappings
    pc.mutex.Unlock()
    
    return nil
}

func (pc *PodCorrelator) GetMapping(podIP string) (*PodGPUMapping, bool) {
    pc.mutex.RLock()
    defer pc.mutex.RUnlock()
    mapping, exists := pc.mappings[podIP]
    return mapping, exists
}

func (pc *PodCorrelator) GetAllMappings() []*PodGPUMapping {
    pc.mutex.RLock()
    defer pc.mutex.RUnlock()
    
    result := make([]*PodGPUMapping, 0, len(pc.mappings))
    for _, m := range pc.mappings {
        result = append(result, m)
    }
    return result
}
```

#### 3.3 pkg/gpumon/endpoint_tracker.go
```go
// Endpoint health tracking for LoxiLB integration
package gpumon

import (
    "fmt"
    "sync"
    "time"
)

type GPUEndpointHealth struct {
    EndpointIP      string
    PodName         string
    GPUDevices      []int
    
    // Health metrics
    HealthScore     float32    // 0.0 to 1.0
    GPUMemoryFreeGB float32
    GPUMemoryUsedGB float32
    GPUUtilization  uint32     // 0-100%
    ActiveRequests  int32
    ECCErrors       uint64
    ThermalThrottle uint32     // Throttle percentage
    
    // Status
    Quarantined     bool
    QuarantineReason string
    LastUpdate      time.Time
}

type EndpointTracker struct {
    podCorrelator *PodCorrelator
    nvmlDriver    *NVMLDriver
    
    // endpointIP -> health
    healthCache map[string]*GPUEndpointHealth
    mutex       sync.RWMutex
}

func NewEndpointTracker(pc *PodCorrelator, nvml *NVMLDriver) *EndpointTracker {
    return &EndpointTracker{
        podCorrelator: pc,
        nvmlDriver:    nvml,
        healthCache:   make(map[string]*GPUEndpointHealth),
    }
}

func (et *EndpointTracker) UpdateHealth(ctx context.Context) error {
    mappings := et.podCorrelator.GetAllMappings()
    
    newCache := make(map[string]*GPUEndpointHealth)
    
    for _, mapping := range mappings {
        health := &GPUEndpointHealth{
            EndpointIP: mapping.PodIP,
            PodName:    mapping.PodName,
            GPUDevices: mapping.GPUDevices,
            LastUpdate: time.Now(),
        }
        
        // Aggregate metrics from all GPUs assigned to this pod
        for _, gpuID := range mapping.GPUDevices {
            metrics, err := et.nvmlDriver.GetDeviceMetrics(gpuID)
            if err != nil {
                tk.LogIt(tk.LogError, "[EndpointTracker] GPU %d metrics failed: %v\n", gpuID, err)
                continue
            }
            
            health.GPUMemoryFreeGB += float32(metrics.MemoryFree) / 1024 / 1024 / 1024
            health.GPUMemoryUsedGB += float32(metrics.MemoryUsed) / 1024 / 1024 / 1024
            health.GPUUtilization += metrics.Utilization
            health.ECCErrors += metrics.ECCErrors
            health.ThermalThrottle = max(health.ThermalThrottle, metrics.ThrottleReason)
        }
        
        // Average utilization across GPUs
        if len(mapping.GPUDevices) > 0 {
            health.GPUUtilization /= uint32(len(mapping.GPUDevices))
        }
        
        // Calculate health score
        health.HealthScore = et.calculateHealthScore(health)
        
        // Check quarantine conditions
        if health.ECCErrors > 0 {
            health.Quarantined = true
            health.QuarantineReason = fmt.Sprintf("ECC errors: %d", health.ECCErrors)
        }
        
        newCache[mapping.PodIP] = health
    }
    
    et.mutex.Lock()
    et.healthCache = newCache
    et.mutex.Unlock()
    
    return nil
}

func (et *EndpointTracker) GetEndpointHealth(endpointIP string) (*GPUEndpointHealth, error) {
    et.mutex.RLock()
    defer et.mutex.RUnlock()
    
    health, exists := et.healthCache[endpointIP]
    if !exists {
        return nil, fmt.Errorf("endpoint not found: %s", endpointIP)
    }
    
    return health, nil
}

func (et *EndpointTracker) calculateHealthScore(health *GPUEndpointHealth) float32 {
    score := 1.0
    
    // ECC errors = instant fail
    if health.ECCErrors > 0 {
        return 0.0
    }
    
    // Thermal throttling penalty
    if health.ThermalThrottle > 0 {
        score *= (1.0 - float32(health.ThermalThrottle)/100.0)
    }
    
    // Memory availability factor
    if health.GPUMemoryFreeGB < 5.0 {
        score *= 0.5
    }
    
    // Utilization penalty (prefer less busy)
    if health.GPUUtilization > 90 {
        score *= 0.7
    }
    
    return float32(score)
}
```

#### 3.4 api/swagger.yml
```yaml
swagger: "2.0"
info:
  title: loxilb-gpu-mon API
  version: 1.0.0

paths:
  /v1/gpu/processes:
    get:
      summary: Get per-process GPU metrics
      responses:
        200:
          description: Success
          schema:
            type: array
            items:
              $ref: '#/definitions/GPUProcessStats'
  
  /v1/gpu/devices:
    get:
      summary: Get per-device GPU metrics
      responses:
        200:
          description: Success
  
  /v1/gpu/endpoints:
    get:
      summary: Get all endpoints with GPU health (NEW)
      responses:
        200:
          description: Success
          schema:
            type: array
            items:
              $ref: '#/definitions/GPUEndpointHealth'
  
  /v1/gpu/endpoint/{ip}:
    get:
      summary: Get GPU health for specific endpoint (NEW)
      parameters:
        - name: ip
          in: path
          required: true
          type: string
      responses:
        200:
          description: Success
          schema:
            $ref: '#/definitions/GPUEndpointHealth'

definitions:
  GPUProcessStats:
    type: object
    properties:
      pid:
        type: integer
      process_name:
        type: string
      gpu_id:
        type: integer
      memory_allocated:
        type: integer
      kernel_count:
        type: integer
  
  GPUEndpointHealth:
    type: object
    properties:
      endpoint_ip:
        type: string
      pod_name:
        type: string
      gpu_devices:
        type: array
        items:
          type: integer
      health_score:
        type: number
      gpu_memory_free_gb:
        type: number
      gpu_utilization:
        type: integer
      ecc_errors:
        type: integer
      thermal_throttle:
        type: integer
      quarantined:
        type: boolean
```

#### 3.5 manifests/daemonset.yaml
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-gpu-mon
  namespace: monitoring
spec:
  selector:
    matchLabels:
      app: loxilb-gpu-mon
  template:
    metadata:
      labels:
        app: loxilb-gpu-mon
    spec:
      hostNetwork: true
      hostPID: true
      nodeSelector:
        nvidia.com/gpu: "true"
      serviceAccountName: gpu-agent  # NEW: For K8s API access
      containers:
      - name: gpu-mon
        image: ghcr.io/netlox-dev/loxilb-gpu-mon:latest
        env:
        - name: NODE_NAME
          valueFrom:
            fieldRef:
              fieldPath: spec.nodeName
        securityContext:
          privileged: true
          capabilities:
            add: ["SYS_ADMIN", "SYS_RESOURCE", "BPF"]
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
        - name: debugfs
          mountPath: /sys/kernel/debug
        - name: kubelet-pod-resources  # NEW: For Pod Resources API
          mountPath: /var/lib/kubelet/pod-resources
          readOnly: true
        ports:
        - containerPort: 9090
          name: metrics
        - containerPort: 9091
          name: grpc
      volumes:
      - name: bpffs
        hostPath:
          path: /sys/fs/bpf
      - name: debugfs
        hostPath:
          path: /sys/kernel/debug
      - name: kubelet-pod-resources
        hostPath:
          path: /var/lib/kubelet/pod-resources
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: gpu-agent
  namespace: monitoring
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: gpu-agent
rules:
- apiGroups: [""]
  resources: ["pods", "nodes"]
  verbs: ["get", "list", "watch"]
- apiGroups: [""]
  resources: ["endpoints"]
  verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: gpu-agent
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: gpu-agent
subjects:
- kind: ServiceAccount
  name: gpu-agent
  namespace: monitoring
```

## Implementation Order

### Sprint 1: eBPF Foundation (Week 1-2)
1. ✅ Set up repository structure
2. ✅ Copy loxilb build system (Makefile, common.mk)
3. ✅ Define eBPF map structures (gpu_kern_cdefs.h)
4. ✅ Implement basic kprobes (gpu_mon.c)
5. ✅ Build C library (gpu_libdp.c)
6. ✅ Test eBPF loading and map access

### Sprint 2: Go Bridge (Week 3)
1. ✅ Implement CGO bindings (gpuebpf_linux.go)
2. ✅ Test map read/write from Go
3. ✅ Implement per-CPU aggregation
4. ✅ Add NVML integration (nvml.go)

### Sprint 3: Metrics & API (Week 4)
1. ✅ Implement Prometheus exporter
2. ✅ Design and generate Swagger API
3. ✅ Implement REST API handlers
4. ✅ Add OTLP exporter (optional)

### Sprint 4: Deployment (Week 5)
1. ✅ Create Dockerfile
2. ✅ Create K8s manifests (DaemonSet, Service, ServiceMonitor)
3. ✅ Create Helm chart
4. ✅ End-to-end testing on GPU cluster

### Sprint 5: Production Hardening (Week 6+)
1. ✅ Add comprehensive logging
2. ✅ Add error handling and recovery
3. ✅ Performance tuning (map sizes, sampling rates)
4. ✅ Documentation (README, deployment guide, API docs)
5. ✅ CI/CD pipeline
