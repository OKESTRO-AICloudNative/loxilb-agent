# GPU Agent Utility Scripts

This directory contains utility scripts for setting up and managing the loxilb-ebpf-agent, following the proven patterns from loxilb's eBPF infrastructure.

## Scripts Overview

### 🚀 `install_gpu_agent.sh` - Complete Installation Script
**Primary installation tool** that automates the entire setup process.

```bash
# Standard installation
sudo ./scripts/install_gpu_agent.sh

# Custom installation location
sudo ./scripts/install_gpu_agent.sh --prefix /opt/gpu-agent

# Preview installation steps without executing
sudo ./scripts/install_gpu_agent.sh --dry-run

# Skip building (use existing binary)
sudo ./scripts/install_gpu_agent.sh --skip-build

# Install without systemd service
sudo ./scripts/install_gpu_agent.sh --skip-service
```

**Features:**
- ✅ Validates system prerequisites (kernel version, eBPF support, CUDA)
- ✅ Sets up eBPF environment and BPF filesystem
- ✅ Builds the GPU agent with eBPF subsystem
- ✅ Creates system user and directories
- ✅ Installs binaries and utilities to system paths
- ✅ Generates production-ready configuration
- ✅ Creates and enables systemd service
- ✅ Comprehensive post-installation validation

### 🛠️ `mkgpu_bpffs.sh` - BPF Filesystem Setup
Sets up BPF filesystem mount for GPU agent eBPF maps and programs.

```bash
# Setup BPF filesystem
sudo ./scripts/mkgpu_bpffs.sh
```

**What it does:**
- Mounts BPF filesystem at `/opt/loxilb/gpu-agent/dp/`
- Creates directory structure for eBPF maps and programs
- Sets appropriate permissions for GPU monitoring
- Validates kernel eBPF feature support

**Equivalent to loxilb's `mkllb_bpffs.sh` but GPU-agent specific paths**

### 🔧 `mkgpu_env.sh` - Environment Configuration
Comprehensive system environment setup for GPU monitoring with eBPF.

```bash
# Full environment setup
sudo ./scripts/mkgpu_env.sh

# Validate environment only
sudo ./scripts/mkgpu_env.sh validate

# Clean up environment
sudo ./scripts/mkgpu_env.sh clean

# Show help
./scripts/mkgpu_env.sh help
```

**Features:**
- 🔍 **Kernel Features**: Enables debugfs, tracing, kprobe/uprobe support
- 🎮 **CUDA Detection**: Validates NVIDIA drivers and CUDA libraries
- 🧠 **eBPF Validation**: Checks kernel eBPF capabilities and configuration
- ⚡ **Performance**: Sets perf event limits for high-throughput monitoring
- 📁 **Debug Setup**: Creates debug directories and caches CUDA paths

### 🔍 `gpu_agent_tool` - Debug and Monitoring Tool
Comprehensive debugging utility for GPU eBPF maps and statistics.

```bash
# Show process GPU statistics
sudo ./scripts/gpu_agent_tool --dump-proc-stats

# Show device statistics
sudo ./scripts/gpu_agent_tool --dump-device-stats

# List all eBPF maps
sudo ./scripts/gpu_agent_tool --list-maps

# Watch live statistics
sudo ./scripts/gpu_agent_tool --watch 2

# System information
sudo ./scripts/gpu_agent_tool --system-info

# Validate setup
sudo ./scripts/gpu_agent_tool --validate

# Show CUDA library paths
sudo ./scripts/gpu_agent_tool --cuda-libs

# Enable eBPF tracing
sudo ./scripts/gpu_agent_tool --trace
```

**Capabilities:**
- 📊 **Map Inspection**: Dump and analyze eBPF map contents
- 📈 **Live Monitoring**: Real-time GPU statistics watching
- 🔍 **System Validation**: Comprehensive setup verification
- 🐛 **Debug Support**: eBPF trace logging and troubleshooting
- 💾 **CUDA Integration**: Library detection and uprobe path validation

**Based on loxilb's `loxilb_dp_tool` with GPU-specific enhancements**

### 📦 `install-bpftool.sh` - BPF Tool Installation
Utility to install bpftool for eBPF debugging (existing script).

```bash
# Install bpftool
sudo ./scripts/install-bpftool.sh
```

## Usage Workflow

### 1. Fresh Installation
```bash
# One-command complete installation
sudo ./scripts/install_gpu_agent.sh

# Manual step-by-step (for development)
sudo ./scripts/mkgpu_env.sh
sudo ./scripts/mkgpu_bpffs.sh
make build
sudo systemctl start gpu-agent
```

### 2. Development Setup
```bash
# Setup environment for development
sudo ./scripts/mkgpu_env.sh
sudo ./scripts/mkgpu_bpffs.sh

# Build and test
make build
sudo ./gpu-agent --config=configs/dev.yaml

# Debug with tools
sudo ./scripts/gpu_agent_tool --watch
```

### 3. Production Deployment
```bash
# Production installation with custom settings
sudo ./scripts/install_gpu_agent.sh \
    --prefix /opt/loxilb-gpu \
    --user gpu-monitoring \
    --config-dir /etc/loxilb/gpu-agent

# Verify deployment
sudo ./scripts/gpu_agent_tool --validate
sudo systemctl status gpu-agent
```

### 4. Troubleshooting
```bash
# Validate environment
sudo ./scripts/mkgpu_env.sh validate

# Check system information
sudo ./scripts/gpu_agent_tool --system-info

# Monitor eBPF activity
sudo ./scripts/gpu_agent_tool --trace

# Dump all statistics
sudo ./scripts/gpu_agent_tool --dump-all-maps
```

## Script Relationships

```
install_gpu_agent.sh (Master Installer)
├── mkgpu_env.sh (Environment Setup)
├── mkgpu_bpffs.sh (BPF Filesystem)
├── make build (Build Process)
└── systemd service creation

gpu_agent_tool (Debug/Monitor)
├── Requires: mkgpu_bpffs.sh (BPF filesystem)
├── Uses: bpftool (eBPF debugging)
└── Reads: mkgpu_env.sh outputs (CUDA paths)
```

## Files Created by Scripts

### System Files
- `/usr/local/bin/gpu-agent` - Main binary
- `/usr/local/sbin/mkgpu_*` - Utility scripts
- `/usr/local/sbin/gpu_agent_tool` - Debug tool
- `/etc/systemd/system/gpu-agent.service` - Systemd service

### Configuration
- `/etc/gpu-agent/config.yaml` - Main configuration
- `/var/lib/gpu-agent/` - Data directory
- `/var/log/gpu-agent/` - Log directory

### Runtime
- `/opt/loxilb/gpu-agent/dp/` - BPF filesystem mount
- `/opt/loxilb/gpu-agent/debug/` - Debug information
- `/opt/loxilb/gpu-agent/debug/cuda_lib_paths.txt` - CUDA library cache

## Requirements

### System Requirements
- **OS**: Linux with kernel 5.8+ (for eBPF RINGBUF support)
- **GPU**: NVIDIA GPUs with CUDA drivers installed
- **Privileges**: Root access for eBPF operations

### Build Dependencies
```bash
sudo apt install -y \
    clang llvm libbpf-dev bpftool \
    linux-headers-$(uname -r) \
    libnvidia-ml-dev \
    gcc make golang-go
```

### Runtime Dependencies
- **eBPF**: Kernel with CONFIG_BPF_SYSCALL=y
- **CUDA**: NVIDIA drivers and CUDA runtime libraries
- **Network**: Access to loxilb gRPC endpoint (for integration)

## Security Considerations

### File Permissions
- Scripts require root privileges for eBPF operations
- Service runs as dedicated `gpu-agent` user for security
- Configuration files are readable only by service group
- BPF filesystem has restricted access permissions

### Network Security
- gRPC communication can be secured with TLS
- Prometheus metrics endpoint can be restricted
- No external network access required for basic operation

## Integration with loxilb

These scripts prepare the GPU agent for integration with loxilb load balancer:

1. **eBPF Data Plane**: Monitors GPU processes and correlates with HTTP requests
2. **Health API**: Provides real-time GPU health scores for routing decisions
3. **Metrics Export**: Exposes GPU metrics for loxilb consumption via Prometheus
4. **gRPC Service**: Enables direct health queries from loxilb control plane

The utility scripts ensure proper setup of all prerequisites for this integration.

## Troubleshooting

### Common Issues

**BPF filesystem mount fails**
```bash
# Check kernel support
grep bpf /proc/filesystems

# Manually mount
sudo mount -t bpf bpf /opt/loxilb/gpu-agent/dp/
```

**CUDA libraries not found**
```bash
# Re-run environment setup
sudo ./scripts/mkgpu_env.sh validate

# Check detected paths
sudo ./scripts/gpu_agent_tool --cuda-libs
```

**eBPF programs won't load**
```bash
# Check kernel version
uname -r

# Validate eBPF features
sudo ./scripts/gpu_agent_tool --validate

# Enable debug tracing
sudo ./scripts/gpu_agent_tool --trace
```

**Service fails to start**
```bash
# Check logs
sudo journalctl -u gpu-agent -f

# Validate configuration
sudo ./scripts/gpu_agent_tool --dump-config

# Test binary directly
sudo /usr/local/bin/gpu-agent --config /etc/gpu-agent/config.yaml --dry-run
```