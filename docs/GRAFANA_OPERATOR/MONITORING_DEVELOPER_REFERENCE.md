# Monitoring Developer Reference

## Document Version
- **Version**: 1.0.0
- **Created**: 2026-02-05
- **Status**: Production Reference
- **Audience**: Developers and Engineers implementing new metrics

---

## Overview

This document provides a comprehensive reference for developers and engineers working with the loxilb-ebpf-agent monitoring infrastructure. It covers:
1. **Architecture**: How metrics flow from data sources to visualization
2. **Implementation Patterns**: How to add new metrics following existing patterns
3. **Troubleshooting**: Common issues and debugging techniques

---

## 1. Monitoring Architecture

### 1.1 Data Flow Overview

```
┌─────────────────────────────────────────────────────────────────────────────────┐
│                          loxilb-ebpf-agent GPU Node                             │
│                                                                                 │
│  ┌─────────────────────┐    ┌─────────────────────┐    ┌────────────────────┐   │
│  │   Data Sources      │    │   Go Control Plane  │    │ Prometheus Export  │   │
│  │                     │    │                     │    │                    │   │
│  │  ┌───────────────┐  │    │  ┌───────────────┐  │    │  /metrics endpoint │   │
│  │  │ eBPF Maps     │──┼───▶│  │ GPUMonitor    │──┼───▶│  :9090             │   │
│  │  │ (CUDA uprobe) │  │    │  │               │  │    │                    │   │
│  │  └───────────────┘  │    │  │ collectAnd-   │  │    │  prometheus.       │   │
│  │                     │    │  │ Process()     │  │    │  client_golang     │   │
│  │  ┌───────────────┐  │    │  │               │  │    │                    │   │
│  │  │ NVML API      │──┼───▶│  │ UpdateMetrics │  │    └─────────┬──────────┘   │
│  │  │ (GPU device)  │  │    │  │ ()            │  │              │              │
│  │  └───────────────┘  │    │  └───────────────┘  │              │              │
│  │                     │    │                     │              │              │
│  │  ┌───────────────┐  │    │  ┌───────────────┐  │              │              │
│  │  │ vLLM Phase    │──┼───▶│  │ VLLMMetrics-  │──┼──────────────┤              │
│  │  │ BPF Maps      │  │    │  │ Exporter      │  │              │              │
│  │  └───────────────┘  │    │  └───────────────┘  │              │              │
│  └─────────────────────┘    └─────────────────────┘              │              │
│                                                                  │              │
└──────────────────────────────────────────────────────────────────┼──────────────┘
                                                                   │
                                                                   ▼
┌─────────────────────────────────────────────────────────────────────────────────┐
│                            Monitoring Stack                                     │
│                                                                                 │
│  ┌─────────────────────┐    ┌─────────────────────┐    ┌────────────────────┐   │
│  │ Prometheus :9091    │    │ Grafana :3000       │    │ Alertmanager :9093 │   │
│  │                     │    │                     │    │                    │   │
│  │ • Scrape /metrics   │───▶│ • 5 Dashboards      │    │ • Alert rules      │   │
│  │ • 5s interval       │    │ • Custom queries    │    │ • Notification     │   │
│  │ • Recording rules   │    │ • Annotations       │    │   channels         │   │
│  │ • Alert evaluation  │───▶│                     │───▶│                    │   │
│  └─────────────────────┘    └─────────────────────┘    └────────────────────┘   │
│                                                                                 │
└─────────────────────────────────────────────────────────────────────────────────┘
```

### 1.2 Component Responsibilities

| Component | File | Responsibility |
|-----------|------|----------------|
| `GPUMonitor` | `pkg/gpumon/monitor.go` | Orchestrates all monitors, periodic collection |
| `prometheusExporterImpl` | `pkg/gpumon/prometheus.go` | Core GPU metrics Prometheus export |
| `VLLMMetricsExporter` | `pkg/gpumon/vllm_metrics.go` | vLLM phase detection metrics export |
| `CommonMetrics` | `pkg/aimon/common/metrics_registry.go` | Framework-agnostic AI metrics |
| `VLLMMetrics` | `pkg/aimon/common/metrics_registry.go` | vLLM-specific metrics schema |

---

## 2. Existing Metrics Implementation

### 2.1 Core GPU Metrics (prometheus.go)

The core Prometheus exporter (`pkg/gpumon/prometheus.go`) provides:

#### GPU Device Metrics (NVML-sourced)
| Metric Name | Type | Labels | Description |
|-------------|------|--------|-------------|
| `gpu_agent_gpu_temperature_celsius` | Gauge | device_id, device_name | GPU temperature |
| `gpu_agent_gpu_power_usage_milliwatts` | Gauge | device_id, device_name | Power consumption |
| `gpu_agent_gpu_memory_total_bytes` | Gauge | device_id, device_name | Total VRAM |
| `gpu_agent_gpu_memory_used_bytes` | Gauge | device_id, device_name | Used VRAM |
| `gpu_agent_gpu_memory_free_bytes` | Gauge | device_id, device_name | Free VRAM |
| `gpu_agent_gpu_utilization_percent` | Gauge | device_id, device_name | GPU utilization |
| `gpu_agent_gpu_memory_utilization_percent` | Gauge | device_id, device_name | Memory utilization |
| `gpu_agent_gpu_throttling` | Gauge | device_id, device_name | Throttling state |
| `gpu_agent_gpu_clock_sm_mhz` | Gauge | device_id, device_name | SM clock speed |
| `gpu_agent_gpu_clock_memory_mhz` | Gauge | device_id, device_name | Memory clock |
| `gpu_agent_gpu_ecc_errors_total` | Counter | device_id, device_name | ECC error count |

#### Process Metrics (eBPF-sourced)
| Metric Name | Type | Labels | Description |
|-------------|------|--------|-------------|
| `gpu_agent_process_gpu_memory_bytes` | Gauge | pid, device_id, pod_name, namespace | Per-process GPU memory |
| `gpu_agent_ebpf_kernel_launches` | Gauge | pid, device_id, pod_name, namespace | CUDA kernel launches |
| `gpu_agent_cuda_total_alloc_bytes` | Gauge | pid, device_id, pod_name, namespace | Cumulative allocations |
| `gpu_agent_cuda_active_alloc_bytes` | Gauge | pid, device_id, pod_name, namespace | Current allocations |
| `gpu_agent_cuda_memcpy_h2d_bytes` | Gauge | pid, device_id, pod_name, namespace | Host-to-Device transfers |
| `gpu_agent_cuda_memcpy_d2h_bytes` | Gauge | pid, device_id, pod_name, namespace | Device-to-Host transfers |
| `gpu_agent_cuda_sync_count` | Gauge | pid, device_id, pod_name, namespace | Synchronization calls |
| `gpu_agent_cuda_sync_duration_total_ns` | Gauge | pid, device_id, pod_name, namespace | Sync duration |

#### Health Score Metrics
| Metric Name | Type | Labels | Description |
|-------------|------|--------|-------------|
| `gpu_agent_gpu_health_score_overall` | Gauge | device_id, device_name, recommendation | Composite health (0.0-1.0) |
| `gpu_agent_gpu_health_score_temperature` | Gauge | device_id, device_name | Temperature factor |
| `gpu_agent_gpu_health_score_memory` | Gauge | device_id, device_name | Memory factor |
| `gpu_agent_gpu_health_score_utilization` | Gauge | device_id, device_name | Utilization factor |

### 2.2 vLLM Phase Detection Metrics (vllm_metrics.go)

The vLLM metrics exporter (`pkg/gpumon/vllm_metrics.go`) provides inference phase metrics:

| Metric Name | Type | Labels | Description |
|-------------|------|--------|-------------|
| `gpu_agent_vllm_phase_invocations_total` | Gauge | phase | Total phase invocations |
| `gpu_agent_vllm_phase_duration_total_ns` | Gauge | phase | Total phase duration |
| `gpu_agent_vllm_phase_duration_avg_ns` | Gauge | phase | Average duration |
| `gpu_agent_vllm_phase_duration_min_ns` | Gauge | phase | Minimum duration |
| `gpu_agent_vllm_phase_duration_max_ns` | Gauge | phase | Maximum duration |
| `gpu_agent_vllm_phase_duration_p50_us` | Gauge | phase | P50 latency |
| `gpu_agent_vllm_phase_duration_p95_us` | Gauge | phase | P95 latency |
| `gpu_agent_vllm_phase_duration_p99_us` | Gauge | phase | P99 latency |
| `gpu_agent_vllm_phase_grid_size_avg` | Gauge | phase | Average grid size |
| `gpu_agent_vllm_phase_invocations_rate` | Gauge | phase | Invocations per second |
| `gpu_agent_vllm_phase_histogram` | Gauge | phase, bucket | Duration histogram |

**Note**: vLLM metrics use `phase` label with values: `prefill`, `decode`

### 2.3 Integration Status

**Current Integration Chain:**

```
main.go
  └─► gpumon.NewGPUMonitor(opts)
        ├─► NewPrometheusExporter()  → prometheus.go metrics ✅
        ├─► NewEBPFMonitor()         → CUDA uprobe stats ✅
        ├─► NewNVMLMonitor()         → Device metrics ✅
        └─► NewVLLMHelloMonitor()    → vllm hello verification ✅
            or NewVLLMMarkerMonitor()→ vllm production markers ✅

GPUMonitor.monitorLoop()
  └─► collectAndProcess()
        ├─► nvmlMon.GetDeviceStats()
        ├─► ebpfMon.GetProcessStats()
        ├─► ebpfMon.GetCUDAUprobeStats()
        └─► exporter.UpdateMetrics(gpuMetrics, processMetrics, kernelMetrics, cudaStats)
```

**VLLMMetricsExporter** (vllm_metrics.go) is a **standalone exporter** that:
- Creates its own Prometheus metrics with `gpu_agent_vllm_*` namespace
- Registers metrics directly with `prometheus.MustRegister()` in `initMetrics()`
- Provides `Register()` and `Unregister()` methods for lifecycle management
- Updates metrics via `Update()` method which fetches from `VLLMPhaseMonitor`

**Integration Points:**
1. VLLMMetricsExporter.Register() must be called to register with Prometheus
2. VLLMMetricsExporter.Update() must be called periodically (e.g., in monitor loop)
3. VLLMMetricsExporter.Unregister() should be called on shutdown

---

## 3. Adding New Metrics

### 3.1 Step-by-Step Process

#### Step 1: Define Metric in Exporter

Add the metric field to the exporter struct:

```go
// pkg/gpumon/prometheus.go (for core metrics)
// or pkg/gpumon/vllm_metrics.go (for vLLM metrics)
// or pkg/gpumon/new_feature_metrics.go (for new feature)

type MyFeatureMetricsExporter struct {
    monitor   *MyFeatureMonitor
    namespace string

    // Add new metric fields
    myNewMetric      *prometheus.GaugeVec
    myCounterMetric  *prometheus.CounterVec
    myHistogram      *prometheus.HistogramVec
}
```

#### Step 2: Initialize Metric in initMetrics()

```go
func (e *MyFeatureMetricsExporter) initMetrics() {
    ns := e.namespace

    e.myNewMetric = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Namespace: ns,
            Name:      "my_new_metric",
            Help:      "Description of the metric and its unit",
        },
        []string{"label1", "label2"},  // Label names
    )

    e.myCounterMetric = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Namespace: ns,
            Name:      "my_counter_total",
            Help:      "Total count of something",
        },
        []string{"label1"},
    )

    e.myHistogram = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Namespace: ns,
            Name:      "my_duration_seconds",
            Help:      "Duration in seconds",
            Buckets:   prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~30s
        },
        []string{"operation"},
    )
}
```

#### Step 3: Register Metrics

```go
func (e *MyFeatureMetricsExporter) Register() error {
    collectors := []prometheus.Collector{
        e.myNewMetric,
        e.myCounterMetric,
        e.myHistogram,
    }

    for _, c := range collectors {
        if err := prometheus.Register(c); err != nil {
            // Handle already registered error gracefully
            if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
                return fmt.Errorf("failed to register metric: %w", err)
            }
        }
    }
    return nil
}
```

#### Step 4: Update Metrics

```go
func (e *MyFeatureMetricsExporter) Update() error {
    // Fetch data from your monitor
    data, err := e.monitor.GetData()
    if err != nil {
        return err
    }

    // Update Gauge metrics
    e.myNewMetric.WithLabelValues("value1", "value2").Set(data.SomeValue)

    // Update Counter metrics (use Add for increments)
    e.myCounterMetric.WithLabelValues("value1").Add(data.IncrementAmount)

    // Update Histogram metrics
    e.myHistogram.WithLabelValues("operation_name").Observe(data.DurationSeconds)

    return nil
}
```

#### Step 5: Integrate with GPUMonitor

Add initialization in `monitor.go`:

```go
// In NewGPUMonitor()
if opts.EnableMyFeature {
    myFeatureMon, err := NewMyFeatureMonitor(opts)
    if err != nil {
        logrus.Warnf("Failed to create MyFeature monitor: %v", err)
    } else {
        monitor.myFeatureMon = myFeatureMon

        // Create and register metrics exporter
        monitor.myFeatureMetrics = NewMyFeatureMetricsExporter(myFeatureMon, "gpu_agent")
        if err := monitor.myFeatureMetrics.Register(); err != nil {
            logrus.Warnf("Failed to register MyFeature metrics: %v", err)
        }
    }
}

// In collectAndProcess() loop
if g.myFeatureMetrics != nil {
    if err := g.myFeatureMetrics.Update(); err != nil {
        logrus.WithError(err).Warn("Failed to update MyFeature metrics")
    }
}
```

### 3.2 Metric Type Selection Guide

| Scenario | Metric Type | Example |
|----------|-------------|---------|
| Current value that can go up/down | Gauge | Memory usage, temperature |
| Cumulative count (always increases) | Counter | Total requests, errors |
| Distribution of values | Histogram | Latency, request sizes |
| Snapshot counts (from eBPF maps) | Gauge | Per-process stats |

### 3.3 Label Best Practices

1. **Keep label cardinality low**: Avoid high-cardinality labels (like request IDs)
2. **Use consistent names**: Follow existing patterns (`device_id`, `pod_name`, `namespace`)
3. **PID handling**: Delete metrics when processes exit to prevent label explosion

```go
// Example: PID cleanup pattern from prometheus.go
currentPIDs := make(map[string]bool)
for pid := range processMetrics {
    pidKey := fmt.Sprintf("%d_%d", pid, deviceID)
    currentPIDs[pidKey] = true
}

// Delete stale PIDs
for oldKey := range e.activePIDs {
    if !currentPIDs[oldKey] {
        parts := strings.Split(oldKey, "_")
        e.myMetric.DeleteLabelValues(parts[0], parts[1], "unknown", "unknown")
    }
}
e.activePIDs = currentPIDs
```

---

## 4. Grafana Dashboard Development

### 4.1 Dashboard Location

Dashboards are stored in: `monitoring/grafana/dashboards/`

| Dashboard File | Purpose |
|----------------|---------|
| `gpu-overview.json` | Fleet-wide GPU health summary |
| `gpu-processes.json` | Per-process GPU usage details |
| `gpu-troubleshooting.json` | Debugging and diagnostics |
| `gpu-capacity-planning.json` | Resource planning and trends |
| `gpu-slo.json` | SLO/SLI monitoring |

### 4.2 Adding Panels for New Metrics

1. **Export existing dashboard** from Grafana UI (Share → Export → Save to file)
2. **Edit JSON** to add new panel:

```json
{
  "panels": [
    {
      "title": "My New Metric",
      "type": "graph",
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 24 },
      "targets": [
        {
          "expr": "gpu_agent_my_new_metric{device_id=~\"$device\"}",
          "legendFormat": "Device {{device_id}}",
          "refId": "A"
        }
      ],
      "yaxes": [
        { "label": "Value", "format": "short" }
      ]
    }
  ]
}
```

3. **Import updated dashboard** to `monitoring/grafana/dashboards/`

### 4.3 Common PromQL Patterns

```promql
# Rate of counter over 5 minutes
rate(gpu_agent_my_counter_total[5m])

# Average over time window
avg_over_time(gpu_agent_my_gauge[1h])

# Percentile from histogram
histogram_quantile(0.95, rate(gpu_agent_my_duration_seconds_bucket[5m]))

# Group by label
sum by (device_id) (gpu_agent_my_metric)

# Filter by label
gpu_agent_my_metric{namespace="production"}
```

---

## 5. Alerting Configuration

### 5.1 Alert Rules Location

Alert rules are defined in: `monitoring/prometheus/alerts/`

### 5.2 Alert Rule Structure

```yaml
# monitoring/prometheus/alerts/my_feature_alerts.yml
groups:
  - name: my_feature_alerts
    rules:
      - alert: MyFeatureHighValue
        expr: gpu_agent_my_new_metric > 100
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High value detected on {{ $labels.device_id }}"
          description: "Value is {{ $value }}, threshold is 100"

      - alert: MyFeatureCritical
        expr: gpu_agent_my_new_metric > 200
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "Critical value on {{ $labels.device_id }}"
```

### 5.3 Testing Alerts

```bash
# Validate alert rules syntax
promtool check rules monitoring/prometheus/alerts/*.yml

# Test alerting with Prometheus
curl -X POST http://localhost:9091/-/reload
```

---

## 6. Troubleshooting Guide

### 6.1 Metrics Not Appearing

**Symptom**: New metrics not showing in `/metrics` endpoint

**Checklist**:
1. ✅ Metric registered with `prometheus.Register()` or `prometheus.MustRegister()`
2. ✅ Exporter's `Register()` method called during initialization
3. ✅ Exporter's `Update()` method called in monitor loop
4. ✅ No registration errors in logs

**Debug Command**:
```bash
# Check if metric is registered
curl -s http://localhost:9090/metrics | grep my_new_metric
```

### 6.2 Prometheus Not Scraping

**Symptom**: Metrics exist on agent but not in Prometheus

**Checklist**:
1. ✅ Agent endpoint reachable: `curl http://<agent-ip>:9090/metrics`
2. ✅ Prometheus target status: Prometheus UI → Status → Targets
3. ✅ Scrape config in `monitoring/prometheus/prometheus.yml`

**prometheus.yml verification**:
```yaml
scrape_configs:
  - job_name: 'loxilb-agent'
    static_configs:
      - targets: ['<agent-ip>:9090']
    scrape_interval: 5s
```

### 6.3 Grafana Dashboard Issues

**Symptom**: Dashboard shows "No Data"

**Checklist**:
1. ✅ Prometheus data source configured in Grafana
2. ✅ Query syntax correct (check in Explore tab)
3. ✅ Time range includes data
4. ✅ Variable selectors match label values

**Debug in Grafana**:
1. Open Explore tab
2. Select Prometheus data source
3. Run raw query: `{__name__=~"gpu_agent_.*"}`

### 6.4 Memory/Cardinality Issues

**Symptom**: High memory usage, slow queries

**Checklist**:
1. ✅ Delete stale PID metrics on process exit
2. ✅ Avoid high-cardinality labels
3. ✅ Check series count: `prometheus_tsdb_head_series`

**Cardinality check**:
```promql
# Count series per metric
count by (__name__) ({__name__=~"gpu_agent_.*"})
```

### 6.5 Common Log Patterns

```bash
# Agent logs
journalctl -u loxilb-agent -f | grep -E "(Prometheus|metrics|exporter)"

# Look for registration errors
grep -i "register\|metric" /var/log/loxilb-agent.log

# Check scrape status
curl -s http://localhost:9091/api/v1/targets | jq '.data.activeTargets'
```

---

## 7. Quick Reference

### 7.1 File Locations

| Purpose | Location |
|---------|----------|
| Core GPU metrics | `pkg/gpumon/prometheus.go` |
| vLLM phase metrics | `pkg/gpumon/vllm_metrics.go` |
| AI framework metrics | `pkg/aimon/common/metrics_registry.go` |
| Monitor orchestration | `pkg/gpumon/monitor.go` |
| Prometheus config | `monitoring/prometheus/prometheus.yml` |
| Alert rules | `monitoring/prometheus/alerts/` |
| Grafana dashboards | `monitoring/grafana/dashboards/` |
| Docker compose | `monitoring/docker-compose.yml` |

### 7.2 Metric Naming Convention

```
<namespace>_<subsystem>_<metric_name>_<unit>

Examples:
gpu_agent_gpu_temperature_celsius
gpu_agent_cuda_alloc_count
gpu_agent_vllm_phase_duration_p95_us
```

### 7.3 Common Commands

```bash
# Start monitoring stack
cd monitoring && docker-compose up -d

# Check Prometheus targets
curl http://localhost:9091/api/v1/targets

# Query metrics
curl 'http://localhost:9091/api/v1/query?query=gpu_agent_gpu_temperature_celsius'

# Reload Prometheus config
curl -X POST http://localhost:9091/-/reload

# Access Grafana
open http://localhost:3000  # admin/admin default
```

### 7.4 Development Workflow

```
1. Add metric definition  → pkg/gpumon/*_metrics.go
2. Initialize in init()   → NewXxxVec() + prometheus.MustRegister()
3. Update in loop         → exporter.Update() called from collectAndProcess()
4. Add dashboard panel    → monitoring/grafana/dashboards/*.json
5. Add alert rule         → monitoring/prometheus/alerts/*.yml
6. Test locally           → curl localhost:9090/metrics | grep new_metric
7. Verify in Grafana      → Explore → query metric
```

---

## 8. References

- [Prometheus Go Client Documentation](https://pkg.go.dev/github.com/prometheus/client_golang/prometheus)
- [Grafana Dashboard JSON Model](https://grafana.com/docs/grafana/latest/dashboards/json-model/)
- [PromQL Query Language](https://prometheus.io/docs/prometheus/latest/querying/basics/)
- Project Documentation:
  - `docs/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md`
  - `docs/VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md`
  - `monitoring/README.md`
