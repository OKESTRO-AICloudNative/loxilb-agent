# loxilb-ebpf-agent Documentation

**Version:** 3.0
**Last Updated:** 2026-02-19
**Status:** Production Ready | Multi-Framework Architecture | Multi-Vendor Design

## Documentation Index

### Architecture & Design

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [Architecture Overview](ARCHITECTURE_OVERVIEW.md) | Three-layer monitoring, data flow, deployment | All | Current |
| [Unified Accelerator Design](../UNIFIED_ACCELERATOR_DESIGN.md) | Multi-vendor GPU/NPU abstraction layer | Core Developers | Design |
| [AI Framework Instrumentation Guide](../AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md) | Framework-agnostic marker patterns | Framework Developers | Current |
| [AI Workload MCP Server Design](../AI_WORKLOAD_MCP_SERVER_DESIGN.md) | MCP server for AI workload analysis | Core Developers | Design |

### Accelerator Probe (Layer 3 - Vendor-Specific)

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [CUDA Probe Overview](../CUDA_PROBE/README.md) | NVIDIA CUDA Runtime API uprobe suite | eBPF Developers | Production |
| [Phase 1: CPU Runtime Tracing](../CUDA_PROBE/01_PHASE1_CPU_RUNTIME_TRACING.md) | cudaMalloc/Free/Memcpy/Launch uprobes | eBPF Developers | Complete |
| [Phase 2: GPU Kernel Tracing](../CUDA_PROBE/02_PHASE2_GPU_KERNEL_TRACING.md) | bpftime GPU-internal monitoring | GPU Developers | Planned |
| [Data Structures & Events](../CUDA_PROBE/03_DATA_STRUCTURES_EVENTS.md) | Event formats, BPF map schemas | Backend Developers | Complete |
| [Metrics Integration](../CUDA_PROBE/04_METRICS_INTEGRATION.md) | Prometheus metrics, health scoring | SRE/Platform | Complete |
| [CUDA Probing Extension Guide](CUDA_PROBING_EXTENSION_GUIDE.md) | Adding new CUDA function hooks | eBPF Developers | Current |

### AI Framework Probe (Layer 2 - Framework-Specific)

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [vLLM Production Instrumentation](../VLLM_PROBE/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md) | vLLM marker instrumentation design | Core Developers | Complete |
| [vLLM Hello World Quickstart](../VLLM_PROBE/VLLM_HELLO_WORLD_QUICKSTART.md) | Getting started with vLLM tracing | New Users | Complete |
| [vLLM Monitoring Deep Dive](../VLLM_PROBE/VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md) | vLLM phase detection internals | Core Developers | Complete |
| [vLLM Integration Review](../VLLM_PROBE/VLLM_INTEGRATION_REVIEW.md) | Code review and integration status | Reviewers | Complete |
| [Triton Production Instrumentation](../TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md) | NVIDIA Triton Inference Server probes | Core Developers | Design |

### Common Probe (Layer 1 - Hardware-Agnostic)

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [Common Probe Requirement](../COMMON_PROBE/COMMON_PROBE_REQUIREMENT.md) | Tier 1 kprobe design requirements | Architects | Complete |
| [Common Probe Implementation Plan](../COMMON_PROBE/TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md) | Network/scheduler/memory/thermal probes | eBPF Developers | Complete |
| [Common Probe Deep Dive](../COMMON_PROBE/TIER1_COMMON_PROBE_DEEPDIVE.md) | eBPF program internals | eBPF Developers | Complete |
| [Common Probe Quickstart](../COMMON_PROBE/TIER1_COMMON_PROBE_QUICKSTART.md) | Getting started with common probes | New Users | Complete |
| [Common Probe Integration Guide](../COMMON_PROBE/COMMON_PROBE_INTEGRATION_GUIDE.md) | Wiring probes into GPUMonitor | Backend Developers | Complete |

### E2E Workload Analysis

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [vLLM Workload E2E Analysis](../VLLM_WORKLOAD_E2E_ANALYSIS.md) | End-to-end vLLM inference monitoring | All | Complete |
| [Triton Workload E2E Analysis](../TRITON_WORKLOAD_E2E_ANALYSIS.md) | End-to-end Triton inference monitoring | All | Complete |

### Monitoring & Observability

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [Metrics Reference](../METRIC/METRICS_REFERENCE.md) | Complete metric catalog | SRE/Platform | Current |
| [Metrics Quality Validation](../METRIC/METRICS_QUALITY_VALIDATION.md) | Metric correctness verification | QA/SRE | Current |
| [Metrics Data Correctness](../METRIC/METRIC_DATA_CORRECTNESS_ANALYSIS.md) | Data pipeline correctness analysis | Core Developers | Current |
| [Metric Validation Quickstart](../METRIC/METRIC_VALIDATION_QUICKSTART.md) | Quick metric validation steps | Operators | Current |
| [Monitoring Developer Reference](../GRAFANA_OPERATOR/MONITORING_DEVELOPER_REFERENCE.md) | Adding new metrics end-to-end | Developers | Current |

### Grafana Operator Guides

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [Operator Guides Index](../GRAFANA_OPERATOR/OPERATOR_GUIDES_INDEX.md) | All Grafana dashboard guides | Operators | Current |
| [GPU Overview Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Overview.md) | GPU fleet overview | Operators | Current |
| [GPU Processes Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Processes.md) | Per-process GPU tracking | Operators | Current |
| [vLLM Inference Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_vLLM_Inference.md) | vLLM phase detection dashboard | Operators | Current |
| [vLLM Markers Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_vLLM_Markers.md) | vLLM marker event dashboard | Operators | Current |
| [CUDA Monitoring Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_CUDA_Monitoring.md) | CUDA API monitoring dashboard | Operators | Current |
| [GPU SLO Dashboard](../GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_SLO.md) | SLO tracking dashboard | SRE | Current |
| [GPU Capacity Planning](../GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Capacity_Planning.md) | Capacity planning dashboard | Platform | Current |
| [GPU Troubleshooting](../GRAFANA_OPERATOR/OPERATOR_GUIDE_GPU_Troubleshooting.md) | Troubleshooting dashboard | Operators | Current |

### MCP Server

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [MCP Implementation Plan](../MCP/MCP_IMPLEMENTATION_PLAN.md) | MCP server design and implementation | Core Developers | Complete |
| [MCP Next Steps](../MCP/MCP_NEXT_IMPLEMENTATION_TODO.md) | Remaining MCP work items | Core Developers | In Progress |

### Developer Guides

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [Developer Extension Guide](DEVELOPER_EXTENSION_GUIDE.md) | Adding custom features | Developers | Current |
| [Developer Quick Reference](DEVELOPER_QUICK_REFERENCE.md) | Quick debugging and modification guide | Developers | Current |
| [Implementation Complete Guide](IMPLEMENTATION_COMPLETE.md) | Full technical documentation | Developers | Current |
| [Troubleshooting Guide](TROUBLESHOOTING_GUIDE.md) | Common issues and solutions | All | Current |
| [vLLM Operator Quick Reference](VLLM_OPERATOR_QUICK_REFERENCE.md) | vLLM operations quick ref | Operators | Current |

### Reference Architecture

| Document | Focus | Audience | Status |
|----------|-------|----------|--------|
| [GPU Monitor Deep Dive](GPU_MONITOR_DEEP_DIVE.md) | Detailed component analysis | Developers | Current |
| [Advanced CUDA Tracing](ADVANCED_CUDA_TRACING.md) | Advanced tracing techniques | eBPF Developers | Reference |
| [CUDA Uprobe Go Integration](CUDA_UPROBE_GO_INTEGRATION.md) | CGO bridge architecture | Developers | Reference |
| [Advanced State Tracing Design](ADVANCED_STATE_TRACING_DESIGN.md) | Future state tracing design | Architects | Reference |
| [vLLM Architecture Diagrams](VLLM_ARCHITECTURE_DIAGRAMS.md) | vLLM component diagrams | All | Reference |
| [vLLM bpftime Implementation](VLLM_BPFTIME_IMPLEMENTATION.md) | bpftime + vLLM integration | Developers | Reference |
| [vLLM bpftime Critical Patterns](VLLM_BPFTIME_CRITICAL_PATTERNS.md) | Key patterns for bpftime | Developers | Reference |

---

## Quick Navigation

| Question | Document |
|----------|----------|
| Get started quickly? | [Main README](../../README.md) |
| Understand architecture? | [Architecture Overview](ARCHITECTURE_OVERVIEW.md) |
| Multi-vendor GPU/NPU design? | [Unified Accelerator Design](../UNIFIED_ACCELERATOR_DESIGN.md) |
| Add new CUDA function hook? | [CUDA Probing Extension Guide](CUDA_PROBING_EXTENSION_GUIDE.md) |
| Add new AI framework? | [AI Framework Instrumentation Guide](../AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md) |
| vLLM E2E monitoring? | [vLLM Workload E2E Analysis](../VLLM_WORKLOAD_E2E_ANALYSIS.md) |
| Triton E2E monitoring? | [Triton Workload E2E Analysis](../TRITON_WORKLOAD_E2E_ANALYSIS.md) |
| Fix missing metrics? | [Troubleshooting Guide](TROUBLESHOOTING_GUIDE.md) |
| Deploy to Kubernetes? | [Implementation Complete Guide](IMPLEMENTATION_COMPLETE.md) |
| Query Prometheus metrics? | [Metrics Reference](../METRIC/METRICS_REFERENCE.md) |
| Grafana dashboard guides? | [Operator Guides Index](../GRAFANA_OPERATOR/OPERATOR_GUIDES_INDEX.md) |

---

**Maintained by:** loxilb-ebpf-agent team
**License:** Apache 2.0
