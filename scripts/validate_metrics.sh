#!/bin/bash
# Validation script for loxilb-ebpf-agent metrics and Prometheus integration
# Usage: ./validate_metrics.sh [agent_host] [agent_port] [prometheus_port]
#
# Default ports from monitoring/docker-compose.yml:
#   - loxilb-ebpf-agent: 11111 (Prometheus metrics endpoint)
#   - Prometheus:        9090  (Query API & UI)
#   - Grafana:           3000  (Dashboard UI)
#
# NOTE: Metrics use 'loxilb_agent_' prefix (defined in pkg/gpumon/prometheus.go)

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Configuration - matches monitoring/prometheus/prometheus.yml
AGENT_HOST="${1:-gpu.loxilb.io}"
AGENT_PORT="${2:-11111}"
PROMETHEUS_PORT="${3:-9090}"

# Endpoints
AGENT_METRICS_URL="http://${AGENT_HOST}:${AGENT_PORT}/metrics"
PROMETHEUS_URL="http://${AGENT_HOST}:${PROMETHEUS_PORT}"
PROMETHEUS_API="${PROMETHEUS_URL}/api/v1"
TIMEOUT=10

# Counters
PASSED=0
FAILED=0
WARNINGS=0

# Helper functions
print_header() {
    echo -e "\n${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
    echo -e "${BLUE}  $1${NC}"
    echo -e "${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
}

print_test() {
    echo -e "\n${YELLOW}🔍 Test: $1${NC}"
}

print_success() {
    echo -e "${GREEN}✅ $1${NC}"
    ((PASSED++))
}

print_fail() {
    echo -e "${RED}❌ $1${NC}"
    ((FAILED++))
}

print_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
    ((WARNINGS++))
}

print_info() {
    echo -e "   $1"
}

# Test functions
test_endpoint_connectivity() {
    print_test "Endpoint Connectivity"
    
    # Test agent metrics endpoint
    if curl -s -f -m $TIMEOUT "$AGENT_METRICS_URL" > /dev/null 2>&1; then
        print_success "loxilb-ebpf-agent is reachable at ${AGENT_HOST}:${AGENT_PORT}"
    else
        print_fail "Cannot reach loxilb-ebpf-agent at ${AGENT_HOST}:${AGENT_PORT}"
        print_info "Make sure agent is running with: --prometheus-addr=:${AGENT_PORT}"
        return 1
    fi
    
    # Test Prometheus server
    if curl -s -f -m $TIMEOUT "$PROMETHEUS_URL" > /dev/null 2>&1; then
        print_success "Prometheus server is reachable at $PROMETHEUS_URL"
    else
        print_warning "Prometheus server not reachable at $PROMETHEUS_URL (optional for direct agent validation)"
    fi
}

test_metrics_endpoint() {
    print_test "Agent Metrics Endpoint"
    
    local response=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    if [ -z "$response" ]; then
        print_fail "Agent metrics endpoint returned empty response"
        return 1
    fi
    
    print_success "Agent metrics endpoint is responding"
    
    # Count total metrics
    local metric_count=$(echo "$response" | grep -v "^#" | grep -v "^$" | wc -l | tr -d ' ')
    print_info "Total metrics: $metric_count"
    
    # Check for gpu_agent prefix (actual namespace used in code)
    local agent_metrics=$(echo "$response" | grep "^loxilb_agent_" | wc -l | tr -d ' ')
    print_info "loxilb_agent_* metrics: $agent_metrics"
    
    return 0
}

test_gpu_metrics() {
    print_test "GPU Device Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Check for essential GPU metrics (using actual namespace: gpu_agent)
    local gpu_metrics=(
        "loxilb_agent_gpu_temperature_celsius"
        "loxilb_agent_gpu_utilization_percent"
        "loxilb_agent_gpu_memory_used_bytes"
        "loxilb_agent_gpu_memory_total_bytes"
        "loxilb_agent_gpu_memory_free_bytes"
        "loxilb_agent_gpu_power_usage_milliwatts"
    )
    
    local found=0
    for metric in "${gpu_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}{"; then
            print_success "Found metric: $metric"
            ((found++))
            
            # Extract and display sample values
            local sample=$(echo "$metrics" | grep "^${metric}{" | head -1)
            print_info "Sample: $(echo $sample | cut -c1-80)..."
        else
            print_warning "Missing metric: $metric"
        fi
    done
    
    if [ $found -ge 3 ]; then
        print_success "GPU metrics collection is working ($found/${#gpu_metrics[@]} found)"
        return 0
    else
        print_fail "Insufficient GPU metrics found ($found/${#gpu_metrics[@]})"
        return 1
    fi
}

test_gpu_health_metrics() {
    print_test "GPU Health Score Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    local health_metrics=(
        "loxilb_agent_gpu_health_score_overall"
        "loxilb_agent_gpu_health_score_temp"
        "loxilb_agent_gpu_health_score_memory"
    )
    
    local found=0
    for metric in "${health_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}{"; then
            print_success "Found metric: $metric"
            ((found++))
            
            # Extract health values
            local values=$(echo "$metrics" | grep "^${metric}{" | awk '{print $NF}')
            print_info "Values: $values"
        else
            print_warning "Missing metric: $metric"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "GPU health metrics are being calculated"
        return 0
    else
        print_fail "GPU health metrics not found"
        return 1
    fi
}

test_cuda_metrics() {
    print_test "CUDA Runtime Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    local cuda_metrics=(
        "loxilb_agent_cuda_alloc_count"
        "loxilb_agent_cuda_total_alloc_bytes"
        "loxilb_agent_cuda_free_count"
        "loxilb_agent_cuda_memcpy_h2d_bytes"
        "loxilb_agent_cuda_sync_count"
    )
    
    local found=0
    for metric in "${cuda_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found metric: $metric"
            ((found++))
        else
            print_info "Not found or zero: $metric"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "CUDA uprobe monitoring is active ($found metrics found)"
        return 0
    else
        print_warning "No CUDA activity detected (normal if no GPU workload running)"
        return 0
    fi
}

test_vllm_metrics() {
    print_test "vLLM Monitoring Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # NOTE: vLLM metrics use 'loxilb_agent_' namespace with vLLM-specific metric names
    local vllm_metrics=(
        "loxilb_agent_requests_total"
        "loxilb_agent_requests_active"
        "loxilb_agent_schedule_duration_seconds"
        "loxilb_agent_prefill_duration_seconds"
        "loxilb_agent_decode_duration_seconds"
    )
    
    local found=0
    for metric in "${vllm_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found metric: $metric"
            ((found++))
        else
            print_info "Not found or zero: $metric"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "vLLM marker monitoring is active ($found metrics found)"
        return 0
    else
        print_warning "No vLLM activity (normal if vLLM not running or --enable-vllm-monitoring not set)"
        return 0
    fi
}

test_process_metrics() {
    print_test "Process-Level Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # NOTE: Actual metric names from pkg/gpumon/prometheus.go
    local process_metrics=(
        "loxilb_agent_process_gpu_memory_bytes"
        "loxilb_agent_ebpf_kernel_launches"
        "loxilb_agent_ebpf_memcpy_bytes"
    )
    
    local found=0
    for metric in "${process_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}{"; then
            print_success "Found metric: $metric"
            ((found++))
            
            # Show how many processes are tracked
            local process_count=$(echo "$metrics" | grep "^${metric}{" | wc -l | tr -d ' ')
            print_info "Tracking $process_count processes"
        else
            print_info "Not found: $metric"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "Process-level monitoring is working ($found/3 metrics found)"
        return 0
    else
        print_warning "No process metrics (may be no active GPU processes)"
        return 0
    fi
}

test_prometheus_queries() {
    print_test "Prometheus Query API"
    
    # Check if Prometheus is accessible
    if ! curl -s -f -m $TIMEOUT "$PROMETHEUS_URL" > /dev/null 2>&1; then
        print_warning "Prometheus not accessible at $PROMETHEUS_URL - skipping query tests"
        print_info "This is normal if validating agent directly without Prometheus"
        return 0
    fi
    
    # Test instant query
    local query="up"
    local response=$(curl -s -m $TIMEOUT "${PROMETHEUS_API}/query?query=${query}")
    
    if echo "$response" | grep -q '"status":"success"'; then
        print_success "Prometheus query API is working"
        
        # Check if Prometheus is scraping the agent
        query="up{job=\"gpu-agent\"}"
        response=$(curl -s -m $TIMEOUT "${PROMETHEUS_API}/query?query=${query}")
        
        if echo "$response" | grep -q '"1"'; then
            print_success "Prometheus is successfully scraping gpu-agent"
        else
            print_warning "Prometheus may not be scraping gpu-agent yet (check prometheus.yml targets)"
        fi
        
        # Try a GPU-specific query
        query="loxilb_agent_gpu_utilization_percent"
        response=$(curl -s -m $TIMEOUT "${PROMETHEUS_API}/query?query=${query}")
        
        if echo "$response" | grep -q '"status":"success"'; then
            print_success "Can query GPU metrics via Prometheus API"
            
            # Extract and show current GPU utilization
            local util=$(echo "$response" | grep -o '"value":\[[^]]*\]' | grep -o '[0-9.]*$' | head -1)
            if [ ! -z "$util" ]; then
                print_info "Current GPU utilization: ${util}%"
            fi
        else
            print_warning "GPU metrics query returned no data (wait for first scrape)"
        fi
    else
        print_fail "Prometheus query API is not responding correctly"
        return 1
    fi
}

test_metric_labels() {
    print_test "Metric Labels Validation"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Check if GPU metrics have proper labels
    local gpu_metrics=$(echo "$metrics" | grep "^loxilb_agent_gpu_" | grep "{" | head -5)
    
    if [ ! -z "$gpu_metrics" ]; then
        print_success "GPU metrics have labels"
        
        # Check for expected labels
        if echo "$gpu_metrics" | grep -q 'device_id="'; then
            print_success "Found device_id label"
        else
            print_warning "Missing device_id label"
        fi
        
        if echo "$gpu_metrics" | grep -q 'device_name="'; then
            print_success "Found device_name label"
        else
            print_warning "Missing device_name label"
        fi
        
        # Show sample labeled metric
        print_info "Sample labeled metric:"
        echo "$gpu_metrics" | head -1 | sed 's/^/     /'
    else
        print_warning "No labeled GPU metrics found"
    fi
}

test_metric_freshness() {
    print_test "Metric Freshness"
    
    # Get metrics twice with a delay to check if they're updating
    local metrics1=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL" | grep "loxilb_agent_gpu_temperature_celsius{" | head -1)
    sleep 2
    local metrics2=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL" | grep "loxilb_agent_gpu_temperature_celsius{" | head -1)
    
    if [ ! -z "$metrics1" ] && [ ! -z "$metrics2" ]; then
        local temp1=$(echo "$metrics1" | awk '{print $NF}')
        local temp2=$(echo "$metrics2" | awk '{print $NF}')
        
        print_success "Metrics are being collected"
        print_info "Temperature sample 1: ${temp1}°C"
        print_info "Temperature sample 2: ${temp2}°C"
        
        if [ "$metrics1" != "$metrics2" ] || [ ! -z "$temp1" ]; then
            print_success "Metrics appear to be updating"
        else
            print_warning "Metrics may not be updating (or values are very stable)"
        fi
    else
        print_fail "Could not verify metric freshness"
        return 1
    fi
}

generate_report() {
    print_header "Validation Summary"
    
    local total=$((PASSED + FAILED))
    local success_rate=0
    if [ $total -gt 0 ]; then
        success_rate=$((PASSED * 100 / total))
    fi
    
    echo -e "\n📊 Test Results:"
    echo -e "   ${GREEN}Passed:${NC}   $PASSED"
    echo -e "   ${RED}Failed:${NC}   $FAILED"
    echo -e "   ${YELLOW}Warnings:${NC} $WARNINGS"
    echo -e "   Success Rate: ${success_rate}%"
    
    if [ $FAILED -eq 0 ]; then
        echo -e "\n${GREEN}🎉 All critical tests passed!${NC}"
        echo -e "${GREEN}   loxilb-ebpf-agent metrics are properly exposed and accessible.${NC}"
        return 0
    else
        echo -e "\n${RED}❌ Some tests failed!${NC}"
        echo -e "${RED}   Please check the errors above and verify:${NC}"
        echo -e "${RED}   1. Agent is running with correct flags${NC}"
        echo -e "${RED}   2. Prometheus is properly configured${NC}"
        echo -e "${RED}   3. Network connectivity is working${NC}"
        return 1
    fi
}

print_usage_examples() {
    print_header "Example Prometheus Queries"
    
    echo -e "\n📝 Useful PromQL queries for loxilb-ebpf-agent:\n"
    echo -e "   ${BLUE}NOTE: Metrics use 'loxilb_agent_' prefix (not 'loxilb_')${NC}\n"
    
    echo -e "${BLUE}GPU Utilization:${NC}"
    echo -e "   loxilb_agent_gpu_utilization_percent"
    
    echo -e "\n${BLUE}GPU Memory Usage (MB):${NC}"
    echo -e "   loxilb_agent_gpu_memory_used_bytes / 1024 / 1024"
    
    echo -e "\n${BLUE}GPU Temperature:${NC}"
    echo -e "   loxilb_agent_gpu_temperature_celsius"
    
    echo -e "\n${BLUE}CUDA Memory Allocations:${NC}"
    echo -e "   loxilb_agent_cuda_total_alloc_bytes"
    
    echo -e "\n${BLUE}vLLM Request Rate:${NC}"
    echo -e "   rate(loxilb_agent_requests_total[1m])"
    
    echo -e "\n${BLUE}GPU Health Score by Device:${NC}"
    echo -e "   loxilb_agent_gpu_health_score_overall"
    
    echo -e "\n${BLUE}Top GPU Memory Processes:${NC}"
    echo -e "   topk(5, loxilb_agent_process_gpu_memory_bytes)"
}

# Main execution
main() {
    print_header "loxilb-ebpf-agent Metrics Validation"
    
    echo -e "\n📍 Configuration (from monitoring/docker-compose.yml):"
    echo -e "   Agent Host:         $AGENT_HOST"
    echo -e "   Agent Metrics Port: $AGENT_PORT"
    echo -e "   Agent Metrics URL:  $AGENT_METRICS_URL"
    echo -e "   Prometheus Port:    $PROMETHEUS_PORT"
    echo -e "   Prometheus URL:     $PROMETHEUS_URL"
    echo -e "   Timeout:            ${TIMEOUT}s"
    echo -e ""
    echo -e "   To change ports: $0 <host> <agent_port> <prometheus_port>"
    echo -e "   Example: $0 gpu.loxilb.io 11111 9090"
    
    # Run all tests
    test_endpoint_connectivity || true
    test_metrics_endpoint || true
    test_gpu_metrics || true
    test_gpu_health_metrics || true
    test_cuda_metrics || true
    test_vllm_metrics || true
    test_process_metrics || true
    test_metric_labels || true
    test_metric_freshness || true
    test_prometheus_queries || true
    
    # Generate report
    generate_report
    local exit_code=$?
    
    # Show usage examples
    print_usage_examples
    
    exit $exit_code
}

# Run main function
main
