# loxilb-ebpf-agent Documentation

**Version:** 2.0  
**Last Updated:** 2026-02-03  
**Status:** Production Ready ✅ | Multi-Framework Architecture 🚀

## 📖 Documentation Index

### 🆕 Multi-Framework AI Monitoring (NEW!)

The agent now supports multiple AI inference frameworks with a unified monitoring approach:

1. **[AI Framework Instrumentation Guide](../AI_FRAMEWORK_INSTRUMENTATION_GUIDE.md)** ⭐ **START HERE FOR NEW FRAMEWORKS**
   - Framework-agnostic design patterns
   - Step-by-step integration guide
   - Common marker library interface
   - eBPF event correlation
   - Support for vLLM, TensorFlow Serving, PyTorch Serve, Triton, and more

2. **[Framework Plugin API Specification](../FRAMEWORK_PLUGIN_API.md)**
   - Go monitor plugin interface
   - Event processing pipeline
   - Metrics export patterns
   - Complete implementation examples

3. **[vLLM Production Instrumentation Plan](../VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md)**
   - Reference implementation for vLLM v1
   - Detailed instrumentation points
   - Python marker module
   - Multi-GPU and distributed support

### For New Users

Start here to understand what the agent does and how to get it running:

1. **[Main README](../README.md)** - Project overview, quick start, features
2. **[Troubleshooting Guide](TROUBLESHOOTING.md)** - Common issues and how to fix them
3. **[Configuration Reference](../README.md#configuration)** - All configuration options

### For Developers

Deep dive into implementation details, architecture, and extending the agent:

1. **[Implementation Complete Guide](IMPLEMENTATION_COMPLETE.md)** ⭐ **START HERE**
   - Complete technical documentation
   - System architecture and data flow
   - All implementation components explained
   - Issues encountered and solutions
   - Performance characteristics
   - Deployment guide
   - Future enhancements

2. **[Developer Quick Reference](DEVELOPER_QUICK_REFERENCE.md)**
   - Quick debugging workflows
   - Code modification patterns
   - Build system details
   - Testing procedures

3. **[CUDA Uprobe Integration](CUDA_UPROBE_GO_INTEGRATION.md)**
   - Original architecture design
   - Ring buffer vs. shared memory decisions
   - eBPF program structure
   - Critical implementation lessons

4. **[Architecture Overview](ARCHITECTURE_OVERVIEW.md)**
   - High-level system design
   - Three-layer monitoring architecture
   - Component interactions
   - Technology stack

### For Operators

Running and maintaining the agent in production:

1. **[Troubleshooting Guide](TROUBLESHOOTING.md)**
   - Diagnostic scripts
   - No metrics appearing
   - Metrics showing zero
   - High CPU/memory usage
   - Kubernetes-specific issues
   - Advanced debugging techniques

2. **[Deployment Guide](IMPLEMENTATION_COMPLETE.md#deployment-guide)**
   - Kubernetes DaemonSet configuration
   - Production best practices
   - Resource requirements
   - Monitoring the monitor

---

## 🎯 Quick Navigation

| Question | Document | Section |
|----------|----------|---------|
| **Get started quickly?** | [README](../README.md) | Quick Start |
| **Fix missing metrics?** | [Troubleshooting](TROUBLESHOOTING.md) | No Metrics Appearing |
| **Fix zero sync metrics?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | Issue #1 |
| **Understand architecture?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | System Architecture |
| **Add new CUDA function?** | [Developer Reference](DEVELOPER_QUICK_REFERENCE.md) | Code Modification Patterns |
| **Deploy to Kubernetes?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | Deployment Guide |
| **Debug uprobe issues?** | [Troubleshooting](TROUBLESHOOTING.md) | Uprobes Not Attached |
| **Optimize performance?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | Performance Characteristics |
| **Query metrics?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | Appendix: Metric Reference |
| **Understand design decisions?** | [Implementation Guide](IMPLEMENTATION_COMPLETE.md) | Critical Design Decisions |

---

**Maintained by:** loxilb-ebpf-agent team  
**License:** Apache 2.0
