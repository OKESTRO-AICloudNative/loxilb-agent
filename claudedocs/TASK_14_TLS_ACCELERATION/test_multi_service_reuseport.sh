#!/bin/bash

# Multi-Service SO_REUSEPORT Test Script
# Tests the new per-service thread pool implementation

set -e

echo "🚀 Multi-Service SO_REUSEPORT Test Suite"
echo "======================================="

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Test configuration
LB_HOST="10.10.10.254"
SERVICE1_PORT="2020"
SERVICE2_PORT="2021"
TIMEOUT="10"
RETRY_COUNT="3"

# Helper functions
log_info() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

log_warn() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

check_thread_assignment() {
    local port=$1
    local service_name=$2

    log_info "Checking thread assignment for $service_name (port $port)..."

    # Check for worker threads accepting connections on this port
    local thread_count=$(docker logs llb1 2>/dev/null | grep "Accepting connections" | grep -c "fd=.*$port" || echo "0")

    if [ "$thread_count" -gt 0 ]; then
        log_info "✅ Found $thread_count worker threads for $service_name"
        return 0
    else
        log_error "❌ No worker threads found for $service_name"
        return 1
    fi
}

test_connectivity() {
    local port=$1
    local service_name=$2
    local success_count=0

    log_info "Testing connectivity to $service_name (port $port)..."

    for i in $(seq 1 $RETRY_COUNT); do
        if timeout $TIMEOUT curl --max-time $TIMEOUT -H "HOST: $LB_HOST" --insecure -s "https://$LB_HOST:$port" >/dev/null 2>&1; then
            success_count=$((success_count + 1))
        fi
        sleep 1
    done

    if [ "$success_count" -eq "$RETRY_COUNT" ]; then
        log_info "✅ Connectivity test passed for $service_name ($success_count/$RETRY_COUNT)"
        return 0
    elif [ "$success_count" -gt 0 ]; then
        log_warn "⚠️ Partial connectivity for $service_name ($success_count/$RETRY_COUNT)"
        return 1
    else
        log_error "❌ No connectivity to $service_name ($success_count/$RETRY_COUNT)"
        return 1
    fi
}

test_concurrent_connections() {
    log_info "Testing concurrent connections to both services..."

    local port1_pid=""
    local port2_pid=""
    local results_file="/tmp/concurrent_test_results"

    # Clear results file
    > "$results_file"

    # Start concurrent connection tests
    (
        for i in $(seq 1 5); do
            if timeout $TIMEOUT curl --max-time $TIMEOUT -H "HOST: $LB_HOST" --insecure -s "https://$LB_HOST:$SERVICE1_PORT" >/dev/null 2>&1; then
                echo "port1_success" >> "$results_file"
            else
                echo "port1_fail" >> "$results_file"
            fi
        done
    ) &
    port1_pid=$!

    (
        for i in $(seq 1 5); do
            if timeout $TIMEOUT curl --max-time $TIMEOUT -H "HOST: $LB_HOST" --insecure -s "https://$LB_HOST:$SERVICE2_PORT" >/dev/null 2>&1; then
                echo "port2_success" >> "$results_file"
            else
                echo "port2_fail" >> "$results_file"
            fi
        done
    ) &
    port2_pid=$!

    # Wait for both background jobs
    wait $port1_pid
    wait $port2_pid

    # Analyze results
    local port1_success=$(grep -c "port1_success" "$results_file" 2>/dev/null || echo "0")
    local port2_success=$(grep -c "port2_success" "$results_file" 2>/dev/null || echo "0")
    local port1_total=5
    local port2_total=5

    log_info "Concurrent test results:"
    log_info "  Service 1 (port $SERVICE1_PORT): $port1_success/$port1_total"
    log_info "  Service 2 (port $SERVICE2_PORT): $port2_success/$port2_total"

    if [ "$port1_success" -ge 4 ] && [ "$port2_success" -ge 4 ]; then
        log_info "✅ Concurrent connectivity test passed"
        rm -f "$results_file"
        return 0
    else
        log_error "❌ Concurrent connectivity test failed"
        rm -f "$results_file"
        return 1
    fi
}

show_lb_status() {
    log_info "Current Load Balancer Status:"
    echo "================================"
    docker exec llb1 loxicmd get lb -o wide 2>/dev/null || log_warn "Could not fetch LB status"
    echo ""
}

show_thread_logs() {
    log_info "Recent Thread Assignment Logs:"
    echo "============================="
    docker logs llb1 2>/dev/null | grep -E "(SO_REUSEPORT|Accepting connections)" | tail -20 || log_warn "No thread logs found"
    echo ""
}

# Main test execution
main() {
    echo "Starting multi-service SO_REUSEPORT tests..."
    echo ""

    # Show initial status
    show_lb_status
    show_thread_logs

    local test_results=()

    # Test 1: Thread Assignment Check
    log_info "Test 1: Verifying per-service thread assignment"
    if check_thread_assignment "$SERVICE1_PORT" "HTTP/1.1 Service" && \
       check_thread_assignment "$SERVICE2_PORT" "HTTP/2 Service"; then
        test_results+=("✅ Thread Assignment Test: PASSED")
    else
        test_results+=("❌ Thread Assignment Test: FAILED")
    fi
    echo ""

    # Test 2: Individual Connectivity
    log_info "Test 2: Individual service connectivity"
    local conn1_result=0
    local conn2_result=0

    test_connectivity "$SERVICE1_PORT" "HTTP/1.1 Service" && conn1_result=1
    test_connectivity "$SERVICE2_PORT" "HTTP/2 Service" && conn2_result=1

    if [ "$conn1_result" -eq 1 ] && [ "$conn2_result" -eq 1 ]; then
        test_results+=("✅ Individual Connectivity Test: PASSED")
    else
        test_results+=("❌ Individual Connectivity Test: FAILED")
    fi
    echo ""

    # Test 3: Concurrent Connections
    log_info "Test 3: Concurrent multi-service connections"
    if test_concurrent_connections; then
        test_results+=("✅ Concurrent Connectivity Test: PASSED")
    else
        test_results+=("❌ Concurrent Connectivity Test: FAILED")
    fi
    echo ""

    # Results Summary
    echo "🔬 TEST RESULTS SUMMARY"
    echo "======================"
    for result in "${test_results[@]}"; do
        echo "$result"
    done
    echo ""

    # Determine overall result
    local failed_tests=$(printf '%s\n' "${test_results[@]}" | grep -c "❌" || echo "0")
    local total_tests=${#test_results[@]}
    local passed_tests=$((total_tests - failed_tests))

    echo "Overall Result: $passed_tests/$total_tests tests passed"

    if [ "$failed_tests" -eq 0 ]; then
        log_info "🎉 All tests PASSED! Multi-service SO_REUSEPORT is working correctly."
        exit 0
    else
        log_error "❌ $failed_tests test(s) FAILED. Multi-service SO_REUSEPORT needs investigation."

        # Show diagnostic info for failed tests
        echo ""
        log_info "Diagnostic Information:"
        show_thread_logs

        exit 1
    fi
}

# Check prerequisites
if ! command -v docker >/dev/null 2>&1; then
    log_error "Docker is not installed or not in PATH"
    exit 1
fi

if ! docker ps | grep -q "llb1"; then
    log_error "Container 'llb1' is not running. Please start the test environment first."
    exit 1
fi

# Run main test
main