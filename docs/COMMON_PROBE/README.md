# Tier 1 Common Probe Documentation

## Overview

This directory contains comprehensive documentation for the **Tier 1 Common Probe** - a framework-agnostic eBPF-based monitoring system for AI inference workloads. The system provides kernel-level observability without requiring application modifications.

**Current Release Status**: Phase 1-2 Complete (Network Monitoring Operational)

## Quick Links

| Document | Purpose | Audience |
|----------|---------|----------|
| [TIER1_COMMON_PROBE_QUICKSTART.md](./TIER1_COMMON_PROBE_QUICKSTART.md) | Build, test, and verify Common Probe | Developers, DevOps |
| [COMMON_PROBE_INTEGRATION_GUIDE.md](./COMMON_PROBE_INTEGRATION_GUIDE.md) | Step-by-step integration testing | QA, Integration Engineers |
| [TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md](./TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md) | Architecture and implementation strategy | Architects, Senior Engineers |
| [TIER1_COMMON_PROBE_DEEPDIVE.md](./TIER1_COMMON_PROBE_DEEPDIVE.md) | Technical deep dive and troubleshooting | Expert Engineers |
| [PHASE1_2_COMPLETION_STATUS.md](./PHASE1_2_COMPLETION_STATUS.md) | Implementation status and validation results | Project Managers, Stakeholders |
| [COMMON_PROBE_REQUIREMENT.md](./COMMON_PROBE_REQUIREMENT.md) | Original requirements specification | All |

## Implementation Status

### ✅ Phase 1-2: Ring Buffer + Network Monitoring (COMPLETE)

**Validated: 2026-02-09** | **Production Ready**

#### Implemented Components
- **Ring Buffer Infrastructure**
  - libbpf-based zero-copy event streaming
  - 8MB default size (configurable)
  - CGO callback integration pattern
  - Per-CPU ring buffer (no lock contention)

- **Network TCP Monitoring**
  - Kprobes: `tcp_sendmsg`, `tcp_recvmsg`, `tcp_retransmit_skb`
  - Connection lifecycle: `tcp_v4_connect`, `tcp_close`
  - RTT latency measurement (kprobe entry/kretprobe return)
  - 4-tuple connection tracking (src/dst IP:port)

- **14 Network Metrics**
  ```
  loxilb_agent_network_rtt_avg_ms
  loxilb_agent_network_rtt_min_ms
  loxilb_agent_network_rtt_max_ms
  loxilb_agent_network_connections_active
  loxilb_agent_network_connections_established_total
  loxilb_agent_network_connections_closed_total
  loxilb_agent_network_bytes_sent_total
  loxilb_agent_network_bytes_received_total
  loxilb_agent_network_retransmissions_total
  loxilb_agent_network_throughput_bytes_sent
  loxilb_agent_network_throughput_bytes_received
  loxilb_agent_common_probe_events_total
  loxilb_agent_common_probe_events_dropped
  loxilb_agent_common_probe_bytes_submitted
  ```

#### Performance Metrics (Production Validation)
- **Events Processed**: 688,536 events
- **Events Dropped**: 0
- **CPU Overhead**: <0.5% (measured on Jetson Xavier)
- **RTT Latency Range**: 17.7 - 37.7 microseconds
- **Throughput**: ~6,885 events/sec peak

#### File Structure
```
pkg/commonmon/                  ✅ Fully Implemented
├── monitor.go                  ✅ Orchestrator with libbpf CGO
├── bpf_reader.go              ✅ Ring buffer reader
├── collectors.go              ✅ Network event processing
├── events.go                  ✅ Event structures
├── connection_tracker.go      ✅ TCP connection state
├── metrics.go                 ✅ Prometheus metrics
├── safety.go                  ✅ Safety breaker
└── *_test.go                  ✅ Unit tests

pkg/gpumon/
└── common_probe_monitor_wrapper.go  ✅ Integration wrapper

gpu-ebpf/programs/
├── network_kprobe.bpf.c       ✅ TCP kprobes (457 lines)
└── network_sockops.bpf.c      ✅ Sockops RTT tracking

gpu-ebpf/headers/
├── common_probe_events.h      ✅ Event definitions
├── common_probe_maps.h        ✅ BPF map definitions
└── tier1_network.bpf.h        ✅ Network helpers
```

### 📋 Phase 3-5: Scheduler, Memory, Thermal (PLANNED)

**Infrastructure Ready** | Headers and Go collectors prepared for future implementation

- **Phase 3**: Scheduler probes
  - Tracepoints: `sched_switch`, `sched_wakeup`
  - Metrics: Runqueue latency, context switches, preemption
  - Headers ready: `tier1_sched.bpf.h`

- **Phase 4**: Memory probes
  - Tracepoints: `oom:oom_kill`, `kmem:mm_page_alloc_extfrag`
  - Metrics: OOM kills, page faults, memory pressure
  - Headers ready: `tier1_memory.bpf.h`

- **Phase 5**: Thermal probes
  - Tracepoints: `power:cpu_frequency`, `thermal:thermal_zone_trip`
  - Metrics: CPU throttling, thermal zone trips
  - Headers ready: `tier1_thermal.bpf.h`

## Getting Started

### For First-Time Users

1. **Read Quickstart**: [TIER1_COMMON_PROBE_QUICKSTART.md](./TIER1_COMMON_PROBE_QUICKSTART.md)
   - Build instructions
   - Basic testing
   - Metric verification

2. **Run Integration Tests**: [COMMON_PROBE_INTEGRATION_GUIDE.md](./COMMON_PROBE_INTEGRATION_GUIDE.md)
   - Step-by-step validation
   - Expected output
   - Troubleshooting

### For Integration Engineers

1. **Review Architecture**: [TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md](./TIER1_COMMON_PROBE_IMPLEMENTATION_PLAN.md)
2. **Check Validation Results**: [PHASE1_2_COMPLETION_STATUS.md](./PHASE1_2_COMPLETION_STATUS.md)
3. **Understand Technical Details**: [TIER1_COMMON_PROBE_DEEPDIVE.md](./TIER1_COMMON_PROBE_DEEPDIVE.md)

### For Production Deployment

**Prerequisites**:
- Linux kernel 5.8+ (eBPF ring buffer support)
- BTF enabled (`/sys/kernel/btf/vmlinux` exists)
- Root privileges (for eBPF operations)
- Go 1.21+
- Clang/LLVM 14+

**Basic Deployment**:
```bash
# Build
make subsys    # Build eBPF programs
make build     # Build agent

# Run
sudo ./loxilb-agent --enable-common-probe --log-level=info

# Verify
curl http://localhost:11111/metrics | grep loxilb_agent_network
```

## Key Features

### 🎯 Framework-Agnostic
- Works with vLLM, Triton, TensorFlow Serving, any AI inference framework
- No application code changes required
- Pure kernel-level tracing

### ⚡ Production-Ready Performance
- <1% CPU overhead
- Zero-copy ring buffer
- Safety breaker prevents overload
- Validated with 688K+ events

### 📊 Comprehensive Metrics
- Network: TCP latency, connections, throughput, retransmissions
- (Future) Scheduler: CPU scheduling latency, context switches
- (Future) Memory: OOM events, page faults, pressure
- (Future) Thermal: CPU throttling, frequency scaling

### 🔒 Safety Mechanisms
- Configurable ring buffer size (default 8MB)
- Rate limiting (default 10K events/sec)
- Automatic probe detachment on overload
- PID filtering support

## Metrics Namespace

All metrics use the `loxilb_agent` namespace:
- Network: `loxilb_agent_network_*`
- Internal: `loxilb_agent_common_probe_*`
- (Future) Scheduler: `loxilb_agent_sched_*`
- (Future) Memory: `loxilb_agent_memory_*`
- (Future) Thermal: `loxilb_agent_thermal_*`

## Configuration Options

```bash
# Enable Common Probe
--enable-common-probe

# Set log level
--log-level=info|debug

# Configure metrics port (default: 11111)
--metrics-port=11111
```

**Go Configuration**:
```go
config := &commonmon.CommonMonitorConfig{
    EnableNetwork: true,
    EnableSched:   false,  // Phase 3
    EnableMemory:  false,  // Phase 4
    EnableThermal: false,  // Phase 5
    
    RingBufferSizeMB: 8,
    MaxEventsPerSec:  10000,
    
    TracePIDs: []uint32{},  // Empty = trace all
    
    MetricsNamespace: "loxilb_agent",
    InstanceID:       "localhost",
}
```

## Troubleshooting

### Common Issues

1. **"Permission denied" when starting agent**
   - Solution: Run with `sudo` (eBPF requires root)

2. **"Failed to load BPF object"**
   - Check: BTF support (`ls /sys/kernel/btf/vmlinux`)
   - Check: eBPF programs built (`ls gpu-ebpf/programs/*.o`)

3. **No metrics appearing**
   - Generate network traffic: `curl http://example.com`
   - Check logs: `--log-level=debug`
   - Verify metrics endpoint: `curl localhost:11111/metrics`

4. **Events dropped**
   - Increase ring buffer: `RingBufferSizeMB: 16`
   - Enable safety breaker in config

See [TIER1_COMMON_PROBE_DEEPDIVE.md](./TIER1_COMMON_PROBE_DEEPDIVE.md) for detailed troubleshooting.

## Document Relationships

```
┌─────────────────────────────────────────────────────┐
│  COMMON_PROBE_REQUIREMENT.md                        │
│  (Original requirements - reference only)           │
└────────────────────┬────────────────────────────────┘
                     │
        ┌────────────┼────────────┐
        ▼            ▼            ▼
┌──────────────┐ ┌──────────────┐ ┌──────────────┐
│ QUICKSTART   │ │ INTEGRATION  │ │ IMPL PLAN    │
│ (Build/Test) │ │ (Testing)    │ │ (Architecture)│
└──────┬───────┘ └──────┬───────┘ └──────┬───────┘
       │                │                │
       └────────────────┼────────────────┘
                        ▼
              ┌─────────────────┐
              │  DEEP DIVE      │
              │  (Technical)    │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ PHASE1_2_STATUS │
              │ (Validation)    │
              └─────────────────┘
```

## Contact & Support

- **Documentation Issues**: File issue in project repository
- **Implementation Questions**: See [TIER1_COMMON_PROBE_DEEPDIVE.md](./TIER1_COMMON_PROBE_DEEPDIVE.md)
- **Requirements Clarification**: See [COMMON_PROBE_REQUIREMENT.md](./COMMON_PROBE_REQUIREMENT.md)

## Version History

| Version | Date | Changes |
|---------|------|---------|
| 1.2.0 | 2026-02-13 | Documentation synchronized with Phase 1-2 implementation |
| 1.1.0 | 2026-02-09 | Phase 1-2 completion validation |
| 1.0.0 | 2026-02-07 | Initial architecture and implementation plan |

---

**Last Updated**: 2026-02-13  
**Status**: Phase 1-2 Complete ✅ | Phase 3-5 Planned 📋
