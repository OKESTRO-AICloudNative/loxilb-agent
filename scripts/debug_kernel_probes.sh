#!/bin/bash
# debug_kernel_probes.sh - Monitor eBPF trace output to see if kernel launch probes fire

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

echo -e "${BLUE}=== CUDA Kernel Launch Probe Debug ===${NC}\n"

# Check if vLLM is running
VLLM_PID=$(ps aux | grep "[p]ython.*vllm" | awk '{print $2}' | head -1)
if [ -z "$VLLM_PID" ]; then
    echo -e "${RED}❌ vLLM not running${NC}"
    exit 1
fi

echo -e "${GREEN}✅ vLLM PID: $VLLM_PID${NC}"

# Check if probes are loaded
echo -e "\n${BLUE}Checking loaded probes:${NC}"
sudo bpftool prog list | grep -E "launch.*kernel" | head -10

# Clear trace buffer
echo -e "\n${BLUE}Clearing trace buffer...${NC}"
sudo cat /sys/kernel/debug/tracing/trace_pipe > /dev/null 2>&1 &
CLEAR_PID=$!
sleep 1
kill $CLEAR_PID 2>/dev/null || true

echo -e "${BLUE}Monitoring kernel launch probes (10 seconds)...${NC}"
echo -e "${YELLOW}Watching for debug prints from eBPF...${NC}\n"

# Monitor trace output
timeout 10 sudo cat /sys/kernel/debug/tracing/trace_pipe 2>/dev/null | \
    grep --line-buffered "CUDA-KERNEL-DEBUG" || true

echo -e "\n${BLUE}=== Analysis ===${NC}"

# Check if any events were captured
TRACE_COUNT=$(sudo cat /sys/kernel/debug/tracing/trace 2>/dev/null | grep -c "CUDA-KERNEL-DEBUG" || echo "0")

if [ "$TRACE_COUNT" -gt 0 ]; then
    echo -e "${GREEN}✅ Captured $TRACE_COUNT kernel launch events!${NC}"
    echo -e "\n${BLUE}Sample events:${NC}"
    sudo cat /sys/kernel/debug/tracing/trace 2>/dev/null | grep "CUDA-KERNEL-DEBUG" | tail -5
    
    echo -e "\n${GREEN}Probes are working! But metric still zero?${NC}"
    echo -e "${YELLOW}Next steps:${NC}"
    echo "  1. Check if userspace collector is reading ringbuf events"
    echo "  2. Verify metric calculation in cuda_collector.go"
    echo "  3. Check stats map updates"
else
    echo -e "${RED}❌ No kernel launch events captured${NC}"
    echo -e "\n${YELLOW}Possible issues:${NC}"
    echo "  1. Probes not attached to correct library"
    echo "  2. PyTorch using different function names"
    echo "  3. Uprobe attachment failed"
    
    echo -e "\n${BLUE}Checking uprobe events:${NC}"
    sudo cat /sys/kernel/debug/tracing/uprobe_events 2>/dev/null | grep -i launch || \
        echo "No uprobe events found"
fi

echo -e "\n${BLUE}Current metric value:${NC}"
curl -s http://localhost:11111/metrics | grep kernel_launch | grep -v "^#"
