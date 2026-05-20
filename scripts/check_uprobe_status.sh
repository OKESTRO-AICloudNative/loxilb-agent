#!/bin/bash
# check_uprobe_status.sh - Check which uprobes are actually attached

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

echo -e "${BLUE}=== Uprobe Attachment Status ===${NC}\n"

# 1. Check which uprobes are defined in the agent
echo -e "${BLUE}1. Checking uprobe events in kernel:${NC}"
if [ -f /sys/kernel/debug/tracing/uprobe_events ]; then
    UPROBE_COUNT=$(sudo cat /sys/kernel/debug/tracing/uprobe_events | wc -l)
    echo -e "Total uprobes: $UPROBE_COUNT"
    
    echo -e "\n${YELLOW}Memory uprobes:${NC}"
    sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i "malloc\|free\|memcpy" | head -5
    
    echo -e "\n${YELLOW}Sync uprobes:${NC}"
    sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i "sync" | head -5
    
    echo -e "\n${RED}Kernel launch uprobes:${NC}"
    sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i "launch" || \
        echo -e "${RED}❌ NO KERNEL LAUNCH UPROBES FOUND${NC}"
else
    echo -e "${RED}❌ Cannot access uprobe_events${NC}"
fi

# 2. Check agent logs for attachment
echo -e "\n${BLUE}2. Checking agent logs for kernel launch attachment:${NC}"
sudo journalctl -u loxilb-agent -n 1000 --no-pager | \
    grep -i "launch\|Attached.*uprobe" | tail -20 || \
    echo -e "${RED}❌ No launch-related log entries${NC}"

# 3. Check which functions exist in the CUDA library
echo -e "\n${BLUE}3. Checking CUDA library for kernel launch functions:${NC}"
VLLM_PID=$(ps aux | grep "[p]ython.*vllm" | awk '{print $2}' | head -1)
CUDA_LIB=$(cat /proc/$VLLM_PID/maps | grep "libcudart" | awk '{print $NF}' | head -1)

if [ -n "$CUDA_LIB" ]; then
    echo "Library: $CUDA_LIB"
    echo -e "\n${YELLOW}Available launch functions:${NC}"
    nm -D "$CUDA_LIB" | grep -i "launch.*kernel" | grep -v "Cooperative"
    
    echo -e "\n${YELLOW}Checking if our target functions exist:${NC}"
    for func in cudaLaunchKernel cudaLaunchKernel_ptsz cudaLaunchKernelExC __cudaLaunchKernel; do
        if nm -D "$CUDA_LIB" | grep -q "\\b${func}\\b"; then
            echo -e "  ${GREEN}✅ $func${NC}"
        else
            echo -e "  ${RED}❌ $func (not found)${NC}"
        fi
    done
fi

# 4. Check bpftool for loaded programs
echo -e "\n${BLUE}4. Checking loaded eBPF programs:${NC}"
LAUNCH_PROGS=$(sudo bpftool prog list | grep -c "launch" || echo "0")
echo "Kernel launch programs loaded: $LAUNCH_PROGS"

if [ "$LAUNCH_PROGS" -gt 0 ]; then
    echo -e "${GREEN}Programs exist:${NC}"
    sudo bpftool prog list | grep "launch"
else
    echo -e "${RED}❌ No kernel launch programs loaded${NC}"
fi

# 5. Check current metrics
echo -e "\n${BLUE}5. Current kernel launch metrics:${NC}"
curl -s http://localhost:11111/metrics | grep kernel_launch | grep -v "^#"

echo -e "\n${BLUE}=== SUMMARY ===${NC}"
echo -e "${RED}Issue: Kernel launch uprobes are NOT being attached to CUDA library${NC}"
echo -e "${YELLOW}Next step: Check agent startup logs for why attachment failed${NC}"
echo ""
echo "Run: sudo journalctl -u loxilb-agent -b | grep -A5 -B5 'launch'"
