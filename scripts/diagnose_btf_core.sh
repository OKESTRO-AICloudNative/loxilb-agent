#!/bin/bash

# CO-RE BTF Compatibility Diagnostic Script
# Diagnoses and fixes BTF issues while preserving CO-RE functionality

echo "🔍 Diagnosing CO-RE BTF compatibility issues..."
echo "=============================================="

# Check current environment
echo "1. System Information:"
uname -r
echo "Kernel: $(uname -r)"
echo "Architecture: $(uname -m)"
echo ""

echo "2. BTF Support Check:"
if [ -f /sys/kernel/btf/vmlinux ]; then
    echo "✅ BTF available: $(stat -c%s /sys/kernel/btf/vmlinux) bytes"
else
    echo "❌ BTF not available at /sys/kernel/btf/vmlinux"
fi
echo ""

echo "3. Available LLVM Tools:"
which clang-17 || echo "❌ clang-17 not found"
which llvm-17 || echo "❌ llvm-17 not found"
which bpftool || echo "❌ bpftool not found"
echo ""

echo "4. eBPF Object Analysis:"
if [ -f gpu-ebpf/kernel/gpu_mon.o ]; then
    echo "✅ eBPF object exists"
    file gpu-ebpf/kernel/gpu_mon.o
    echo ""

    echo "BTF information in eBPF object:"
    llvm-objdump -h gpu-ebpf/kernel/gpu_mon.o | grep -i btf || echo "❌ No BTF sections found"
else
    echo "❌ eBPF object not found"
fi
echo ""

echo "5. Generated vmlinux.h Analysis:"
if [ -f gpu-ebpf/kernel/vmlinux.h ]; then
    echo "✅ vmlinux.h exists ($(stat -c%s gpu-ebpf/kernel/vmlinux.h) bytes)"
    head -10 gpu-ebpf/kernel/vmlinux.h | grep -v "^$"
else
    echo "❌ vmlinux.h not generated"
fi
echo ""

echo "🛠️  POTENTIAL FIXES:"
echo "=================="

# Solution 1: Regenerate vmlinux.h with proper BTF
echo "Solution 1: Regenerate vmlinux.h with compatible BTF"
echo "cd gpu-ebpf/kernel"
echo "sudo bpftool btf dump file /sys/kernel/btf/vmlinux format c > vmlinux.h.new"
echo "mv vmlinux.h.new vmlinux.h"
echo ""

# Solution 2: Force clang-17 for BTF generation
echo "Solution 2: Use clang-17 explicitly for CO-RE"
echo "Update BPF_CFLAGS in Makefile:"
echo "CLANG := clang-17"
echo "BPF_CFLAGS += -g -D__TARGET_ARCH_x86"
echo ""

# Solution 3: Enable BTF debug info
echo "Solution 3: Enable BTF debug information"
echo "BPF_CFLAGS += -g -O2 -target bpf"
echo ""

# Solution 4: Verify libbpf version
echo "Solution 4: Check libbpf version compatibility"
echo "pkg-config --modversion libbpf"
echo ""

echo "🚀 Recommended fix sequence:"
echo "1. Run this script first to diagnose"
echo "2. Try regenerating vmlinux.h"
echo "3. Ensure clang-17 is used for compilation"
echo "4. Verify BTF sections are generated in eBPF object"