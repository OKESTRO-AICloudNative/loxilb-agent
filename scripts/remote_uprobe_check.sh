#!/bin/bash
# Remote System Uprobe Verification
# Run this on the remote system after deploying the fix

echo "=================================================="
echo "🔍 GPU Uprobe Status Check"
echo "=================================================="
echo

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

# Check 1: eBPF Programs
echo "1️⃣  Checking eBPF program types..."
echo "---"
sudo bpftool prog show | grep -A2 "tag" | head -20
echo

# Look for uprobe/kprobe types (good) vs perf_event (bad)
if sudo bpftool prog show | grep -q "perf_event"; then
    echo -e "${YELLOW}⚠️  WARNING: Found perf_event programs${NC}"
    sudo bpftool prog show | grep "perf_event"
else
    echo -e "${GREEN}✅ No perf_event programs found${NC}"
fi

if sudo bpftool prog show | grep -q "kprobe"; then
    echo -e "${GREEN}✅ Found kprobe programs (uprobe shows as kprobe)${NC}"
    sudo bpftool prog show | grep "kprobe"
else
    echo -e "${YELLOW}⚠️  No kprobe programs found${NC}"
fi

# Check 2: GPU Maps
echo
echo "2️⃣  Checking GPU eBPF maps..."
echo "---"
sudo bpftool map show | grep gpu

# Check 3: Map Contents
echo
echo "3️⃣  Checking map contents..."
echo "---"

# Get map IDs
PID_MAP=$(sudo bpftool map show | grep "gpu_pid_device_" | awk '{print $1}' | tr -d ':')
PROC_MAP=$(sudo bpftool map show | grep "gpu_proc_stats_" | awk '{print $1}' | tr -d ':')

if [ -n "$PID_MAP" ]; then
    echo "PID Device Map (ID: $PID_MAP):"
    ELEM_COUNT=$(sudo bpftool map dump id $PID_MAP 2>/dev/null | grep "Found" | awk '{print $2}')
    if [ "$ELEM_COUNT" -gt 0 ] 2>/dev/null; then
        echo -e "${GREEN}✅ Found $ELEM_COUNT elements (events captured!)${NC}"
        sudo bpftool map dump id $PID_MAP | head -10
    else
        echo -e "${RED}❌ Map is empty (no events captured)${NC}"
    fi
else
    echo -e "${RED}❌ PID device map not found${NC}"
fi

echo

if [ -n "$PROC_MAP" ]; then
    echo "Process Stats Map (ID: $PROC_MAP):"
    ELEM_COUNT=$(sudo bpftool map dump id $PROC_MAP 2>/dev/null | grep "Found" | awk '{print $2}')
    if [ "$ELEM_COUNT" -gt 0 ] 2>/dev/null; then
        echo -e "${GREEN}✅ Found $ELEM_COUNT elements${NC}"
    else
        echo -e "${YELLOW}⚠️  Map is empty${NC}"
    fi
fi

# Check 4: Kernel Uprobe Events
echo
echo "4️⃣  Checking kernel uprobe events..."
echo "---"
if [ -f /sys/kernel/debug/tracing/uprobe_events ]; then
    UPROBE_COUNT=$(sudo cat /sys/kernel/debug/tracing/uprobe_events | wc -l)
    if [ "$UPROBE_COUNT" -gt 0 ]; then
        echo -e "${GREEN}✅ Found $UPROBE_COUNT uprobe events${NC}"
        sudo cat /sys/kernel/debug/tracing/uprobe_events | head -10
    else
        echo -e "${YELLOW}⚠️  No uprobe events registered${NC}"
    fi
else
    echo -e "${YELLOW}⚠️  Cannot access /sys/kernel/debug/tracing/uprobe_events${NC}"
fi

# Check 5: CUDA Library
echo
echo "5️⃣  Checking CUDA library..."
echo "---"
CUDA_LIB="/usr/lib/x86_64-linux-gnu/libcudart.so.11.5.117"
if [ -f "$CUDA_LIB" ]; then
    echo -e "${GREEN}✅ CUDA library found: $CUDA_LIB${NC}"
    ls -lh "$CUDA_LIB"
else
    echo -e "${RED}❌ CUDA library not found: $CUDA_LIB${NC}"
    echo "Searching for alternative CUDA libraries..."
    find /usr -name "libcudart.so*" 2>/dev/null | head -5
fi

# Check 6: GPU Agent Process
echo
echo "6️⃣  Checking GPU agent process..."
echo "---"
if pgrep -f gpu-agent > /dev/null; then
    echo -e "${GREEN}✅ GPU agent is running${NC}"
    ps aux | grep "[g]pu-agent"
else
    echo -e "${RED}❌ GPU agent is not running${NC}"
fi

# Check 7: GPU Agent Logs
echo
echo "7️⃣  Recent GPU agent logs..."
echo "---"
if [ -f /var/log/gpudp.log ]; then
    echo "Last 10 lines from /var/log/gpudp.log:"
    tail -10 /var/log/gpudp.log
elif journalctl -u gpu-agent >/dev/null 2>&1; then
    echo "Last 10 lines from journalctl:"
    sudo journalctl -u gpu-agent -n 10 --no-pager
else
    echo -e "${YELLOW}⚠️  No log file found${NC}"
fi

# Summary
echo
echo "=================================================="
echo "📊 Summary"
echo "=================================================="
echo

PERF_EVENT_COUNT=$(sudo bpftool prog show | grep -c "perf_event" || true)
KPROBE_COUNT=$(sudo bpftool prog show | grep -c "kprobe" || true)
MAP_WITH_DATA=0

if [ -n "$PID_MAP" ]; then
    ELEM_COUNT=$(sudo bpftool map dump id $PID_MAP 2>/dev/null | grep "Found" | awk '{print $2}')
    if [ "$ELEM_COUNT" -gt 0 ] 2>/dev/null; then
        MAP_WITH_DATA=1
    fi
fi

echo "eBPF Program Types:"
echo "  - perf_event: $PERF_EVENT_COUNT"
echo "  - kprobe/uprobe: $KPROBE_COUNT"
echo

if [ $PERF_EVENT_COUNT -gt 0 ] && [ $KPROBE_COUNT -eq 0 ]; then
    echo -e "${RED}❌ STATUS: BROKEN - Using perf_events instead of uprobes${NC}"
    echo "   → The fix may not be deployed or agent needs restart"
elif [ $KPROBE_COUNT -gt 0 ] && [ $MAP_WITH_DATA -eq 1 ]; then
    echo -e "${GREEN}✅ STATUS: WORKING - Uprobes attached and capturing events${NC}"
    echo "   → Everything is functioning correctly!"
elif [ $KPROBE_COUNT -gt 0 ] && [ $MAP_WITH_DATA -eq 0 ]; then
    echo -e "${YELLOW}⚠️  STATUS: PARTIAL - Uprobes attached but no events yet${NC}"
    echo "   → Run a GPU workload to generate events"
else
    echo -e "${YELLOW}⚠️  STATUS: UNKNOWN - Unable to determine status${NC}"
fi

echo
echo "=================================================="
echo "💡 Troubleshooting Tips"
echo "=================================================="
echo

if [ $PERF_EVENT_COUNT -gt 0 ]; then
    echo "If seeing perf_event programs:"
    echo "  1. Verify gpu_mon.o is the new version with offsets"
    echo "  2. Stop agent: sudo pkill gpu-agent"
    echo "  3. Clean old programs: sudo bpftool prog show | grep gpu"
    echo "  4. Restart agent: sudo ./gpu-agent"
fi

if [ $MAP_WITH_DATA -eq 0 ]; then
    echo
    echo "If maps are empty:"
    echo "  1. Run a GPU test: cd test-workloads && ./simple_gpu_load"
    echo "  2. Check agent logs for attachment success"
    echo "  3. Verify CUDA library path matches agent config"
fi

echo
echo "For detailed logs, check:"
echo "  - journalctl -f -u gpu-agent"
echo "  - tail -f /var/log/gpudp.log"
echo "  - dmesg | grep -i bpf"
