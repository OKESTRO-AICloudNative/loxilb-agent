#!/bin/bash
# Remote vLLM Marker System Validation
# Tests end-to-end synchronization on remote server

COLOR_RED='\033[0;31m'
COLOR_GREEN='\033[0;32m'
COLOR_YELLOW='\033[1;33m'
COLOR_BLUE='\033[0;34m'
COLOR_NC='\033[0m' # No Color

REMOTE_HOST="${REMOTE_HOST:-gpu.loxilb.io}"
METRICS_PORT="${METRICS_PORT:-11111}"

echo "========================================="
echo "vLLM Marker System Remote Validation"
echo "Target: $REMOTE_HOST:$METRICS_PORT"
echo "========================================="
echo

# Test 1: Event Type Synchronization
echo -e "${COLOR_BLUE}Test 1: Event Type Synchronization${COLOR_NC}"

# Extract event constants from eBPF header
EBPF_EVENTS=$(grep "#define AI_EVENT_" gpu-ebpf/headers/ai_framework_common.bpf.h | awk '{print $2, $3}')

# Extract event constants from Go code
GO_EVENTS=$(grep "AIEvent.*=" pkg/aimon/vllm/vllm_marker_monitor.go | grep -v "//" | awk '{print $1, $3}')

echo "Checking event type consistency..."
SYNC_ERRORS=0

# Check critical events
check_event() {
    local event_name=$1
    local expected_value=$2
    
    ebpf_val=$(echo "$EBPF_EVENTS" | grep "AI_EVENT_$event_name" | awk '{print $2}')
    go_val=$(echo "$GO_EVENTS" | grep "AIEvent$event_name" | awk '{print $2}')
    
    if [ "$ebpf_val" = "$expected_value" ] && [ "$go_val" = "$expected_value" ]; then
        echo -e "${COLOR_GREEN}✅ $event_name = $expected_value${COLOR_NC}"
    else
        echo -e "${COLOR_RED}❌ $event_name mismatch: eBPF=$ebpf_val Go=$go_val Expected=$expected_value${COLOR_NC}"
        SYNC_ERRORS=$((SYNC_ERRORS + 1))
    fi
}

check_event "SCHEDULE_START" "12"
check_event "SCHEDULE_END" "13"
check_event "PREFILL_START" "22"
check_event "PREFILL_END" "23"
check_event "DECODE_START" "24"
check_event "DECODE_END" "25"
check_event "FORWARD_START" "26"
check_event "FORWARD_END" "27"

if [ $SYNC_ERRORS -eq 0 ]; then
    echo -e "${COLOR_GREEN}✅ Event types synchronized${COLOR_NC}"
else
    echo -e "${COLOR_RED}❌ $SYNC_ERRORS event type mismatches${COLOR_NC}"
fi
echo

# Test 2: Remote Metrics Endpoint
echo -e "${COLOR_BLUE}Test 2: Remote Metrics Endpoint${COLOR_NC}"
if curl -sf "http://$REMOTE_HOST:$METRICS_PORT/metrics" > /dev/null 2>&1; then
    echo -e "${COLOR_GREEN}✅ Metrics endpoint accessible${COLOR_NC}"
else
    echo -e "${COLOR_RED}❌ Metrics endpoint not accessible${COLOR_NC}"
    exit 1
fi
echo

# Test 3: Histogram Metrics Registration
echo -e "${COLOR_BLUE}Test 3: Histogram Metrics Registration${COLOR_NC}"
METRICS_DATA=$(curl -sf "http://$REMOTE_HOST:$METRICS_PORT/metrics")

check_histogram() {
    local metric_name=$1
    if echo "$METRICS_DATA" | grep -q "${metric_name}_bucket"; then
        count=$(echo "$METRICS_DATA" | grep "${metric_name}_count" | awk '{print $2}')
        echo -e "${COLOR_GREEN}✅ ${metric_name} (count: ${count})${COLOR_NC}"
        return 0
    else
        echo -e "${COLOR_RED}❌ ${metric_name} not found${COLOR_NC}"
        return 1
    fi
}

MISSING_METRICS=0
check_histogram "schedule_duration_seconds" || MISSING_METRICS=$((MISSING_METRICS + 1))
check_histogram "prefill_duration_seconds" || MISSING_METRICS=$((MISSING_METRICS + 1))
check_histogram "decode_duration_seconds" || MISSING_METRICS=$((MISSING_METRICS + 1))
check_histogram "forward_duration_seconds" || MISSING_METRICS=$((MISSING_METRICS + 1))
check_histogram "sample_duration_seconds" || MISSING_METRICS=$((MISSING_METRICS + 1))

if [ $MISSING_METRICS -eq 0 ]; then
    echo -e "${COLOR_GREEN}All histograms registered${COLOR_NC}"
else
    echo -e "${COLOR_YELLOW}⚠️  $MISSING_METRICS histograms missing - may need agent restart${COLOR_NC}"
fi
echo

# Test 4: Data Collection Status
echo -e "${COLOR_BLUE}Test 4: Data Collection Status${COLOR_NC}"

check_observations() {
    local metric_name=$1
    local count=$(echo "$METRICS_DATA" | grep "${metric_name}_count" | awk '{print $2}')
    if [ -z "$count" ]; then
        count=0
    fi
    
    if [ "$count" -gt 0 ]; then
        echo -e "${COLOR_GREEN}✅ ${metric_name}: ${count} observations${COLOR_NC}"
        return 0
    else
        echo -e "${COLOR_YELLOW}⚠️  ${metric_name}: 0 observations${COLOR_NC}"
        return 1
    fi
}

INACTIVE_METRICS=0
check_observations "schedule_duration_seconds" || INACTIVE_METRICS=$((INACTIVE_METRICS + 1))
check_observations "prefill_duration_seconds" || INACTIVE_METRICS=$((INACTIVE_METRICS + 1))
check_observations "decode_duration_seconds" || INACTIVE_METRICS=$((INACTIVE_METRICS + 1))
check_observations "forward_duration_seconds" || INACTIVE_METRICS=$((FORWARD_MISSING=1))
check_observations "sample_duration_seconds" || true

if [ $INACTIVE_METRICS -eq 0 ]; then
    echo -e "${COLOR_GREEN}All metrics collecting data${COLOR_NC}"
else
    echo -e "${COLOR_YELLOW}⚠️  $INACTIVE_METRICS metrics not collecting data${COLOR_NC}"
fi
echo

# Test 5: Request Tracking
echo -e "${COLOR_BLUE}Test 5: Request Tracking${COLOR_NC}"
total_requests=$(echo "$METRICS_DATA" | grep "^requests_total " | awk '{print $2}')
active_requests=$(echo "$METRICS_DATA" | grep "^requests_active " | awk '{print $2}')
error_requests=$(echo "$METRICS_DATA" | grep "^requests_errors_total " | awk '{print $2}')

if [ -n "$total_requests" ] && [ "$total_requests" -gt 0 ]; then
    echo -e "${COLOR_GREEN}✅ Total requests: $total_requests${COLOR_NC}"
    echo -e "   Active: ${active_requests:-0}"
    echo -e "   Errors: ${error_requests:-0}"
else
    echo -e "${COLOR_YELLOW}⚠️  No requests tracked yet${COLOR_NC}"
fi
echo

# Summary
echo "========================================="
if [ $SYNC_ERRORS -eq 0 ] && [ $MISSING_METRICS -eq 0 ] && [ $INACTIVE_METRICS -eq 0 ]; then
    echo -e "${COLOR_GREEN}✅ All Validation Tests Passed${COLOR_NC}"
    echo "========================================="
elif [ $INACTIVE_METRICS -gt 0 ]; then
    echo -e "${COLOR_YELLOW}⚠️  System Operational - Some Metrics Inactive${COLOR_NC}"
    echo "========================================="
    echo
    echo "Possible causes:"
    echo "- vLLM not processing requests"
    echo "- Marker library not installed"
    echo "- eBPF probes not attached"
    echo
    echo "Next steps:"
    echo "1. Check vLLM process: ps aux | grep vllm"
    echo "2. Check eBPF probes: bpftool prog list | grep vllm"
    echo "3. Send test request to vLLM"
else
    echo -e "${COLOR_RED}❌ Validation Failed${COLOR_NC}"
    echo "========================================="
fi
echo
