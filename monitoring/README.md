# loxilb-ebpf-agent GPU Monitoring Stack

Production-ready Prometheus + Grafana monitoring for AI infrastructure operators.

## Overview

This monitoring stack provides comprehensive GPU observability including:

- **Real-time GPU health scores** with routing recommendations
- **Per-process GPU memory tracking** via eBPF instrumentation
- **Thermal and power monitoring** with SLO-based alerting
- **Multi-GPU fleet visibility** for cluster-wide management

## Quick Start

### 1. Start the Monitoring Stack

```bash
cd monitoring

# Start core services (Prometheus + Grafana + Alertmanager)
docker-compose up -d

# Include node-exporter for host metrics
docker-compose --profile full up -d
```

### 2. Start the GPU Agent

```bash
# From the project root
sudo ./loxilb-agent --prometheus-addr :9090
```

### 3. Access Dashboards

| Service | URL | Credentials |
|---------|-----|-------------|
| **Grafana** | http://localhost:3000 | admin / admin |
| **Prometheus** | http://localhost:9090 | - |
| **Alertmanager** | http://localhost:9093 | - |

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         GPU Node                                │
│                                                                 │
│  ┌─────────────────┐    ┌────────────────────────────────────┐  │
│  │  GPU Workloads  │    │       loxilb-ebpf-agent            │  │
│  │  (vLLM, etc.)   │    │  ├─ eBPF CUDA tracing              │  │
│  │                 │◄──►│  ├─ NVML device metrics            │  │
│  │                 │    │  └─ Prometheus exporter :9090      │  │
│  └─────────────────┘    └─────────────┬──────────────────────┘  │
└───────────────────────────────────────│─────────────────────────┘
                                        │
                    ┌───────────────────▼───────────────────┐
                    │           Monitoring Stack            │
                    │                                       │
                    │  ┌─────────────┐  ┌───────────────┐   │
                    │  │ Prometheus  │  │  Alertmanager │   │
                    │  │   :9090     │──│     :9093     │   │
                    │  └──────┬──────┘  └───────────────┘   │
                    │         │                             │
                    │  ┌──────▼──────┐                      │
                    │  │   Grafana   │                      │
                    │  │    :3000    │                      │
                    │  └─────────────┘                      │
                    └───────────────────────────────────────┘
```

## Dashboards

The monitoring stack includes **8 production-ready dashboards** (132 panels total) for comprehensive AI infrastructure monitoring.

**Complete Documentation**: See [Operator Guides Index](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDES_INDEX.md) for detailed dashboard usage guides.

### Core GPU Monitoring Dashboards

### 1. GPU Fleet Overview (`gpu-overview.json`)
**Use case**: Daily operations, NOC monitoring, executive visibility

- Fleet health status (healthy/degraded/critical counts)
- Per-GPU health scores with routing recommendations
- Temperature, power, and utilization trends
- Agent health and collection metrics
- Real-time GPU state visualization

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Overview.md)**

### 2. GPU Process Metrics (`gpu-processes.json`)
**Use case**: Application debugging, resource attribution, multi-tenant accounting

- Per-process GPU memory allocation tracking
- CUDA kernel launch rates and patterns
- Namespace-level GPU usage (Kubernetes workload attribution)
- eBPF device monitoring status
- Process-to-GPU correlation analysis

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Processes.md)**

### 3. GPU Troubleshooting (`gpu-troubleshooting.json`)
**Use case**: Root cause analysis, incident response, performance debugging

- **P99 Latency Analysis**: Kernel execution time percentiles for latency spike detection
- **OOM Risk Detection**: Memory pressure monitoring with predictive alerts
- **Thermal Throttling Analysis**: Temperature correlation with performance degradation
- **Resource Abuse Detection**: Abnormal memory allocation pattern identification
- **Process Trace View**: Per-process GPU activity timeline for debugging
- **Error Correlation**: ECC errors, collection failures, and throttling events

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Troubleshooting.md)**

### 4. GPU Capacity Planning (`gpu-capacity-planning.json`)
**Use case**: Cost optimization, procurement planning, resource allocation

- **Utilization Efficiency Matrix**: GPU utilization vs memory usage correlation
- **Underutilization Detection**: Identify idle/wasted GPU resources (cost savings)
- **Capacity Forecasting**: 7-day memory exhaustion prediction using linear regression
- **Fleet Utilization Heatmap**: Visual GPU efficiency across all devices
- **Power Consumption Tracking**: Total fleet power usage for cost estimation
- **Growth Planning Metrics**: Trend analysis for procurement decisions

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Capacity_Planning.md)**

### 5. GPU SLO/SLI Dashboard (`gpu-slo.json`)
**Use case**: SRE operations, SLA compliance, reliability engineering

- **SLI Gauges**: GPU availability, memory availability, thermal headroom
- **SLO Trend Analysis**: 24-hour SLI trends with target lines
- **Error Budget Tracking**: Budget consumption and remaining capacity
- **Burn Rate Analysis**: Fast (1h) and slow (6h) burn rate indicators
- **Per-GPU SLI Breakdown**: Detailed health status table per device
- **SLO Compliance Reports**: Hourly breakdown of time in each health state
- **Latency SLIs**: Agent collection P95/P99 for data freshness monitoring

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_SLO.md)**

### AI Framework Monitoring Dashboards

### 6. CUDA Runtime Monitoring (`cuda-monitoring.json`)
**Use case**: Native CUDA application monitoring, memory leak detection

- CUDA API call tracking (cudaMalloc, cudaFree, cudaMemcpy)
- Per-process memory allocation and leak detection
- Memory transfer bandwidth (H2D, D2H, D2D)
- Kernel launch rates and synchronization metrics
- Process-level CUDA resource attribution

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_CUDA_Monitoring.md)**

### 7. vLLM Inference Monitoring (`vllm-inference.json`)
**Use case**: vLLM production operations, inference SLO tracking

- **Complete inference pipeline**: Schedule → Prefill → Decode → Forward → Sample
- **SLO compliance tracking**: TTFT P95 < 500ms, ITL P95 < 50ms
- Request queue management (running/waiting/preempted)
- Latency percentiles (P50/P95/P99) for all stages
- KV cache utilization and resource monitoring
- Error tracking and throughput analysis

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_vLLM_Inference.md)**

### 8. vLLM Marker Monitoring (`vllm-markers.json`)
**Use case**: vLLM request lifecycle debugging, phase-level analysis

- Marker-based request lifecycle tracking
- Prefill/decode phase duration analysis
- Per-request trace visualization
- Event correlation and timing analysis
- Marker function call rates

**📖 [Operator Guide](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDE_vLLM_Markers.md)**

## Operational Scenarios

### Scenario 1: P99 Latency Spike Investigation
**Dashboard**: GPU Troubleshooting → P99 Analysis section

1. Check kernel execution time histogram for spike patterns
2. Correlate with thermal throttling events
3. Identify affected processes via process trace view
4. Check memory pressure during spike timeframe

### Scenario 2: OOM Prevention
**Dashboard**: GPU Troubleshooting → OOM Risk section + Capacity Planning

1. Monitor memory exhaustion prediction (7-day forecast)
2. Identify top memory consumers by process
3. Check memory allocation rate trends
4. Set alerts for memory pressure thresholds

### Scenario 3: Cost Optimization
**Dashboard**: GPU Capacity Planning → Utilization Efficiency

1. Identify GPUs with <20% average utilization
2. Review underutilization duration patterns
3. Correlate low utilization with specific workloads
4. Generate recommendations for consolidation

### Scenario 4: SLO Breach Prevention
**Dashboard**: GPU SLO/SLI → Burn Rate Analysis

1. Monitor fast burn rate (1h window) for immediate risks
2. Track slow burn rate (6h window) for gradual degradation
3. Review error budget remaining for the period
4. Investigate contributing factors via troubleshooting dashboard

### Scenario 5: Incident Response
**Dashboard**: GPU Troubleshooting → Error Correlation

1. Start with health score drop timeline
2. Check ECC errors and throttling correlation
3. Identify affected processes and namespaces
4. Review thermal and power anomalies

## Alert Configuration

### Alert Severities

| Severity | Description | Response Time |
|----------|-------------|---------------|
| **critical** | Immediate action required | < 5 minutes |
| **warning** | Action needed soon | < 1 hour |
| **info** | Informational | Next business day |

### Key Alerts

| Alert | Severity | Condition |
|-------|----------|-----------|
| `GPUHealthCritical` | critical | Health score < 0.4 |
| `GPUTemperatureCritical` | critical | Temperature > 90°C |
| `GPUMemoryExhausted` | critical | Memory < 5% free |
| `MultipleGPUsThrottling` | critical | > 1 GPU throttling |
| `GPUAgentDown` | critical | Agent not responding |
| `GPUHealthDegraded` | warning | Health score < 0.7 |
| `GPUTemperatureHigh` | warning | Temperature > 80°C |
| `GPUThrottling` | warning | GPU is throttling |
| `GPUUnderutilized` | info | Utilization < 20% (cost) |

### Notification Channels

Edit `alertmanager/alertmanager.yml` to configure:

```yaml
# Slack
slack_api_url: 'https://hooks.slack.com/services/YOUR/WEBHOOK'

# Email
smtp_smarthost: 'smtp.your-company.com:587'

# PagerDuty (for critical alerts)
# Uncomment pagerduty_configs section
```

## Configuration

### GPU Agent Target

By default, Prometheus scrapes the GPU agent at `host.docker.internal:9090` (for Docker Desktop).

For other environments, edit `prometheus/prometheus.yml`:

```yaml
# Linux with Docker bridge
- targets: ['172.17.0.1:9090']

# Kubernetes
- targets: ['loxilb-agent.kube-system.svc.cluster.local:9090']

# Multiple nodes
- targets:
    - 'node1:9090'
    - 'node2:9090'
    - 'node3:9090'
```

### Kubernetes Deployment

For Kubernetes deployments, uncomment the `kubernetes_sd_configs` section in `prometheus/prometheus.yml` for automatic discovery.

## Recording Rules

Pre-computed metrics for dashboard performance:

| Rule | Description |
|------|-------------|
| `gpu_agent:health_score_overall:avg` | Average health across all GPUs |
| `gpu_agent:health_score_overall:min` | Worst GPU health score |
| `gpu_agent:memory_utilization_percent:avg` | Average memory utilization |
| `gpu_agent:temperature_celsius:max` | Hottest GPU temperature |
| `gpu_agent:power_usage_watts:sum` | Total power consumption |
| `gpu_agent:sli_gpu_availability` | SLO: GPU availability |

## Documentation

### Complete Documentation Structure

For comprehensive implementation details and developer guides:

- **[Operator Guides Index](../docs/GRAFANA_OPERATOR/OPERATOR_GUIDES_INDEX.md)** - Complete dashboard documentation
- **[Monitoring Developer Reference](../docs/GRAFANA_OPERATOR/MONITORING_DEVELOPER_REFERENCE.md)** - How to add new metrics
- **[Common Probe Guide](../docs/COMMON_PROBE/)** - Network monitoring implementation
- **[CUDA Probe Guide](../docs/CUDA_PROBE/)** - CUDA Runtime API monitoring
- **[vLLM Probe Guide](../docs/VLLM_PROBE/)** - vLLM inference monitoring
- **[Metrics Reference](../docs/METRIC/METRICS_REFERENCE.md)** - Complete metric documentation
- **[MCP Server Design](../docs/MCP/)** - AI workload analysis server

## Customization

### Adding Custom Dashboards

Place JSON files in `grafana/dashboards/` and restart Grafana.

**See**: [Monitoring Developer Reference](../docs/GRAFANA_OPERATOR/MONITORING_DEVELOPER_REFERENCE.md) for implementation patterns.

### Adding Custom Alerts

Add YAML files to `prometheus/alerts/` and reload Prometheus:

```bash
curl -X POST http://localhost:9090/-/reload
```

### Extending Prometheus Config

Edit `prometheus/prometheus.yml` and reload:

```bash
curl -X POST http://localhost:9090/-/reload
```

## Troubleshooting

### No Metrics in Grafana

1. Check agent is running: `curl http://localhost:9090/metrics`
2. Check Prometheus targets: http://localhost:9090/targets
3. Verify network connectivity between containers and host

### Alerts Not Firing

1. Check Alertmanager config: http://localhost:9093/#/status
2. Verify alert rules: http://localhost:9090/rules
3. Check inhibition rules in `alertmanager/alertmanager.yml`

### High Memory Usage

Reduce retention in `docker-compose.yml`:

```yaml
- '--storage.tsdb.retention.time=7d'
- '--storage.tsdb.retention.size=5GB'
```

## Data Retention

| Service | Default | Location |
|---------|---------|----------|
| Prometheus | 30 days / 10GB | `gpu-prometheus-data` volume |
| Grafana | Unlimited | `gpu-grafana-data` volume |
| Alertmanager | 120 hours | `gpu-alertmanager-data` volume |

## Cleanup

```bash
# Stop services
docker-compose down

# Remove volumes (deletes all data)
docker-compose down -v
```

## Security Notes

For production deployments:

1. **Change default passwords**: Update `GF_SECURITY_ADMIN_PASSWORD` in docker-compose.yml
2. **Enable TLS**: Add reverse proxy (nginx/traefik) with TLS termination
3. **Restrict access**: Configure firewall rules or Kubernetes NetworkPolicies
4. **Use secrets management**: Replace inline credentials with Docker secrets or Kubernetes secrets

## License

Apache License 2.0 - See LICENSE file in the project root.
