#!/bin/bash
# Diagnostic script for vLLM performance issues
# Helps identify why latencies are 100x higher than expected

set -euo pipefail

AGENT_ENDPOINT="${AGENT_ENDPOINT:-http://localhost:11111}"
VLLM_ENDPOINT="${VLLM_ENDPOINT:-http://localhost:8000}"

echo "========================================="
echo "vLLM Performance Diagnostic Tool"
echo "========================================="
echo

# Color codes
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

check_vllm_health() {
    echo "1. Checking vLLM Service Health..."
    if curl -sf "${VLLM_ENDPOINT}/health" > /dev/null 2>&1; then
        echo -e "${GREEN}✓${NC} vLLM service is responding"
    else
        echo -e "${RED}✗${NC} vLLM service not accessible at ${VLLM_ENDPOINT}"
        return 1
    fi
    echo
}

check_gpu_utilization() {
    echo "2. Checking GPU Utilization..."
    if ! command -v nvidia-smi &> /dev/null; then
        echo -e "${YELLOW}⚠${NC} nvidia-smi not found, skipping GPU check"
        return
    fi
    
    echo "Current GPU state:"
    nvidia-smi --query-gpu=index,name,memory.used,memory.total,utilization.gpu --format=csv,noheader,nounits
    
    # Check if vLLM process is using GPU
    if pgrep -f "vllm" > /dev/null; then
        echo
        echo "vLLM GPU usage:"
        nvidia-smi pmon -c 1 | grep -i python || echo "No vLLM process using GPU!"
    else
        echo -e "${RED}✗${NC} No vLLM process found"
    fi
    echo
}

check_metrics() {
    echo "3. Analyzing Current Metrics..."
    
    # Get decode duration stats
    decode_sum=$(curl -s "${AGENT_ENDPOINT}/metrics" | grep "loxilb_agent_decode_duration_seconds_sum" | awk '{print $2}')
    decode_count=$(curl -s "${AGENT_ENDPOINT}/metrics" | grep "loxilb_agent_decode_duration_seconds_count" | awk '{print $2}')
    
    if [[ -n "$decode_sum" && -n "$decode_count" && "$decode_count" != "0" ]]; then
        decode_avg=$(echo "scale=3; $decode_sum / $decode_count" | bc)
        decode_avg_ms=$(echo "scale=1; $decode_avg * 1000" | bc)
        
        echo "Decode Performance:"
        echo "  Average: ${decode_avg_ms}ms per token"
        
        if (( $(echo "$decode_avg > 0.1" | bc -l) )); then
            echo -e "  ${RED}✗ CRITICAL${NC}: 100x slower than expected (should be ~10-50ms)"
            echo "  This indicates GPU is NOT being used or severe misconfiguration"
        elif (( $(echo "$decode_avg > 0.05" | bc -l) )); then
            echo -e "  ${YELLOW}⚠ WARNING${NC}: Slower than typical (should be ~10-50ms)"
        else
            echo -e "  ${GREEN}✓ OK${NC}: Within normal range"
        fi
    else
        echo -e "${YELLOW}⚠${NC} No decode metrics yet"
    fi
    
    # Check prefill
    prefill_sum=$(curl -s "${AGENT_ENDPOINT}/metrics" | grep "loxilb_agent_prefill_duration_seconds_sum" | awk '{print $2}')
    prefill_count=$(curl -s "${AGENT_ENDPOINT}/metrics" | grep "loxilb_agent_prefill_duration_seconds_count" | awk '{print $2}')
    
    if [[ -n "$prefill_count" && "$prefill_count" != "0" ]]; then
        if [[ "$prefill_sum" == "0" ]]; then
            echo
            echo "Prefill Performance:"
            echo -e "  ${RED}✗ CRITICAL${NC}: Duration sum is 0 (timestamps not being captured)"
        fi
    fi
    
    # Check preemptions
    preemptions=$(curl -s "${AGENT_ENDPOINT}/metrics" | grep "loxilb_agent_schedule_preemptions_total" | awk '{print $2}')
    if [[ -n "$preemptions" ]]; then
        if (( $(echo "$preemptions > 1000000" | bc -l) )); then
            echo
            echo "Preemptions:"
            echo -e "  ${RED}✗ CRITICAL${NC}: $preemptions (garbage data from eBPF)"
            echo "  This is a known bug - preemption counter reading wrong memory"
        fi
    fi
    echo
}

test_inference() {
    echo "4. Testing Live Inference Performance..."
    
    if ! curl -sf "${VLLM_ENDPOINT}/v1/models" > /dev/null 2>&1; then
        echo -e "${YELLOW}⚠${NC} Cannot reach vLLM API, skipping inference test"
        return
    fi
    
    # Get model name
    model=$(curl -s "${VLLM_ENDPOINT}/v1/models" | jq -r '.data[0].id' 2>/dev/null || echo "unknown")
    
    if [[ "$model" == "unknown" || "$model" == "null" ]]; then
        echo -e "${YELLOW}⚠${NC} Could not detect model, skipping inference test"
        return
    fi
    
    echo "Testing with model: $model"
    echo "Running 5-token generation..."
    
    start_time=$(date +%s.%N)
    response=$(curl -s -X POST "${VLLM_ENDPOINT}/v1/completions" \
        -H "Content-Type: application/json" \
        -d "{\"model\": \"$model\", \"prompt\": \"Hello\", \"max_tokens\": 5, \"temperature\": 0}" \
        2>/dev/null)
    end_time=$(date +%s.%N)
    
    if [[ -z "$response" ]]; then
        echo -e "${RED}✗${NC} Inference failed"
        return
    fi
    
    duration=$(echo "$end_time - $start_time" | bc)
    duration_ms=$(echo "scale=0; $duration * 1000" | bc)
    
    echo "  Total time: ${duration_ms}ms"
    
    if (( $(echo "$duration > 5" | bc -l) )); then
        echo -e "  ${RED}✗ CRITICAL${NC}: Extremely slow (>5s for 5 tokens)"
        echo "  vLLM is likely running on CPU or not started properly"
    elif (( $(echo "$duration > 1" | bc -l) )); then
        echo -e "  ${YELLOW}⚠ WARNING${NC}: Slower than expected (>1s for 5 tokens)"
    else
        echo -e "  ${GREEN}✓ OK${NC}: Reasonable performance"
    fi
    echo
}

check_vllm_config() {
    echo "5. Checking vLLM Configuration..."
    
    if command -v docker &> /dev/null; then
        vllm_container=$(docker ps --filter "name=vllm" --format "{{.Names}}" | head -1)
        if [[ -n "$vllm_container" ]]; then
            echo "Found vLLM container: $vllm_container"
            echo
            echo "Checking startup command:"
            docker inspect "$vllm_container" | jq -r '.[0].Config.Cmd | join(" ")' | head -c 200
            echo
            echo
            echo "Environment variables:"
            docker inspect "$vllm_container" | jq -r '.[0].Config.Env[]' | grep -E "(CUDA|GPU|DEVICE)" || echo "No GPU-related env vars"
        else
            echo -e "${YELLOW}⚠${NC} No vLLM container found"
        fi
    else
        if pgrep -f "vllm" > /dev/null; then
            echo "vLLM process found, checking command line:"
            ps aux | grep -i vllm | grep -v grep | head -1
        else
            echo -e "${RED}✗${NC} No vLLM process running"
        fi
    fi
    echo
}

recommendations() {
    echo "========================================="
    echo "RECOMMENDATIONS"
    echo "========================================="
    echo
    
    # Based on metrics, provide specific fixes
    decode_sum=$(curl -s "${AGENT_ENDPOINT}/metrics" 2>/dev/null | grep "loxilb_agent_decode_duration_seconds_sum" | awk '{print $2}')
    decode_count=$(curl -s "${AGENT_ENDPOINT}/metrics" 2>/dev/null | grep "loxilb_agent_decode_duration_seconds_count" | awk '{print $2}')
    
    if [[ -n "$decode_sum" && -n "$decode_count" && "$decode_count" != "0" ]]; then
        decode_avg=$(echo "scale=3; $decode_sum / $decode_count" | bc)
        
        if (( $(echo "$decode_avg > 0.5" | bc -l) )); then
            echo "🔴 CRITICAL ISSUE: vLLM running extremely slow (GPU not used)"
            echo
            echo "Likely causes:"
            echo "  1. Model loaded on CPU instead of GPU"
            echo "  2. CUDA/GPU not properly initialized"
            echo "  3. Wrong device assignment"
            echo
            echo "Immediate fixes to try:"
            echo "  1. Restart vLLM with explicit GPU assignment:"
            echo "     vllm serve <model> --tensor-parallel-size 1 --gpu-memory-utilization 0.9"
            echo
            echo "  2. Check GPU is visible:"
            echo "     nvidia-smi"
            echo "     echo \$CUDA_VISIBLE_DEVICES"
            echo
            echo "  3. Verify model downloaded completely:"
            echo "     ls -lh ~/.cache/huggingface/hub/"
            echo
            return
        fi
    fi
    
    preemptions=$(curl -s "${AGENT_ENDPOINT}/metrics" 2>/dev/null | grep "loxilb_agent_schedule_preemptions_total" | awk '{print $2}')
    if [[ -n "$preemptions" ]] && (( $(echo "$preemptions > 1000000" | bc -l) 2>/dev/null )); then
        echo "🟡 INSTRUMENTATION BUG: Preemption counter"
        echo "  - This is fixed in the latest code"
        echo "  - Rebuild and restart the agent"
        echo
    fi
    
    echo "For detailed debugging, see:"
    echo "  docs/DEBUGGING_GUIDE_VLLM_METRICS.md"
    echo
}

# Main execution
main() {
    check_vllm_health || true
    check_gpu_utilization || true
    check_metrics || true
    test_inference || true
    check_vllm_config || true
    recommendations
}

main "$@"
