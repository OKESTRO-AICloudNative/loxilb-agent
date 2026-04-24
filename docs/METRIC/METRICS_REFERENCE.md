# loxilb-ebpf-agent Metrics Reference

Complete reference for all Prometheus metrics exposed by loxilb-ebpf-agent on `:11111/metrics`

## Table of Contents

- [GPU Hardware Metrics](#gpu-hardware-metrics)
- [CUDA Runtime Metrics (eBPF)](#cuda-runtime-metrics-ebpf)
- [GPU Process Metrics](#gpu-process-metrics)
- [vLLM Inference Metrics](#vllm-inference-metrics)
- [vLLM Scheduling Metrics](#vllm-scheduling-metrics)
- [KV Cache Metrics](#kv-cache-metrics)
- [Network Metrics](#network-metrics)
- [System Health Metrics](#system-health-metrics)
- [Agent Internal Metrics](#agent-internal-metrics)

---

## GPU Hardware Metrics

Collected via NVIDIA NVML API (nvidia-smi equivalent)

### Temperature & Power

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_gpu_temperature_celsius` | Gauge | `device_id`, `instance` | GPU temperature in Celsius |
| `loxilb_agent_gpu_power_usage_milliwatts` | Gauge | `device_id`, `instance` | Current power draw in milliwatts |

**Example Query:**
```promql
# Temperature alert
loxilb_agent_gpu_temperature_celsius > 85

# Power consumption rate
rate(loxilb_agent_gpu_power_usage_milliwatts[5m])
```

### Memory

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_gpu_memory_total_bytes` | Gauge | `device_id`, `instance` | Total GPU memory capacity |
| `loxilb_agent_gpu_memory_used_bytes` | Gauge | `device_id`, `instance` | Currently used GPU memory |
| `loxilb_agent_gpu_memory_free_bytes` | Gauge | `device_id`, `instance` | Available GPU memory |
| `loxilb_agent_gpu_memory_utilization_percent` | Gauge | `device_id`, `instance` | Memory utilization percentage |

**Example Query:**
```promql
# Memory pressure
(loxilb_agent_gpu_memory_used_bytes / loxilb_agent_gpu_memory_total_bytes) * 100 > 90

# Free memory trend (predict OOM)
predict_linear(loxilb_agent_gpu_memory_free_bytes[10m], 3600) < 0
```

### Utilization & Clocks

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_gpu_utilization_percent` | Gauge | `device_id`, `instance` | GPU compute utilization |
| `loxilb_agent_gpu_clock_sm_mhz` | Gauge | `device_id`, `instance` | Streaming Multiprocessor clock |
| `loxilb_agent_gpu_clock_memory_mhz` | Gauge | `device_id`, `instance` | Memory clock speed |
| `loxilb_agent_gpu_throttling` | Gauge | `device_id`, `instance` | Throttling status (1=yes, 0=no) |

**Example Query:**
```promql
# High utilization without throughput (potential issue)
loxilb_agent_gpu_utilization_percent > 90 and rate(loxilb_agent_schedule_batch_size[5m]) < 10

# Clock throttling correlation
loxilb_agent_gpu_throttling * 100
```

### Health Scores

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_gpu_health_score_overall` | Gauge | `device_id`, `instance` | Overall health (0.0-1.0) |
| `loxilb_agent_gpu_health_score_temperature` | Gauge | `device_id`, `instance` | Temperature health (0.0-1.0) |
| `loxilb_agent_gpu_health_score_memory` | Gauge | `device_id`, `instance` | Memory health (0.0-1.0) |
| `loxilb_agent_gpu_health_score_utilization` | Gauge | `device_id`, `instance` | Utilization health (0.0-1.0) |

**Health Score Calculation:**
- 1.0 = Healthy
- 0.8-1.0 = Good
- 0.6-0.8 = Warning
- <0.6 = Critical

---

## CUDA Runtime Metrics (eBPF)

Collected via eBPF uprobes on CUDA runtime library functions

### Kernel Launches

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_ebpf_kernel_launches` | Gauge | `device_id`, `pid`, `instance`, `namespace`, `pod_name` | Total CUDA kernel/graph launches |

**What it tracks:**
- `cudaLaunchKernel*` - Individual kernel launches
- `cudaGraphLaunch*` - CUDA graph launches (vLLM uses this!)

**Example Query:**
```promql
# Kernel launch rate per process
rate(loxilb_agent_ebpf_kernel_launches[1m])

# Top GPU consumers by activity
topk(5, rate(loxilb_agent_ebpf_kernel_launches[5m]))
```

### Memory Operations

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_cuda_total_alloc_bytes` | Gauge | `device_id`, `pid`, `instance` | Cumulative bytes allocated |
| `loxilb_agent_cuda_total_free_bytes` | Gauge | `device_id`, `pid`, `instance` | Cumulative bytes freed |
| `loxilb_agent_cuda_active_alloc_bytes` | Gauge | `device_id`, `pid`, `instance` | Currently allocated bytes |
| `loxilb_agent_cuda_alloc_count` | Gauge | `device_id`, `pid`, `instance` | Number of allocations |
| `loxilb_agent_cuda_free_count` | Gauge | `device_id`, `pid`, `instance` | Number of frees |
| `loxilb_agent_cuda_active_allocations` | Gauge | `device_id`, `pid`, `instance` | Active allocation count |

**Example Query:**
```promql
# Memory leak detection (growing active allocations)
deriv(loxilb_agent_cuda_active_alloc_bytes[5m]) > 1000000

# Allocation vs free ratio
loxilb_agent_cuda_alloc_count / loxilb_agent_cuda_free_count
```

### Memory Transfers

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_cuda_memcpy_h2d_bytes` | Gauge | `device_id`, `pid`, `instance` | Host→Device bytes |
| `loxilb_agent_cuda_memcpy_d2h_bytes` | Gauge | `device_id`, `pid`, `instance` | Device→Host bytes |
| `loxilb_agent_cuda_memcpy_d2d_bytes` | Gauge | `device_id`, `pid`, `instance` | Device→Device bytes |

**Example Query:**
```promql
# Transfer bandwidth
rate(loxilb_agent_cuda_memcpy_h2d_bytes[1m])

# Transfer imbalance (high H2D without D2H may indicate stall)
rate(loxilb_agent_cuda_memcpy_h2d_bytes[5m]) / rate(loxilb_agent_cuda_memcpy_d2h_bytes[5m])
```

### Synchronization

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_cuda_sync_count` | Gauge | `device_id`, `pid`, `instance` | Number of sync operations |
| `loxilb_agent_cuda_sync_duration_total_ns` | Gauge | `device_id`, `pid`, `instance` | Total sync time (nanoseconds) |

**Example Query:**
```promql
# Average sync latency (proxy for kernel execution time)
rate(loxilb_agent_cuda_sync_duration_total_ns[5m]) / rate(loxilb_agent_cuda_sync_count[5m]) / 1e9

# Sync frequency
rate(loxilb_agent_cuda_sync_count[1m])
```

**Note:** Since CUDA kernel launches are asynchronous, sync duration serves as a proxy for kernel execution time.

---

## GPU Process Metrics

Per-process GPU resource usage

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_process_gpu_memory_bytes` | Gauge | `device_id`, `pid`, `instance`, `namespace`, `pod_name` | GPU memory used by process |

**Labels:**
- `pod_name="unknown"` indicates non-Kubernetes process (potential abuse)
- `namespace` is Kubernetes namespace

**Example Query:**
```promql
# Top memory consumers
topk(5, loxilb_agent_process_gpu_memory_bytes)

# Unknown/untracked processes
loxilb_agent_process_gpu_memory_bytes{pod_name="unknown"} > 1e9

# Per-namespace memory usage
sum by (namespace) (loxilb_agent_process_gpu_memory_bytes)
```

---

## vLLM Inference Metrics

vLLM-specific inference phase tracking via shared memory markers

### Request Lifecycle

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_requests_total` | Counter | `instance`, `namespace` | Total requests processed |
| `loxilb_agent_requests_active` | Gauge | `instance`, `namespace` | Currently active requests |
| `loxilb_agent_errors_total` | Counter | `instance`, `namespace` | Total errors |

### Schedule Phase

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_schedule_duration_seconds` | Histogram | `instance`, `namespace` | Schedule phase latency |
| `loxilb_agent_schedule_batch_size` | Gauge | `instance`, `namespace` | Batch size at schedule |
| `loxilb_agent_schedule_waiting_requests` | Gauge | `instance`, `namespace` | Waiting requests |
| `loxilb_agent_schedule_running_requests` | Gauge | `instance`, `namespace` | Running requests |
| `loxilb_agent_schedule_tokens` | Gauge | `instance`, `namespace`, `type` | Tokens by type (prefill/decode) |
| `loxilb_agent_schedule_preemptions_total` | Counter | `instance`, `namespace` | Request preemptions |

**Example Query:**
```promql
# P99 schedule latency
histogram_quantile(0.99, rate(loxilb_agent_schedule_duration_seconds_bucket[5m]))

# Preemption rate
rate(loxilb_agent_schedule_preemptions_total[5m])
```

### Prefill Phase

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_prefill_duration_seconds` | Histogram | `instance`, `namespace` | Prefill phase latency |
| `loxilb_agent_prefill_requests_total` | Counter | `instance`, `namespace` | Prefill requests |
| `loxilb_agent_prefill_tokens_total` | Counter | `instance`, `namespace` | Tokens processed |

**Example Query:**
```promql
# Average prefill tokens per request
rate(loxilb_agent_prefill_tokens_total[5m]) / rate(loxilb_agent_prefill_requests_total[5m])

# P95 prefill latency
histogram_quantile(0.95, rate(loxilb_agent_prefill_duration_seconds_bucket[5m]))
```

### Decode Phase

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_decode_duration_seconds` | Histogram | `instance`, `namespace` | Decode iteration latency |
| `loxilb_agent_decode_iterations_total` | Counter | `instance`, `namespace` | Decode iterations |
| `loxilb_agent_decode_tokens_per_second` | Gauge | `instance`, `namespace` | Decode throughput |

**Example Query:**
```promql
# Average decode latency
rate(loxilb_agent_decode_duration_seconds_sum[5m]) / rate(loxilb_agent_decode_duration_seconds_count[5m])

# Token generation rate
rate(loxilb_agent_decode_tokens_per_second[1m])
```

### Forward Pass

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_forward_duration_seconds` | Histogram | `instance`, `namespace` | Forward pass latency |
| `loxilb_agent_forward_batch_size` | Gauge | `instance`, `namespace` | Forward batch size |

### Sampling

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_sample_duration_seconds` | Histogram | `instance`, `namespace` | Sampling phase latency |
| `loxilb_agent_sample_tokens_total` | Counter | `instance`, `namespace` | Tokens sampled |

---

## KV Cache Metrics

PagedAttention KV cache monitoring

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_kv_cache_blocks` | Gauge | `instance`, `namespace`, `state` | Blocks by state (free/used) |
| `loxilb_agent_kv_cache_bytes` | Gauge | `instance`, `namespace` | Cache memory usage |
| `loxilb_agent_kv_cache_hit_ratio` | Gauge | `instance`, `namespace` | Cache hit ratio (0.0-1.0) |

**Example Query:**
```promql
# Cache utilization
loxilb_agent_kv_cache_blocks{state="used"} / sum(loxilb_agent_kv_cache_blocks)

# Cache effectiveness
loxilb_agent_kv_cache_hit_ratio
```

---

## Network Metrics

**Note:** These metrics require starting the agent with `--enable-common-probe` and `--probe-categories=network`.

Network performance and TCP health (eBPF-based)

### Latency

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_network_latency_seconds` | Histogram | `source`, `destination` | Request-response latency |
| `loxilb_agent_network_latency_p99_ms` | Gauge | `source`, `destination` | P99 latency (DEPRECATED) |
| `loxilb_agent_network_latency_p95_ms` | Gauge | `source`, `destination` | P95 latency (DEPRECATED) |
| `loxilb_agent_network_latency_p50_ms` | Gauge | `source`, `destination` | P50 latency (DEPRECATED) |

**Prefer histogram for percentiles:**
```promql
histogram_quantile(0.99, rate(loxilb_agent_network_latency_seconds_bucket[5m]))
```

### Throughput

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_network_bytes_sent_total` | Counter | `source`, `destination` | Total bytes sent |
| `loxilb_agent_network_bytes_received_total` | Counter | `source`, `destination` | Total bytes received |
| `loxilb_agent_network_throughput_bytes_sent` | Gauge | `source`, `destination` | Send rate (bytes/sec) |
| `loxilb_agent_network_throughput_bytes_received` | Gauge | `source`, `destination` | Receive rate (bytes/sec) |

### Reliability

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_network_retransmissions_total` | Counter | `source`, `destination` | TCP retransmissions |
| `loxilb_agent_network_retransmission_rate` | Gauge | `source`, `destination` | Retransmits/sec |
| `loxilb_agent_network_errors_total` | Counter | `source`, `destination`, `error_type` | Network errors |
| `loxilb_agent_network_timeouts_total` | Counter | `source`, `destination` | Connection timeouts |

### Connections

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_network_connections_active` | Gauge | `source`, `destination` | Active connections |
| `loxilb_agent_network_connections_total` | Counter | `source`, `destination` | Total connections tracked |
| `loxilb_agent_network_connections_established_total` | Counter | `source`, `destination` | Connections established |
| `loxilb_agent_network_connections_closed_total` | Counter | `source`, `destination` | Connections closed |

### RTT

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_network_rtt_avg_ms` | Gauge | `source`, `destination` | Average RTT |
| `loxilb_agent_network_rtt_min_ms` | Gauge | `source`, `destination` | Minimum RTT |
| `loxilb_agent_network_rtt_max_ms` | Gauge | `source`, `destination` | Maximum RTT |

---

## System Health Metrics

System-level monitoring via eBPF probes

### Common Probes

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_common_probe_events_total` | Counter | `event_type` | Total eBPF events |
| `loxilb_agent_common_probe_events_dropped_total` | Counter | - | Events dropped (buffer full) |
| `loxilb_agent_common_probe_events_filtered_total` | Counter | - | Events filtered by PID |
| `loxilb_agent_common_probe_bytes_submitted_total` | Counter | - | Bytes submitted to ringbuf |
| `loxilb_agent_common_probe_errors_total` | Counter | `error_type` | Probe errors |

**Example Query:**
```promql
# Event drop rate (indicates system overload)
rate(loxilb_agent_common_probe_events_dropped_total[5m])
```

---

## Agent Internal Metrics

Agent health and performance

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `loxilb_agent_collection_duration_seconds` | Histogram | `collector` | Metric collection time |
| `loxilb_agent_device_monitoring_enabled` | Gauge | `device_id` | GPU monitoring status |

**Example Query:**
```promql
# Slow collectors
histogram_quantile(0.95, rate(loxilb_agent_collection_duration_seconds_bucket[5m])) > 1
```

---

## Common Label Reference

### Standard Labels

| Label | Description | Example Values |
|-------|-------------|----------------|
| `instance` | Server IP address | `172.31.43.237` |
| `device_id` | GPU device index | `0`, `1`, `2` |
| `pid` | Process ID | `1190947` |
| `namespace` | Kubernetes namespace | `default`, `unknown` |
| `pod_name` | Kubernetes pod name | `vllm-server-xyz`, `unknown` |

### Label Meanings

- `pod_name="unknown"` → Non-Kubernetes process
- `namespace="unknown"` → Process not in k8s
- Missing labels → Metric not applicable

---

## Query Examples

### GPU Health Dashboard

```promql
# GPU temperature alert
loxilb_agent_gpu_temperature_celsius > 85

# Memory pressure
(loxilb_agent_gpu_memory_used_bytes / loxilb_agent_gpu_memory_total_bytes) * 100

# Throttling events
changes(loxilb_agent_gpu_throttling[5m]) > 0
```

### vLLM Performance

```promql
# End-to-end P99 latency (schedule + prefill + decode)
histogram_quantile(0.99, rate(loxilb_agent_schedule_duration_seconds_bucket[5m]))
+ histogram_quantile(0.99, rate(loxilb_agent_prefill_duration_seconds_bucket[5m]))
+ histogram_quantile(0.99, rate(loxilb_agent_decode_duration_seconds_bucket[5m]))

# Throughput (tokens/second)
sum(rate(loxilb_agent_decode_tokens_per_second[1m]))

# Batch efficiency
loxilb_agent_schedule_batch_size / loxilb_agent_schedule_running_requests
```

### CUDA Kernel Analysis

```promql
# Kernel launch rate
rate(loxilb_agent_ebpf_kernel_launches[1m])

# Average kernel execution time (via sync proxy)
rate(loxilb_agent_cuda_sync_duration_total_ns[5m]) / rate(loxilb_agent_cuda_sync_count[5m]) / 1e9

# GPU utilization without kernel activity (anomaly)
loxilb_agent_gpu_utilization_percent > 50 and rate(loxilb_agent_ebpf_kernel_launches[1m]) < 1
```

### Resource Abuse Detection

```promql
# Unknown processes using GPU
loxilb_agent_process_gpu_memory_bytes{pod_name="unknown"} > 1e9

# Memory leak detection
deriv(loxilb_agent_cuda_active_alloc_bytes[5m]) > 1000000

# Process churn (new processes appearing)
changes(count(loxilb_agent_process_gpu_memory_bytes) by (instance, device_id)[5m])
```

---

## Metric Type Reference

- **Gauge**: Instantaneous value (can go up or down)
- **Counter**: Cumulative value (only increases, use `rate()` or `increase()`)
- **Histogram**: Distribution with quantiles (use `histogram_quantile()`)

---

## Troubleshooting

### No Data in Dashboards

1. **Check agent is running:**
   ```bash
   systemctl status loxilb-agent
   curl http://gpu.loxilb.io:11111/metrics | grep loxilb_agent
   ```

2. **Verify eBPF probes attached:**
   ```bash
   journalctl -u loxilb-agent | grep "Attached.*uprobe"
   ```

3. **Check for errors:**
   ```bash
   journalctl -u loxilb-agent -p err
   ```

### Missing Metrics

| Issue | Possible Cause | Solution |
|-------|----------------|----------|
| No `ebpf_kernel_launches` | Process started before agent | Restart vLLM |
| No `cuda_alloc_*` | PyTorch pre-allocated memory | Expected - use sync metrics |
| No `kernel_execution_time_seconds_bucket` | Data source retired in Phase 1; metric name is still registered but emits zeros | Awaiting Phase 2.1 — data source will be restored via a kernel-uprobe path |
| No vLLM metrics | vLLM marker library not injected | Check vLLM startup logs for libvllm_markers.so |

### Zero Values

| Metric | Why Zero | Fix |
|--------|----------|-----|
| `cuda_total_alloc_bytes` | vLLM started before agent | Restart vLLM or wait for new allocations |
| `ebpf_kernel_launches` | vLLM using CUDA graphs | **FIXED** - now tracks `cudaGraphLaunch` |
| `kv_cache_hit_ratio` | No cache sharing | Enable prefix caching in vLLM |

---

## Version History

- **v1.0** (2026-02-11): Initial comprehensive metrics documentation
- Added CUDA graph launch tracking (`cudaGraphLaunch`, `cudaGraphLaunch_ptsz`)
- Fixed dashboard queries to use sync duration as kernel execution proxy

---

## See Also

- [Grafana Dashboard Guide](../monitoring/README.md)
- [CUDA Kernel Tracking](CUDA_ALLOCATION_TRACKING.md)
- [vLLM Marker Integration](VLLM_MARKER_SYNC_ANALYSIS.md)
- [Prometheus Query Examples](../monitoring/prometheus/alerts.yml)
