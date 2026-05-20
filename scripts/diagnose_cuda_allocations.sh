#!/bin/bash
# diagnose_cuda_allocations.sh - Diagnose why CUDA allocation metrics are zero
# This script helps identify if the issue is timing-related or probe-related

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

echo -e "${BLUE}=== CUDA Allocation Diagnostics ===${NC}\n"

# 1. Check if vLLM process exists
echo -e "${BLUE}1. Checking vLLM process:${NC}"
VLLM_PID=$(ps aux | grep "[p]ython.*vllm" | awk '{print $2}' | head -1)
if [ -z "$VLLM_PID" ]; then
    echo -e "${RED}❌ No vLLM process found${NC}"
    exit 1
else
    echo -e "${GREEN}✅ vLLM process found: PID $VLLM_PID${NC}"
    ps aux | grep "[p]ython.*vllm" | head -1
fi

# 2. Check loxilb-agent process
echo -e "\n${BLUE}2. Checking loxilb-agent:${NC}"
AGENT_PID=$(ps aux | grep "[l]oxilb-agent" | awk '{print $2}' | head -1)
if [ -z "$AGENT_PID" ]; then
    echo -e "${RED}❌ loxilb-agent not running${NC}"
    exit 1
else
    echo -e "${GREEN}✅ loxilb-agent running: PID $AGENT_PID${NC}"
fi

# 3. Compare start times
echo -e "\n${BLUE}3. Process start times (critical for allocation tracking):${NC}"
VLLM_START=$(ps -o lstart= -p $VLLM_PID)
AGENT_START=$(ps -o lstart= -p $AGENT_PID)
echo -e "vLLM started:  ${YELLOW}$VLLM_START${NC}"
echo -e "Agent started: ${YELLOW}$AGENT_START${NC}"

VLLM_EPOCH=$(date -d "$VLLM_START" +%s 2>/dev/null || echo "0")
AGENT_EPOCH=$(date -d "$AGENT_START" +%s 2>/dev/null || echo "0")

if [ "$VLLM_EPOCH" -lt "$AGENT_EPOCH" ]; then
    echo -e "${RED}⚠️  ISSUE FOUND: vLLM started BEFORE agent${NC}"
    echo -e "   ${RED}→ PyTorch allocated GPU memory before probes were attached${NC}"
    echo -e "   ${RED}→ This is why allocation metrics are zero${NC}"
else
    echo -e "${GREEN}✅ Agent started before vLLM (good)${NC}"
fi

# 4. Check eBPF probes
echo -e "\n${BLUE}4. Checking eBPF CUDA probes:${NC}"
CUDA_PROBES=$(sudo bpftool prog list | grep -c "trace_cuda" || echo "0")
if [ "$CUDA_PROBES" -eq 0 ]; then
    echo -e "${RED}❌ No CUDA probes loaded${NC}"
else
    echo -e "${GREEN}✅ $CUDA_PROBES CUDA probes loaded${NC}"
fi

# Check specifically for allocation probes
echo -e "\n${BLUE}Allocation-specific probes:${NC}"
sudo bpftool prog list | grep -E "(malloc|alloc|free)" | grep -E "cuda" | while read line; do
    echo -e "  ${GREEN}✓${NC} $line"
done

# 5. Check metrics
echo -e "\n${BLUE}5. Checking allocation metrics:${NC}"
ALLOC_METRICS=$(curl -s http://localhost:11111/metrics | grep -E "cuda_alloc_count|cuda_malloc_count" | grep -v "^#")
echo "$ALLOC_METRICS"

ALLOC_COUNT=$(echo "$ALLOC_METRICS" | grep -oP 'cuda_alloc_count.*\K\d+' | head -1)
if [ -z "$ALLOC_COUNT" ] || [ "$ALLOC_COUNT" -eq 0 ]; then
    echo -e "${RED}❌ Zero allocations tracked${NC}"
else
    echo -e "${GREEN}✅ $ALLOC_COUNT allocations tracked${NC}"
fi

# 6. Check other CUDA metrics
echo -e "\n${BLUE}6. Checking other CUDA metrics (memcpy, sync):${NC}"
curl -s http://localhost:11111/metrics | grep -E "cuda_(memcpy|sync)_" | grep -v "^#" | grep -v "_bucket" | head -5

# 7. PyTorch GPU memory info
echo -e "\n${BLUE}7. PyTorch GPU memory status:${NC}"
python3 -c "
import torch
if torch.cuda.is_available():
    print(f'GPU Memory Allocated: {torch.cuda.memory_allocated(0) / 1024**3:.2f} GB')
    print(f'GPU Memory Reserved:  {torch.cuda.memory_reserved(0) / 1024**3:.2f} GB')
    print(f'GPU Memory Cached:    {torch.cuda.memory_cached(0) / 1024**3:.2f} GB')
else:
    print('CUDA not available')
" 2>/dev/null || echo "Could not query PyTorch memory (may need to install torch)"

# 8. Summary and recommendations
echo -e "\n${BLUE}=== DIAGNOSIS SUMMARY ===${NC}"
if [ "$VLLM_EPOCH" -lt "$AGENT_EPOCH" ]; then
    echo -e "${RED}
╔═══════════════════════════════════════════════════════════════╗
║  ISSUE: Timing Problem - vLLM Started Before Agent           ║
╚═══════════════════════════════════════════════════════════════╝${NC}"
    echo -e "
${YELLOW}Why allocation metrics are zero:${NC}
  1. PyTorch allocates GPU memory at vLLM startup
  2. loxilb-agent started later and missed these allocations
  3. vLLM uses PyTorch's caching allocator during inference
  4. No new cudaMalloc calls → zero allocations tracked

${YELLOW}Why memcpy/sync metrics work:${NC}
  - These happen continuously during inference
  - Probes catch them in real-time

${GREEN}SOLUTIONS:${NC}

${BLUE}Option 1: Restart in correct order (Quick Fix)${NC}
  sudo systemctl stop loxilb-agent  # or however you manage it
  sudo systemctl start loxilb-agent
  # Wait 5 seconds
  # Then start vLLM

${BLUE}Option 2: Use existing allocation dashboard${NC}
  - CUDA allocations are most relevant at startup
  - Focus on runtime metrics: memcpy, sync, kernels
  - These tell you about inference performance

${BLUE}Option 3: Query current GPU memory (Future Enhancement)${NC}
  - Add cudaMemGetInfo polling to track current usage
  - Would show total allocated memory even if we missed allocations
  - See: gpu-ebpf/programs/cuda_probe.c
"
else
    echo -e "${GREEN}✅ Process timing looks correct${NC}"
    echo -e "\nIf allocations are still zero, check:"
    echo -e "  1. Are you using CUDA 11.2+ with cudaMallocAsync?"
    echo -e "  2. Check probe attachment: sudo bpftool prog tracelog"
    echo -e "  3. Verify library paths: ldd \$(which python3) | grep cuda"
fi
