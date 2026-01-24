#!/bin/bash
#
# mkgpu_env.sh - Setup kernel debugging and tracing environment for GPU agent
# Copyright (c) 2024-2025 LoxiLB Authors
#
# Prepares the system environment for GPU monitoring with eBPF:
# - Enables kernel debugging and tracing features
# - Sets up uprobe/kprobe requirements
# - Configures CUDA library detection paths
# - Validates GPU and eBPF prerequisites
#

set -e

# Configuration
DEBUGFS_MOUNT="/sys/kernel/debug"
TRACEFS_MOUNT="/sys/kernel/debug/tracing"
GPU_AGENT_DEBUG_PATH="/opt/loxilb/gpu-agent/debug"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

print_status() {
    echo -e "${BLUE}[GPU-ENV]${NC} $1"
}

print_success() {
    echo -e "${GREEN}✓${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}⚠️${NC} $1"
}

print_error() {
    echo -e "${RED}✗${NC} $1"
}

# Check if running as root
check_root() {
    if [ "$EUID" -ne 0 ]; then
        print_error "This script must be run as root (use sudo)"
        exit 1
    fi
}

# Mount debugfs if not already mounted
setup_debugfs() {
    print_status "Setting up kernel debug filesystem..."

    if ! mountpoint -q "$DEBUGFS_MOUNT"; then
        mkdir -p "$DEBUGFS_MOUNT"
        if mount -t debugfs none "$DEBUGFS_MOUNT"; then
            print_success "Debugfs mounted at $DEBUGFS_MOUNT"
        else
            print_error "Failed to mount debugfs"
            exit 1
        fi
    else
        print_success "Debugfs already mounted at $DEBUGFS_MOUNT"
    fi

    # Ensure proper permissions
    chmod 755 "$DEBUGFS_MOUNT"

    # Verify tracing directory exists
    if [ -d "$TRACEFS_MOUNT" ]; then
        print_success "Tracing filesystem available at $TRACEFS_MOUNT"
    else
        print_warning "Tracing filesystem not found - some debugging features may be limited"
    fi
}

# Enable kprobe/uprobe support
setup_probes() {
    print_status "Configuring kprobe/uprobe support..."

    # Enable kprobe events
    if [ -f "$TRACEFS_MOUNT/events/kprobes/enable" ]; then
        echo 1 > "$TRACEFS_MOUNT/events/kprobes/enable"
        print_success "Kprobe events enabled"
    fi

    # Enable uprobe events
    if [ -f "$TRACEFS_MOUNT/events/uprobes/enable" ]; then
        echo 1 > "$TRACEFS_MOUNT/events/uprobes/enable"
        print_success "Uprobe events enabled"
    fi

    # Enable function tracing for better debugging
    if [ -f "$TRACEFS_MOUNT/tracing_on" ]; then
        echo 1 > "$TRACEFS_MOUNT/tracing_on"
        print_success "Function tracing enabled"
    fi

    # Set trace buffer size (16MB for high-throughput GPU monitoring)
    if [ -f "$TRACEFS_MOUNT/buffer_size_kb" ]; then
        echo 16384 > "$TRACEFS_MOUNT/buffer_size_kb"
        print_success "Trace buffer size set to 16MB"
    fi
}

# Validate CUDA installation and libraries
validate_cuda() {
    print_status "Validating CUDA environment..."

    # Check for CUDA driver
    if command -v nvidia-smi &> /dev/null; then
        CUDA_VERSION=$(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -1)
        print_success "NVIDIA driver detected: $CUDA_VERSION"
    else
        print_warning "nvidia-smi not found - ensure NVIDIA drivers are installed"
    fi

    # Check for CUDA runtime libraries
    CUDA_LIBS=()
    COMMON_CUDA_PATHS=(
        "/usr/local/cuda/lib64"
        "/usr/lib/x86_64-linux-gnu"
        "/usr/lib64"
        "/lib/x86_64-linux-gnu"
        "/lib64"
        "/opt/cuda/lib64"
    )

    for path in "${COMMON_CUDA_PATHS[@]}"; do
        if [ -f "$path/libcudart.so" ]; then
            CUDA_LIBS+=("$path/libcudart.so")
        fi
        if [ -f "$path/libcuda.so" ]; then
            CUDA_LIBS+=("$path/libcuda.so")
        fi
    done

    if [ ${#CUDA_LIBS[@]} -gt 0 ]; then
        print_success "CUDA libraries found:"
        for lib in "${CUDA_LIBS[@]}"; do
            echo "  - $lib"
        done

        # Store library paths for uprobe configuration
        mkdir -p "$GPU_AGENT_DEBUG_PATH"
        printf '%s\n' "${CUDA_LIBS[@]}" > "$GPU_AGENT_DEBUG_PATH/cuda_lib_paths.txt"
        print_success "CUDA library paths cached for uprobe setup"
    else
        print_warning "No CUDA libraries found - GPU monitoring may not work"
    fi
}

# Check eBPF kernel features
validate_ebpf() {
    print_status "Validating eBPF kernel support..."

    # Check for required eBPF features
    REQUIRED_FEATURES=(
        "BPF_MAP_TYPE_PERCPU_HASH"
        "BPF_MAP_TYPE_PERCPU_ARRAY"
        "BPF_MAP_TYPE_RINGBUF"
        "BPF_PROG_TYPE_KPROBE"
        "BPF_PROG_TYPE_UPROBE"
    )

    # Check kernel config if available
    if [ -f "/proc/config.gz" ]; then
        CONFIG_FILE="/tmp/gpu_agent_config_check"
        zcat /proc/config.gz > "$CONFIG_FILE"

        # Check for essential eBPF config options
        if grep -q "CONFIG_BPF_SYSCALL=y" "$CONFIG_FILE"; then
            print_success "BPF syscall support enabled"
        else
            print_error "BPF syscall support not enabled in kernel"
        fi

        if grep -q "CONFIG_BPF_JIT=y" "$CONFIG_FILE"; then
            print_success "BPF JIT compilation enabled"
        else
            print_warning "BPF JIT compilation not enabled - performance may be reduced"
        fi

        rm -f "$CONFIG_FILE"
    else
        print_warning "Kernel config not available - unable to verify eBPF features"
    fi

    # Check for BPF filesystem support
    if grep -q bpf /proc/filesystems; then
        print_success "BPF filesystem support available"
    else
        print_error "BPF filesystem support not available"
        exit 1
    fi
}

# Set up GPU monitoring specific configurations
setup_gpu_monitoring() {
    print_status "Configuring GPU monitoring environment..."

    # Create debug output directory
    mkdir -p "$GPU_AGENT_DEBUG_PATH"
    chmod 755 "$GPU_AGENT_DEBUG_PATH"

    # Set up perf event limits for high-throughput monitoring
    if [ -f "/proc/sys/kernel/perf_event_max_contexts_per_stack" ]; then
        echo 8 > /proc/sys/kernel/perf_event_max_contexts_per_stack
        print_success "Perf event context limit increased for GPU monitoring"
    fi

    if [ -f "/proc/sys/kernel/perf_event_max_stack" ]; then
        echo 127 > /proc/sys/kernel/perf_event_max_stack
        print_success "Perf event stack depth limit set"
    fi

    # Enable BPF statistics collection
    if [ -f "/proc/sys/kernel/bpf_stats_enabled" ]; then
        echo 1 > /proc/sys/kernel/bpf_stats_enabled
        print_success "BPF statistics collection enabled"
    fi
}

# Main execution
main() {
    print_status "Setting up GPU agent environment..."

    check_root
    setup_debugfs
    setup_probes
    validate_cuda
    validate_ebpf
    setup_gpu_monitoring

    print_success "GPU agent environment setup complete!"
    print_status "Next steps:"
    echo "  1. Run: sudo ./scripts/mkgpu_bpffs.sh"
    echo "  2. Build GPU agent: make build"
    echo "  3. Run GPU agent: sudo ./gpu-agent"
    echo ""
    print_status "Debug information available at: $GPU_AGENT_DEBUG_PATH"
}

# Handle script arguments
case "${1:-setup}" in
    setup|"")
        main
        ;;
    validate)
        print_status "Validating GPU agent environment..."
        validate_cuda
        validate_ebpf
        ;;
    clean)
        print_status "Cleaning up GPU agent environment..."
        rm -rf "$GPU_AGENT_DEBUG_PATH"
        echo 0 > "$TRACEFS_MOUNT/events/kprobes/enable" 2>/dev/null || true
        echo 0 > "$TRACEFS_MOUNT/events/uprobes/enable" 2>/dev/null || true
        print_success "Environment cleanup complete"
        ;;
    help|--help|-h)
        echo "GPU Agent Environment Setup Script"
        echo ""
        echo "Usage: $0 [command]"
        echo ""
        echo "Commands:"
        echo "  setup     - Full environment setup (default)"
        echo "  validate  - Validate CUDA and eBPF support only"
        echo "  clean     - Clean up environment configurations"
        echo "  help      - Show this help message"
        ;;
    *)
        print_error "Unknown command: $1"
        echo "Run '$0 help' for usage information"
        exit 1
        ;;
esac