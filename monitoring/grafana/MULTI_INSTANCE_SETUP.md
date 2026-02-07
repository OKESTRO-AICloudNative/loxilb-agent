# Multi-Instance GPU Fleet Monitoring Configuration

## Overview
Both vLLM dashboards now support filtering by **Instance**, **GPU Device**, and **Node** to enable monitoring across multiple loxilb-agents running on different GPU nodes.

## Dashboard Variables

### 1. Instance
- **Label**: `instance`
- **Source**: `label_values(loxilb_agent_requests_total, instance)`
- **Format**: `<IP>:<PORT>` (e.g., `172.31.43.237:11111`)
- **Multi-select**: ✅ Yes
- **Include All**: ✅ Yes

### 2. GPU Device
- **Label**: `device_id`
- **Source**: `label_values(loxilb_agent_requests_total{instance=~"$instance"}, device_id)`
- **Format**: Device ID number (e.g., `0`, `1`, `2`)
- **Multi-select**: ✅ Yes
- **Include All**: ✅ Yes
- **Cascading**: Filtered by selected instances

### 3. Node
- **Label**: `node`
- **Source**: `label_values(loxilb_agent_requests_total{instance=~"$instance"}, node)`
- **Format**: Node hostname (e.g., `localhost`, `gpu-node-01`)
- **Multi-select**: ✅ Yes
- **Include All**: ✅ Yes
- **Cascading**: Filtered by selected instances

## Required Prometheus Configuration

### Static Labels (prometheus.yml)
Ensure your Prometheus scrape configuration includes labels for node identification:

```yaml
scrape_configs:
  - job_name: 'gpu-agent'
    static_configs:
      - targets:
          - '172.31.43.237:11111'  # GPU Node 1
          - '172.31.43.238:11111'  # GPU Node 2
          - '172.31.43.239:11111'  # GPU Node 3
        labels:
          datacenter: 'production'
          region: 'us-west-2'
          cluster: 'gpu-fleet-01'
    
    relabel_configs:
      # Extract node name from hostname
      - source_labels: [__address__]
        target_label: __tmp_hostname
        regex: '([^:]+):.*'
        replacement: '${1}'
      
      # Set node label (optional if already set by agent)
      - source_labels: [__tmp_hostname]
        target_label: node
        regex: '(.*)'
        replacement: '${1}'
```

### Alternative: Service Discovery
For dynamic fleet monitoring, use Kubernetes service discovery:

```yaml
scrape_configs:
  - job_name: 'gpu-agent'
    kubernetes_sd_configs:
      - role: pod
        namespaces:
          names:
            - loxilb-agent
    
    relabel_configs:
      # Use pod name as node
      - source_labels: [__meta_kubernetes_pod_name]
        target_label: node
      
      # Use node name from Kubernetes
      - source_labels: [__meta_kubernetes_node_name]
        target_label: k8s_node
      
      # Keep only loxilb-agent pods
      - source_labels: [__meta_kubernetes_pod_label_app]
        regex: loxilb-agent
        action: keep
```

## Agent Metric Labels

The loxilb-agent should export the following labels with all `loxilb_agent_*` metrics:

| Label | Description | Example | Source |
|-------|-------------|---------|--------|
| `instance` | Agent endpoint | `172.31.43.237:11111` | Prometheus (auto) |
| `job` | Scrape job name | `gpu-agent` | Prometheus (scrape config) |
| `node` | Host/node identifier | `gpu-node-01` | Agent or Prometheus relabel |
| `device_id` | GPU device number | `0`, `1`, `2`, `3` | Agent (vLLM) |
| `device_name` | GPU model name | `NVIDIA A100-SXM4-80GB` | Agent (CUDA) |
| `datacenter` | Datacenter location | `production`, `development` | Prometheus (static label) |
| `region` | Cloud region | `us-west-2`, `local` | Prometheus (static label) |

## Query Pattern Examples

### Single Instance, Specific GPU
```promql
loxilb_agent_requests_total{instance="172.31.43.237:11111",device_id="0"}
```

### All Instances, GPU 0 Only
```promql
sum(loxilb_agent_requests_total{device_id="0"}) by (instance)
```

### Specific Node, All GPUs
```promql
sum(loxilb_agent_requests_total{node="gpu-node-01"}) by (device_id)
```

### Aggregated Fleet Metrics
```promql
sum(loxilb_agent_requests_total)
```

### Per-Instance Latency (P95)
```promql
histogram_quantile(0.95, 
  sum(rate(loxilb_agent_prefill_duration_seconds_bucket[5m])) by (instance, le)
)
```

### Cross-Device Comparison
```promql
sum(rate(loxilb_agent_requests_total[1m])) by (device_id, node)
```

## Dashboard Usage

### Filtering Workflow
1. **Select Instance(s)**: Choose one or more agent endpoints
2. **Select GPU Device(s)**: Choose specific GPU(s) or "All"
3. **Select Node(s)**: Filter by hostname if needed
4. All panels automatically update based on selections

### Use Cases

#### Single GPU Deep Dive
- Instance: `172.31.43.237:11111`
- Device: `0`
- Node: `localhost`
→ Focus on one GPU's performance

#### Multi-GPU Comparison
- Instance: `172.31.43.237:11111`
- Device: `All`
- Node: `localhost`
→ Compare GPUs on same node

#### Fleet-Wide Overview
- Instance: `All`
- Device: `All`
- Node: `All`
→ Aggregate view across entire fleet

#### Load Balancing Analysis
- Instance: `All`
- Device: `0` (same GPU on all nodes)
- Node: `All`
→ Compare same GPU across nodes

## Verification Commands

### Check Label Availability
```bash
# List all unique instances
curl -s "http://gpu.loxilb.io:9090/api/v1/label/instance/values" | jq -r '.data[]'

# List all device IDs
curl -s "http://gpu.loxilb.io:9090/api/v1/label/device_id/values" | jq -r '.data[]'

# List all nodes
curl -s "http://gpu.loxilb.io:9090/api/v1/label/node/values" | jq -r '.data[]'
```

### Test Filter Query
```bash
# Verify filtered query works
curl -G "http://gpu.loxilb.io:9090/api/v1/query" \
  --data-urlencode 'query=loxilb_agent_requests_total{instance=~".*",device_id=~".*",node=~".*"}' \
  | jq '.data.result[] | {instance: .metric.instance, device_id: .metric.device_id, node: .metric.node, value: .value[1]}'
```

## Troubleshooting

### Issue: "No data" after selecting specific instance
**Cause**: Instance label format mismatch
**Solution**: 
```bash
# Check actual instance label format
curl -s "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_requests_total" \
  | jq -r '.data.result[].metric.instance' | head -1
```
Ensure dashboard variable matches exact format (IP:PORT vs hostname).

### Issue: Device ID not appearing in dropdown
**Cause**: Missing `device_id` label in metrics
**Solution**: Verify agent exports device_id:
```bash
curl -s "http://gpu.loxilb.io:9090/api/v1/query?query=loxilb_agent_requests_total" \
  | jq '.data.result[0].metric | keys[]' | grep device
```

### Issue: Histogram queries return no data with filters
**Cause**: Aggregation loses labels
**Solution**: Use `sum() by (le)` for histogram quantiles:
```promql
histogram_quantile(0.95, 
  sum(rate(loxilb_agent_prefill_duration_seconds_bucket{instance=~"$instance"}[5m])) by (le)
)
```

## Dashboard Files Updated
- ✅ `monitoring/grafana/dashboards/vllm-inference.json` (43 panels, 48 queries filtered)
- ✅ `monitoring/grafana/dashboards/vllm-markers.json` (26 queries filtered)

## Related Documentation
- [vLLM Monitoring Guide](../docs/AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md)
- [Prometheus Configuration](../README.md)
- [loxilb-agent Metrics](../pkg/aimon/README.md)
