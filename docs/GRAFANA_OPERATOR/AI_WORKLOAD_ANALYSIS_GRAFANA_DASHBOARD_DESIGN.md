# Grafana Dashboard Design for AI Workload Observability

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design Specification |
| Author | LoxiLB Team |
| Date | 2026-02-09 |
| Audience | AI Infrastructure Operators, SRE Teams |

---

## Executive Summary

This document specifies 5 pre-built Grafana dashboards for comprehensive AI workload monitoring using loxilb-ebpf-agent metrics. The dashboards provide real-time visibility into inference performance, resource utilization, and cross-layer correlation for production AI/ML deployments.

### Dashboard Suite

| Dashboard | Purpose | Primary Users | Update Frequency |
|-----------|---------|---------------|------------------|
| **1. AI Workload Overview** | High-level KPIs, health scores | Ops managers, SREs | 30s |
| **2. Request Lifecycle Deep Dive** | E2E latency breakdown, bottleneck analysis | Performance engineers | 15s |
| **3. GPU Resource Monitoring** | CUDA memory, kernel execution, utilization | ML engineers, DevOps | 10s |
| **4. Network & System Health** | Network latency, connections, scheduler | Network engineers, SRE | 30s |
| **5. Memory Leak Detection** | CUDA allocation tracking, leak alerts | SRE, On-call engineers | 1m |

---

## Dashboard 1: AI Workload Overview

**Purpose**: Executive dashboard showing overall health and performance KPIs.

### Layout (16:9 aspect ratio)

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ AI Workload Overview - Process: vllm-server (PID 12345)        [Last 1h ▼]  │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│ ┌─────────────┐ ┌─────────────┐ ┌─────────────┐ ┌─────────────┐             │
│ │ Requests/s  │ │ P50 Latency │ │ P99 Latency │ │ GPU Util    │             │
│ │             │ │             │ │             │ │             │             │
│ │   125.3     │ │   48.2 ms   │ │   198.5 ms  │ │   82.5%     │             │
│ │   ↑ 5.2%    │ │   ↓ 2.1%    │ │   ↑ 8.3%    │ │   ✓ Healthy │             │
│ └─────────────┘ └─────────────┘ └─────────────┘ └─────────────┘             │
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ Request Latency Percentiles (ms)                                    │     │
│ │                                                                     │     │
│ │ 250 ┤                                                      ╭──P99   │     │
│ │     │                                            ╭─────────╯        │     │
│ │ 150 ┤                                    ╭───────╯        ──P95     │     │
│ │     │                            ╭───────╯                          │     │
│ │  50 ┤────────────────────────────╯                       ───P50     │     │
│ │     │                                                               │     │
│ │   0 └────────────────────────────────────────────────────────────   │     │
│ │     14:00  14:15  14:30  14:45  15:00  15:15  15:30  15:45          │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ Latency Breakdown (Stacked)  │ │ GPU Memory Usage                     │   │
│ │                              │ │                                      │   │
│ │ 100% ┤██████████████████████ │ │ 24GB ┤                               │   │
│ │      │ Decode (75%)          │ │      │      ╭───────Allocated        │   │
│ │  75% ┤                       │ │ 18GB ┤  ╭───╯                        │   │
│ │      │                       │ │      │  │                            │   │
│ │  50% ┤ Prefill (15%)         │ │ 12GB ┤──╯     ───Freed               │   │
│ │      │                       │ │      │                               │   │
│ │  25% ┤ Network (5%)          │ │  6GB ┤                               │   │
│ │      │ CUDA Memcpy (3%)      │ │      │                               │   │
│ │   0% ┤ Other (2%)            │ │  0GB └────────────────────────────── │   │
│ └──────────────────────────────┘ └──────────────────────────────────────┘   │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ Health Indicators            │ │ Active Alerts                        │   │
│ │                              │ │                                      │   │
│ │ ✅ Request Completion: 99.8% │ │ 🔴 HighP99Latency (2m ago)           │    │
│ │ ✅ Memory Leak: None         │ │ ⚠️  GPUUnderUtilized (10m ago)       │    │
│ │ ✅ Network Health: Excellent │ │                                      │    │
│ │ ⚠️  GPU Utilization: Low     │ │ [View All Alerts →]                  │    │
│ └──────────────────────────────┘ └──────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Panel Definitions

#### Row 1: KPI Stat Panels (4 panels)

**Panel 1.1: Requests Per Second**
```json
{
  "type": "stat",
  "title": "Requests/sec",
  "targets": [
    {
      "expr": "rate(loxilb_agent_vllm_requests_total{pid=~\"$pid\"}[5m])",
      "legendFormat": "{{pid}}"
    }
  ],
  "options": {
    "reduceOptions": {
      "calcs": ["lastNotNull"]
    },
    "textMode": "value_and_name",
    "colorMode": "value",
    "graphMode": "area",
    "orientation": "horizontal"
  },
  "fieldConfig": {
    "defaults": {
      "thresholds": {
        "mode": "absolute",
        "steps": [
          {"value": null, "color": "red"},
          {"value": 50, "color": "yellow"},
          {"value": 100, "color": "green"}
        ]
      },
      "unit": "reqps"
    }
  }
}
```

**Panel 1.2: P50 Latency**
```json
{
  "type": "stat",
  "title": "P50 Latency",
  "targets": [
    {
      "expr": "histogram_quantile(0.50, rate(loxilb_agent_request_latency_ms_bucket{pid=~\"$pid\"}[5m]))",
      "legendFormat": "P50"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "thresholds": {
        "steps": [
          {"value": null, "color": "green"},
          {"value": 100, "color": "yellow"},
          {"value": 200, "color": "red"}
        ]
      },
      "unit": "ms"
    }
  }
}
```

**Panel 1.3: P99 Latency**
```json
{
  "type": "stat",
  "title": "P99 Latency",
  "targets": [
    {
      "expr": "histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid=~\"$pid\"}[5m]))",
      "legendFormat": "P99"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "thresholds": {
        "steps": [
          {"value": null, "color": "green"},
          {"value": 300, "color": "yellow"},
          {"value": 500, "color": "red"}
        ]
      },
      "unit": "ms"
    }
  }
}
```

**Panel 1.4: GPU Utilization**
```json
{
  "type": "stat",
  "title": "GPU Utilization",
  "targets": [
    {
      "expr": "(rate(loxilb_agent_cuda_kernel_duration_seconds_sum{pid=~\"$pid\"}[5m]) / rate(loxilb_agent_process_wall_clock_seconds[5m])) * 100",
      "legendFormat": "GPU {{device_id}}"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "thresholds": {
        "steps": [
          {"value": null, "color": "red"},
          {"value": 70, "color": "yellow"},
          {"value": 85, "color": "green"}
        ]
      },
      "unit": "percent"
    }
  }
}
```

#### Row 2: Latency Timeseries

**Panel 2.1: Request Latency Percentiles**
```json
{
  "type": "timeseries",
  "title": "Request Latency Percentiles (ms)",
  "targets": [
    {
      "expr": "histogram_quantile(0.50, rate(loxilb_agent_request_latency_ms_bucket{pid=~\"$pid\"}[5m]))",
      "legendFormat": "P50"
    },
    {
      "expr": "histogram_quantile(0.95, rate(loxilb_agent_request_latency_ms_bucket{pid=~\"$pid\"}[5m]))",
      "legendFormat": "P95"
    },
    {
      "expr": "histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid=~\"$pid\"}[5m]))",
      "legendFormat": "P99"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "custom": {
        "lineWidth": 2,
        "fillOpacity": 10
      },
      "unit": "ms"
    }
  },
  "options": {
    "legend": {
      "displayMode": "table",
      "placement": "right",
      "calcs": ["mean", "last", "max"]
    }
  }
}
```

#### Row 3: Breakdown Charts

**Panel 3.1: Latency Breakdown (Stacked Bar)**
```json
{
  "type": "timeseries",
  "title": "Latency Breakdown (Stacked %)",
  "targets": [
    {
      "expr": "(sum(rate(loxilb_agent_network_latency_p50_ms[5m])) / sum(rate(loxilb_agent_request_latency_ms_sum[5m]))) * 100",
      "legendFormat": "Network"
    },
    {
      "expr": "(sum(rate(loxilb_agent_vllm_prefill_latency_ms[5m])) / sum(rate(loxilb_agent_request_latency_ms_sum[5m]))) * 100",
      "legendFormat": "Prefill"
    },
    {
      "expr": "(sum(rate(loxilb_agent_vllm_decode_latency_ms[5m])) / sum(rate(loxilb_agent_request_latency_ms_sum[5m]))) * 100",
      "legendFormat": "Decode"
    },
    {
      "expr": "(sum(rate(loxilb_agent_cuda_memcpy_duration_seconds_sum[5m])) * 1000 / sum(rate(loxilb_agent_request_latency_ms_sum[5m]))) * 100",
      "legendFormat": "CUDA Memcpy"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "custom": {
        "stacking": {
          "mode": "percent"
        }
      },
      "unit": "percent"
    }
  }
}
```

**Panel 3.2: GPU Memory Usage**
```json
{
  "type": "timeseries",
  "title": "GPU Memory Usage",
  "targets": [
    {
      "expr": "loxilb_agent_cuda_memory_allocated_bytes{pid=~\"$pid\"} / 1073741824",
      "legendFormat": "Allocated (GB)"
    },
    {
      "expr": "loxilb_agent_cuda_memory_freed_bytes{pid=~\"$pid\"} / 1073741824",
      "legendFormat": "Freed (GB)"
    },
    {
      "expr": "(loxilb_agent_cuda_memory_allocated_bytes{pid=~\"$pid\"} - loxilb_agent_cuda_memory_freed_bytes{pid=~\"$pid\"}) / 1073741824",
      "legendFormat": "Net (GB)"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "unit": "decgbytes"
    }
  }
}
```

#### Row 4: Health Indicators

**Panel 4.1: Health Indicators (Stat Grid)**
```json
{
  "type": "stat",
  "title": "Health Indicators",
  "targets": [
    {
      "expr": "(rate(loxilb_agent_vllm_requests_completed_total{pid=~\"$pid\"}[5m]) / rate(loxilb_agent_vllm_requests_total{pid=~\"$pid\"}[5m])) * 100",
      "legendFormat": "Completion Rate"
    },
    {
      "expr": "(loxilb_agent_cuda_memory_allocated_bytes{pid=~\"$pid\"} - loxilb_agent_cuda_memory_freed_bytes{pid=~\"$pid\"}) / 1073741824",
      "legendFormat": "Net Memory (GB)"
    },
    {
      "expr": "avg(loxilb_agent_network_rtt_avg_ms{pid=~\"$pid\"})",
      "legendFormat": "Avg RTT (ms)"
    }
  ],
  "options": {
    "orientation": "vertical",
    "textMode": "value_and_name"
  }
}
```

**Panel 4.2: Active Alerts (Table)**
```json
{
  "type": "table",
  "title": "Active Alerts",
  "targets": [
    {
      "expr": "ALERTS{alertstate=\"firing\", pid=~\"$pid\"}",
      "format": "table",
      "instant": true
    }
  ],
  "transformations": [
    {
      "id": "organize",
      "options": {
        "excludeByName": {},
        "indexByName": {
          "alertname": 0,
          "severity": 1,
          "Time": 2
        }
      }
    }
  ]
}
```

---

## Dashboard 2: Request Lifecycle Deep Dive

**Purpose**: Detailed request tracing with phase-level latency attribution.

### Layout

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ Request Lifecycle Deep Dive - PID: $pid                    [Last 15m ▼]     │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────────┐ │
│ │ Request Latency Waterfall (ms) - Sample Request ID: 0xabcd1234          │ │
│ │                                                                         │ │
│ │ Network Ingress      │▓│                    (1.2ms)                     │ │
│ │ Framework Queue      │▓▓▓│                  (5.5ms)                     │ │
│ │ Batch Formation      │▓▓▓▓▓▓▓▓│             (42.0ms) ⚠️                 │ │
│ │ Prefill Phase        │▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓│     (45.0ms)                    │ │
│ │ CUDA Memcpy H2D      │▓▓│                   (2.5ms)                     │ │
│ │ Decode Phase         │▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓│ (380.0ms)  │ │
│ │ CUDA Kernel          │▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓│ (405.0ms)  │ │
│ │ Network Egress       │▓│                    (1.8ms)                     │ │
│ │                                                                         │ │
│ │ E2E Total: 502.3ms | Bottleneck: Batch Formation (42ms, 8.4%)           │ │
│ └─────────────────────────────────────────────────────────────────────────┘ │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ Phase Latency Distribution   │ │ Request Lifecycle Stages             │   │
│ │ (Heatmap)                    │ │ (Sankey Diagram)                     │   │
│ │                              │ │                                      │   │
│ │ Decode  ████████████░░░      │ │ Arrived (100%) ──┐                   │   │
│ │ Prefill ██████░░░░░░░        │ │                  ├──→ Prefilled (98%)│   │
│ │ Network ██░░░░░░░░░░░        │ │                  │   ├──→ Decoded    │   │
│ │ Memcpy  ░░░░░░░░░░░░░        │ │                  │   │    (95%)      │   │
│ │                              │ │                  │   └──→ Completed  │   │
│ │ [Color: Red=High, Green=Low] │ │                  │        (94%)      │   │
│ └──────────────────────────────┘ │                  └──→ Preempted (2%) │   │
│                                  └──────────────────────────────────────┘   │
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ Token Generation Metrics                                            │     │
│ │                                                                     │     │
│ │ 150 tps ┤      ╭───╮                                                │     │
│ │         │  ╭───╯   ╰───╮                                            │     │
│ │ 100 tps ┤──╯           ╰───╮                                        │     │
│ │         │                  ╰───╮                                    │     │
│ │  50 tps ┤                      ╰───────                             │     │
│ │         │                                                           │     │
│ │   0 tps └──────────────────────────────────────────────────────── ──│     │
│ │         Prompt Tokens: 50 | Generated: 21 | Throughput: 125 tps     │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ Request Completion Rate      │ │ Batch Processing Efficiency          │   │
│ │                              │ │                                      │   │
│ │ 100% ┤────────────────────── │ │ Avg Batch Size: 4.2                  │   │
│ │      │ ✓ Completed (94%)     │ │ Max Batch Size: 8                    │   │
│ │  75% ┤                       │ │ Utilization: 52.5%  ⚠️               │   │
│ │      │                       │ │                                      │   │
│ │  50% ┤                       │ │ Batch Formation Time: 42ms  ⚠️        │  │
│ │      │                       │ │ Recommendation: Reduce batch timeout │   │
│ │  25% ┤                       │ │ to improve utilization               │   │
│ │      │ ✗ Preempted (2%)      │ │                                      │   │
│ │   0% ┤ ✗ Errored (4%)        │ │                                      │   │
│ └──────────────────────────────┘ └──────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Key Panels

**Panel 2.1: Request Waterfall (using Bar Gauge)**
```json
{
  "type": "bargauge",
  "title": "Request Latency Waterfall",
  "targets": [
    {"expr": "avg(loxilb_agent_network_latency_p50_ms{pid=~\"$pid\"})", "legendFormat": "Network Ingress"},
    {"expr": "avg(loxilb_agent_vllm_queue_wait_ms{pid=~\"$pid\"})", "legendFormat": "Framework Queue"},
    {"expr": "avg(loxilb_agent_vllm_batch_formation_duration_ms{pid=~\"$pid\"})", "legendFormat": "Batch Formation"},
    {"expr": "avg(loxilb_agent_vllm_prefill_latency_ms{pid=~\"$pid\"})", "legendFormat": "Prefill Phase"},
    {"expr": "avg(loxilb_agent_vllm_decode_latency_ms{pid=~\"$pid\"})", "legendFormat": "Decode Phase"}
  ],
  "options": {
    "orientation": "horizontal",
    "displayMode": "gradient"
  },
  "fieldConfig": {
    "defaults": {
      "thresholds": {
        "steps": [
          {"value": null, "color": "green"},
          {"value": 20, "color": "yellow"},
          {"value": 50, "color": "red"}
        ]
      },
      "unit": "ms"
    }
  }
}
```

**Panel 2.2: Lifecycle Sankey (using flowchart plugin)**
```json
{
  "type": "ae3e-plotly-panel",
  "title": "Request Lifecycle Stages",
  "targets": [
    {"expr": "rate(loxilb_agent_vllm_requests_arrive_total{pid=~\"$pid\"}[5m])", "legendFormat": "Arrived"},
    {"expr": "rate(loxilb_agent_vllm_prefill_completed_total{pid=~\"$pid\"}[5m])", "legendFormat": "Prefilled"},
    {"expr": "rate(loxilb_agent_vllm_decode_completed_total{pid=~\"$pid\"}[5m])", "legendFormat": "Decoded"},
    {"expr": "rate(loxilb_agent_vllm_requests_completed_total{pid=~\"$pid\"}[5m])", "legendFormat": "Completed"},
    {"expr": "rate(loxilb_agent_vllm_requests_preempted_total{pid=~\"$pid\"}[5m])", "legendFormat": "Preempted"}
  ],
  "options": {
    "config": {
      "data": {
        "type": "sankey",
        "arrangement": "snap",
        "node": {"pad": 15, "thickness": 20}
      }
    }
  }
}
```

---

## Dashboard 3: GPU Resource Monitoring

**Purpose**: Comprehensive GPU and CUDA resource tracking.

### Layout

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ GPU Resource Monitoring - Device 0 (NVIDIA A100)           [Last 5m ▼]      │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│ ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐     │
│ │ GPU     │ │ Kernel  │ │ Avg     │ │ Memcpy  │ │ Memory  │ │ Streams │     │
│ │ Util    │ │ Launches│ │ Kernel  │ │ Throughp│ │ Usage   │ │ Active  │     │
│ │         │ │         │ │ Time    │ │         │ │         │ │         │     │
│ │ 82.5%   │ │ 12.3K/s │ │ 18.5 ms │ │ 45 GB/s │ │ 18/24GB │ │    7    │     │
│ └─────────┘ └─────────┘ └─────────┘ └─────────┘ └─────────┘ └─────────┘     │
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ GPU Kernel Execution Timeline                                       │     │
│ │                                                                     │     │
│ │ Stream 7 ████████░░██████░░████████████░░░░████████                 │     │
│ │ Stream 5 ░░░░████░░░░░░████████░░░░░░░░████░░░░░░░░                 │     │
│ │ Stream 3 ██░░░░░░████░░░░░░░░████░░░░░░░░░░████████                 │     │
│ │ Stream 1 ░░░░██████░░░░████░░░░░░████████░░░░░░░░░░                 │     │
│ │                                                                     │     │
│ │ [█ = Kernel Active, ░ = Idle]                                       │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ CUDA Memory Operations       │ │ GPU Utilization & Idle Analysis      │   │
│ │                              │ │                                      │   │
│ │ 100 GB/s ┤                   │ │ 100% ┤                               │   │
│ │          │     ╭╮            │ │      │  ╭───╮   ╭───╮                │   │
│ │  50 GB/s ┤  ╭──╯╰╮           │ │  80% ┤──╯   ╰───╯   ╰──╮             │   │
│ │          │  │    │           │ │      │                 │             │   │
│ │   0 GB/s └──╯    ╰───────────│ │  60% ┤                 ╰──╮          │   │
│ │                              │ │      │                    │          │   │
│ │ H2D: 45 GB/s                 │ │  40% ┤                    ╰──        │   │
│ │ D2H: 12 GB/s                 │ │      │                               │   │
│ │ D2D: 3 GB/s                  │ │  20% └─────────────────────────────. │   │
│ └──────────────────────────────┘ │                                      │   │
│                                  │ Idle Periods (Top 3):                │   │
│ ┌──────────────────────────────┐ │ • 125ms - Batch formation wait       │   │
│ │ CUDA API Call Distribution   │ │ •  98ms - Scheduler overhead         │   │
│ │ (Pie Chart)                  │ │ •  87ms - KV cache allocation        │   │
│ │        cudaLaunchKernel      │ └──────────────────────────────────────┘   │
│ │          (45%)               │                                            │
│ │     ╱────────╲               │ ┌──────────────────────────────────────┐   │
│ │   ╱ cudaMalloc ╲             │ │ Memory Allocation Histogram          │   │
│ │  ╱   (20%)      ╲            │ │                                      │   │
│ │ │ cudaFree (18%) │           │ │ 5K ┤     █                           │   │
│ │  ╲ cudaMemcpy   ╱            │ │    │     █                           │   │
│ │   ╲  (12%)     ╱             │ │ 4K ┤     █  █                        │   │
│ │    ╲──────────╱              │ │    │  █  █  █                        │   │
│ │     cudaSync (5%)            │ │ 3K ┤  █  █  █  █                     │   │
│ └──────────────────────────────┘ │    │  █  █  █  █  █                  │   │
│                                  │ 2K ┤  █  █  █  █  █  █               │   │
│                                  │    └─────────────────────────────────│   │
│                                  │    1MB 4MB 16MB 64MB 256MB 1GB       │   │
│                                  └──────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Key Panels

**Panel 3.1: Kernel Execution Timeline (using trace plugin)**
```json
{
  "type": "ae3e-plotly-panel",
  "title": "GPU Kernel Execution Timeline",
  "targets": [
    {
      "expr": "loxilb_agent_cuda_kernel_start_time_ns{pid=~\"$pid\"}",
      "format": "table"
    }
  ],
  "options": {
    "data": {
      "type": "scatter",
      "mode": "markers",
      "marker": {
        "size": 10,
        "color": "stream_id",
        "colorscale": "Viridis"
      }
    },
    "layout": {
      "yaxis": {"title": "CUDA Stream"},
      "xaxis": {"title": "Time"}
    }
  }
}
```

**Panel 3.2: Memory Operations Throughput**
```json
{
  "type": "timeseries",
  "title": "CUDA Memory Operations",
  "targets": [
    {
      "expr": "rate(loxilb_agent_cuda_memcpy_bytes_total{pid=~\"$pid\",kind=\"H2D\"}[5m])",
      "legendFormat": "Host to Device"
    },
    {
      "expr": "rate(loxilb_agent_cuda_memcpy_bytes_total{pid=~\"$pid\",kind=\"D2H\"}[5m])",
      "legendFormat": "Device to Host"
    },
    {
      "expr": "rate(loxilb_agent_cuda_memcpy_bytes_total{pid=~\"$pid\",kind=\"D2D\"}[5m])",
      "legendFormat": "Device to Device"
    }
  ],
  "fieldConfig": {
    "defaults": {
      "unit": "Bps"
    }
  }
}
```

---

## Dashboard 4: Network & System Health

**Purpose**: System-level monitoring from Common Probe (Tier 1).

### Layout

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ Network & System Health - PID: $pid                        [Last 30m ▼]     │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│ ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────┐            │
│ │ Avg RTT  │ │ Retrans  │ │ Active   │ │ Throughp │ │ Context  │            │
│ │          │ │ Rate     │ │ Conns    │ │          │ │ Switches │            │
│ │ 0.018 ms │ │ 0.01%    │ │   12     │ │ 1.2 Gbps │ │ 450/min  │            │
│ │ ✅       │ │ ✅       │ │ ✅        │ │ ✅       │ │ ⚠️        │            │
│ └──────────┘ └──────────┘ └──────────┘ └──────────┘ └──────────┘            │
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ Network Latency Components (Breakdown)                              │     │
│ │                                                                     │     │
│ │ 20ms ┤                                                              │     │
│ │      │        ╭──TCP Send (avg 18μs)                                │     │
│ │ 15ms ┤    ╭───╯                                                     │     │
│ │      │╭───╯ ──TCP Recv (avg 0.5ms)                                  │     │
│ │ 10ms ┤│                                                             │     │
│ │      ││   ──RTT (avg 0.018ms)                                       │     │
│ │  5ms ┤│                                                             │     │
│ │      │╰────────────────────────────────────────────────────────     │     │
│ │  0ms └───────────────────────────────────────────────────────────── │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐   │
│ │ Network Throughput           │ │ Connection Lifecycle                 │   │
│ │                              │ │                                      │   │
│ │ 2 Gbps ┤       ╭╮            │ │ Established: 1250                    │   │
│ │        │    ╭──╯╰╮           │ │ Closed: 1248                         │   │
│ │ 1 Gbps ┤────╯    ╰───╮       │ │ Active: 12                           │   │
│ │        │            ╰──      │ │                                      │   │
│ │ 0 Gbps └─────────────────────│ │ Avg Lifetime: 2.5 seconds            │   │
│ │                              │ │                                      │   │
│ │ RX: 1.2 Gbps                 │ │ ┌────────────────────────────────┐   │   │
│ │ TX: 0.8 Gbps                 │ │ │ TCP State Distribution         │   │   │
│ └──────────────────────────────┘ │ │                                │   │   │
│                                  │ │ ESTABLISHED ████████████ (85%) │   │   │
│ ┌──────────────────────────────┐ │ │ TIME_WAIT   ████░░░░░░░░ (10%) │   │   │
│ │ Scheduler Metrics            │ │ │ CLOSE_WAIT  ██░░░░░░░░░░ (5%)  │   │   │
│ │                              │ │ └────────────────────────────────┘   │   │
│ │ Context Switches: 450/min    │ └──────────────────────────────────────┘   │
│ │ Wait Time: 8.5ms avg         │                                            │
│ │ CPU Time: 95% (Good)         │ ┌──────────────────────────────────────┐   │
│ │ Run Queue: 2.3 avg           │ │ Retransmission Analysis              │   │
│ │                              │ │                                      │   │
│ │ ┌────────────────────────┐   │ │ Total: 25 retransmits                │   │
│ │ │ Scheduler Events       │   │ │ Rate: 0.01% (Excellent)              │   │
│ │ │                        │   │ │                                      │   │
│ │ │ Switch   ████████████  │   │ │ By Connection:                       │   │
│ │ │ Wakeup   ████████░░░░  │   │ │ • 172.31.43.237:22 → 10 retrans      │   │
│ │ │ Wait     ████░░░░░░░░  │   │ │ • 172.31.43.237:443 → 8 retrans      │   │
│ │ └────────────────────────┘   │ │ • Others → 7 retrans                 │   │
│ └──────────────────────────────┘ └──────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## Dashboard 5: Memory Leak Detection

**Purpose**: Real-time CUDA memory leak detection and alerts.

### Layout

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ Memory Leak Detection - PID: $pid                          [Last 1h ▼]      │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ 🔴 ALERT: 256 MB Memory Leak Detected                               │     │
│ │ 12 unfreed allocations detected over 1 hour                         │     │
│ │ Action: Investigate request lifecycle and cleanup logic             │     │
│ │ [View Details] [Create Incident] [Silence 1h]                       │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌─────────────────────────────────────────────────────────────────────┐     │
│ │ Net CUDA Memory Trend (Allocated - Freed)                           │     │
│ │                                                                     │     │
│ │ 24GB ┤                                                              │     │
│ │      │                                        ╭───Leak Growth       │     │
│ │ 18GB ┤                                    ╭───╯                     │     │
│ │      │                                ╭───╯                         │     │
│ │ 12GB ┤                            ╭───╯                             │     │
│ │      │                        ╭───╯                                 │     │
│ │  6GB ┤────────────────────────╯                                     │     │
│ │      │                                                              │     │
│ │  0GB └──────────────────────────────────────────────────────────────│     │
│ │                                                                     │     │
│ │ 🔴 Threshold: 1GB     Current: 256MB     Growth Rate: +20MB/hour    │     │
│ └─────────────────────────────────────────────────────────────────────┘     │
│                                                                             │
│ ┌──────────────────────────────┐ ┌──────────────────────────────────────┐  │
│ │ Allocation/Free Balance      │ │ Leaked Allocation Details (Table)    │  │
│ │                              │ │                                      │  │
│ │ 5K ┤                         │ │ Address       Size   Age   Request   │  │
│ │    │ ─Allocations            │ │ 0x7f8a40... 16MB  2h15m 0xabcd1234   │  │
│ │ 4K ┤ ─Frees                  │ │ 0x7f8a50... 32MB  1h45m 0xef123456   │  │
│ │    │                         │ │ 0x7f8a60... 64MB   30m  0x12345678   │  │
│ │ 3K ┤                         │ │ ...                                  │  │
│ │    │                         │ │                                      │  │
│ │ 2K ┤                         │ │ [Export CSV] [Investigate Selected]  │  │
│ │    └─────────────────────────│ └──────────────────────────────────────┘  │
│ │                              │                                           │
│ │ Imbalance: 12 unfreed allocs │ ┌──────────────────────────────────────┐  │
│ │ Ratio: 1.015 (1.5% more)     │ │ Leak Correlation Analysis            │  │
│ └──────────────────────────────┘ │                                      │  │
│                                  │ Suspected Root Cause:                │  │
│ ┌──────────────────────────────┐ │ Incomplete requests (preempted)      │  │
│ │ Memory Operations Timeline   │ │                                      │  │
│ │ (Event Log)                  │ │ Request Completion Rate:             │  │
│ │                              │ │ • Completed: 94%                     │  │
│ │ 14:52 cudaMalloc 16MB        │ │ • Preempted: 2%  ← Leak source       │  │
│ │ 14:53 cudaMalloc 32MB        │ │ • Errored: 4%                        │  │
│ │ 14:54 cudaFree   32MB  ✓     │ │                                      │  │
│ │ 14:55 cudaMalloc 64MB        │ │ Recommendation:                      │  │
│ │ 14:56 cudaFree   16MB  ✗     │ │ Add cleanup in preemption handler    │  │
│ │       (mismatched!)          │ │                                      │  │
│ │ ...                          │ │ [Generate Incident Report]           │  │
│ └──────────────────────────────┘ └──────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## Dashboard Variables & Templating

All dashboards use these common variables:

```json
{
  "templating": {
    "list": [
      {
        "name": "pid",
        "label": "Process ID",
        "type": "query",
        "query": "label_values(loxilb_agent_vllm_requests_total, pid)",
        "multi": false,
        "includeAll": false,
        "refresh": 1
      },
      {
        "name": "device_id",
        "label": "GPU Device",
        "type": "query",
        "query": "label_values(loxilb_agent_cuda_device_info{pid=~\"$pid\"}, device_id)",
        "multi": false,
        "includeAll": true,
        "refresh": 1
      },
      {
        "name": "time_range",
        "label": "Time Range",
        "type": "interval",
        "options": [
          {"text": "Last 5m", "value": "5m"},
          {"text": "Last 15m", "value": "15m"},
          {"text": "Last 30m", "value": "30m"},
          {"text": "Last 1h", "value": "1h"},
          {"text": "Last 6h", "value": "6h"},
          {"text": "Last 24h", "value": "24h"}
        ],
        "current": {"text": "Last 1h", "value": "1h"}
      }
    ]
  }
}
```

---

## Dashboard Provisioning

**File**: `monitoring/grafana/provisioning/dashboards/ai-workload-dashboards.yaml`

```yaml
apiVersion: 1

providers:
  - name: 'AI Workload Dashboards'
    orgId: 1
    folder: 'AI Observability'
    folderUid: 'ai-observability'
    type: file
    disableDeletion: false
    updateIntervalSeconds: 30
    allowUiUpdates: true
    options:
      path: /etc/grafana/provisioning/dashboards/ai-workload
```

**Deployment**:
```bash
# Install dashboards
cd monitoring/grafana
docker-compose up -d

# Dashboards auto-load from:
# ./dashboards/ai-workload/*.json

# Verify
curl http://localhost:3000/api/dashboards/home
```

---

## Alert Integration

**Configure alert notifications in dashboards**:

```json
{
  "alert": {
    "name": "High P99 Latency",
    "conditions": [
      {
        "evaluator": {
          "params": [500],
          "type": "gt"
        },
        "query": {
          "params": ["A", "5m", "now"]
        },
        "type": "query"
      }
    ],
    "frequency": "60s",
    "handler": 1,
    "notifications": [
      {"uid": "slack-ai-ops"},
      {"uid": "pagerduty-oncall"}
    ]
  }
}
```

---

## References

- [Grafana Documentation](https://grafana.com/docs/)
- [Prometheus Query Examples](https://prometheus.io/docs/prometheus/latest/querying/examples/)
- [END_TO_END_AI_WORKLOAD_ANALYSIS.md](./END_TO_END_AI_WORKLOAD_ANALYSIS.md) - Analysis architecture
- [PHASE1_2_COMPLETION_STATUS.md](./COMMON_PROBE/PHASE1_2_COMPLETION_STATUS.md) - Common Probe metrics

---

**End of Document**
