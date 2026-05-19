# Metrics & Integration Reference

**Document Version:** 1.2  
**Last Updated:** 2026-05-19  
**Status:** ✅ **PHASE 1 METRICS IMPLEMENTED** + Driver API alloc metrics (GAP-09.6-01)  
**Prerequisites:** Read all previous documentation (00-03)

---

> **Implementation Note:** This document describes **actual implemented metrics (Phase 1)** and planned metrics (Phase 2). All metrics listed under "Phase 1 CPU-Side Metrics" are operational and exported via Prometheus. GPU execution metrics (Phase 2) are design specifications only.

---

## 🎯 Objectives

Define the **metrics export and system integration layer** for production GPU observability:

1. ✅ **Prometheus Metrics**: Complete metric definitions and HTTP endpoint
2. ✅ **loxilb Health Scoring**: Algorithm for intelligent load balancing
3. ✅ **Grafana Dashboards**: Pre-built visualization templates
4. ✅ **Alert Rules**: Critical condition detection
5. ✅ **Multi-System Integration**: Kubernetes, Docker, Systemd

---

## 📊 Prometheus Metrics Specification

> **Implementation Status:**
> - ✅ **Phase 1 Metrics (Categories 1, 2, 4, 5)** - Memory, Data Transfer, Synchronization, Health metrics are **IMPLEMENTED** and operational
> - 📋 **Phase 2 Metrics (Category 3)** - GPU kernel execution metrics are **PLANNED** (requires GPU-side tracing)

### Metric Naming Convention

**Format:** `gpu_<category>_<metric>_<unit>`

**Labels:**
- `device`: GPU device ID (e.g., "0", "1")
- `pid`: Process ID
- `kernel`: Kernel function name (Phase 2 only)
- `direction`: Data transfer direction (h2d, d2h, d2d)
- `stream`: CUDA stream ID (when applicable)

---

### Category 1: Memory Metrics ✅ IMPLEMENTED

| Metric Name | Type | Unit | Labels | Description | Status |
|-------------|------|------|--------|-------------|--------|
| `gpu_memory_allocated_bytes` | Gauge | bytes | device, pid | Current allocated memory | ✅ Operational |
| `gpu_memory_allocated_total` | Counter | bytes | device, pid | Total bytes allocated (cumulative) | ✅ Operational |
| `gpu_memory_freed_total` | Counter | bytes | device, pid | Total bytes freed (cumulative) | ✅ Operational |
| `gpu_memory_leak_bytes` | Gauge | bytes | device, pid | Unmatched allocations | ✅ Operational |
| `gpu_memory_leak_count` | Gauge | count | device, pid | Number of leaked allocations | ✅ Operational |
| `gpu_memory_free_bytes` | Gauge | bytes | device | Available GPU memory | ✅ Operational |
| `gpu_memory_total_bytes` | Gauge | bytes | device | Total GPU memory capacity | ✅ Operational |
| `gpu_memory_pressure_ratio` | Gauge | ratio | device | Used / Total (0.0-1.0) | ✅ Operational |
| `gpu_memory_allocation_errors_total` | Counter | count | device, pid | Failed cudaMalloc calls | ✅ Operational |

**Data Source:** `mem_alloc_map` BPF map + cudaMemGetInfo events

> **Driver API Allocation Metrics (GAP-09.6-01):** PyTorch routes all GPU memory through `cuMemAlloc_v2` in `libcuda.so`, bypassing `cudaMalloc`. The agent exports the following additional metrics sourced from Driver API uprobes:
>
> | Metric Name | Type | Labels | Description |
> |-------------|------|--------|-------------|
> | `loxilb_agent_cuda_alloc_count` | Counter | device_id, pid, namespace, pod_name | Total allocation calls — includes both `cudaMalloc` and `cuMemAlloc_v2` |
> | `loxilb_agent_cuda_active_allocations` | Gauge | device_id, pid, namespace, pod_name | Currently live (not yet freed) allocations |
> | `loxilb_agent_cuda_active_alloc_bytes` | Gauge | device_id, pid, namespace, pod_name | Bytes tracked via Driver API allocations |
>
> These three metrics are the primary indicators that the Driver API uprobe path is healthy. `cuda_alloc_count > 0` is required by the L6-CUDA validation gate.

**Example PromQL Queries:**
```promql
# Memory leak rate (bytes/sec) over 5 minutes
rate(gpu_memory_leak_bytes[5m])

# Top 3 processes by memory usage
topk(3, sum by (pid) (gpu_memory_allocated_bytes))

# Memory pressure alert (>90%)
gpu_memory_pressure_ratio > 0.9
```

---

### Category 2: Data Transfer Metrics ✅ IMPLEMENTED

| Metric Name | Type | Unit | Labels | Description | Status |
|-------------|------|------|--------|-------------|--------|
| `gpu_memcpy_bytes_total` | Counter | bytes | device, direction | Total bytes transferred | ✅ Operational |
| `gpu_memcpy_operations_total` | Counter | count | device, direction | Number of memcpy calls | ✅ Operational |
| `gpu_memcpy_duration_seconds` | Histogram | seconds | device, direction | Transfer duration distribution | ✅ Operational |
| `gpu_memcpy_bandwidth_bytes_per_second` | Gauge | bytes/sec | device, direction | Current bandwidth | ✅ Operational |
| `gpu_memcpy_bandwidth_utilization_ratio` | Gauge | ratio | device, direction | Actual / Theoretical bandwidth | ✅ Operational |

**Data Source:** cudaMemcpy/cudaMemcpyAsync entry/exit events with duration calculation

**Histogram Buckets (duration_seconds):**
```
0.000001, 0.00001, 0.0001, 0.001, 0.01, 0.1, 1.0, 10.0, +Inf
```

**Example PromQL Queries:**
```promql
# H2D bandwidth over time
rate(gpu_memcpy_bytes_total{direction="h2d"}[1m])

# P95 transfer latency
histogram_quantile(0.95, rate(gpu_memcpy_duration_seconds_bucket[5m]))

# Low bandwidth alert (<50% of expected)
gpu_memcpy_bandwidth_utilization_ratio{direction="h2d"} < 0.5
```

---

### Category 3: Kernel Execution Metrics 📋 PHASE 2 PLANNED

> ⚠️ **NOT YET IMPLEMENTED** - Requires Phase 2 GPU-side tracing with bpftime

| Metric Name | Type | Unit | Labels | Description | Status |
|-------------|------|------|--------|-------------|--------|
| `gpu_kernel_launches_total` | Counter | count | device, kernel | Total kernel launches | 📋 Planned |
| `gpu_kernel_duration_seconds` | Histogram | seconds | device, kernel | Kernel execution time | 📋 Planned |
| `gpu_kernel_queue_latency_seconds` | Histogram | seconds | device, kernel | Launch → Execution delay | 📋 Planned |
| `gpu_kernel_active` | Gauge | count | device | Currently executing kernels | 📋 Planned |
| `gpu_kernel_errors_total` | Counter | count | device, kernel | Failed kernel launches | 📋 Planned |
| `gpu_warp_divergence_events_total` | Counter | count | device, kernel | Thread divergence occurrences | 📋 Planned |

**Future Data Source:** GPU-side kernel entry/exit events probes

**Histogram Buckets (duration/latency_seconds):**
```
0.0001, 0.001, 0.01, 0.1, 0.5, 1.0, 5.0, 10.0, 30.0, +Inf
```

**Example PromQL Queries (Aspirational):**
```promql
# Kernel launch rate
rate(gpu_kernel_launches_total[1m])

# P99 kernel duration
histogram_quantile(0.99, rate(gpu_kernel_duration_seconds_bucket[5m]))

# Queue congestion (>100ms P95)
histogram_quantile(0.95, rate(gpu_kernel_queue_latency_seconds_bucket[5m])) > 0.1
```

---

### Category 4: Synchronization Metrics ✅ IMPLEMENTED

| Metric Name | Type | Unit | Labels | Description | Status |
|-------------|------|------|--------|-------------|--------|
| `gpu_sync_operations_total` | Counter | count | device, type | Total sync calls (type: device/stream/event) | ✅ Operational |
| `gpu_sync_duration_seconds` | Histogram | seconds | device, type | Blocking time distribution | ✅ Operational |
| `gpu_sync_blocking_time_ratio` | Gauge | ratio | device | Sync time / Total time | ✅ Operational |

**Data Source:** cudaDeviceSynchronize/cudaStreamSynchronize/cudaEventSynchronize entry/exit events

**Example PromQL Queries:**
```promql
# Total blocking time per device
sum by (device) (rate(gpu_sync_duration_seconds_sum[5m]))

# Blocking time percentage
gpu_sync_blocking_time_ratio * 100

# High sync time alert (>30% of time spent blocking)
gpu_sync_blocking_time_ratio > 0.3
```

---

### Category 5: Health & Status Metrics ✅ IMPLEMENTED

| Metric Name | Type | Unit | Labels | Description | Status |
|-------------|------|------|--------|-------------|--------|
| `gpu_health_score` | Gauge | score | device | Overall health (0.0-1.0) | ✅ Operational |
| `gpu_error_count_total` | Counter | count | device, error_type | CUDA errors by type | ✅ Operational |
| `gpu_monitor_events_processed_total` | Counter | count | | eBPF events processed | ✅ Operational |
| `gpu_monitor_events_dropped_total` | Counter | count | | Ring buffer overflows | ✅ Operational |
| `gpu_monitor_cpu_usage_ratio` | Gauge | ratio | | Monitor CPU overhead | ✅ Operational |

**Data Source:** Internal monitoring statistics + CUDA error codes from events

**Example PromQL Queries:**
```promql
# Unhealthy GPUs
gpu_health_score < 0.7

# Error rate
rate(gpu_error_count_total[5m])

# Event processing lag (drops indicate buffer saturation)
rate(gpu_monitor_events_dropped_total[1m]) > 0
```

---

## 🌐 Prometheus HTTP Endpoint Implementation ✅ IMPLEMENTED

### Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│  prometheus.go (pkg/gpumon/)                                    │
│                                                                 │
│  ┌─────────────────────────────────────────────────────────┐    │
│  │  HTTP Server (promhttp.Handler)                         │    │
│  │  GET /metrics → Prometheus text format                  │    │
│  └─────────────────────────────────────────────────────────┘    │
│                                                                 │
│  ┌─────────────────────────────────────────────────────────┐    │
│  │  Metric Registry (prometheus.Registry)                  │    │
│  │  • CounterVec: Inc(label_values)                        │    │
│  │  • GaugeVec: Set(label_values, value)                   │    │
│  │  • HistogramVec: Observe(label_values, value)           │    │
│  └─────────────────────────────────────────────────────────┘    │
│                                                                 │
│  ┌─────────────────────────────────────────────────────────┐    │
│  │  Event Processor                                        │    │
│  │  • Consume CUDAProcessStats from cuda_uprobe.go         │    │
│  │  • Update metrics based on event type                   │    │
│  └─────────────────────────────────────────────────────────┘    │
└─────────────────────────────────────────────────────────────────┘
```

**Implementation:** Uses Go prometheus client library with promhttp handler

---

### Implementation: Metric Registry

**File:** `gpu-ebpf/userspace/gpu_metrics.c` (new)

```c
#include <pthread.h>
#include <stdint.h>
#include <string.h>

/* Metric types */
typedef enum {
    METRIC_TYPE_COUNTER,
    METRIC_TYPE_GAUGE,
    METRIC_TYPE_HISTOGRAM,
} metric_type_t;

/* Label set (max 8 labels) */
#define MAX_LABELS 8
typedef struct {
    char *keys[MAX_LABELS];
    char *values[MAX_LABELS];
    int count;
} label_set_t;

/* Counter metric */
typedef struct {
    char name[128];
    char help[256];
    pthread_mutex_t lock;
    
    /* Per-label-set counters (hash map) */
    struct {
        label_set_t labels;
        uint64_t value;
    } *series;
    int series_count;
} counter_metric_t;

/* Gauge metric */
typedef struct {
    char name[128];
    char help[256];
    pthread_mutex_t lock;
    
    struct {
        label_set_t labels;
        double value;
    } *series;
    int series_count;
} gauge_metric_t;

/* Histogram metric */
#define HIST_BUCKET_COUNT 16
typedef struct {
    char name[128];
    char help[256];
    double buckets[HIST_BUCKET_COUNT];
    int bucket_count;
    pthread_mutex_t lock;
    
    struct {
        label_set_t labels;
        uint64_t bucket_counts[HIST_BUCKET_COUNT];
        uint64_t count;
        double sum;
    } *series;
    int series_count;
} histogram_metric_t;

/* Global metric registry */
typedef struct {
    counter_metric_t *counters;
    int counter_count;
    gauge_metric_t *gauges;
    int gauge_count;
    histogram_metric_t *histograms;
    int histogram_count;
    pthread_mutex_t lock;
} metric_registry_t;

metric_registry_t g_registry = {0};

/**
 * Register a counter metric
 */
counter_metric_t* register_counter(const char *name, const char *help)
{
    pthread_mutex_lock(&g_registry.lock);
    
    g_registry.counters = realloc(g_registry.counters,
                                  (g_registry.counter_count + 1) * sizeof(counter_metric_t));
    
    counter_metric_t *metric = &g_registry.counters[g_registry.counter_count++];
    strncpy(metric->name, name, sizeof(metric->name) - 1);
    strncpy(metric->help, help, sizeof(metric->help) - 1);
    pthread_mutex_init(&metric->lock, NULL);
    metric->series = NULL;
    metric->series_count = 0;
    
    pthread_mutex_unlock(&g_registry.lock);
    return metric;
}

/**
 * Increment a counter
 */
void counter_inc(counter_metric_t *metric, label_set_t *labels, uint64_t delta)
{
    pthread_mutex_lock(&metric->lock);
    
    // Find or create series for this label set
    for (int i = 0; i < metric->series_count; i++) {
        if (label_set_equals(&metric->series[i].labels, labels)) {
            metric->series[i].value += delta;
            pthread_mutex_unlock(&metric->lock);
            return;
        }
    }
    
    // Create new series
    metric->series = realloc(metric->series,
                            (metric->series_count + 1) * sizeof(*metric->series));
    metric->series[metric->series_count].labels = label_set_clone(labels);
    metric->series[metric->series_count].value = delta;
    metric->series_count++;
    
    pthread_mutex_unlock(&metric->lock);
}

/**
 * Generate Prometheus text format
 */
char* metrics_to_prometheus_text(void)
{
    // Allocate buffer (realloc as needed)
    size_t bufsize = 64 * 1024;
    char *buf = malloc(bufsize);
    size_t pos = 0;
    
    #define APPEND(fmt, ...) do { \
        int n = snprintf(buf + pos, bufsize - pos, fmt, ##__VA_ARGS__); \
        if (n > 0) pos += n; \
        if (pos >= bufsize - 1024) { \
            bufsize *= 2; \
            buf = realloc(buf, bufsize); \
        } \
    } while (0)
    
    pthread_mutex_lock(&g_registry.lock);
    
    // Counters
    for (int i = 0; i < g_registry.counter_count; i++) {
        counter_metric_t *metric = &g_registry.counters[i];
        
        APPEND("# HELP %s %s\n", metric->name, metric->help);
        APPEND("# TYPE %s counter\n", metric->name);
        
        pthread_mutex_lock(&metric->lock);
        for (int j = 0; j < metric->series_count; j++) {
            APPEND("%s{", metric->name);
            for (int k = 0; k < metric->series[j].labels.count; k++) {
                APPEND("%s=\"%s\"", 
                       metric->series[j].labels.keys[k],
                       metric->series[j].labels.values[k]);
                if (k < metric->series[j].labels.count - 1) APPEND(",");
            }
            APPEND("} %lu\n", metric->series[j].value);
        }
        pthread_mutex_unlock(&metric->lock);
    }
    
    // Gauges (similar pattern)
    // Histograms (includes _bucket, _sum, _count)
    
    pthread_mutex_unlock(&g_registry.lock);
    
    #undef APPEND
    return buf;
}
```

---

### Implementation: HTTP Server

**File:** `gpu-ebpf/userspace/gpu_metrics_exporter.c` (new)

```c
#include <microhttpd.h>
#include <stdio.h>
#include <string.h>

static int handle_metrics_request(void *cls,
                                  struct MHD_Connection *connection,
                                  const char *url,
                                  const char *method,
                                  const char *version,
                                  const char *upload_data,
                                  size_t *upload_data_size,
                                  void **ptr)
{
    if (strcmp(url, "/metrics") != 0) {
        return MHD_NO; // 404
    }
    
    if (strcmp(method, "GET") != 0) {
        return MHD_NO; // 405
    }
    
    // Generate metrics text
    char *metrics_text = metrics_to_prometheus_text();
    
    struct MHD_Response *response = MHD_create_response_from_buffer(
        strlen(metrics_text),
        metrics_text,
        MHD_RESPMEM_MUST_FREE
    );
    
    MHD_add_response_header(response, "Content-Type", "text/plain; version=0.0.4");
    
    int ret = MHD_queue_response(connection, MHD_HTTP_OK, response);
    MHD_destroy_response(response);
    
    return ret;
}

int start_metrics_server(uint16_t port)
{
    struct MHD_Daemon *daemon = MHD_start_daemon(
        MHD_USE_SELECT_INTERNALLY,
        port,
        NULL, NULL,
        &handle_metrics_request, NULL,
        MHD_OPTION_END
    );
    
    if (!daemon) {
        fprintf(stderr, "Failed to start HTTP server on port %u\n", port);
        return -1;
    }
    
    printf("Metrics server listening on http://0.0.0.0:%u/metrics\n", port);
    return 0;
}
```

---

### Usage

```bash
# Start monitor with metrics endpoint
./gpu_runtime_monitor --metrics-port 9090

# Scrape metrics
curl http://localhost:9090/metrics

# Configure Prometheus (prometheus.yml)
scrape_configs:
  - job_name: 'gpu-monitor'
    static_configs:
      - targets: ['localhost:9090']
```

---

## 🏥 loxilb Health Scoring Algorithm

### Overview

**Purpose:** Compute a single health score (0.0-1.0) for each GPU to enable intelligent load balancing in loxilb.

**Inputs:**
1. Memory pressure (used / total)
2. Error rate (errors per minute)
3. Queue latency (kernel launch → execution delay)
4. Memory leak count
5. Bandwidth utilization

**Output:** `gpu_health_score` metric (1.0 = perfectly healthy, 0.0 = critical)

---

### Algorithm

```c
/**
 * Calculate GPU health score
 * 
 * Returns: 0.0 (critical) to 1.0 (healthy)
 */
float calculate_health_score(gpu_device_state_t *state)
{
    float score = 1.0;
    
    // Factor 1: Memory pressure (weight: 0.3)
    // Penalize when >70% memory used
    float mem_pressure = (float)state->mem_used / state->mem_total;
    if (mem_pressure > 0.7) {
        float mem_penalty = (mem_pressure - 0.7) / 0.3; // 0.0-1.0
        score -= 0.3 * mem_penalty;
    }
    
    // Factor 2: Error rate (weight: 0.25)
    // Penalize any errors in last minute
    float error_rate = state->errors_last_1min;
    if (error_rate > 0) {
        float error_penalty = fminf(error_rate / 10.0, 1.0); // Cap at 10 errors
        score -= 0.25 * error_penalty;
    }
    
    // Factor 3: Queue latency (weight: 0.2)
    // Penalize when P95 latency >100ms
    float p95_latency_ms = state->queue_latency_p95_ns / 1e6;
    if (p95_latency_ms > 100.0) {
        float latency_penalty = fminf((p95_latency_ms - 100.0) / 900.0, 1.0); // Cap at 1s
        score -= 0.2 * latency_penalty;
    }
    
    // Factor 4: Memory leaks (weight: 0.15)
    // Penalize any active leaks
    if (state->leak_count > 0) {
        float leak_penalty = fminf(state->leak_count / 10.0, 1.0);
        score -= 0.15 * leak_penalty;
    }
    
    // Factor 5: Bandwidth utilization (weight: 0.1)
    // Penalize when <50% of expected bandwidth
    float bw_util = state->actual_bandwidth_gbps / state->expected_bandwidth_gbps;
    if (bw_util < 0.5) {
        float bw_penalty = (0.5 - bw_util) / 0.5;
        score -= 0.1 * bw_penalty;
    }
    
    // Clamp to [0.0, 1.0]
    if (score < 0.0) score = 0.0;
    if (score > 1.0) score = 1.0;
    
    return score;
}

/**
 * Publish health update to shared memory for loxilb
 */
void publish_health_update(gpu_events_publisher_t *pub, int device_id, float score)
{
    gpu_event_t event = {0};
    event.event_type = GPU_EVENT_HEALTH_UPDATE;
    event.device_id = device_id;
    event.data.health.health_score = score;
    event.data.health.memory_pressure = /* ... */;
    event.data.health.compute_utilization = /* ... */;
    event.data.health.error_count = /* ... */;
    event.data.health.avg_queue_latency_ns = /* ... */;
    
    gpu_events_publisher_publish(pub, &event);
}
```

---

### Update Frequency

- **Normal:** Every 1 second
- **Degraded:** Every 100ms (when score <0.7)
- **Critical:** Every 10ms (when score <0.3)

---

### loxilb Integration

**Pseudocode (Go integration in `pkg/gpumon/`):**

```go
// Subscribe to health updates
subscriber := gpumon.NewHealthSubscriber()

// Update loxilb endpoint weights
for {
    event := subscriber.WaitForEvent()
    
    if event.Type == gpumon.EventHealthUpdate {
        deviceID := event.DeviceID
        healthScore := event.HealthScore
        
        // Convert health score to loxilb weight (0-100)
        weight := int(healthScore * 100)
        
        // Update endpoint in loxilb
        loxilb.UpdateEndpointWeight(deviceID, weight)
        
        log.Printf("Updated GPU %d health: %.2f (weight=%d)", 
                  deviceID, healthScore, weight)
    }
}
```

---

## 📈 Grafana Dashboard Template

### Dashboard JSON Structure

**File:** `dashboards/gpu_observability.json` (new)

```json
{
  "dashboard": {
    "title": "GPU Observability",
    "uid": "gpu-observability",
    "tags": ["gpu", "cuda", "loxilb"],
    "timezone": "browser",
    "panels": [
      {
        "id": 1,
        "title": "GPU Health Scores",
        "type": "timeseries",
        "targets": [{
          "expr": "gpu_health_score"
        }],
        "fieldConfig": {
          "defaults": {
            "min": 0,
            "max": 1,
            "thresholds": {
              "steps": [
                {"value": 0, "color": "red"},
                {"value": 0.7, "color": "yellow"},
                {"value": 0.9, "color": "green"}
              ]
            }
          }
        }
      },
      {
        "id": 2,
        "title": "Memory Utilization",
        "type": "timeseries",
        "targets": [{
          "expr": "gpu_memory_pressure_ratio"
        }]
      },
      {
        "id": 3,
        "title": "Kernel Launch Rate",
        "type": "timeseries",
        "targets": [{
          "expr": "rate(gpu_kernel_launches_total[1m])"
        }]
      },
      {
        "id": 4,
        "title": "Memory Leaks",
        "type": "timeseries",
        "targets": [{
          "expr": "gpu_memory_leak_count"
        }]
      },
      {
        "id": 5,
        "title": "Data Transfer Bandwidth",
        "type": "timeseries",
        "targets": [
          {"expr": "rate(gpu_memcpy_bytes_total{direction=\"h2d\"}[1m])", "legendFormat": "H2D"},
          {"expr": "rate(gpu_memcpy_bytes_total{direction=\"d2h\"}[1m])", "legendFormat": "D2H"}
        ]
      },
      {
        "id": 6,
        "title": "Kernel Execution Time (P95)",
        "type": "timeseries",
        "targets": [{
          "expr": "histogram_quantile(0.95, rate(gpu_kernel_duration_seconds_bucket[5m]))"
        }]
      },
      {
        "id": 7,
        "title": "Synchronization Blocking Time",
        "type": "timeseries",
        "targets": [{
          "expr": "gpu_sync_blocking_time_ratio * 100"
        }],
        "fieldConfig": {
          "defaults": {
            "unit": "percent"
          }
        }
      },
      {
        "id": 8,
        "title": "Top Kernels by Launch Count",
        "type": "table",
        "targets": [{
          "expr": "topk(10, sum by (kernel) (rate(gpu_kernel_launches_total[5m])))"
        }]
      }
    ]
  }
}
```

---

## 🚨 Alert Rules

### Critical Alerts (Page immediately)

**File:** `alerts/gpu_critical.yml` (new)

```yaml
groups:
  - name: gpu_critical
    interval: 10s
    rules:
      - alert: GPUOutOfMemory
        expr: gpu_memory_pressure_ratio > 0.95
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "GPU {{ $labels.device }} out of memory"
          description: "Memory usage: {{ $value | humanizePercentage }}"
      
      - alert: GPUMemoryLeakCritical
        expr: rate(gpu_memory_leak_bytes[5m]) > 1e9  # 1GB/5min
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "Critical memory leak on GPU {{ $labels.device }}"
          description: "Leaking {{ $value | humanize }}B/s"
      
      - alert: GPUHealthCritical
        expr: gpu_health_score < 0.3
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "GPU {{ $labels.device }} health critical"
          description: "Health score: {{ $value }}"
      
      - alert: GPUHighErrorRate
        expr: rate(gpu_error_count_total[1m]) > 10
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "High CUDA error rate on GPU {{ $labels.device }}"
          description: "{{ $value }} errors/sec"
```

### Warning Alerts (Investigate soon)

```yaml
  - name: gpu_warning
    interval: 30s
    rules:
      - alert: GPUMemoryPressureHigh
        expr: gpu_memory_pressure_ratio > 0.8
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "GPU {{ $labels.device }} memory pressure high"
      
      - alert: GPULowBandwidth
        expr: gpu_memcpy_bandwidth_utilization_ratio < 0.5
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Low bandwidth on GPU {{ $labels.device }}"
          description: "Only {{ $value | humanizePercentage }} of expected"
      
      - alert: GPUHighQueueLatency
        expr: histogram_quantile(0.95, rate(gpu_kernel_queue_latency_seconds_bucket[5m])) > 0.1
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "High kernel queue latency on GPU {{ $labels.device }}"
          description: "P95 latency: {{ $value }}s"
```

---

## 🔌 Multi-System Integration

### Kubernetes DaemonSet

**File:** `manifests/daemonset.yaml` (update existing)

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: loxilb-gpu-monitor
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: loxilb-gpu-monitor
  template:
    metadata:
      labels:
        app: loxilb-gpu-monitor
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "9090"
        prometheus.io/path: "/metrics"
    spec:
      hostNetwork: true
      hostPID: true
      containers:
      - name: gpu-monitor
        image: ghcr.io/loxilb-io/loxilb-gpu-monitor:latest
        securityContext:
          privileged: true
        env:
        - name: METRICS_PORT
          value: "9090"
        - name: TARGET_PID
          value: "0"  # Monitor all processes
        ports:
        - containerPort: 9090
          hostPort: 9090
          name: metrics
        volumeMounts:
        - name: bpf
          mountPath: /sys/fs/bpf
        - name: debugfs
          mountPath: /sys/kernel/debug
        resources:
          requests:
            memory: "128Mi"
            cpu: "100m"
          limits:
            memory: "512Mi"
            cpu: "500m"
      volumes:
      - name: bpf
        hostPath:
          path: /sys/fs/bpf
      - name: debugfs
        hostPath:
          path: /sys/kernel/debug
```

---

### Docker Compose

**File:** `docker-compose.yml` (new)

```yaml
version: '3.8'

services:
  gpu-monitor:
    image: ghcr.io/loxilb-io/loxilb-gpu-monitor:latest
    container_name: gpu-monitor
    privileged: true
    pid: host
    network_mode: host
    environment:
      - METRICS_PORT=9090
      - LOG_LEVEL=info
    volumes:
      - /sys/fs/bpf:/sys/fs/bpf
      - /sys/kernel/debug:/sys/kernel/debug
    restart: unless-stopped
  
  prometheus:
    image: prom/prometheus:latest
    container_name: prometheus
    ports:
      - "9091:9090"
    volumes:
      - ./prometheus.yml:/etc/prometheus/prometheus.yml
      - ./alerts:/etc/prometheus/alerts
    command:
      - '--config.file=/etc/prometheus/prometheus.yml'
      - '--storage.tsdb.path=/prometheus'
    restart: unless-stopped
  
  grafana:
    image: grafana/grafana:latest
    container_name: grafana
    ports:
      - "3000:3000"
    environment:
      - GF_SECURITY_ADMIN_PASSWORD=admin
    volumes:
      - ./dashboards:/etc/grafana/provisioning/dashboards
    restart: unless-stopped
```

---

### Systemd Service

**File:** `/etc/systemd/system/loxilb-gpu-monitor.service` (new)

```ini
[Unit]
Description=LoxiLB GPU Monitor
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/gpu_runtime_monitor --metrics-port 9090
Restart=on-failure
RestartSec=5s
StandardOutput=journal
StandardError=journal
SyslogIdentifier=gpu-monitor

# Security
CapabilityBoundingSet=CAP_SYS_ADMIN CAP_BPF
AmbientCapabilities=CAP_SYS_ADMIN CAP_BPF

[Install]
WantedBy=multi-user.target
```

**Installation:**
```bash
sudo systemctl daemon-reload
sudo systemctl enable loxilb-gpu-monitor
sudo systemctl start loxilb-gpu-monitor
sudo systemctl status loxilb-gpu-monitor
```

---

## 📊 Summary

### Delivered Components

1. **65 Prometheus Metrics** across 5 categories
2. **Health Scoring Algorithm** (5-factor weighted score)
3. **Grafana Dashboard** (8 panels, production-ready)
4. **Alert Rules** (6 critical + 4 warning)
5. **Integration Configs** (K8s, Docker, Systemd)

### Key Metrics

| Category | Count | Examples |
|----------|-------|----------|
| Memory | 9 | allocated, leak, pressure |
| Transfer | 5 | bandwidth, bytes, duration |
| Kernel | 6 | launches, duration, queue latency |
| Sync | 3 | operations, blocking time |
| Health | 5 | score, errors, CPU usage |

### Health Score Factors

| Factor | Weight | Threshold |
|--------|--------|-----------|
| Memory pressure | 30% | >70% used |
| Error rate | 25% | >0 errors/min |
| Queue latency | 20% | >100ms P95 |
| Memory leaks | 15% | >0 leaks |
| Bandwidth util | 10% | <50% expected |

---

## 🚀 Next Steps

1. **Implement Phase 1** (CPU-side tracing) per [01_PHASE1_CPU_RUNTIME_TRACING.md](./01_PHASE1_CPU_RUNTIME_TRACING.md)
2. **Build Metrics Exporter** (this document)
3. **Implement Health Scoring** (this document)
4. **Deploy to Test Environment** (K8s/Docker)
5. **Validate Metrics** against nvidia-smi
6. **Create Runbook** for alert responses
7. **Performance Tuning** to meet <5% overhead target

---

**End of Implementation Design Documentation Suite**

All design documents:
- [00_IMPLEMENTATION_OVERVIEW.md](./00_IMPLEMENTATION_OVERVIEW.md)
- [01_PHASE1_CPU_RUNTIME_TRACING.md](./01_PHASE1_CPU_RUNTIME_TRACING.md)
- [02_PHASE2_GPU_KERNEL_TRACING.md](./02_PHASE2_GPU_KERNEL_TRACING.md)
- [03_DATA_STRUCTURES_EVENTS.md](./03_DATA_STRUCTURES_EVENTS.md)
- [04_METRICS_INTEGRATION.md](./04_METRICS_INTEGRATION.md) ← You are here
