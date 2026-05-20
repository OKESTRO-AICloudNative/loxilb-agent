#!/bin/bash
# diagnose_kernel_launches.sh - Figure out why kernel launch metrics are zero
# Checks which CUDA kernel launch APIs vLLM/PyTorch actually uses

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

echo -e "${BLUE}=== CUDA Kernel Launch Diagnostics ===${NC}\n"

# 1. Find vLLM process
echo -e "${BLUE}1. Finding vLLM process:${NC}"
VLLM_PID=$(ps aux | grep "[p]ython.*vllm" | awk '{print $2}' | head -1)
if [ -z "$VLLM_PID" ]; then
    echo -e "${RED}❌ No vLLM process found${NC}"
    exit 1
fi
echo -e "${GREEN}✅ vLLM PID: $VLLM_PID${NC}"

# 2. Find CUDA runtime library
echo -e "\n${BLUE}2. Finding CUDA runtime library:${NC}"
CUDA_LIB=$(lsof -p $VLLM_PID 2>/dev/null | grep "libcudart" | awk '{print $NF}' | head -1)
if [ -z "$CUDA_LIB" ]; then
    echo -e "${YELLOW}⚠️  Trying alternate method...${NC}"
    CUDA_LIB=$(cat /proc/$VLLM_PID/maps | grep "libcudart" | awk '{print $NF}' | head -1)
fi

if [ -z "$CUDA_LIB" ]; then
    echo -e "${RED}❌ Could not find libcudart${NC}"
else
    echo -e "${GREEN}✅ CUDA Runtime: $CUDA_LIB${NC}"
fi

# 3. Check what kernel launch symbols exist in the library
echo -e "\n${BLUE}3. Available kernel launch functions in CUDA runtime:${NC}"
if [ -n "$CUDA_LIB" ]; then
    echo -e "${YELLOW}Checking symbols in $CUDA_LIB...${NC}"
    nm -D "$CUDA_LIB" 2>/dev/null | grep -i "launch" | grep -i "kernel" | head -20 || \
        echo "nm command failed, trying readelf..."
    
    if ! nm -D "$CUDA_LIB" 2>/dev/null | grep -q "launch"; then
        readelf -s "$CUDA_LIB" 2>/dev/null | grep -i "launch" | grep -i "kernel" | head -20 || \
            echo "Could not read symbols"
    fi
else
    echo -e "${RED}❌ Cannot check - library not found${NC}"
fi

# 4. Check what our probe is hooking
echo -e "\n${BLUE}4. What our eBPF probe hooks:${NC}"
PROBE_INFO=$(sudo bpftool prog list | grep -A3 "launch_kernel")
if [ -z "$PROBE_INFO" ]; then
    echo -e "${RED}❌ No kernel launch probe loaded${NC}"
else
    echo -e "${GREEN}✅ Probe loaded:${NC}"
    echo "$PROBE_INFO"
fi

# 5. Check metrics
echo -e "\n${BLUE}5. Current kernel launch metrics:${NC}"
curl -s http://localhost:11111/metrics | grep -E "kernel_launch|kernel_execution" | grep -v "^#"

# 6. Common CUDA kernel launch APIs
echo -e "\n${BLUE}6. Common CUDA kernel launch APIs (what might be used):${NC}"
echo -e "
${YELLOW}Legacy (CUDA < 7):${NC}
  - cudaLaunch (deprecated)
  
${YELLOW}Modern (CUDA 7+):${NC}
  - cudaLaunchKernel                 ${GREEN}← We hook this${NC}
  - cudaLaunchKernel_ptsz            ${RED}← We DON'T hook this (likely cause!)${NC}
  - cudaLaunchKernelExC              ${RED}← We DON'T hook this${NC}
  
${YELLOW}Cooperative:${NC}
  - cudaLaunchCooperativeKernel
  
${YELLOW}Graph API (modern):${NC}
  - cudaGraphLaunch
  - cudaGraphInstantiate
  
${YELLOW}Stream Capture:${NC}
  - cudaStreamBeginCapture
  - cudaStreamEndCapture
"

# 7. Try to detect which one is being used with strace
echo -e "${BLUE}7. Attempting to detect actual kernel launch calls (5 second sample):${NC}"
echo -e "${YELLOW}Running strace for 5 seconds...${NC}"

timeout 5 sudo strace -e trace=none -f -p $VLLM_PID 2>&1 | \
    grep -i "cuda.*launch" | head -10 &

STRACE_PID=$!
sleep 6
kill $STRACE_PID 2>/dev/null || true

echo -e "\n${YELLOW}Note: strace might not catch library calls, checking alternatives...${NC}"

# 8. Check if uprobes are attached to the right functions
echo -e "\n${BLUE}8. Checking uprobe attachments:${NC}"
sudo cat /sys/kernel/debug/tracing/uprobe_events 2>/dev/null | grep -i launch | head -10 || \
    echo "Could not read uprobe_events (may need debugfs mounted)"

# 9. Diagnosis summary
echo -e "\n${BLUE}=== DIAGNOSIS ===${NC}"

KERNEL_COUNT=$(curl -s http://localhost:11111/metrics | grep "kernel_launches" | grep -oP '\d+$' | head -1)

if [ "$KERNEL_COUNT" = "0" ]; then
    echo -e "${RED}
╔═══════════════════════════════════════════════════════════════╗
║  ISSUE: Zero Kernel Launches Detected                        ║
╚═══════════════════════════════════════════════════════════════╝${NC}

${YELLOW}Most Likely Cause:${NC}
  PyTorch/vLLM uses cudaLaunchKernel_ptsz (per-thread default stream)
  instead of cudaLaunchKernel

${YELLOW}Why this happens:${NC}
  - CUDA 11.2+ deprecated cudaLaunchKernel
  - New runtime uses *_ptsz variants for better stream semantics
  - Our probe only hooks the old function name

${GREEN}SOLUTION: Add missing probe${NC}

1. Edit: gpu-ebpf/programs/cuda_runtime_trace.bpf.c

2. Add after existing cudaLaunchKernel probe:

   SEC(\"uprobe/cudaLaunchKernel_ptsz\")
   int trace_cuda_launch_kernel_ptsz_entry(struct pt_regs *ctx)
   {
       return trace_cuda_launch_kernel_entry(ctx);
   }

3. Also add:
   SEC(\"uprobe/cudaLaunchKernelExC\")
   SEC(\"uprobe/cudaGraphLaunch\")

4. Update pkg/gpumon/cuda_collector.go to attach new probes

5. Rebuild and restart agent

${YELLOW}Quick verification:${NC}
  # Check if _ptsz variant exists:
  nm -D $CUDA_LIB 2>/dev/null | grep cudaLaunchKernel
"
else
    echo -e "${GREEN}✅ Kernel launches are being tracked ($KERNEL_COUNT launches)${NC}"
fi

echo -e "\n${BLUE}For detailed fix instructions, see:${NC}"
echo "  docs/CUDA_KERNEL_LAUNCH_FIX.md (to be created)"
