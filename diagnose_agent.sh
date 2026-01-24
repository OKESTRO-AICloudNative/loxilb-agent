#!/bin/bash
# Diagnostic script for GPU agent (non-systemd deployment)

echo "=== GPU Agent Process Status ==="
AGENT_PID=$(pgrep -f "loxilb-agent")
if [ -z "$AGENT_PID" ]; then
    echo "❌ Agent NOT running"
    echo ""
    echo "Check if it crashed:"
    echo "  tail -100 /tmp/loxilb-agent.log"
    echo ""
    echo "Start agent:"
    echo "  sudo ./loxilb-agent > /tmp/loxilb-agent.log 2>&1 &"
    exit 1
else
    echo "✅ Agent running (PID: $AGENT_PID)"
    ps -fp $AGENT_PID
fi

echo ""
echo "=== Agent Binary Info ==="
ls -lh ./loxilb-agent
echo "Built: $(stat -c '%y' ./loxilb-agent 2>/dev/null || stat -f '%Sm' ./loxilb-agent)"
echo ""

echo "=== Check Reusable Buffer Code ==="
if grep -q "proc_stats_buf.*calloc" gpu-ebpf/kernel/gpu_libdp.c; then
    echo "✅ Reusable buffer pattern found in source"
else
    echo "❌ Reusable buffer pattern NOT found - using old code!"
fi
echo ""

echo "=== Agent Logs (Last 50 lines) ==="
if [ -f /tmp/loxilb-agent.log ]; then
    tail -50 /tmp/loxilb-agent.log
else
    echo "❌ No log file at /tmp/loxilb-agent.log"
fi
echo ""

echo "=== eBPF Initialization Logs ==="
if [ -f /tmp/loxilb-agent.log ]; then
    grep -i "ebpf\|uprobe\|bpf\|load\|attach" /tmp/loxilb-agent.log | tail -20
else
    echo "No logs found"
fi
echo ""

echo "=== eBPF Map Data (Live Check) ==="
MAP_ID=$(sudo bpftool map list | grep "gpu_proc_stats_" | tail -1 | awk '{print $1}' | tr -d ':')
if [ -n "$MAP_ID" ]; then
    echo "Map ID: $MAP_ID"
    ENTRY_COUNT=$(sudo bpftool map dump id $MAP_ID -j 2>/dev/null | jq 'length' 2>/dev/null || echo "0")
    echo "Entries in map: $ENTRY_COUNT"
    
    if [ "$ENTRY_COUNT" -gt 0 ]; then
        echo "✅ Map has data - eBPF capturing events"
        echo ""
        echo "Sample entry:"
        sudo bpftool map dump id $MAP_ID -j 2>/dev/null | jq '.[0]' 2>/dev/null || sudo bpftool map dump id $MAP_ID | head -30
    else
        echo "⚠️  Map exists but EMPTY"
    fi
else
    echo "❌ Cannot find gpu_proc_stats map"
fi
echo ""

echo "=== Prometheus Metrics Check ==="
echo "eBPF metrics:"
curl -s http://localhost:9090/metrics | grep "gpu_agent_ebpf" | head -10
if [ $? -eq 0 ]; then
    COUNT=$(curl -s http://localhost:9090/metrics | grep "gpu_agent_ebpf" | wc -l)
    if [ "$COUNT" -eq 0 ]; then
        echo "❌ NO eBPF metrics exported!"
    else
        echo "✅ Found $COUNT eBPF metrics"
    fi
else
    echo "⚠️  Cannot connect to Prometheus endpoint"
fi
echo ""

echo "=== C Library Symbol Check ==="
if [ -f gpu-ebpf/kernel/libgpu_dp.a ]; then
    echo "✅ Static library exists"
    nm gpu-ebpf/kernel/libgpu_dp.a | grep -E "gpu_dp_get_proc_stats|gpu_dp_get_device_stats"
else
    echo "❌ Static library not found"
fi
echo ""

echo "=== Recent Stderr/Errors ==="
if [ -f /tmp/loxilb-agent.log ]; then
    grep -i "error\|fail\|panic\|fatal" /tmp/loxilb-agent.log | tail -20
    if [ $? -ne 0 ]; then
        echo "No errors found in logs"
    fi
else
    echo "No log file"
fi
echo ""

echo "=== Diagnostic Summary ==="
echo "1. Agent running: $([ -n "$AGENT_PID" ] && echo YES || echo NO)"
echo "2. eBPF map has data: $([ "$ENTRY_COUNT" -gt 0 ] 2>/dev/null && echo YES || echo NO)"
echo "3. eBPF metrics exported: $(curl -s http://localhost:9090/metrics | grep -q "gpu_agent_ebpf" && echo YES || echo NO)"
echo ""
echo "=== Next Steps ==="
if curl -s http://localhost:9090/metrics | grep -q "gpu_agent_ebpf"; then
    echo "✅ Everything working!"
else
    echo "To debug missing eBPF metrics:"
    echo "  1. Check if agent was rebuilt: make clean && make"
    echo "  2. Restart agent: sudo pkill loxilb-agent && sudo ./loxilb-agent > /tmp/loxilb-agent.log 2>&1 &"
    echo "  3. Watch logs: tail -f /tmp/loxilb-agent.log"
    echo "  4. Check map iteration: grep 'Collecting eBPF' /tmp/loxilb-agent.log"
fi
