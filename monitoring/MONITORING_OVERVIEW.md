# loxilb-agent Monitoring Stack - Complete Overview

## 📊 Metrics Collection Summary

### Total Metrics: **53 metrics** from loxilb-agent

| Category | Metrics | Dashboard Coverage | Status |
|----------|---------|-------------------|--------|
| **CUDA Runtime** | 11 | ✅ CUDA Runtime Monitoring | **NEW** |
| **GPU Hardware** | 14 | ✅ GPU Fleet Overview, SLO, Troubleshooting | Active |
| **vLLM Inference** | 20 | ✅ vLLM Inference Monitoring, vLLM Markers | Active |
| **Process Monitoring** | 1 | ✅ GPU Process Metrics | Active |
| **eBPF Kernel** | 1 | ✅ CUDA Runtime Monitoring | Active |
| **Error Tracking** | 1 | ✅ All dashboards | Active |
| **Collection Stats** | 3 | ✅ GPU Overview | Active |
| **KV Cache** | 1 | ✅ vLLM dashboards | Active |
| **Device Monitoring** | 1 | ✅ GPU Overview | Active |

## 📈 Dashboard Inventory

### 8 Production-Ready Dashboards (132 panels total)

| Dashboard | UID | Panels | Primary Focus | Variables |
|-----------|-----|--------|---------------|-----------|
| [CUDA Runtime Monitoring](dashboards/cuda-monitoring.json) | `cuda-monitoring` | 20 | CUDA API calls, memory ops, transfers | instance, device_id, **pid** |
| [vLLM Inference Monitoring](dashboards/vllm-inference.json) | `vllm-inference` | 20 | Full inference pipeline + SLO tracking | instance, device_id, node |
| [vLLM Marker Monitoring](dashboards/vllm-markers.json) | `vllm-markers` | 12 | Marker-based lifecycle tracking | instance, device_id, node |
| [GPU SLO/SLI Dashboard](dashboards/gpu-slo.json) | `gpu-slo` | 17 | Service level objectives | instance, device_id |
| [GPU Fleet Overview](dashboards/gpu-overview.json) | `gpu-overview` | 15 | High-level fleet health | instance, device_id |
| [GPU Capacity Planning](dashboards/gpu-capacity-planning.json) | `gpu-capacity` | 15 | Resource planning & forecasting | instance, device_id |
| [GPU Troubleshooting](dashboards/gpu-troubleshooting.json) | `gpu-troubleshooting` | 13 | Diagnostics & debugging | instance, device_id |
| [GPU Process Metrics](dashboards/gpu-processes.json) | `gpu-processes` | 12 | Per-process resource usage | instance, device_id |

## 🎯 Monitoring Coverage by Layer

### Layer 1: Hardware (GPU/CUDA)
**Metrics**: 25 (11 CUDA + 14 GPU)  
**Dashboards**: CUDA Runtime, GPU Overview, GPU Troubleshooting  
**What's Tracked**:
- ✅ CUDA memory allocations (cudaMalloc/cudaFree)
- ✅ CUDA memory transfers (H2D, D2H, D2D)
- ✅ CUDA synchronizations (cudaDeviceSynchronize)
- ✅ Kernel launches (cudaLaunchKernel)
- ✅ GPU utilization, temperature, power
- ✅ GPU memory usage (free/used/total)
- ✅ GPU clocks (SM, memory)
- ✅ GPU health scores

### Layer 2: Framework (vLLM)
**Metrics**: 20  
**Dashboards**: vLLM Inference, vLLM Markers  
**What's Tracked**:
- ✅ Request lifecycle (schedule → prefill → decode → forward → sample)
- ✅ Queue management (running/waiting requests)
- ✅ Latency percentiles (P50/P95/P99) for all stages
- ✅ SLO compliance (TTFT P95 < 500ms, ITL P95 < 50ms)
- ✅ KV cache utilization
- ✅ Preemptions and errors
- ✅ Throughput (ops/sec per stage)

### Layer 3: System (Process/eBPF)
**Metrics**: 8  
**Dashboards**: GPU Processes, CUDA Runtime  
**What's Tracked**:
- ✅ Per-process GPU memory
- ✅ eBPF kernel launch tracking
- ✅ Device monitoring status
- ✅ Collection statistics
- ✅ Error counters

## 🔍 Metric Namespace Structure

All metrics follow the pattern: `loxilb_agent_<category>_<metric_name>`

### CUDA Runtime Metrics (`loxilb_agent_cuda_*`)
```
loxilb_agent_cuda_active_alloc_bytes         # Current GPU memory allocated
loxilb_agent_cuda_active_allocations         # Number of active allocations
loxilb_agent_cuda_alloc_count                # Total cudaMalloc calls
loxilb_agent_cuda_free_count                 # Total cudaFree calls
loxilb_agent_cuda_memcpy_h2d_bytes          # Host→Device transfer bytes
loxilb_agent_cuda_memcpy_d2h_bytes          # Device→Host transfer bytes
loxilb_agent_cuda_memcpy_d2d_bytes          # Device↔Device transfer bytes
loxilb_agent_cuda_sync_count                 # Synchronization operations
loxilb_agent_cuda_sync_duration_total_ns     # Total sync duration
loxilb_agent_cuda_total_alloc_bytes          # Lifetime allocation total
loxilb_agent_cuda_total_free_bytes           # Lifetime free total
```

### GPU Hardware Metrics (`loxilb_agent_gpu_*`)
```
loxilb_agent_gpu_clock_memory_mhz           # Memory clock speed
loxilb_agent_gpu_clock_sm_mhz               # SM clock speed
loxilb_agent_gpu_health_score_memory        # Memory health (0-100)
loxilb_agent_gpu_health_score_overall       # Overall health (0-100)
loxilb_agent_gpu_health_score_temperature   # Thermal health (0-100)
loxilb_agent_gpu_health_score_utilization   # Utilization health (0-100)
loxilb_agent_gpu_memory_free_bytes          # Free GPU memory
loxilb_agent_gpu_memory_total_bytes         # Total GPU memory
loxilb_agent_gpu_memory_used_bytes          # Used GPU memory
loxilb_agent_gpu_memory_utilization_percent # Memory utilization %
loxilb_agent_gpu_power_usage_milliwatts     # Power consumption
loxilb_agent_gpu_temperature_celsius        # GPU temperature
loxilb_agent_gpu_throttling                 # Throttling indicator
loxilb_agent_gpu_utilization_percent        # GPU compute utilization
```

### vLLM Inference Metrics (`loxilb_agent_*`)
```
# Request Management
loxilb_agent_requests_total                  # Total inference requests
loxilb_agent_requests_active                 # Currently active requests
loxilb_agent_errors_total                    # Total errors

# Scheduler
loxilb_agent_schedule_duration_seconds_*     # Schedule latency histogram
loxilb_agent_schedule_running_requests       # Requests in execution
loxilb_agent_schedule_waiting_requests       # Requests in queue
loxilb_agent_schedule_preemptions_total      # Preempted requests

# Inference Pipeline Stages (all have _duration_seconds_bucket/count/sum)
loxilb_agent_prefill_duration_seconds_*      # Prefill stage (TTFT driver)
loxilb_agent_decode_duration_seconds_*       # Decode stage (ITL driver)
loxilb_agent_forward_duration_seconds_*      # Forward pass latency
loxilb_agent_sample_duration_seconds_*       # Sampling latency

# KV Cache
loxilb_agent_kv_cache_blocks                # KV cache blocks by state
```

## 🏷️ Label Structure

All metrics include consistent labels for filtering:

### Common Labels (All Metrics)
```promql
{
  instance="172.31.43.237:11111",    # Agent endpoint
  job="gpu-agent",                   # Prometheus job name
  datacenter="development",          # Static label
  region="local"                     # Static label
}
```

### GPU-Specific Labels
```promql
{
  device_id="0",                     # GPU device number (0-7)
  device_name="NVIDIA A10G",         # GPU model name
  node="localhost"                   # Hostname/node identifier
}
```

### Process-Specific Labels (CUDA metrics only)
```promql
{
  pid="379660",                      # Process ID
  namespace="unknown",               # K8s namespace (if available)
  pod_name="unknown"                 # K8s pod name (if available)
}
```

## 🎛️ Dashboard Variable Support

All dashboards support multi-instance GPU fleet monitoring:

| Variable | Scope | Multi-Select | Description |
|----------|-------|--------------|-------------|
| **instance** | All dashboards | ✅ | Agent endpoint (IP:PORT) |
| **device_id** | All dashboards | ✅ | GPU device ID (0-7) |
| **node** | vLLM dashboards | ✅ | Node/hostname |
| **pid** | CUDA dashboard | ✅ | Process ID (for per-process analysis) |

### Filtering Examples
```promql
# Single GPU on single instance
loxilb_agent_gpu_utilization_percent{instance="172.31.43.237:11111",device_id="0"}

# All GPUs across fleet
sum(loxilb_agent_gpu_utilization_percent) by (device_id, instance)

# Specific process CUDA usage
loxilb_agent_cuda_active_alloc_bytes{pid="379660"}

# Cross-node vLLM comparison
sum(loxilb_agent_requests_total) by (node)
```

## 📊 Use Case → Dashboard Mapping

| Use Case | Primary Dashboard | Secondary Dashboard |
|----------|------------------|---------------------|
| **Memory leak detection** | CUDA Runtime Monitoring | GPU Troubleshooting |
| **vLLM latency issues** | vLLM Inference Monitoring | vLLM Markers |
| **GPU overheating** | GPU Troubleshooting | GPU Fleet Overview |
| **SLO violations (TTFT/ITL)** | vLLM Inference Monitoring | GPU SLO Dashboard |
| **Capacity planning** | GPU Capacity Planning | GPU Fleet Overview |
| **Process resource usage** | GPU Process Metrics | CUDA Runtime |
| **Transfer bottlenecks** | CUDA Runtime Monitoring | GPU Troubleshooting |
| **Queue management** | vLLM Inference Monitoring | vLLM Markers |
| **Multi-GPU load balancing** | GPU Fleet Overview | GPU Process Metrics |
| **Hardware health** | GPU Fleet Overview | GPU Troubleshooting |

## 🚀 Quick Start

### 1. Verify Metrics Collection
```bash
# Check all loxilb-agent metrics
curl "http://gpu.loxilb.io:9090/api/v1/label/__name__/values" | jq -r '.data[]' | grep loxilb_agent | wc -l
# Expected: 53 metrics

# Test CUDA metrics
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_cuda_active_alloc_bytes"

# Test GPU metrics
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_gpu_utilization_percent"

# Test vLLM metrics
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_requests_total"
```

### 2. Import Dashboards to Grafana
```bash
# Navigate to Grafana
open http://gpu.loxilb.io:3000

# For each dashboard:
# 1. Go to Dashboards → Import
# 2. Upload JSON file from monitoring/grafana/dashboards/
# 3. Select Prometheus datasource
# 4. Import

# Dashboards to import:
# - cuda-monitoring.json       (NEW - CUDA operations)
# - vllm-inference.json        (vLLM production monitoring)
# - vllm-markers.json          (vLLM detailed lifecycle)
# - gpu-overview.json          (Fleet health overview)
# - gpu-slo.json               (SLO tracking)
# - gpu-capacity-planning.json (Capacity forecasting)
# - gpu-troubleshooting.json   (Diagnostics)
# - gpu-processes.json         (Per-process metrics)
```

### 3. Configure Prometheus (if multi-instance)
```yaml
# Edit monitoring/prometheus/prometheus.yml
scrape_configs:
  - job_name: 'gpu-agent'
    scrape_interval: 15s
    static_configs:
      - targets:
          - '172.31.43.237:11111'  # GPU Node 1
          - '172.31.43.238:11111'  # GPU Node 2
          - '172.31.43.239:11111'  # GPU Node 3
        labels:
          datacenter: 'production'
          region: 'us-west-2'
```

## 📚 Documentation

| Document | Location | Purpose |
|----------|----------|---------|
| **CUDA Monitoring Guide** | [CUDA_MONITORING.md](CUDA_MONITORING.md) | CUDA dashboard details, queries, troubleshooting |
| **Multi-Instance Setup** | [MULTI_INSTANCE_SETUP.md](MULTI_INSTANCE_SETUP.md) | Fleet monitoring configuration |
| **AI Framework Instrumentation** | [../docs/AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md](../docs/AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md) | vLLM marker implementation |
| **Monitoring Developer Reference** | [../docs/MONITORING_DEVELOPER_REFERENCE.md](../docs/MONITORING_DEVELOPER_REFERENCE.md) | Metric definitions, eBPF details |
| **CUDA Probing Extension** | [../docs/CUDA_PROBING_EXTENSION/](../docs/CUDA_PROBING_EXTENSION/) | eBPF implementation details |

## 🔧 Troubleshooting

### No CUDA metrics appearing
```bash
# Check if metrics exist
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_cuda_active_alloc_bytes"

# Verify eBPF probes loaded
sudo bpftool prog list | grep cuda

# Check agent logs
journalctl -u loxilb-agent -f | grep -i cuda
```

### Dashboard shows "No data"
```bash
# Verify metric namespace
curl "http://gpu.loxilb.io:9090/api/v1/label/__name__/values" | jq -r '.data[]' | grep loxilb_agent_requests

# Check instance label format
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_requests_total" | jq -r '.data.result[0].metric.instance'

# Test filtered query
curl -G "http://gpu.loxilb.io:9090/api/v1/query" \
  --data-urlencode 'query=loxilb_agent_requests_total{instance=~".*"}' | jq '.data.result[0]'
```

### vLLM metrics not updating
```bash
# Check if vLLM marker monitoring is enabled
curl "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_device_monitoring_enabled"

# Verify vLLM process is running
ps aux | grep vllm

# Check marker exports
python3 -c "from vllm_markers import check_exports; check_exports()"
```

## 📊 Current Status

### ✅ Metrics Collection
- **53 metrics** actively collected
- **11 CUDA metrics** tracking memory, transfers, syncs
- **14 GPU hardware metrics** tracking utilization, health, clocks
- **20 vLLM metrics** tracking full inference pipeline

### ✅ Dashboard Coverage
- **8 production dashboards** (132 panels)
- **NEW**: CUDA Runtime Monitoring (20 panels)
- All dashboards support multi-instance filtering

### ✅ Tested & Verified
- CUDA metrics: ✅ 21 GB active allocations detected
- GPU metrics: ✅ A10G GPU @ 72°C, 42% utilization
- vLLM metrics: ✅ 644 requests tracked

### 🎯 Ready for Production
All monitoring components are deployed and operational!

## 🔗 Quick Links

- **Prometheus**: http://gpu.loxilb.io:9090
- **Grafana**: http://gpu.loxilb.io:3000
- **CUDA Dashboard**: http://gpu.loxilb.io:3000/d/cuda-monitoring
- **vLLM Dashboard**: http://gpu.loxilb.io:3000/d/vllm-inference
- **GPU Overview**: http://gpu.loxilb.io:3000/d/gpu-overview
