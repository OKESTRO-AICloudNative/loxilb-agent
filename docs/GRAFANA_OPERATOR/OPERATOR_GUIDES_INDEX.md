# Grafana Dashboard Operator Guides - Index

**Target Audience**: AI Infrastructure Operators  
**Purpose**: Comprehensive user manuals for GPU monitoring dashboards

---

## 📚 Available Guides

This directory contains detailed operator guides for all Grafana dashboards in your GPU monitoring stack. Each guide is written for AI infrastructure operators and includes practical examples, troubleshooting workflows, and actionable guidance.

---

## 🎯 Quick Navigation by Use Case

### "I need to check daily GPU health"
→ Start with: **[GPU Fleet Overview](OPERATOR_GUIDE_GPU_Overview.md)**

### "Users complaining about slow responses"
→ Check: **[vLLM Inference Monitoring](OPERATOR_GUIDE_vLLM_Inference.md)**  
→ Then: **[GPU Troubleshooting](OPERATOR_GUIDE_GPU_Troubleshooting.md)**

### "GPU memory issues or out of memory errors"
→ Check: **[CUDA Runtime Monitoring](OPERATOR_GUIDE_CUDA_Monitoring.md)**  
→ Also: **[GPU Troubleshooting](OPERATOR_GUIDE_GPU_Troubleshooting.md)** (Scenario 2)

### "Need to identify which process is problematic"
→ Use: **[GPU Processes](OPERATOR_GUIDE_GPU_Processes.md)**

### "Are we meeting our performance targets?"
→ Check: **[GPU SLO Dashboard](OPERATOR_GUIDE_GPU_SLO.md)**

### "Should we buy more GPUs?"
→ Analyze: **[GPU Capacity Planning](OPERATOR_GUIDE_GPU_Capacity_Planning.md)**

### "Deep vLLM pipeline analysis"
→ Use: **[vLLM Marker Monitoring](OPERATOR_GUIDE_vLLM_Markers.md)**

---

## 📖 Dashboard Guides Overview

### 1. [GPU Fleet Overview](OPERATOR_GUIDE_GPU_Overview.md)
**Dashboard UID**: `gpu-overview`  
**When to use**: Daily health checks, initial investigation  
**What it shows**: GPU utilization, temperature, memory, throttling, health scores

**Key sections**:
- GPU utilization and temperature monitoring
- Memory usage tracking
- Throttling and power management
- Overall health scoring
- Multi-GPU fleet monitoring

**Start here if**: This is your **first stop** for any GPU issue.

---

### 2. [vLLM Inference Monitoring](OPERATOR_GUIDE_vLLM_Inference.md)
**Dashboard UID**: `vllm-inference`  
**When to use**: vLLM performance issues, SLO violations  
**What it shows**: Request queue, latencies (TTFT/ITL), throughput, SLO compliance

**Key sections**:
- Service health and request rates
- Queue management (waiting, running, swapped)
- Latency analysis (prefill, decode, forward, sample)
- Throughput metrics
- SLO tracking

**Start here if**: Users report slow responses or you see vLLM performance issues.

---

### 3. [CUDA Runtime Monitoring](OPERATOR_GUIDE_CUDA_Monitoring.md)
**Dashboard UID**: `cuda-monitoring`  
**When to use**: Memory leaks, allocation issues, transfer bottlenecks  
**What it shows**: CUDA library calls, memory allocations, data transfers, synchronization

**Key sections**:
- Memory management (cudaMalloc/cudaFree)
- Memory transfers (H2D, D2H, D2D bandwidth)
- Synchronization analysis
- Memory leak detection
- Per-process CUDA activity

**Start here if**: Memory issues, suspected leaks, or need deep memory analysis.

---

### 4. [GPU Troubleshooting](OPERATOR_GUIDE_GPU_Troubleshooting.md)
**Dashboard UID**: `gpu-troubleshooting`  
**When to use**: Diagnosing root causes of GPU issues  
**What it shows**: Scenario-based diagnostics for common problems

**Key sections**:
- Scenario 1: P99 latency spike detection
- Scenario 2: Out of memory investigation
- Scenario 3: Thermal & power issues
- Scenario 4: Resource abuse detection

**Start here if**: You've identified a problem and need to understand **why** it's happening.

---

### 5. [GPU Processes](OPERATOR_GUIDE_GPU_Processes.md)
**Dashboard UID**: `gpu-processes`  
**When to use**: Multi-tenant environments, process identification  
**What it shows**: Per-process GPU usage, memory, CUDA activity

**Key sections**:
- Process overview and counts
- Per-process resource usage
- Memory leak detection per process
- Zombie process identification
- Fair sharing analysis

**Start here if**: Multiple apps per GPU or need to identify which process is problematic.

---

### 6. [GPU SLO Dashboard](OPERATOR_GUIDE_GPU_SLO.md)
**Dashboard UID**: `gpu-slo`  
**When to use**: SLO compliance tracking, executive reporting  
**What it shows**: SLO compliance, error budgets, burn rates

**Key sections**:
- SLO overview and executive summary
- Error budget tracking
- Burn rate analysis
- Per-GPU SLO breakdown
- Monthly compliance trends

**Start here if**: Reporting to management or tracking performance targets.

---

### 7. [GPU Capacity Planning](OPERATOR_GUIDE_GPU_Capacity_Planning.md)
**Dashboard UID**: `gpu-capacity-planning`  
**When to use**: Planning GPU purchases, cost optimization  
**What it shows**: Utilization trends, capacity forecasts, cost analysis

**Key sections**:
- Capacity overview
- Utilization trends and forecasting
- Cost analysis and optimization
- Underutilized GPU identification
- Scaling decision support

**Start here if**: Planning capacity or optimizing costs.

---

### 8. [vLLM Marker Monitoring](OPERATOR_GUIDE_vLLM_Markers.md)
**Dashboard UID**: `vllm-markers`  
**When to use**: Detailed vLLM pipeline debugging  
**What it shows**: Fine-grained vLLM lifecycle stages via eBPF markers

**Key sections**:
- Marker instrumentation overview
- 5-stage pipeline breakdown
- Per-stage latency analysis
- Comparison with vLLM Inference dashboard
- Advanced optimization guidance

**Start here if**: Need detailed vLLM pipeline analysis beyond standard metrics.

---

## 🔄 Troubleshooting Flow Chart

```
┌─────────────────────┐
│  Problem Detected   │
└──────────┬──────────┘
           │
           ▼
┌─────────────────────────────────┐
│ Start: GPU Fleet Overview       │ ← Daily health check
└──────────┬──────────────────────┘
           │
           ├─── GPU Hot/Throttling? ──→ GPU Troubleshooting (Scenario 3)
           │
           ├─── High Memory Usage? ──→ CUDA Monitoring → Check for leaks
           │
           ├─── vLLM Slow? ──→ vLLM Inference → Check queue/latency
           │
           ├─── SLO Violated? ──→ GPU SLO → Check error budget
           │
           └─── Multiple Processes? ──→ GPU Processes → Identify culprit
                                            │
                                            ▼
                                   GPU Troubleshooting (root cause)
                                            │
                                            ▼
                                   CUDA Monitoring (deep dive)
```

---

## 📊 Dashboard Relationship Matrix

| If You See This... | First Check | Then Check | Deep Dive |
|-------------------|-------------|------------|-----------|
| **High latency** | vLLM Inference | GPU Overview | GPU Troubleshooting |
| **Memory full** | GPU Overview | CUDA Monitoring | GPU Processes |
| **GPU throttling** | GPU Overview | GPU Troubleshooting | - |
| **Queue growing** | vLLM Inference | GPU Overview | Capacity Planning |
| **SLO violation** | GPU SLO | vLLM Inference | GPU Troubleshooting |
| **Unknown process** | GPU Processes | CUDA Monitoring | - |
| **Memory leak** | CUDA Monitoring | GPU Processes | GPU Troubleshooting |
| **Need more capacity** | Capacity Planning | GPU Overview | GPU SLO |

---

## 🎓 Learning Path for New Operators

### Week 1: Essential Dashboards
1. **[GPU Fleet Overview](OPERATOR_GUIDE_GPU_Overview.md)** - Master daily health checks
2. **[vLLM Inference](OPERATOR_GUIDE_vLLM_Inference.md)** - Understand application performance
3. **[GPU Processes](OPERATOR_GUIDE_GPU_Processes.md)** - Learn process monitoring

**Goal**: Handle 80% of common issues

### Week 2: Deep Diagnostics
4. **[GPU Troubleshooting](OPERATOR_GUIDE_GPU_Troubleshooting.md)** - Root cause analysis
5. **[CUDA Monitoring](OPERATOR_GUIDE_CUDA_Monitoring.md)** - Memory deep dives

**Goal**: Investigate complex problems

### Week 3: Strategic Monitoring
6. **[GPU SLO](OPERATOR_GUIDE_GPU_SLO.md)** - Performance tracking
7. **[Capacity Planning](OPERATOR_GUIDE_GPU_Capacity_Planning.md)** - Resource planning
8. **[vLLM Markers](OPERATOR_GUIDE_vLLM_Markers.md)** - Advanced optimization

**Goal**: Proactive monitoring and optimization

---

## 💡 Pro Tips Across All Dashboards

1. **Use time range selector**: Change from default (15m) to investigate historical issues
2. **Use filters effectively**: Instance, device_id, node, pid filters help isolate problems
3. **Cross-reference dashboards**: One dashboard identifies problem, another explains why
4. **Take screenshots**: Essential for escalation and incident reports
5. **Learn your baseline**: Know what "normal" looks like for your workload
6. **Set up alerts**: Don't wait to discover problems manually
7. **Use annotations**: Mark deployments and changes for correlation
8. **Regular reviews**: Weekly capacity planning, monthly SLO reviews

---

## 🆘 Escalation Guide

### Severity 1 (Immediate - 15 minutes)
- 🚨 GPU throttling continuously
- 🚨 Memory exhaustion causing crashes
- 🚨 ECC errors detected
- 🚨 SLO compliance < 90%
- 🚨 Unknown process consuming resources

**Gather**: Screenshots from relevant dashboards, time of incident, recent changes

### Severity 2 (Urgent - 1 hour)
- ⚠️ Memory leak confirmed
- ⚠️ High temperatures sustained (> 85°C)
- ⚠️ SLO compliance 90-95%
- ⚠️ Capacity at 85%+
- ⚠️ Zombie processes

**Gather**: Same as Sev1 + longer time range data (7d)

### Severity 3 (Standard - 4 hours)
- ⚠️ Performance degradation (< 20% impact)
- ⚠️ Suboptimal utilization
- ⚠️ Inefficient processes detected
- ⚠️ Capacity planning concerns

**Gather**: Trend analysis, capacity forecasts, optimization opportunities

---

## 📁 File Locations

All guides are located in:
```
/Users/gongseoghwan/go/src/loxilb-ebpf-agent/monitoring/grafana/dashboards/
```

Dashboard JSON files:
- `gpu-overview.json`
- `vllm-inference.json`
- `cuda-monitoring.json`
- `gpu-troubleshooting.json`
- `gpu-processes.json`
- `gpu-slo.json`
- `gpu-capacity-planning.json`
- `vllm-markers.json`

Operator Guides:
- `OPERATOR_GUIDE_GPU_Overview.md`
- `OPERATOR_GUIDE_vLLM_Inference.md`
- `OPERATOR_GUIDE_CUDA_Monitoring.md`
- `OPERATOR_GUIDE_GPU_Troubleshooting.md`
- `OPERATOR_GUIDE_GPU_Processes.md`
- `OPERATOR_GUIDE_GPU_SLO.md`
- `OPERATOR_GUIDE_GPU_Capacity_Planning.md`
- `OPERATOR_GUIDE_vLLM_Markers.md`

---

## 🔗 Additional Resources

### Related Documentation
- [Multi-Instance Setup Guide](../MULTI_INSTANCE_SETUP.md) - Configure multi-GPU/multi-node monitoring
- [CUDA Monitoring Technical Guide](../CUDA_MONITORING.md) - Technical details on CUDA instrumentation
- [Monitoring Overview](../../MONITORING_OVERVIEW.md) - Complete monitoring stack reference

### External Resources
- NVIDIA GPU Documentation: https://docs.nvidia.com/
- vLLM Documentation: https://docs.vllm.ai/
- Prometheus Query Language: https://prometheus.io/docs/prometheus/latest/querying/basics/
- Grafana Documentation: https://grafana.com/docs/

---

## 📝 Document Maintenance

**Last Updated**: 2026-02-06  
**Version**: 1.0  
**Maintainer**: AI Infrastructure Team

**Update Schedule**:
- Review quarterly for accuracy
- Update when dashboards change
- Incorporate operator feedback
- Add new scenarios based on incidents

**Feedback**: Report issues or suggest improvements via internal ticket system

---

## 🎯 Quick Reference Card

### Daily Checklist (5 minutes)
```
□ GPU Fleet Overview - All health scores > 80?
□ vLLM Inference - SLO compliance > 95%?
□ GPU Processes - Expected processes only?
□ CUDA Monitoring - Memory growth < 500 MB?
```

### Weekly Review (30 minutes)
```
□ GPU SLO - Review monthly trends
□ Capacity Planning - Check utilization trends
□ GPU Troubleshooting - Review any incidents
□ Document findings and trends
```

### Monthly Tasks (2 hours)
```
□ Capacity Planning - Update forecasts
□ GPU SLO - Monthly compliance report
□ Cost Analysis - Identify optimization opportunities
□ Operator training - Review new patterns
```

---

**Remember**: These guides are your reference. Start with the overview dashboards, drill down to diagnostics when needed, and don't hesitate to cross-reference multiple guides for complex issues. Good luck! 🚀
