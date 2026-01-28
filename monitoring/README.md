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
| **Prometheus** | http://localhost:9091 | - |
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
                    │  │   :9091     │──│     :9093     │   │
                    │  └──────┬──────┘  └───────────────┘   │
                    │         │                             │
                    │  ┌──────▼──────┐                      │
                    │  │   Grafana   │                      │
                    │  │    :3000    │                      │
                    │  └─────────────┘                      │
                    └───────────────────────────────────────┘
```

## Dashboards

### GPU Fleet Overview
- Fleet health status (healthy/degraded/critical)
- Per-GPU health scores with routing recommendations
- Temperature, power, and utilization trends
- Agent health and collection metrics

### GPU Process Metrics
- Per-process GPU memory allocation
- CUDA kernel launch tracking
- Namespace-level GPU usage (Kubernetes)
- eBPF device monitoring status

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
- targets: ['gpu-agent.kube-system.svc.cluster.local:9090']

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

## Customization

### Adding Custom Dashboards

Place JSON files in `grafana/dashboards/` and restart Grafana.

### Adding Custom Alerts

Add YAML files to `prometheus/alerts/` and reload Prometheus:

```bash
curl -X POST http://localhost:9091/-/reload
```

### Extending Prometheus Config

Edit `prometheus/prometheus.yml` and reload:

```bash
curl -X POST http://localhost:9091/-/reload
```

## Troubleshooting

### No Metrics in Grafana

1. Check agent is running: `curl http://localhost:9090/metrics`
2. Check Prometheus targets: http://localhost:9091/targets
3. Verify network connectivity between containers and host

### Alerts Not Firing

1. Check Alertmanager config: http://localhost:9093/#/status
2. Verify alert rules: http://localhost:9091/rules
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
