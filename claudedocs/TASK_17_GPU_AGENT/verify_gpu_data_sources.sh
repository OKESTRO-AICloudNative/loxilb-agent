#!/bin/bash
#
# GPU Agent Data Source Verification Script
# 
# This script automates verification of all 3 data sources:
# 1. Kernel eBPF (kprobes on CUDA functions)
# 2. bpftime (GPU-internal metrics) - optional
# 3. NVML (device metrics)
#
# Usage: sudo ./verify_gpu_data_sources.sh
#

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Test results
KERNEL_EBPF_OK=0
BPFTIME_OK=0
NVML_OK=0

echo_header() {
    echo ""
    echo "=========================================="
    echo "  $1"
    echo "=========================================="
    echo ""
}

echo_test() {
    echo -e "${BLUE}[TEST]${NC} $1"
}

echo_success() {
    echo -e "${GREEN}[✓]${NC} $1"
}

echo_fail() {
    echo -e "${RED}[✗]${NC} $1"
}

echo_warn() {
    echo -e "${YELLOW}[!]${NC} $1"
}

check_prerequisites() {
    echo_header "Prerequisites Check"
    
    local all_ok=1
    
    # Check if running as root
    if [ "$EUID" -ne 0 ]; then 
        echo_fail "This script must be run as root (sudo)"
        exit 1
    fi
    echo_success "Running as root"
    
    # Check kernel version
    echo_test "Checking kernel version..."
    KERNEL_VERSION=$(uname -r)
    KERNEL_MAJOR=$(echo "$KERNEL_VERSION" | cut -d. -f1)
    KERNEL_MINOR=$(echo "$KERNEL_VERSION" | cut -d. -f2)
    
    if [ "$KERNEL_MAJOR" -ge 5 ] && [ "$KERNEL_MINOR" -ge 4 ]; then
        echo_success "Kernel $KERNEL_VERSION (>= 5.4 required)"
    else
        echo_fail "Kernel $KERNEL_VERSION is too old (need >= 5.4)"
        all_ok=0
    fi
    
    # Check NVIDIA driver
    echo_test "Checking NVIDIA driver..."
    if command -v nvidia-smi &> /dev/null; then
        DRIVER_VERSION=$(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -1)
        echo_success "NVIDIA driver $DRIVER_VERSION installed"
    else
        echo_fail "nvidia-smi not found - NVIDIA driver not installed"
        all_ok=0
    fi
    
    # Check CUDA
    echo_test "Checking CUDA toolkit..."
    if command -v nvcc &> /dev/null; then
        CUDA_VERSION=$(nvcc --version | grep "release" | awk '{print $5}' | sed 's/,//')
        echo_success "CUDA $CUDA_VERSION installed"
    else
        echo_warn "nvcc not found - CUDA toolkit not installed (optional)"
    fi
    
    # Check BPF filesystem
    echo_test "Checking BPF filesystem..."
    if mount | grep -q "bpf"; then
        echo_success "BPF filesystem mounted at /sys/fs/bpf"
    else
        echo_warn "BPF filesystem not mounted, mounting now..."
        mkdir -p /sys/fs/bpf
        mount -t bpf bpffs /sys/fs/bpf
        if mount | grep -q "bpf"; then
            echo_success "BPF filesystem mounted successfully"
        else
            echo_fail "Failed to mount BPF filesystem"
            all_ok=0
        fi
    fi
    
    # Check BTF support
    echo_test "Checking BTF support..."
    if [ -f /sys/kernel/btf/vmlinux ]; then
        echo_success "BTF supported (CO-RE available)"
    else
        echo_warn "BTF not available - CO-RE won't work"
    fi
    
    # Check development tools
    echo_test "Checking development tools..."
    local missing_tools=()
    
    command -v clang &> /dev/null || missing_tools+=("clang")
    command -v bpftool &> /dev/null || missing_tools+=("bpftool")
    
    if [ ${#missing_tools[@]} -eq 0 ]; then
        echo_success "All development tools installed"
    else
        echo_fail "Missing tools: ${missing_tools[*]}"
        echo "      Install with: apt-get install clang bpftool libbpf-dev"
        all_ok=0
    fi
    
    if [ $all_ok -eq 0 ]; then
        echo ""
        echo_fail "Prerequisites not met. Please fix issues above."
        exit 1
    fi
    
    echo ""
    echo_success "All prerequisites met!"
}

test_kernel_ebpf() {
    echo_header "Test 1: Kernel eBPF (CUDA uprobes)"
    
    echo_test "Searching for CUDA symbols..."
    
    # Find libcudart.so
    LIBCUDA=$(find /usr -name "libcudart.so*" 2>/dev/null | grep -v "\.debug" | head -1)
    if [ -z "$LIBCUDA" ]; then
        echo_fail "libcudart.so not found"
        echo "      Install CUDA toolkit: apt-get install nvidia-cuda-toolkit"
        return 1
    fi
    echo_success "Found CUDA runtime: $LIBCUDA"
    
    # Check for cudaMalloc symbol
    echo_test "Checking CUDA symbols..."
    if nm -D "$LIBCUDA" 2>/dev/null | grep -q "cudaMalloc"; then
        echo_success "cudaMalloc symbol found"
    else
        echo_fail "cudaMalloc symbol not found in $LIBCUDA"
        return 1
    fi
    
    # Check if we can attach uprobes
    echo_test "Checking uprobe support..."
    if [ -d /sys/kernel/debug/tracing/events/uprobes ]; then
        echo_success "Uprobe support available"
    else
        echo_warn "Uprobe events not found in debugfs"
    fi
    
    # Check available filter functions (kernel symbols)
    echo_test "Checking kernel tracepoints..."
    if [ -f /sys/kernel/debug/tracing/available_filter_functions ]; then
        NVIDIA_SYMBOLS=$(cat /sys/kernel/debug/tracing/available_filter_functions | grep -c "nvidia" || echo "0")
        if [ "$NVIDIA_SYMBOLS" -gt 0 ]; then
            echo_success "Found $NVIDIA_SYMBOLS NVIDIA kernel symbols"
        else
            echo_warn "No NVIDIA symbols in kernel (will use uprobes instead)"
        fi
    else
        echo_warn "Cannot access available_filter_functions (need debugfs)"
    fi
    
    KERNEL_EBPF_OK=1
    echo ""
    echo_success "Kernel eBPF data source: READY ✓"
}

test_bpftime() {
    echo_header "Test 2: bpftime (GPU-internal metrics) [OPTIONAL]"
    
    # Check if bpftime is installed
    echo_test "Checking bpftime installation..."
    if command -v bpftime &> /dev/null; then
        BPFTIME_VERSION=$(bpftime --version 2>&1 | head -1 || echo "unknown")
        echo_success "bpftime installed: $BPFTIME_VERSION"
    else
        echo_warn "bpftime not installed"
        echo "      This is optional for Phase 1-5"
        echo "      Install for Phase 6: see 3rdparty/bpftime/README.md"
        return 0
    fi
    
    # Check if bpftime directory exists
    echo_test "Checking bpftime runtime..."
    if [ -d "$HOME/.bpftime" ]; then
        echo_success "bpftime runtime directory exists"
    else
        echo_warn "bpftime runtime directory not found at ~/.bpftime"
        return 0
    fi
    
    # Check if bpftime maps directory exists (would exist if running)
    echo_test "Checking bpftime status..."
    if [ -d "/sys/fs/bpf/bpftime/" ]; then
        echo_success "bpftime is running (maps directory exists)"
        
        # List maps
        echo_test "Available bpftime maps:"
        ls -1 /sys/fs/bpf/bpftime/ | while read map; do
            echo "      - $map"
        done
        
        BPFTIME_OK=1
    else
        echo_warn "bpftime not currently running"
        echo "      This is normal - bpftime runs when GPU workload starts"
    fi
    
    echo ""
    echo_success "bpftime data source: AVAILABLE (optional) ✓"
}

test_nvml() {
    echo_header "Test 3: NVML (Device metrics)"
    
    # Check for NVML library
    echo_test "Checking NVML library..."
    NVML_LIB=$(ldconfig -p | grep "libnvidia-ml.so" | awk '{print $NF}' | head -1)
    if [ -z "$NVML_LIB" ]; then
        echo_fail "libnvidia-ml.so not found"
        echo "      Install NVIDIA driver"
        return 1
    fi
    echo_success "Found NVML library: $NVML_LIB"
    
    # Check for NVML header
    echo_test "Checking NVML header..."
    NVML_HEADER=$(find /usr -name "nvml.h" 2>/dev/null | head -1)
    if [ -z "$NVML_HEADER" ]; then
        echo_warn "nvml.h not found (needed for compilation)"
        echo "      Install: apt-get install nvidia-cuda-toolkit"
    else
        echo_success "Found NVML header: $NVML_HEADER"
    fi
    
    # Test nvidia-smi (uses NVML)
    echo_test "Testing NVML via nvidia-smi..."
    if nvidia-smi --query-gpu=count --format=csv,noheader &> /dev/null; then
        GPU_COUNT=$(nvidia-smi --query-gpu=count --format=csv,noheader | head -1)
        echo_success "NVML working - detected $GPU_COUNT GPU(s)"
        
        # Show GPU info
        echo_test "GPU Information:"
        nvidia-smi --query-gpu=index,name,memory.total,temperature.gpu,power.draw \
            --format=csv,noheader | while IFS=',' read -r idx name mem temp power; do
            echo "      GPU $idx: $name"
            echo "        Memory: $mem"
            echo "        Temp: $temp"
            echo "        Power: $power"
        done
        
    else
        echo_fail "nvidia-smi query failed"
        return 1
    fi
    
    NVML_OK=1
    echo ""
    echo_success "NVML data source: READY ✓"
}

create_test_programs() {
    echo_header "Creating Test Programs"
    
    local test_dir="/tmp/gpu-agent-test"
    mkdir -p "$test_dir"
    
    echo_test "Creating test directory: $test_dir"
    
    # Create simple CUDA test program
    cat > "$test_dir/test.cu" <<'EOF'
#include <stdio.h>
#include <cuda_runtime.h>

__global__ void simpleKernel(int *data) {
    int idx = threadIdx.x;
    data[idx] = idx * 2;
}

int main() {
    printf("Simple CUDA Test\n");
    printf("PID: %d\n", getpid());
    
    int *d_data;
    cudaMalloc(&d_data, 256 * sizeof(int));
    
    simpleKernel<<<1, 256>>>(d_data);
    cudaDeviceSynchronize();
    
    cudaFree(d_data);
    
    printf("✓ Test complete\n");
    return 0;
}
EOF
    
    # Try to compile if nvcc available
    if command -v nvcc &> /dev/null; then
        echo_test "Compiling CUDA test program..."
        if nvcc "$test_dir/test.cu" -o "$test_dir/test_cuda" 2>/dev/null; then
            echo_success "CUDA test program compiled: $test_dir/test_cuda"
            
            # Run it
            echo_test "Running CUDA test program..."
            if "$test_dir/test_cuda"; then
                echo_success "CUDA test program executed successfully"
            else
                echo_warn "CUDA test program failed to execute"
            fi
        else
            echo_warn "Failed to compile CUDA test program"
        fi
    else
        echo_warn "nvcc not available - skipping CUDA test compilation"
    fi
    
    echo ""
    echo "Test programs created in: $test_dir"
}

print_summary() {
    echo_header "Verification Summary"
    
    echo "Data Source Status:"
    echo ""
    
    if [ $KERNEL_EBPF_OK -eq 1 ]; then
        echo_success "Kernel eBPF: READY for implementation"
    else
        echo_fail "Kernel eBPF: NOT READY"
    fi
    
    if [ $NVML_OK -eq 1 ]; then
        echo_success "NVML: READY for implementation"
    else
        echo_fail "NVML: NOT READY"
    fi
    
    if [ $BPFTIME_OK -eq 1 ]; then
        echo_success "bpftime: AVAILABLE (optional for Phase 6)"
    else
        echo_warn "bpftime: Not available (optional)"
    fi
    
    echo ""
    
    if [ $KERNEL_EBPF_OK -eq 1 ] && [ $NVML_OK -eq 1 ]; then
        echo_success "✅ Ready to start GPU agent implementation!"
        echo ""
        echo "Next steps:"
        echo "  1. Review documentation: claudedocs/TASK_17_GPU_AGENT/"
        echo "  2. See detailed test guide: 15_DATA_SOURCE_VERIFICATION_GUIDE.md"
        echo "  3. Start Phase 1 implementation: 05_PHASED_IMPLEMENTATION.md"
        echo ""
        return 0
    else
        echo_fail "❌ Some data sources are not ready"
        echo ""
        echo "Please fix the issues above before starting implementation."
        echo "See troubleshooting guide in 15_DATA_SOURCE_VERIFICATION_GUIDE.md"
        echo ""
        return 1
    fi
}

# Main execution
main() {
    echo_header "GPU Agent Data Source Verification"
    echo "This script verifies that all data sources are ready"
    echo ""
    
    check_prerequisites
    test_kernel_ebpf
    test_bpftime
    test_nvml
    create_test_programs
    print_summary
}

main "$@"
