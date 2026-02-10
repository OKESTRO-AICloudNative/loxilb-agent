#!/bin/bash
# vLLM Workload-Specific Metric Validation
# Usage: ./validate_vllm_workload.sh [vllm_server_url] [prometheus_url] [duration]
#
# This script runs controlled vLLM workloads and validates that all probes
# correctly capture the expected behavior at each layer:
# - Common Probe: Network connections, latency
# - vLLM Probe: Request lifecycle, prefill/decode phases
# - CUDA Probe: Kernel launches, memory allocation
# - NVML: GPU utilization, memory usage

set -euo pipefail

# Debug trap
trap 'echo "ERROR: Script failed at line $LINENO, command: $BASH_COMMAND" >&2' ERR

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m'

# Configuration
VLLM_SERVER="${1:-http://15.164.49.51:8000}"
PROMETHEUS_URL="${2:-http://gpu.loxilb.io:9090}"
TEST_DURATION="${3:-60}"  # seconds
PROMETHEUS_API="${PROMETHEUS_URL}/api/v1"

MODEL_NAME="facebook/opt-125m"
TEST_PROMPTS=(
    "Explain quantum computing in simple terms"
    "Write a Python function to sort a list"
    "What is the capital of France?"
    "Tell me a short story about AI"
)

# Counters
TESTS_PASSED=0
TESTS_FAILED=0
ANOMALIES_FOUND=0

# Helper functions
print_header() {
    echo -e "\n${CYAN}${BOLD}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
    echo -e "${CYAN}${BOLD}  $1${NC}"
    echo -e "${CYAN}${BOLD}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
}

print_test() {
    echo -e "\n${YELLOW}🧪 Test: $1${NC}"
}

print_success() {
    echo -e "${GREEN}✅ $1${NC}"
    TESTS_PASSED=$((TESTS_PASSED + 1))
}

print_fail() {
    echo -e "${RED}❌ $1${NC}"
    TESTS_FAILED=$((TESTS_FAILED + 1))
}

print_anomaly() {
    echo -e "${RED}🔴 ANOMALY: $1${NC}"
    ANOMALIES_FOUND=$((ANOMALIES_FOUND + 1))
}

print_info() {
    echo -e "   $1"
}

prom_query() {
    local query="$1"
    curl -s -m 10 "${PROMETHEUS_API}/query?query=${query}" 2>/dev/null | \
        jq -r '.data.result[0].value[1] // empty' 2>/dev/null
}

prom_query_sum() {
    local query="$1"
    curl -s -m 10 "${PROMETHEUS_API}/query?query=${query}" 2>/dev/null | \
        jq -r '[.data.result[].value[1] | tonumber] | add // 0' 2>/dev/null
}

# Snapshot metrics
snapshot_metrics() {
    local prefix="$1"
    
    eval "${prefix}_requests_total=$(prom_query_sum 'loxilb_agent_requests_total')"
    eval "${prefix}_requests_active=$(prom_query_sum 'loxilb_agent_requests_active')"
    eval "${prefix}_gpu_util=$(prom_query 'avg(loxilb_agent_gpu_utilization_percent)')"
    eval "${prefix}_gpu_memory=$(prom_query_sum 'loxilb_agent_gpu_memory_used_bytes')"
    eval "${prefix}_cuda_kernel_launches=$(prom_query_sum 'loxilb_agent_ebpf_kernel_launches')"
    eval "${prefix}_cuda_allocations=$(prom_query_sum 'loxilb_agent_cuda_active_allocations')"
    eval "${prefix}_network_connections=$(prom_query_sum 'loxilb_agent_network_connections_active')"
    eval "${prefix}_network_latency=$(prom_query 'avg(loxilb_agent_network_latency_p50_ms)')"
    eval "${prefix}_prefill_duration=$(prom_query_sum 'loxilb_agent_prefill_duration_seconds_sum')"
    eval "${prefix}_decode_duration=$(prom_query_sum 'loxilb_agent_decode_duration_seconds_sum')"
}

compare_metrics() {
    local before_prefix="$1"
    local after_prefix="$2"
    local metric_name="$3"
    
    local before_var="${before_prefix}_${metric_name}"
    local after_var="${after_prefix}_${metric_name}"
    
    local before_val=${!before_var}
    local after_val=${!after_var}
    
    if [ -z "$before_val" ] || [ -z "$after_val" ]; then
        echo "0"
        return
    fi
    
    echo "scale=2; $after_val - $before_val" | bc -l
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# TEST 1: Single Request E2E Tracking
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

test_single_request_e2e() {
    print_test "Single Request End-to-End Tracking"
    
    print_info "Baseline: Capturing pre-request metrics..."
    snapshot_metrics "before"
    
    print_info "Sending single test request..."
    local start_time=$(date +%s.%N)
    
    local response=$(curl -s -X POST "$VLLM_SERVER/v1/completions" \
        -H "Content-Type: application/json" \
        -d "{\"model\":\"$MODEL_NAME\",\"prompt\":\"Test\",\"max_tokens\":5}" \
        2>/dev/null)
    
    local end_time=$(date +%s.%N)
    local request_duration=$(echo "$end_time - $start_time" | bc -l)
    
    if [ -z "$response" ]; then
        print_fail "Failed to send request to vLLM server"
        return 1
    fi
    
    print_info "Request completed in ${request_duration}s"
    print_info "Waiting 15s for all probes to process..."
    sleep 15
    
    print_info "Post-request: Capturing metrics..."
    snapshot_metrics "after"
    
    # Validate all probe layers
    print_info ""
    print_info "${BOLD}Layer-by-Layer Validation:${NC}"
    
    # Layer 1: Common Probe (Network)
    local conn_increase=$(compare_metrics "before" "after" "network_connections")
    print_info "└─ ${CYAN}Common Probe (Network):${NC}"
    if [ ! -z "$conn_increase" ] && (( $(echo "$conn_increase >= 0" | bc -l) )); then
        print_info "   ✓ Network connections tracked: +$conn_increase"
    else
        print_info "   ⚠ No network connection change detected"
    fi
    
    # Layer 2: vLLM Probe
    local req_increase=$(compare_metrics "before" "after" "requests_total")
    print_info "└─ ${CYAN}vLLM Probe (Request Tracking):${NC}"
    if [ ! -z "$req_increase" ] && (( $(echo "$req_increase >= 1" | bc -l) )); then
        print_success "vLLM request correctly tracked: +$req_increase requests"
    else
        print_anomaly "vLLM request NOT tracked (expected +1, got +${req_increase:-0})"
        print_info "   Check: LD_PRELOAD=libvllm_markers.so loaded in vLLM process"
        print_info "   Verify: cat /proc/\$(pgrep vllm)/maps | grep vllm_markers"
    fi
    
    local prefill_increase=$(compare_metrics "before" "after" "prefill_duration")
    local decode_increase=$(compare_metrics "before" "after" "decode_duration")
    print_info "   ✓ Prefill duration: +${prefill_increase}s"
    print_info "   ✓ Decode duration: +${decode_increase}s"
    
    if [ ! -z "$prefill_increase" ] && (( $(echo "$prefill_increase > 0" | bc -l) )); then
        print_success "vLLM phase tracking working (prefill captured)"
    fi
    
    # Layer 3: CUDA Probe
    local kernel_increase=$(compare_metrics "before" "after" "cuda_kernel_launches")
    print_info "└─ ${CYAN}CUDA Probe (Kernel Launches):${NC}"
    if [ ! -z "$kernel_increase" ] && (( $(echo "$kernel_increase > 0" | bc -l) )); then
        print_success "CUDA kernels tracked: +$kernel_increase launches"
    else
        print_anomaly "No CUDA kernel launches detected for vLLM request"
        print_info "   Expected: Multiple kernel launches for inference"
        print_info "   Check: CUDA uprobe attachment, --enable-cuda-monitoring"
    fi
    
    # Layer 4: NVML (GPU Resource Usage)
    local gpu_util_after=$(eval echo \$after_gpu_util)
    print_info "└─ ${CYAN}NVML (GPU Resources):${NC}"
    print_info "   ✓ GPU Utilization: ${gpu_util_after:-0}%"
    
    # Overall E2E validation
    if [ ! -z "$req_increase" ] && (( $(echo "$req_increase >= 1" | bc -l) )) && \
       [ ! -z "$kernel_increase" ] && (( $(echo "$kernel_increase > 0" | bc -l) )); then
        print_success "✅ Full E2E tracking: HTTP → vLLM → CUDA → GPU confirmed"
    else
        print_fail "❌ E2E tracking incomplete (missing probe layer)"
    fi
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# TEST 2: Sustained Load Validation
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

test_sustained_load() {
    print_test "Sustained Load Metric Consistency"
    
    local load_duration=30
    print_info "Running sustained load for ${load_duration}s..."
    snapshot_metrics "load_before"
    
    # Background request loop
    local request_count=0
    local start_time=$(date +%s)
    local end_time=$((start_time + load_duration))
    
    while [ $(date +%s) -lt $end_time ]; do
        local prompt="${TEST_PROMPTS[$((RANDOM % ${#TEST_PROMPTS[@]}))]}"
        curl -s -X POST "$VLLM_SERVER/v1/completions" \
            -H "Content-Type: application/json" \
            -d "{\"model\":\"$MODEL_NAME\",\"prompt\":\"$prompt\",\"max_tokens\":20}" \
            > /dev/null 2>&1 &
        
        ((request_count++))
        sleep 0.5
    done
    
    wait  # Wait for all background requests
    
    print_info "Sent $request_count requests in ${load_duration}s ($(echo "scale=2; $request_count / $load_duration" | bc) req/s)"
    print_info "Waiting 20s for metrics to stabilize..."
    sleep 20
    
    snapshot_metrics "load_after"
    
    # Validate proportional scaling
    print_info ""
    print_info "${BOLD}Proportional Scaling Validation:${NC}"
    
    local req_increase=$(compare_metrics "load_before" "load_after" "requests_total")
    local kernel_increase=$(compare_metrics "load_before" "load_after" "cuda_kernel_launches")
    
    print_info "Requests processed: +${req_increase}"
    print_info "CUDA kernels launched: +${kernel_increase}"
    
    if [ ! -z "$req_increase" ] && [ ! -z "$kernel_increase" ] && \
       (( $(echo "$req_increase > 0" | bc -l) )) && (( $(echo "$kernel_increase > 0" | bc -l) )); then
        
        local kernels_per_req=$(echo "scale=1; $kernel_increase / $req_increase" | bc -l)
        print_info "Kernels per request: $kernels_per_req"
        
        if (( $(echo "$kernels_per_req >= 1 && $kernels_per_req <= 500" | bc -l) )); then
            print_success "Kernel-to-request ratio is reasonable: $kernels_per_req"
        else
            print_anomaly "Unexpected kernel-to-request ratio: $kernels_per_req"
        fi
    fi
    
    # Check for metric anomalies
    local active_after=$(eval echo \$load_after_requests_active)
    if [ ! -z "$active_after" ] && (( $(echo "$active_after > 100" | bc -l) )); then
        print_anomaly "High active requests after load: $active_after (possible request leak)"
    else
        print_success "Active request count is normal: ${active_after:-0}"
    fi
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# TEST 3: Prefill vs Decode Phase Detection
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

test_prefill_decode_phases() {
    print_test "Prefill vs Decode Phase Detection"
    
    print_info "Testing with short prompt (minimal prefill)..."
    snapshot_metrics "short_before"
    
    curl -s -X POST "$VLLM_SERVER/v1/completions" \
        -H "Content-Type: application/json" \
        -d "{\"model\":\"$MODEL_NAME\",\"prompt\":\"Hi\",\"max_tokens\":50}" \
        > /dev/null 2>&1
    
    sleep 10
    snapshot_metrics "short_after"
    
    print_info "Testing with long prompt (significant prefill)..."
    snapshot_metrics "long_before"
    
    local long_prompt="Explain in detail the history of computer science from its origins in the 1800s through modern day. Cover key figures, breakthrough inventions, and major paradigm shifts."
    
    curl -s -X POST "$VLLM_SERVER/v1/completions" \
        -H "Content-Type: application/json" \
        -d "{\"model\":\"$MODEL_NAME\",\"prompt\":\"$long_prompt\",\"max_tokens\":50}" \
        > /dev/null 2>&1
    
    sleep 10
    snapshot_metrics "long_after"
    
    # Compare phase durations
    local short_prefill=$(compare_metrics "short_before" "short_after" "prefill_duration")
    local long_prefill=$(compare_metrics "long_before" "long_after" "prefill_duration")
    
    print_info ""
    print_info "Short prompt prefill: ${short_prefill}s"
    print_info "Long prompt prefill: ${long_prefill}s"
    
    if [ ! -z "$short_prefill" ] && [ ! -z "$long_prefill" ] && \
       (( $(echo "$long_prefill > $short_prefill" | bc -l) )); then
        print_success "Prefill duration scales with prompt length (${short_prefill}s → ${long_prefill}s)"
    else
        print_anomaly "Prefill duration does not scale with prompt length"
        print_info "This suggests vLLM phase detection may not be working correctly"
    fi
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# TEST 4: Network Latency Accuracy
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

test_network_latency_accuracy() {
    print_test "Network Latency Measurement Accuracy"
    
    print_info "Measuring actual round-trip time with curl..."
    
    local -a curl_times=()
    for i in {1..10}; do
        local time_output=$(curl -s -w "%{time_total}" -o /dev/null "$VLLM_SERVER/health" 2>/dev/null)
        if [ ! -z "$time_output" ]; then
            curl_times+=("$time_output")
        fi
        sleep 0.5
    done
    
    # Calculate average
    local sum=0
    for t in "${curl_times[@]}"; do
        sum=$(echo "$sum + $t" | bc -l)
    done
    local avg_curl=$(echo "scale=3; ($sum / ${#curl_times[@]}) * 1000" | bc -l)  # Convert to ms
    
    print_info "Average curl round-trip time: ${avg_curl}ms"
    
    # Get probe-reported latency
    sleep 5
    local probe_latency=$(prom_query "avg(loxilb_agent_network_latency_p50_ms)")
    
    if [ ! -z "$probe_latency" ]; then
        print_info "Common probe P50 latency: ${probe_latency}ms"
        
        # Calculate difference
        local diff=$(echo "scale=2; ($probe_latency - $avg_curl) / $avg_curl" | bc -l | sed 's/^-//')
        local diff_pct=$(echo "scale=0; $diff * 100" | bc)
        
        if [ $diff_pct -lt 50 ]; then
            print_success "Probe latency matches curl measurements (${diff_pct}% difference)"
        else
            print_anomaly "Probe latency differs significantly from curl (${diff_pct}% difference)"
        fi
    else
        print_fail "No network latency data from Common Probe"
    fi
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# TEST 5: Memory Leak Detection
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

test_memory_leak_detection() {
    print_test "CUDA Memory Leak Detection"
    
    print_info "Baseline: Capturing initial GPU memory..."
    local mem_before=$(prom_query_sum "loxilb_agent_gpu_memory_used_bytes")
    local cuda_active_before=$(prom_query_sum "loxilb_agent_cuda_active_alloc_bytes")
    
    print_info "Running workload..."
    for i in {1..20}; do
        curl -s -X POST "$VLLM_SERVER/v1/completions" \
            -H "Content-Type: application/json" \
            -d "{\"model\":\"$MODEL_NAME\",\"prompt\":\"Memory test $i\",\"max_tokens\":10}" \
            > /dev/null 2>&1
        sleep 1
    done
    
    print_info "Waiting for cleanup (30s)..."
    sleep 30
    
    local mem_after=$(prom_query_sum "loxilb_agent_gpu_memory_used_bytes")
    local cuda_active_after=$(prom_query_sum "loxilb_agent_cuda_active_alloc_bytes")
    
    print_info ""
    print_info "GPU Memory:"
    print_info "  Before: $(numfmt --to=iec-i --suffix=B ${mem_before%.*} 2>/dev/null || echo ${mem_before}B)"
    print_info "  After:  $(numfmt --to=iec-i --suffix=B ${mem_after%.*} 2>/dev/null || echo ${mem_after}B)"
    
    print_info "CUDA Tracked Allocations:"
    print_info "  Before: $(numfmt --to=iec-i --suffix=B ${cuda_active_before%.*} 2>/dev/null || echo ${cuda_active_before}B)"
    print_info "  After:  $(numfmt --to=iec-i --suffix=B ${cuda_active_after%.*} 2>/dev/null || echo ${cuda_active_after}B)"
    
    # Check for leaks
    if [ ! -z "$mem_before" ] && [ ! -z "$mem_after" ]; then
        local mem_growth=$(echo "scale=2; (($mem_after - $mem_before) / $mem_before) * 100" | bc -l)
        
        if (( $(echo "$mem_growth > 10" | bc -l) )); then
            print_anomaly "Significant memory growth detected: ${mem_growth}% (possible leak)"
        else
            print_success "No significant memory leak detected (growth: ${mem_growth}%)"
        fi
    fi
}

#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# REPORT
#━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

generate_report() {
    print_header "Workload Validation Report"
    
    echo -e "\n${BOLD}Test Results:${NC}"
    echo -e "   ${GREEN}Passed:${NC}    $TESTS_PASSED"
    echo -e "   ${RED}Failed:${NC}    $TESTS_FAILED"
    echo -e "   ${RED}Anomalies:${NC} $ANOMALIES_FOUND"
    
    echo -e "\n${BOLD}Quality Assessment:${NC}"
    
    if [ $ANOMALIES_FOUND -eq 0 ] && [ $TESTS_FAILED -eq 0 ]; then
        echo -e "${GREEN}✅ EXCELLENT${NC} - All probes correctly track real workloads"
    elif [ $ANOMALIES_FOUND -le 2 ]; then
        echo -e "${YELLOW}⚠️  GOOD${NC} - Minor issues detected, mostly working"
    else
        echo -e "${RED}❌ NEEDS ATTENTION${NC} - Multiple probe issues found"
    fi
    
    echo -e "\n${BOLD}Recommendations:${NC}"
    
    if [ $ANOMALIES_FOUND -gt 0 ]; then
        echo -e "   • Review probe attachment: ${CYAN}sudo bpftool prog list${NC}"
        echo -e "   • Check LD_PRELOAD for vLLM: ${CYAN}libvllm_markers.so${NC}"
        echo -e "   • Enable debug logging: ${CYAN}--log-level=debug${NC}"
        echo -e "   • Verify CUDA Runtime version matches probe"
    fi
    
    if [ $TESTS_FAILED -eq 0 ] && [ $ANOMALIES_FOUND -eq 0 ]; then
        return 0
    else
        return 1
    fi
}

# Main execution
main() {
    echo "[DEBUG-MAIN] main() function started" >&2
    print_header "🧪 vLLM Workload-Specific Validation"
    
    echo -e "\n${BOLD}Configuration:${NC}"
    echo -e "   vLLM Server:  $VLLM_SERVER"
    echo -e "   Prometheus:   $PROMETHEUS_URL"
    echo -e "   Model:        $MODEL_NAME"
    
    # Check server accessibility
    if ! curl -s -f -m 5 "$VLLM_SERVER/health" > /dev/null 2>&1; then
        echo -e "${RED}ERROR: vLLM server not accessible at $VLLM_SERVER${NC}"
        exit 1
    fi
    
    print_success "vLLM server is accessible"
    echo "[DEBUG-MAIN] About to start tests..." >&2
    
    # Run tests
    echo "[DEBUG] About to call test_single_request_e2e..." >&2
    sync
    test_single_request_e2e || { echo "[DEBUG] test_single_request_e2e failed with $?" >&2; exit 1; }
    echo "[DEBUG] test_single_request_e2e completed" >&2
    
    test_sustained_load
    test_prefill_decode_phases
    test_network_latency_accuracy
    test_memory_leak_detection
    
    # Generate report
    generate_report
    exit $?
}

main "$@"
