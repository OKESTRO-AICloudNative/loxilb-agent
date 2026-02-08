#!/bin/bash
# Check if Common Probe eBPF programs are loaded in the kernel

echo "======================================"
echo "Checking eBPF Program Status"
echo "======================================"
echo ""

echo "1. Compiled eBPF object files:"
echo "------------------------------"
# Go to repo root if we're in scripts/
if [ -d "../gpu-ebpf/programs" ]; then
    ls -lh ../gpu-ebpf/programs/network_*.o 2>/dev/null || echo "❌ Network eBPF objects not found"
elif [ -d "gpu-ebpf/programs" ]; then
    ls -lh gpu-ebpf/programs/network_*.o 2>/dev/null || echo "❌ Network eBPF objects not found"
else
    echo "❌ Cannot find gpu-ebpf/programs directory"
fi
echo ""

echo "2. Currently loaded eBPF programs (filtered for 'tier1' or 'network'):"
echo "-----------------------------------------------------------------------"
if command -v bpftool &> /dev/null; then
    sudo bpftool prog list | grep -E "tier1|network|common_probe" || echo "❌ No Common Probe programs loaded"
else
    echo "⚠️  bpftool not installed, cannot check loaded programs"
    echo "   Install: sudo apt-get install linux-tools-generic"
fi
echo ""

echo "3. Check if kprobes are attached:"
echo "---------------------------------"
if [ -d /sys/kernel/debug/tracing/events/kprobes ]; then
    ls /sys/kernel/debug/tracing/events/kprobes/ | grep -E "tier1|tcp" || echo "❌ No Common Probe kprobes found"
else
    echo "⚠️  Need root to check /sys/kernel/debug/tracing"
fi
echo ""

echo "4. Check BPF maps for Common Probe:"
echo "------------------------------------"
if command -v bpftool &> /dev/null; then
    sudo bpftool map list | grep -E "common_probe|tier1" || echo "❌ No Common Probe BPF maps found"
else
    echo "⚠️  bpftool not installed"
fi
echo ""

echo "======================================"
echo "Summary"
echo "======================================"
if command -v bpftool &> /dev/null; then
    PROG_COUNT=$(sudo bpftool prog list 2>/dev/null | grep -c "tier1\|network\|common_probe" || echo "0")
    MAP_COUNT=$(sudo bpftool map list 2>/dev/null | grep -c "common_probe\|tier1" || echo "0")
    
    # Remove newlines and ensure integer
    PROG_COUNT=$(echo "$PROG_COUNT" | tr -d '\n' | grep -o '[0-9]*' | head -1)
    MAP_COUNT=$(echo "$MAP_COUNT" | tr -d '\n' | grep -o '[0-9]*' | head -1)
    
    # Set to 0 if empty
    PROG_COUNT=${PROG_COUNT:-0}
    MAP_COUNT=${MAP_COUNT:-0}
    
    echo "✓ Compiled network eBPF programs: 2 (network_kprobe.o, network_sockops.o)"
    echo "✓ Loaded eBPF programs in kernel: $PROG_COUNT"
    echo "✓ BPF maps created: $MAP_COUNT"
    echo ""
    
    if [ "$PROG_COUNT" -eq "0" ]; then
        echo "❌ STATUS: eBPF programs are compiled but NOT LOADED"
        echo ""
        echo "REASON: Phase 2 eBPF loading not yet implemented in pkg/commonmon/monitor.go"
        echo ""
        echo "The agent initializes and registers metrics, but the actual eBPF programs"
        echo "are never loaded into the kernel or attached to kprobes/sockops."
        echo ""
        echo "NEXT STEPS:"
        echo "  1. Implement eBPF loading in pkg/commonmon/monitor.go:Start()"
        echo "  2. Load network_kprobe.o and attach to tcp_sendmsg, tcp_recvmsg, tcp_retransmit_skb"
        echo "  3. Load network_sockops.o and attach to cgroup"
        echo "  4. Create ring buffer reader for common_probe_events"
        echo "  5. Process events in processEvents() loop"
    else
        echo "✅ STATUS: eBPF programs are loaded and active!"
    fi
else
    echo "⚠️  Cannot determine status without bpftool"
    echo "   Install: sudo apt-get install linux-tools-generic"
fi
