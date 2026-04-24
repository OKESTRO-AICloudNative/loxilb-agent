# loxilb-ebpf-agent Documentation Index

**Version:** 1.0  
**Date:** January 27, 2026

Welcome to the comprehensive documentation suite for **loxilb-ebpf-agent**, a GPU-aware observability agent designed for intelligent load balancing of AI/ML workloads in the loxilb ecosystem.

---

## 📚 Documentation Overview

This documentation is organized into five main sections, designed to serve different audiences and use cases:

### 1. [Architecture Overview](./ARCHITECTURE_OVERVIEW.md) 🏗️
**Target Audience:** Architects, technical leads, new developers

**What you'll learn:**
- System design and component interactions
- Three-layer monitoring architecture (eBPF, NVML, bpftime)
- Data flow from GPU workloads to loxilb routing decisions
- Deployment models (Kubernetes, Docker, systemd)
- Performance characteristics and scalability limits
- Technology stack and dependencies

**Key Topics:**
- Layer 1: Host-side eBPF (Production Ready ✅)
- Layer 2: NVML Device Metrics (Production Ready ✅)
- Layer 3: GPU Kernel Hooks (Experimental ⚠️)
- Integration with loxilb load balancer
- Future roadmap (Phases 1-5)

**Start here if:** You're new to the project or need to understand the big picture.

---

### 2. [GPU Monitor Deep Dive](./GPU_MONITOR_DEEP_DIVE.md) 🔍
**Target Audience:** Developers working with loxilb-gpu-monitor, researchers

**What you'll learn:**
- In-depth analysis of the loxilb-gpu-monitor component
- BPF program internals (kprobe/kretprobe implementations)
- Shared memory pub/sub system architecture
- kernel eBPF integration and limitations
- Performance impact and overhead analysis
- Known limitations and workarounds

**Key Topics:**
- `gpu_device_monitor.bpf.c` - BPF program structure
- `gpu_events_pubsub.h` - Shared memory protocol
- `gpu_device_monitor.c` - Userspace monitor
- Integration with main agent via shared memory
- Extension points for custom monitoring

**Start here if:** You need to understand Layer 3 (bpftime) implementation details or extend GPU kernel monitoring.

---

### 3. [CUDA Probing Extension Guide](./CUDA_PROBING_EXTENSION_GUIDE.md) 🚀
**Target Audience:** Developers extending GPU monitoring capabilities

**What you'll learn:**
- Roadmap for extending basic monitoring to advanced state tracing
- Phase 1: Dynamic kernel discovery (wildcard attachment)
- Phase 2: vLLM hybrid instrumentation (Python ↔ GPU correlation)
- Phase 3: Advanced memory tracking (fragmentation, leak detection)
- Phase 4: Multi-GPU coordination (NUMA affinity)
- Phase 5: NCCL collective monitoring (distributed training)

**Key Topics:**
- Dynamic CUDA kernel discovery techniques
- Hybrid Python/eBPF instrumentation patterns
- Memory lifecycle tracking
- Multi-GPU P2P transfer monitoring
- Distributed tracing across nodes

**Start here if:** You want to add support for new CUDA operations or implement advanced tracing features.

---

### 4. [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md) 🔮
**Target Audience:** Architects, senior developers planning future capabilities

**What you'll learn:**
- Vision for comprehensive AI workload observability
- Execution graph tracing (kernel dependency analysis)
- Memory fragmentation prediction
- Multi-GPU NUMA affinity optimization
- Distributed training straggler detection
- Predictive analytics and ML-based forecasting

**Key Topics:**
- DAG-based execution graph construction
- Real-time fragmentation analysis
- Cross-node event correlation with logical clocks
- Proactive resource management
- Research areas (ML-based performance modeling)

**Start here if:** You're planning long-term features or researching advanced observability techniques.

---

### 5. [Troubleshooting and Debugging Guide](./TROUBLESHOOTING_GUIDE.md) 🔧
**Target Audience:** DevOps engineers, SREs, developers debugging issues

**What you'll learn:**
- Common issues and step-by-step solutions
- Debugging tools (bpftool, bpftrace, nvidia-smi)
- Performance troubleshooting (high CPU, memory leaks)
- Integration problems (loxilb, Prometheus, Kubernetes)
- eBPF-specific issues (verifier errors, probe attachment)
- Layer 3 (bpftime) troubleshooting

**Key Topics:**
- Permission issues (CAP_BPF, BPF filesystem)
- No metrics collected (NVML, probe attachment)
- High CPU usage (profiling, optimization)
- Stale metrics (monitoring loop health)
- Advanced debugging (ftrace, packet capture)

**Start here if:** Something isn't working and you need to diagnose the issue.

---

### 6. [Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md) 👨‍💻
**Target Audience:** Developers contributing new features

**What you'll learn:**
- Development environment setup (dependencies, IDE config)
- Code organization and package structure
- How to add new metrics (Prometheus integration)
- Creating custom eBPF programs (BPF C → Go loader)
- Extending the Go agent (new monitors, event types)
- Testing guidelines (unit, integration, profiling)
- Contributing workflow (Git, code review)

**Key Topics:**
- Step-by-step examples (memory fragmentation metric, stream synchronization tracing)
- Performance profiling (CPU, memory, eBPF)
- Testing patterns (mocking, integration tests)
- Commit message conventions
- Code review checklist

**Start here if:** You're ready to contribute code or extend the agent with custom features.

---

## 🎯 Quick Navigation by Role

### For New Developers
1. Read [Architecture Overview](./ARCHITECTURE_OVERVIEW.md) - Understand the system
2. Review [GPU Monitor Deep Dive](./GPU_MONITOR_DEEP_DIVE.md) - Learn component details
3. Follow [Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md) - Set up environment
4. Keep [Troubleshooting Guide](./TROUBLESHOOTING_GUIDE.md) handy

### For Feature Development
1. Check [CUDA Probing Extension Guide](./CUDA_PROBING_EXTENSION_GUIDE.md) - See if your feature is already planned
2. Review [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md) - Understand future direction
3. Follow [Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md) - Implementation patterns
4. Test thoroughly using [Troubleshooting Guide](./TROUBLESHOOTING_GUIDE.md)

### For Operations/Deployment
1. Read [Architecture Overview](./ARCHITECTURE_OVERVIEW.md) - Deployment models section
2. Bookmark [Troubleshooting Guide](./TROUBLESHOOTING_GUIDE.md) - For incident response
3. Monitor using metrics from [Architecture Overview](./ARCHITECTURE_OVERVIEW.md) - Performance section

### For Research/Experimentation
1. Start with [GPU Monitor Deep Dive](./GPU_MONITOR_DEEP_DIVE.md) - Layer 3 internals
2. Explore [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md) - Research directions
3. Implement POCs using [Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md)

---

## 📖 Documentation Conventions

### Status Indicators

Throughout the documentation, you'll see these status indicators:

- ✅ **Production Ready:** Stable, tested, recommended for production use
- ⚠️ **Experimental:** Works but may have limitations or require special setup
- 🚧 **In Progress:** Actively being developed
- 📋 **Planned:** Designed but not yet implemented
- 🔮 **Future:** Research phase, long-term vision
- 🔬 **Research:** Proof-of-concept, not for production

### Code Examples

```bash
# Shell commands are shown with $ prompt
$ make build

# Output is shown without prompt
Building loxilb-ebpf-agent...
```

```yaml
# YAML configuration examples
config_key: value
```

```go
// Go code examples
func Example() {}
```

```c
// C/eBPF code examples
SEC("uprobe/function")
int probe() { return 0; }
```

### File Paths

- Absolute paths: `/Users/gongseoghwan/go/src/loxilb-ebpf-agent/main.go`
- Relative paths (from repo root): `pkg/gpumon/monitor.go`
- References: [main.go](../main.go)

---

## 🔗 External Resources

### Project Links
- **GitHub Repository:** https://github.com/loxilb-io/loxilb-agent
- **loxilb Load Balancer:** https://github.com/loxilb-io/loxilb
- **Issue Tracker:** https://github.com/loxilb-io/loxilb-agent/issues
- **Slack Community:** #loxilb-ebpf-agent

### Technology Documentation
- **eBPF:** https://ebpf.io/
- **libbpf:** https://github.com/libbpf/libbpf
- **bpftime:** https://github.com/eunomia-bpf/bpftime
- **NVML API:** https://docs.nvidia.com/deploy/nvml-api/
- **CUDA Runtime:** https://docs.nvidia.com/cuda/cuda-runtime-api/
- **Prometheus:** https://prometheus.io/docs/

### Related Documentation in Repo
- `README.md` - Project overview and quick start
- `dev-docs/` - Detailed development notes
  - `PHASE1_PLAN.md` - Dynamic kernel discovery plan
  - `VLLM_HYBRID_INSTRUMENTATION_DETAILS.md` - vLLM integration
  - `PRODUCTION_READINESS_ROADMAP.md` - Production hardening
- `3rdparty/bpftime/example/gpu/loxilb-gpu-monitor/README.md` - Layer 3 usage

---

## 🤝 Contributing to Documentation

Found an error or want to improve the documentation?

1. **Small fixes:** Edit the markdown file directly and submit a PR
2. **New sections:** Discuss in GitHub issues first
3. **Examples:** Code examples are always welcome!
4. **Diagrams:** Use ASCII art or link to external diagrams

**Documentation Style Guide:**
- Use clear, concise language
- Include code examples for every concept
- Explain the "why" not just the "how"
- Add troubleshooting tips to relevant sections
- Use diagrams to explain complex concepts
- Keep examples up-to-date with code changes

---

## 📝 Documentation Changelog

### Version 1.0 (January 27, 2026)
- Initial comprehensive documentation release
- Created 6 main documentation files
- Added extensive code examples
- Included troubleshooting guides
- Documented all three monitoring layers

### Future Planned Documentation
- Video tutorials for common tasks
- Interactive architecture diagrams
- Performance tuning cookbook
- Security best practices guide
- Multi-cluster deployment patterns

---

## 💬 Getting Help

**Documentation Questions:**
- Open a GitHub issue with label `documentation`
- Ask in Slack #loxilb-ebpf-agent

**Technical Support:**
- Check [Troubleshooting Guide](./TROUBLESHOOTING_GUIDE.md) first
- Search existing GitHub issues
- Post in Slack with debug logs
- Open a GitHub issue with label `bug` or `help-wanted`

**Feature Requests:**
- Review [CUDA Probing Extension Guide](./CUDA_PROBING_EXTENSION_GUIDE.md) and [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md)
- If not already planned, open GitHub issue with label `enhancement`
- Provide use case and expected benefits

---

## 🎓 Learning Path

### Beginner (0-2 weeks)
1. ✅ Read [Architecture Overview](./ARCHITECTURE_OVERVIEW.md)
2. ✅ Set up development environment ([Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md))
3. ✅ Run basic examples from project README
4. ✅ Deploy agent in test environment

### Intermediate (2-4 weeks)
1. ✅ Deep dive into [GPU Monitor Deep Dive](./GPU_MONITOR_DEEP_DIVE.md)
2. ✅ Experiment with Layer 1 & 2 monitoring
3. ✅ Add a custom metric ([Developer Extension Guide](./DEVELOPER_EXTENSION_GUIDE.md))
4. ✅ Contribute documentation fixes

### Advanced (1-3 months)
1. ✅ Master [CUDA Probing Extension Guide](./CUDA_PROBING_EXTENSION_GUIDE.md)
2. ✅ Implement Phase 1 features (dynamic kernel discovery)
3. ✅ Write custom eBPF programs
4. ✅ Contribute to [Advanced State Tracing Design](./ADVANCED_STATE_TRACING_DESIGN.md)

---

## ⭐ Documentation Quality

We strive for documentation that is:
- **Accurate:** Tested examples, verified commands
- **Complete:** Covers all features and edge cases
- **Clear:** Easy to understand for target audience
- **Up-to-date:** Synchronized with code changes
- **Actionable:** Readers can immediately apply what they learn

**Help us improve!** If any documentation is unclear, outdated, or missing, please let us know.

---

**Happy monitoring! 🚀**

*Last updated: January 27, 2026*
