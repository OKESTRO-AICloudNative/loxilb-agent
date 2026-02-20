# vLLM Monitoring - Operator Quick Reference

**Last Updated:** January 28, 2026  
**Target Audience:** Platform operators, SREs, DevOps engineers

This is a quick reference guide for operators using loxilb-ebpf-agent to monitor vLLM workloads.

---

## Quick Start

### Enable vLLM Monitoring

```bash
# 1. Start vLLM with observability enabled
docker run -d --name vllm-server \
  --gpus all \
  --shm-size 2g \
  -e VLLM_OBSERVABILITY_ENABLE=1 \
  -p 8000:8000 \
  vllm/vllm-openai:latest \
  --model meta-llama/Llama-2-7b-hf

# 2. Start loxilb-ebpf-agent
docker run -d --name loxilb-agent \
  --privileged \
  --pid host \
  --network host \
  -v /sys/kernel/debug:/sys/kernel/debug:ro \
  -v /dev/shm:/dev/shm:ro \
  -e ENABLE_VLLM_MONITORING=true \
  ghcr.io/netlox-dev/loxilb-ebpf-agent:v2.0

# 3. Access Prometheus metrics
curl http://localhost:9090/metrics | grep vllm
```

---

## Key Metrics to Monitor

### Request Performance

| **Metric** | **Description** | **Alert Threshold** |
|-----------|----------------|---------------------|
| `vllm_request_latency_ms{phase="total",quantile="p95"}` | 95th percentile total latency | >3000ms |
| `vllm_request_latency_ms{phase="prefill",quantile="p95"}` | Prefill latency (first token) | >500ms |
| `vllm_request_latency_ms{phase="decode",quantile="p95"}` | Per-token decode latency | >100ms |
| `vllm_tokens_per_second{type="decode"}` | Token generation throughput | <50 tok/s |

**Example Query (Grafana):**
```promql
histogram_quantile(0.95, 
  rate(vllm_request_latency_ms_bucket{phase="total"}[5m])
)
```

---

### KV Cache Health

| **Metric** | **Description** | **Alert Threshold** |
|-----------|----------------|---------------------|
| `vllm_kv_cache_usage_percent` | % of KV cache used | >90% |
| `vllm_kv_cache_prefix_hit_rate` | % of blocks reused | <20% (low reuse) |
| `vllm_kv_cache_eviction_count` | Forced evictions | >10/min |
| `vllm_kv_cache_fragmentation_percent` | Wasted cache space | >30% |

**Example Alert Rule:**
```yaml
- alert: VLLMKVCacheExhausted
  expr: vllm_kv_cache_usage_percent > 90
  for: 2m
  annotations:
    summary: "KV cache nearly full ({{ $value }}%)"
    action: "Scale out or reduce batch size"
```

---

### Batch Efficiency

| **Metric** | **Description** | **Optimal Range** |
|-----------|----------------|-------------------|
| `vllm_batch_size{phase="prefill"}` | Prefill batch size | 4-16 |
| `vllm_batch_size{phase="decode"}` | Decode batch size | 16-64 |
| `vllm_batch_utilization_percent` | Batch fullness | >70% |
| `vllm_preemption_count` | Requests preempted | <5/min |

**Diagnosis:**
- **Low batch size + high queue**: Increase `max_num_seqs` or `max_num_batched_tokens`
- **High preemption rate**: Increase GPU memory or reduce `max_model_len`

---

### GPU Utilization

| **Metric** | **Description** | **Target Range** |
|-----------|----------------|------------------|
| `gpu_device_utilization` | GPU compute usage | 80-95% |
| `gpu_memory_used_bytes / gpu_memory_total_bytes` | GPU memory usage | 70-90% |
| `gpu_temperature_celsius` | GPU temperature | <85°C |
| `gpu_power_usage_watts` | Power consumption | Model-specific |

**Red Flags:**
- **High memory + low utilization**: Memory-bound workload
- **Low memory + low utilization**: CPU bottleneck (slow preprocessing)
- **High temp + throttling**: Cooling issue

---

## Common Issues & Solutions

### Issue 1: High P95 Latency

**Symptoms:**
```
vllm_request_latency_ms{quantile="p95"} > 5000ms
```

**Investigation Steps:**
1. Check individual slow requests:
   ```promql
   topk(10, vllm_request_latency_ms{phase="total"})
   ```

2. Analyze phase breakdown:
   - **Prefill slow**: Check `num_prompt_tokens` (long sequences?)
   - **Decode slow**: Check `num_gen_tokens` (long generation?)

3. Check GPU kernels:
   ```promql
   topk(5, vllm_cuda_kernel_duration_ms)
   ```

**Common Root Causes:**
- Extremely long prompts (8K+ tokens)
- GPU throttling (thermal)
- KV cache eviction (memory pressure)
- PCIe bottleneck (H2D transfers)

**Solutions:**
- Set `max_model_len` limit (e.g., 2048)
- Enable prompt truncation
- Add input validation
- Scale to more GPUs

---

### Issue 2: KV Cache Exhausted

**Symptoms:**
```
vllm_kv_cache_usage_percent > 95
vllm_preemption_count increasing
```

**Investigation Steps:**
1. Check cache allocation:
   ```promql
   sum(vllm_kv_cache_blocks_allocated)
   ```

2. Check prefix hit rate:
   ```promql
   vllm_kv_cache_prefix_hit_rate
   ```

3. Analyze request patterns:
   - Are prompts similar? (should have high prefix hits)
   - Are sequences very long? (high block count per request)

**Solutions:**
- **Short-term**: Reduce `max_num_seqs` or `max_model_len`
- **Medium-term**: Enable prefix caching if not already
- **Long-term**: Scale horizontally (more GPU nodes)

---

### Issue 3: Low Throughput

**Symptoms:**
```
vllm_tokens_per_second < 50
vllm_batch_size < 4 (capacity: 16)
```

**Investigation Steps:**
1. Check queue depth:
   ```promql
   vllm_queue_size{queue="waiting"}
   ```
   - **High queue**: Scheduler not forming batches → check preemption
   - **Low queue**: Not enough load → normal

2. Check batch utilization:
   ```promql
   vllm_batch_utilization_percent
   ```
   - <50%: Inefficient batching

3. Check GPU utilization:
   ```promql
   gpu_device_utilization
   ```
   - <60%: Not GPU-bound → CPU/memory issue

**Solutions:**
- Tune scheduler parameters:
  ```yaml
  max_num_seqs: 32
  max_num_batched_tokens: 4096
  ```
- Enable continuous batching (default in vLLM)
- Reduce `swap_space` if causing aggressive preemption

---

### Issue 4: GPU Underutilization

**Symptoms:**
```
gpu_device_utilization < 50%
vllm_batch_size < capacity
```

**Root Cause Analysis:**

| **Observation** | **Root Cause** | **Solution** |
|----------------|---------------|-------------|
| High CPU usage | Tokenization bottleneck | Optimize preprocessing, use faster tokenizer |
| High H2D memcpy | Data transfer bottleneck | Check PCIe bandwidth, use pinned memory |
| Small batch size | Not enough concurrent requests | Increase load or reduce `max_model_len` |
| High decode latency | Attention kernel slow | Enable FlashAttention, check sequence lengths |

---

## Alerting Best Practices

### Critical Alerts (Immediate Action)

```yaml
groups:
  - name: vllm_critical
    interval: 30s
    rules:
      - alert: VLLMServiceDown
        expr: up{job="vllm"} == 0
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "vLLM service is down"

      - alert: VLLMKVCacheCritical
        expr: vllm_kv_cache_usage_percent > 98
        for: 1m
        labels:
          severity: critical
        annotations:
          summary: "KV cache at {{ $value }}% - OOM imminent"
          action: "Drain traffic immediately"

      - alert: VLLMGPUThrottling
        expr: gpu_throttle_reasons > 0
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "GPU throttling detected (thermal/power)"
```

---

### Warning Alerts (Monitor Closely)

```yaml
      - alert: VLLMHighLatency
        expr: |
          histogram_quantile(0.95,
            rate(vllm_request_latency_ms_bucket[5m])
          ) > 3000
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "P95 latency {{ $value }}ms (threshold: 3000ms)"

      - alert: VLLMHighPreemption
        expr: rate(vllm_preemption_count[5m]) > 5
        for: 3m
        labels:
          severity: warning
        annotations:
          summary: "{{ $value }} preemptions/sec (memory pressure)"

      - alert: VLLMLowThroughput
        expr: vllm_tokens_per_second{type="decode"} < 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Low token throughput: {{ $value }} tok/s"
```

---

## Dashboard Widgets

### Essential Panels for Grafana

1. **Request Latency Heatmap**
   ```promql
   sum(rate(vllm_request_latency_ms_bucket[5m])) by (le)
   ```
   - **Visualization:** Heatmap
   - **Purpose:** Spot latency anomalies over time

2. **Token Throughput**
   ```promql
   sum(rate(vllm_request_tokens{type="generated"}[1m]))
   ```
   - **Visualization:** Graph
   - **Purpose:** Monitor production throughput

3. **KV Cache Gauge**
   ```promql
   vllm_kv_cache_usage_percent
   ```
   - **Visualization:** Gauge
   - **Thresholds:** Green <80%, Yellow 80-95%, Red >95%

4. **Top Slow Requests**
   ```promql
   topk(10, vllm_request_latency_ms{phase="total"})
   ```
   - **Visualization:** Table
   - **Purpose:** Identify problematic requests

5. **GPU Utilization Multi-Panel**
   ```promql
   gpu_device_utilization
   gpu_memory_used_bytes / gpu_memory_total_bytes * 100
   gpu_temperature_celsius
   ```
   - **Visualization:** Multi-stat
   - **Purpose:** Hardware health at a glance

---

## CLI Debugging Tools

### Check Agent Status

```bash
# Verify agent is running
curl -s http://localhost:9090/metrics | grep "gpu_agent_up"

# Check vLLM event processing
curl -s http://localhost:9090/metrics | grep "vllm_events_processed"

# List monitored processes
curl -s http://localhost:50051/v1/health | jq '.processes'
```

---

### Analyze Specific Request

```bash
# Find slow request ID from Prometheus
REQUEST_ID=$(curl -s 'http://prometheus:9090/api/v1/query?query=topk(1,vllm_request_latency_ms)' \
  | jq -r '.data.result[0].metric.request_id')

# Get detailed trace (if OpenTelemetry enabled)
curl -s "http://jaeger:16686/api/traces/$REQUEST_ID" | jq '.data[0]'
```

---

### Manual vLLM Health Check

```bash
# Send test request
curl http://localhost:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-7b",
    "prompt": "Hello, how are you?",
    "max_tokens": 50,
    "temperature": 0.7
  }' | jq '.'

# Measure E2E latency
time curl -s http://localhost:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "llama-7b", "prompt": "Test", "max_tokens": 10}' \
  > /dev/null
```

---

## Performance Tuning Cheat Sheet

### vLLM Configuration

| **Parameter** | **Default** | **Tune For** | **Recommended** |
|--------------|------------|--------------|-----------------|
| `max_num_seqs` | 256 | Throughput | Increase if GPU underutilized |
| `max_model_len` | 4096 | Memory | Reduce if KV cache full |
| `max_num_batched_tokens` | Unlimited | Latency | Set to 2048-4096 for low latency |
| `gpu_memory_utilization` | 0.9 | Stability | Reduce to 0.8 if OOM issues |
| `enable_prefix_caching` | True | Cache hit rate | Keep enabled if similar prompts |

---

### Agent Configuration

```yaml
# options.yaml
ebpf:
  ring_buffer_size: 4MB      # Increase if high event rate
  poll_interval_ms: 10       # Reduce for lower latency
  enable_kernel_resolution: true  # Enable for per-kernel metrics

vllm:
  enable_monitoring: true
  shm_poll_interval_ms: 5    # Faster polling = lower delay
  request_state_ttl: 300s    # Keep completed requests for 5min

prometheus:
  metrics_interval: 5s       # Match Prometheus scrape interval
  enable_histograms: true    # For latency percentiles
```

---

## Capacity Planning

### Estimate GPU Requirements

**Formula:**
```
GPUs_needed = (Expected_RPS * Avg_Tokens_Per_Request) / (Throughput_Per_GPU * Utilization_Target)
```

**Example:**
- Expected load: 100 req/s
- Avg tokens: 200 (150 prompt + 50 generated)
- Measured throughput: 120 tok/s per GPU
- Target utilization: 80%

```
GPUs = (100 * 200) / (120 * 0.8) = 20000 / 96 = 208 GPUs
```

**Practical Adjustments:**
- Add 20% buffer for spikes: 208 * 1.2 = 250 GPUs
- Round up to deployment unit (e.g., 8 GPUs/node): 32 nodes

---

### Monitoring for Capacity

**Metrics to Track:**
```promql
# Current capacity utilization
gpu_device_utilization > 0.8

# Headroom remaining
100 - vllm_kv_cache_usage_percent

# Request queue depth (should be near 0)
vllm_queue_size{queue="waiting"} > 10
```

**Scale-Out Triggers:**
- GPU utilization >85% for >10 minutes
- KV cache usage >85% sustained
- P95 latency increasing trend (>20% over baseline)

---

## Troubleshooting Checklist

### Before Opening a Support Ticket

- [ ] Check Grafana dashboard for obvious issues
- [ ] Verify agent is running: `curl localhost:9090/metrics`
- [ ] Check vLLM logs: `docker logs vllm-server`
- [ ] Validate GPU health: `nvidia-smi`
- [ ] Test with minimal request: `curl http://localhost:8000/health`
- [ ] Export relevant metrics: `curl localhost:9090/metrics > metrics.txt`
- [ ] Check Prometheus alerts: `curl http://prometheus:9090/api/v1/alerts`

### Information to Include

```bash
# System info
uname -a
nvidia-smi --query-gpu=gpu_name,driver_version --format=csv

# vLLM config
docker inspect vllm-server | jq '.[0].Config.Env'

# Agent version
curl -s localhost:9090/metrics | grep "gpu_agent_version"

# Recent metrics snapshot
curl -s localhost:9090/metrics | grep -E "(vllm|gpu)_" > snapshot.txt

# Error logs (last 100 lines)
docker logs --tail 100 vllm-server 2>&1 | grep -i error
```

---

## Reference Links

- **Detailed Plan:** [VLLM_MONITORING_ENHANCEMENT_PLAN.md](./VLLM_MONITORING_ENHANCEMENT_PLAN.md)
- **Architecture:** [VLLM_ARCHITECTURE_DIAGRAMS.md](./VLLM_ARCHITECTURE_DIAGRAMS.md)
- **Current Agent:** [IMPLEMENTATION_COMPLETE.md](./IMPLEMENTATION_COMPLETE.md)
- **vLLM Docs:** https://docs.vllm.ai/
- **Prometheus Query Guide:** https://prometheus.io/docs/prometheus/latest/querying/basics/

---

## Support

- **GitHub Issues:** https://github.com/netlox-dev/loxilb-agent/issues
- **Community Slack:** #loxilb-gpu-monitoring
- **Email:** support@loxilb.io

---

**Document Version:** 1.0  
**Maintained By:** loxilb-ebpf-agent team  
**Last Reviewed:** January 28, 2026
