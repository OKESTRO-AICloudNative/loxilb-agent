#!/bin/bash
# Validation script for Common Probe (Tier 1) metrics
# Usage: ./validate_common_probe_metrics.sh [agent_host] [agent_port] [prometheus_port]
#
# This script validates the Tier 1 Common Probe framework-agnostic kernel monitoring
# covering 13 Golden Signals across 5 categories: Network, Scheduler, Memory, Thermal, System
#
# Default ports:
#   - loxilb-ebpf-agent: 11111 (Prometheus metrics endpoint)
#   - Prometheus:        9090  (Query API & UI)
#
# NOTE: Metrics use 'loxilb_agent_' prefix with 'common_probe' subsystem

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
MAGENTA='\033[0;35m'
NC='\033[0m' # No Color

# Configuration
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
    echo -e "\n${CYAN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
    echo -e "${CYAN}  $1${NC}"
    echo -e "${CYAN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
}

print_section() {
    echo -e "\n${MAGENTA}▶ $1${NC}"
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

print_metric_value() {
    local metric=$1
    local value=$2
    echo -e "   ${CYAN}${metric}:${NC} ${value}"
}

# Test functions
test_endpoint_connectivity() {
    print_test "Common Probe Endpoint Connectivity"
    
    # Test agent metrics endpoint
    if curl -s -f -m $TIMEOUT "$AGENT_METRICS_URL" > /dev/null 2>&1; then
        print_success "loxilb-ebpf-agent is reachable at ${AGENT_HOST}:${AGENT_PORT}"
    else
        print_fail "Cannot reach loxilb-ebpf-agent at ${AGENT_HOST}:${AGENT_PORT}"
        print_info "Make sure agent is running with: --enable-common-probe --prometheus-addr=:${AGENT_PORT}"
        return 1
    fi
    
    # Test Prometheus server (optional)
    if curl -s -f -m $TIMEOUT "$PROMETHEUS_URL" > /dev/null 2>&1; then
        print_success "Prometheus server is reachable at $PROMETHEUS_URL"
    else
        print_warning "Prometheus server not reachable at $PROMETHEUS_URL (optional for direct agent validation)"
    fi
}

test_common_probe_enabled() {
    print_test "Common Probe Enablement Check"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Check for common_probe metrics
    local common_probe_count=$(echo "$metrics" | grep "^loxilb_agent_common_probe_" | wc -l | tr -d ' ')
    
    if [ "$common_probe_count" -gt 0 ]; then
        print_success "Common Probe monitoring is enabled ($common_probe_count metrics found)"
        return 0
    else
        print_fail "Common Probe metrics not found"
        print_info "Make sure agent started with: --enable-common-probe"
        print_info "Check agent logs for: '[common-probe] Tier 1 Common Probe monitor started'"
        return 1
    fi
}

test_core_event_metrics() {
    print_test "Core Event Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Core event tracking metrics
    local core_metrics=(
        "loxilb_agent_common_probe_events_total"
        "loxilb_agent_common_probe_events_dropped_total"
        "loxilb_agent_common_probe_errors_total"
    )
    
    local found=0
    for metric in "${core_metrics[@]}"; do
        # Match both metrics with labels ({) and without labels (space or newline)
        if echo "$metrics" | grep -q "^${metric}[{ ]"; then
            print_success "Found metric: $metric"
            ((found++))
            
            # Extract event types and counts
            local sample=$(echo "$metrics" | grep "^${metric}" | grep -v "^#" | head -3)
            if [ ! -z "$sample" ]; then
                echo "$sample" | while IFS= read -r line; do
                    local event_type=$(echo "$line" | grep -o 'event_type="[^"]*"' | cut -d'"' -f2)
                    local value=$(echo "$line" | awk '{print $NF}')
                    if [ ! -z "$event_type" ]; then
                        print_metric_value "$event_type" "$value events"
                    fi
                done
            fi
        else
            print_warning "Missing metric: $metric"
        fi
    done
    
    if [ $found -ge 2 ]; then
        print_success "Core event metrics are working ($found/${#core_metrics[@]} found)"
        return 0
    else
        print_fail "Insufficient core event metrics ($found/${#core_metrics[@]})"
        return 1
    fi
}

test_network_metrics() {
    print_section "Network Probe Metrics (Category: network)"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Network latency metrics
    print_test "Network Latency Metrics"
    local latency_metrics=(
        "loxilb_agent_network_latency_p50_ms"
        "loxilb_agent_network_latency_p95_ms"
        "loxilb_agent_network_latency_p99_ms"
        "loxilb_agent_network_latency_max_ms"
    )
    
    local latency_found=0
    for metric in "${latency_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}{"; then
            print_success "Found: $metric"
            ((latency_found++))
            
            # Show latency values by type (send/recv)
            local values=$(echo "$metrics" | grep "^${metric}{" | grep -o 'type="[^"]*".*' | head -2)
            if [ ! -z "$values" ]; then
                echo "$values" | while IFS= read -r line; do
                    local type=$(echo "$line" | grep -o 'type="[^"]*"' | cut -d'"' -f2)
                    local val=$(echo "$line" | awk '{print $NF}')
                    print_metric_value "  $type" "${val}ms"
                done
            fi
        else
            print_info "Not found: $metric (normal if no network activity)"
        fi
    done
    
    # Connection tracking metrics
    print_test "Connection Tracking Metrics"
    local connection_metrics=(
        "loxilb_agent_network_connections_active"
        "loxilb_agent_network_connections_total"
        "loxilb_agent_network_connections_established_total"
        "loxilb_agent_network_connections_closed_total"
    )
    
    local conn_found=0
    for metric in "${connection_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((conn_found++))
            
            # Show connection counts
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            if [ ! -z "$value" ]; then
                print_metric_value "$metric" "$value connections"
            fi
        else
            print_info "Not found: $metric"
        fi
    done
    
    # Throughput metrics
    print_test "Network Throughput Metrics"
    local throughput_metrics=(
        "loxilb_agent_network_throughput_bytes_sent"
        "loxilb_agent_network_throughput_bytes_received"
    )
    
    local throughput_found=0
    for metric in "${throughput_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((throughput_found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            if [ ! -z "$value" ] && [ "$value" != "0" ]; then
                # Convert to MB (handle scientific notation)
                local mb=$(echo "$value" | awk '{printf "%.2f", $1/1048576}')
                print_metric_value "$metric" "${mb} MB"
            fi
        else
            print_info "Not found: $metric"
        fi
    done
    
    # Retransmission metrics
    print_test "Network Retransmission Metrics"
    local retrans_metrics=(
        "loxilb_agent_network_retransmissions_total"
        "loxilb_agent_network_retransmission_rate"
    )
    
    local retrans_found=0
    for metric in "${retrans_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((retrans_found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            print_metric_value "$metric" "$value"
        else
            print_info "Not found: $metric"
        fi
    done
    
    # RTT metrics
    print_test "Round-Trip Time (RTT) Metrics"
    local rtt_metrics=(
        "loxilb_agent_network_rtt_avg_ms"
        "loxilb_agent_network_rtt_min_ms"
        "loxilb_agent_network_rtt_max_ms"
    )
    
    local rtt_found=0
    for metric in "${rtt_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((rtt_found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            print_metric_value "$metric" "${value}ms"
        else
            print_info "Not found: $metric"
        fi
    done
    
    local total_network=$((latency_found + conn_found + throughput_found + retrans_found + rtt_found))
    if [ $total_network -gt 0 ]; then
        print_success "Network monitoring is active ($total_network metrics found)"
        return 0
    else
        print_warning "No network activity detected (normal if no TCP traffic or probes not enabled)"
        return 0
    fi
}

test_scheduler_metrics() {
    print_section "Scheduler Probe Metrics (Category: scheduler)"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Scheduler metrics (Phase 3 - may not be implemented yet)
    local sched_metrics=(
        "loxilb_agent_sched_context_switches_total"
        "loxilb_agent_sched_runqueue_latency_p50_ms"
        "loxilb_agent_sched_runqueue_latency_p99_ms"
        "loxilb_agent_sched_cpu_time_user_seconds"
        "loxilb_agent_sched_cpu_time_system_seconds"
    )
    
    local found=0
    for metric in "${sched_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            print_metric_value "$metric" "$value"
        else
            print_info "Not implemented: $metric (Phase 3)"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "Scheduler monitoring is active ($found metrics found)"
        return 0
    else
        print_warning "Scheduler probes not yet implemented (Phase 3)"
        return 0
    fi
}

test_memory_metrics() {
    print_section "Memory Probe Metrics (Category: memory)"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Memory metrics (Phase 4 - may not be implemented yet)
    local mem_metrics=(
        "loxilb_agent_memory_oom_kills_total"
        "loxilb_agent_memory_page_faults_total"
        "loxilb_agent_memory_major_faults_total"
        "loxilb_agent_memory_swap_in_bytes"
        "loxilb_agent_memory_swap_out_bytes"
    )
    
    local found=0
    for metric in "${mem_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            print_metric_value "$metric" "$value"
        else
            print_info "Not implemented: $metric (Phase 4)"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "Memory monitoring is active ($found metrics found)"
        return 0
    else
        print_warning "Memory probes not yet implemented (Phase 4)"
        return 0
    fi
}

test_thermal_metrics() {
    print_section "Thermal Probe Metrics (Category: thermal)"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Thermal metrics (Phase 5 - may not be implemented yet)
    local thermal_metrics=(
        "loxilb_agent_cpu_throttle_events_total"
        "loxilb_agent_cpu_frequency_current_mhz"
        "loxilb_agent_cpu_frequency_max_mhz"
        "loxilb_agent_cpu_voltage_current_mv"
    )
    
    local found=0
    for metric in "${thermal_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            
            # Format based on metric type
            if echo "$metric" | grep -q "frequency"; then
                print_metric_value "$metric" "${value} MHz"
            elif echo "$metric" | grep -q "voltage"; then
                print_metric_value "$metric" "${value} mV"
            else
                print_metric_value "$metric" "$value"
            fi
        else
            print_info "Not implemented: $metric (Phase 5)"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "Thermal monitoring is active ($found metrics found)"
        return 0
    else
        print_warning "Thermal probes not yet implemented (Phase 5)"
        return 0
    fi
}

test_safety_breaker() {
    print_test "Safety Breaker Metrics"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    local safety_metrics=(
        "loxilb_agent_common_probe_safety_breaker_trips"
        "loxilb_agent_common_probe_events_rate_per_sec"
    )
    
    local found=0
    for metric in "${safety_metrics[@]}"; do
        if echo "$metrics" | grep -q "^${metric}"; then
            print_success "Found: $metric"
            ((found++))
            
            local value=$(echo "$metrics" | grep "^${metric}" | awk '{print $NF}' | head -1)
            print_metric_value "$metric" "$value"
            
            # Warn if breaker has tripped
            if echo "$metric" | grep -q "trips" && [ ! -z "$value" ] && [ "$value" != "0" ]; then
                print_warning "Safety breaker has tripped $value times (check event rate)"
            fi
        else
            print_info "Not found: $metric"
        fi
    done
    
    if [ $found -gt 0 ]; then
        print_success "Safety breaker monitoring is working"
        return 0
    else
        print_warning "Safety breaker metrics not found"
        return 0
    fi
}

test_metric_freshness() {
    print_test "Metric Freshness (Network Events)"
    
    # Sample network events twice to check if they're updating
    local count1=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL" | grep "loxilb_agent_common_probe_events_total{.*network" | awk '{sum+=$NF} END {print sum}')
    
    print_info "Waiting 3 seconds for new events..."
    sleep 3
    
    local count2=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL" | grep "loxilb_agent_common_probe_events_total{.*network" | awk '{sum+=$NF} END {print sum}')
    
    if [ ! -z "$count1" ] && [ ! -z "$count2" ]; then
        print_info "Sample 1: $count1 total network events"
        print_info "Sample 2: $count2 total network events"
        
        if [ "$count2" -gt "$count1" ]; then
            local delta=$((count2 - count1))
            print_success "Metrics are updating (+$delta events in 3s)"
        else
            print_warning "No new events in 3 seconds (may be low traffic)"
        fi
    else
        print_warning "Could not measure event rate (no network events yet)"
    fi
}

test_probe_categories() {
    print_test "Enabled Probe Categories"
    
    local metrics=$(curl -s -m $TIMEOUT "$AGENT_METRICS_URL")
    
    # Check which categories have active metrics
    local has_network=$(echo "$metrics" | grep -c "loxilb_agent_network_" | tr -d ' ')
    local has_sched=$(echo "$metrics" | grep -c "loxilb_agent_sched_" | tr -d ' ')
    local has_memory=$(echo "$metrics" | grep -c "loxilb_agent_memory_" | tr -d ' ')
    local has_thermal=$(echo "$metrics" | grep -c "loxilb_agent_cpu_" | tr -d ' ')
    
    echo ""
    if [ "$has_network" -gt 0 ]; then
        print_success "Network probes: ACTIVE ($has_network metrics)"
    else
        print_info "Network probes: INACTIVE"
    fi
    
    if [ "$has_sched" -gt 0 ]; then
        print_success "Scheduler probes: ACTIVE ($has_sched metrics)"
    else
        print_info "Scheduler probes: NOT IMPLEMENTED (Phase 3)"
    fi
    
    if [ "$has_memory" -gt 0 ]; then
        print_success "Memory probes: ACTIVE ($has_memory metrics)"
    else
        print_info "Memory probes: NOT IMPLEMENTED (Phase 4)"
    fi
    
    if [ "$has_thermal" -gt 0 ]; then
        print_success "Thermal probes: ACTIVE ($has_thermal metrics)"
    else
        print_info "Thermal probes: NOT IMPLEMENTED (Phase 5)"
    fi
    
    print_info ""
    print_info "To enable categories: --probe-categories=network,scheduler,memory,thermal"
}

test_prometheus_integration() {
    print_test "Prometheus Query API Integration"
    
    # Check if Prometheus is accessible
    if ! curl -s -f -m $TIMEOUT "$PROMETHEUS_URL" > /dev/null 2>&1; then
        print_warning "Prometheus not accessible at $PROMETHEUS_URL - skipping integration tests"
        print_info "This is normal if validating agent directly without Prometheus"
        return 0
    fi
    
    # Test instant query for common probe events
    local query="loxilb_agent_common_probe_events_total"
    local response=$(curl -s -m $TIMEOUT "${PROMETHEUS_API}/query?query=${query}")
    
    if echo "$response" | grep -q '"status":"success"'; then
        print_success "Can query Common Probe metrics via Prometheus API"
        
        # Try to get total event count
        local total=$(echo "$response" | grep -o '"value":\[[^]]*\]' | grep -o '[0-9.]*$' | awk '{sum+=$1} END {print sum}')
        if [ ! -z "$total" ]; then
            print_info "Total events processed: $total"
        fi
        
        # Test rate query
        query="rate(loxilb_agent_common_probe_events_total[1m])"
        response=$(curl -s -m $TIMEOUT "${PROMETHEUS_API}/query?query=${query}")
        
        if echo "$response" | grep -q '"status":"success"'; then
            print_success "Rate queries are working"
        fi
    else
        print_warning "Prometheus query returned no data (wait for first scrape)"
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
        echo -e "${GREEN}   Common Probe (Tier 1) metrics are properly exposed and collecting data.${NC}"
        return 0
    else
        echo -e "\n${RED}❌ Some tests failed!${NC}"
        echo -e "${RED}   Please check the errors above and verify:${NC}"
        echo -e "${RED}   1. Agent started with: --enable-common-probe${NC}"
        echo -e "${RED}   2. Desired categories enabled: --probe-categories=network,scheduler,...${NC}"
        echo -e "${RED}   3. eBPF programs loaded successfully (check agent logs)${NC}"
        echo -e "${RED}   4. System has network/CPU activity to generate events${NC}"
        return 1
    fi
}

print_usage_examples() {
    print_header "Example Prometheus Queries for Common Probe"
    
    echo -e "\n📝 Useful PromQL queries for Tier 1 Common Probe metrics:\n"
    
    echo -e "${BLUE}═══ Network Monitoring ═══${NC}"
    echo -e "\n${CYAN}Network Latency P99 (by type):${NC}"
    echo -e "   loxilb_agent_network_latency_p99_ms"
    
    echo -e "\n${CYAN}Active TCP Connections:${NC}"
    echo -e "   loxilb_agent_network_connections_active"
    
    echo -e "\n${CYAN}Network Throughput Rate (bytes/sec):${NC}"
    echo -e "   rate(loxilb_agent_network_throughput_bytes_sent[1m])"
    echo -e "   rate(loxilb_agent_network_throughput_bytes_received[1m])"
    
    echo -e "\n${CYAN}TCP Retransmission Rate:${NC}"
    echo -e "   rate(loxilb_agent_network_retransmissions_total[5m])"
    
    echo -e "\n${CYAN}Average RTT by Connection:${NC}"
    echo -e "   loxilb_agent_network_rtt_avg_ms"
    
    echo -e "\n${BLUE}═══ Event Monitoring ═══${NC}"
    echo -e "\n${CYAN}Event Rate by Type (events/sec):${NC}"
    echo -e "   rate(loxilb_agent_common_probe_events_total[1m])"
    
    echo -e "\n${CYAN}Dropped Events (should be 0):${NC}"
    echo -e "   loxilb_agent_common_probe_events_dropped_total"
    
    echo -e "\n${CYAN}Top Event Types:${NC}"
    echo -e "   topk(5, loxilb_agent_common_probe_events_total)"
    
    echo -e "\n${BLUE}═══ Scheduler Monitoring ═══${NC} ${YELLOW}(Phase 3)${NC}"
    echo -e "\n${CYAN}Context Switch Rate:${NC}"
    echo -e "   rate(loxilb_agent_sched_context_switches_total[1m])"
    
    echo -e "\n${CYAN}Runqueue Latency P99:${NC}"
    echo -e "   loxilb_agent_sched_runqueue_latency_p99_ms"
    
    echo -e "\n${BLUE}═══ Memory Monitoring ═══${NC} ${YELLOW}(Phase 4)${NC}"
    echo -e "\n${CYAN}OOM Kill Events:${NC}"
    echo -e "   loxilb_agent_memory_oom_kills_total"
    
    echo -e "\n${CYAN}Page Fault Rate:${NC}"
    echo -e "   rate(loxilb_agent_memory_page_faults_total[1m])"
    
    echo -e "\n${BLUE}═══ Thermal Monitoring ═══${NC} ${YELLOW}(Phase 5)${NC}"
    echo -e "\n${CYAN}CPU Throttle Events:${NC}"
    echo -e "   loxilb_agent_cpu_throttle_events_total"
    
    echo -e "\n${CYAN}Current CPU Frequency:${NC}"
    echo -e "   loxilb_agent_cpu_frequency_current_mhz"
    
    echo -e "\n${BLUE}═══ Safety & Health ═══${NC}"
    echo -e "\n${CYAN}Safety Breaker Status:${NC}"
    echo -e "   loxilb_agent_common_probe_safety_breaker_trips"
    
    echo -e "\n${CYAN}Event Processing Rate:${NC}"
    echo -e "   loxilb_agent_common_probe_events_rate_per_sec"
}

print_troubleshooting() {
    print_header "Troubleshooting Guide"
    
    echo -e "\n${YELLOW}Common Issues and Solutions:${NC}\n"
    
    echo -e "${RED}Problem:${NC} No common_probe metrics found"
    echo -e "${GREEN}Solution:${NC}"
    echo -e "   1. Start agent with: ${CYAN}--enable-common-probe${NC}"
    echo -e "   2. Check logs for: ${CYAN}[common-probe] Tier 1 Common Probe monitor started${NC}"
    echo -e "   3. Verify eBPF programs compiled: ${CYAN}ls gpu-ebpf/programs/network_*.o${NC}"
    
    echo -e "\n${RED}Problem:${NC} Metrics show zero values"
    echo -e "${GREEN}Solution:${NC}"
    echo -e "   1. Generate network traffic: ${CYAN}curl localhost${NC} or ${CYAN}ping 8.8.8.8${NC}"
    echo -e "   2. Check probe categories: ${CYAN}--probe-categories=network${NC}"
    echo -e "   3. Verify eBPF programs attached: ${CYAN}sudo bpftool prog list${NC}"
    
    echo -e "\n${RED}Problem:${NC} Events dropped"
    echo -e "${GREEN}Solution:${NC}"
    echo -e "   1. Check safety breaker trips: ${CYAN}common_probe_safety_breaker_trips${NC}"
    echo -e "   2. Increase ring buffer: ${CYAN}--common-probe-ringbuffer-mb=16${NC}"
    echo -e "   3. Filter by PID to reduce load"
    
    echo -e "\n${RED}Problem:${NC} eBPF program loading failed"
    echo -e "${GREEN}Solution:${NC}"
    echo -e "   1. Check kernel version: ${CYAN}uname -r${NC} (need 5.8+)"
    echo -e "   2. Verify BTF support: ${CYAN}ls /sys/kernel/btf/vmlinux${NC}"
    echo -e "   3. Check agent logs for detailed error messages"
    
    echo -e "\n${YELLOW}For more details:${NC}"
    echo -e "   Documentation: ${CYAN}docs/COMMON_PROBE/TIER1_COMMON_PROBE_QUICKSTART.md${NC}"
    echo -e "   Agent logs:    ${CYAN}--log-level=debug${NC}"
}

# Main execution
main() {
    print_header "Common Probe (Tier 1) Metrics Validation"
    
    echo -e "\n📍 Configuration:"
    echo -e "   Agent Host:         $AGENT_HOST"
    echo -e "   Agent Metrics Port: $AGENT_PORT"
    echo -e "   Agent Metrics URL:  $AGENT_METRICS_URL"
    echo -e "   Prometheus Port:    $PROMETHEUS_PORT"
    echo -e "   Prometheus URL:     $PROMETHEUS_URL"
    echo -e "   Timeout:            ${TIMEOUT}s"
    echo -e ""
    echo -e "   To change ports: $0 <host> <agent_port> <prometheus_port>"
    echo -e "   Example: $0 localhost 11111 9090"
    
    echo -e "\n${CYAN}About Common Probe (Tier 1):${NC}"
    echo -e "   Framework-agnostic kernel monitoring for 13 Golden Signals"
    echo -e "   Categories: Network, Scheduler, Memory, Thermal, System"
    echo -e "   Implementation: eBPF kprobes, tracepoints, sockops"
    echo -e "   Metrics Prefix: loxilb_agent_common_probe_*, loxilb_agent_network_*, etc."
    
    # Run all tests
    test_endpoint_connectivity || true
    test_common_probe_enabled || true
    test_core_event_metrics || true
    test_network_metrics || true
    # test_scheduler_metrics || true
    # test_memory_metrics || true
    # test_thermal_metrics || true
    # test_safety_breaker || true
    # test_probe_categories || true
    # test_metric_freshness || true
    test_prometheus_integration || true
    
    # Generate report
    generate_report
    local exit_code=$?
    
    # Show usage examples and troubleshooting
    print_usage_examples
    print_troubleshooting
    
    exit $exit_code
}

# Run main function
main
