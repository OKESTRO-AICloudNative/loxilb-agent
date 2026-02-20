#!/bin/bash

# GPU Agent Test Scenarios
# Comprehensive testing scenarios for validating loxilb GPU agent functionality

set -e

# Configuration
AGENT_URL="http://localhost:9090"
GRPC_URL="localhost:50051"
TEST_DURATION=60
VERBOSE=false

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Logging functions
log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

log_warning() {
    echo -e "${YELLOW}[WARNING]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Utility functions
check_gpu_agent() {
    if ! curl -s "$AGENT_URL/metrics" > /dev/null; then
        log_error "GPU agent not responding on $AGENT_URL"
        log_info "Please ensure GPU agent is running: sudo ./loxilb-agent"
        exit 1
    fi
    log_success "GPU agent is responding"
}

check_cuda() {
    if ! command -v nvcc &> /dev/null; then
        log_warning "CUDA compiler not found. Some tests may not work."
        return 1
    fi
    log_success "CUDA toolkit available"
    return 0
}

check_nvidia_smi() {
    if ! command -v nvidia-smi &> /dev/null; then
        log_warning "nvidia-smi not found. GPU detection tests may fail."
        return 1
    fi
    log_success "nvidia-smi available"
    return 0
}

get_baseline_metrics() {
    log_info "Collecting baseline metrics..."
    curl -s "$AGENT_URL/metrics" | grep -E "gpu_(device|process|memory)" > baseline_metrics.txt
    log_info "Baseline metrics saved to baseline_metrics.txt"
}

compare_metrics() {
    log_info "Collecting current metrics..."
    curl -s "$AGENT_URL/metrics" | grep -E "gpu_(device|process|memory)" > current_metrics.txt

    log_info "Metrics comparison:"
    echo "=== BASELINE ==="
    head -10 baseline_metrics.txt
    echo ""
    echo "=== CURRENT ==="
    head -10 current_metrics.txt
    echo ""
}

# Test scenarios
test_basic_functionality() {
    log_info "=== Test 1: Basic Agent Functionality ==="

    # Check if agent is responding
    check_gpu_agent

    # Check available metrics
    local metric_count=$(curl -s "$AGENT_URL/metrics" | grep -c "gpu_")
    log_info "Available GPU metrics: $metric_count"

    if [ $metric_count -gt 5 ]; then
        log_success "Basic functionality test passed"
    else
        log_warning "Limited metrics available ($metric_count). This might be normal without active GPU workloads."
    fi

    echo ""
}

test_simple_gpu_load() {
    log_info "=== Test 2: Simple GPU Load Monitoring ==="

    if [ ! -f "./simple_gpu_load" ]; then
        log_error "simple_gpu_load not found. Run 'make' first."
        return 1
    fi

    get_baseline_metrics

    log_info "Starting simple GPU load test (60 seconds)..."
    ./simple_gpu_load --duration 60 --intensity medium --verbose &
    GPU_LOAD_PID=$!

    # Monitor for 30 seconds
    log_info "Monitoring metrics for 30 seconds..."
    for i in {1..6}; do
        sleep 5
        local gpu_util=$(curl -s "$AGENT_URL/metrics" | grep "gpu_device_utilization" | head -1)
        log_info "Sample $i: $gpu_util"
    done

    # Wait for GPU load to complete
    wait $GPU_LOAD_PID

    compare_metrics
    log_success "Simple GPU load test completed"
    echo ""
}

test_memory_patterns() {
    log_info "=== Test 3: GPU Memory Pattern Monitoring ==="

    if [ ! -f "./memory_stress_test" ]; then
        log_error "memory_stress_test not found. Run 'make' first."
        return 1
    fi

    log_info "Testing sequential memory allocation pattern..."
    get_baseline_metrics

    ./memory_stress_test --duration 45 --pattern sequential --alloc-size 128 --verbose &
    MEMORY_TEST_PID=$!

    # Monitor memory metrics
    for i in {1..5}; do
        sleep 9
        local gpu_memory=$(curl -s "$AGENT_URL/metrics" | grep "gpu_memory" | head -3)
        log_info "Memory sample $i:"
        echo "$gpu_memory" | while read line; do
            log_info "  $line"
        done
    done

    wait $MEMORY_TEST_PID

    compare_metrics
    log_success "Memory pattern test completed"
    echo ""
}

test_vllm_simulation() {
    log_info "=== Test 4: vLLM Workload Simulation ==="

    if [ ! -f "./vllm_simulator" ]; then
        log_error "vllm_simulator not found. Run 'make' first."
        return 1
    fi

    log_info "Starting vLLM simulation (3B model, 120 seconds)..."
    get_baseline_metrics

    ./vllm_simulator --model-size 3B --batch-size 2 --duration 120 --verbose &
    VLLM_PID=$!

    # Monitor comprehensive metrics
    log_info "Monitoring comprehensive GPU metrics..."
    for i in {1..8}; do
        sleep 15
        echo "=== Sample $i ==="

        # GPU utilization
        local gpu_util=$(curl -s "$AGENT_URL/metrics" | grep "gpu_device_utilization")
        log_info "Utilization: $gpu_util"

        # Memory usage
        local gpu_memory=$(curl -s "$AGENT_URL/metrics" | grep "gpu_memory_used")
        log_info "Memory: $gpu_memory"

        # Process correlation (if available)
        local gpu_process=$(curl -s "$AGENT_URL/metrics" | grep "gpu_process_count")
        log_info "Processes: $gpu_process"

        echo ""
    done

    wait $VLLM_PID

    compare_metrics
    log_success "vLLM simulation test completed"
    echo ""
}

test_concurrent_workloads() {
    log_info "=== Test 5: Concurrent Workload Monitoring ==="

    if [ ! -f "./simple_gpu_load" ] || [ ! -f "./memory_stress_test" ]; then
        log_error "Required test programs not found. Run 'make' first."
        return 1
    fi

    log_info "Starting concurrent GPU workloads..."
    get_baseline_metrics

    # Start multiple workloads concurrently
    ./simple_gpu_load --duration 90 --intensity low &
    LOAD1_PID=$!

    sleep 10
    ./memory_stress_test --duration 70 --pattern random --alloc-size 64 &
    MEMORY_PID=$!

    sleep 10
    ./simple_gpu_load --duration 60 --intensity medium &
    LOAD2_PID=$!

    # Monitor concurrent execution
    log_info "Monitoring concurrent workload metrics..."
    for i in {1..6}; do
        sleep 12
        echo "=== Concurrent Sample $i ==="

        # Count active processes
        local active_count=0
        kill -0 $LOAD1_PID 2>/dev/null && ((active_count++))
        kill -0 $MEMORY_PID 2>/dev/null && ((active_count++))
        kill -0 $LOAD2_PID 2>/dev/null && ((active_count++))
        log_info "Active workloads: $active_count"

        # Sample metrics
        local gpu_metrics=$(curl -s "$AGENT_URL/metrics" | grep -E "gpu_(utilization|memory|process)" | head -5)
        echo "$gpu_metrics" | while read line; do
            log_info "  $line"
        done
        echo ""
    done

    # Wait for all workloads to complete
    wait $LOAD1_PID $MEMORY_PID $LOAD2_PID

    compare_metrics
    log_success "Concurrent workload test completed"
    echo ""
}

test_grpc_api() {
    log_info "=== Test 6: gRPC API Validation ==="

    # Check if grpcurl is available
    if ! command -v grpcurl &> /dev/null; then
        log_warning "grpcurl not found. Installing..."
        if command -v go &> /dev/null; then
            go install github.com/fullstorydev/grpcurl/cmd/grpcurl@latest
        else
            log_error "Go not available to install grpcurl. Skipping gRPC tests."
            return 1
        fi
    fi

    # Test gRPC service availability
    log_info "Testing gRPC service availability..."
    if grpcurl -plaintext $GRPC_URL list > /dev/null 2>&1; then
        log_success "gRPC service is responding"

        # List available services
        local services=$(grpcurl -plaintext $GRPC_URL list)
        log_info "Available services: $services"

        # Test specific service methods (if available)
        if echo "$services" | grep -q "GPUHealthService"; then
            log_info "Testing GPUHealthService methods..."
            grpcurl -plaintext $GRPC_URL list GPUHealthService
        fi
    else
        log_warning "gRPC service not responding on $GRPC_URL"
    fi

    echo ""
}

test_system_resources() {
    log_info "=== Test 7: System Resource Impact ==="

    # Get agent process info
    local agent_pid=$(pgrep loxilb-agent)
    if [ -z "$agent_pid" ]; then
        log_error "GPU agent process not found"
        return 1
    fi

    log_info "GPU agent PID: $agent_pid"

    # Monitor resource usage before load
    log_info "Resource usage (before load):"
    local cpu_before=$(ps -p $agent_pid -o pcpu= | tr -d ' ')
    local mem_before=$(ps -p $agent_pid -o pmem= | tr -d ' ')
    log_info "  CPU: ${cpu_before}%, Memory: ${mem_before}%"

    # Start a moderate workload
    if [ -f "./simple_gpu_load" ]; then
        ./simple_gpu_load --duration 60 --intensity medium &
        LOAD_PID=$!

        # Monitor during load
        sleep 30
        log_info "Resource usage (during load):"
        local cpu_during=$(ps -p $agent_pid -o pcpu= | tr -d ' ')
        local mem_during=$(ps -p $agent_pid -o pmem= | tr -d ' ')
        log_info "  CPU: ${cpu_during}%, Memory: ${mem_during}%"

        wait $LOAD_PID
    fi

    # Monitor after load
    sleep 10
    log_info "Resource usage (after load):"
    local cpu_after=$(ps -p $agent_pid -o pcpu= | tr -d ' ')
    local mem_after=$(ps -p $agent_pid -o pmem= | tr -d ' ')
    log_info "  CPU: ${cpu_after}%, Memory: ${mem_after}%"

    log_success "System resource impact test completed"
    echo ""
}

# Main execution
main() {
    log_info "=== GPU Agent Test Scenarios ==="
    log_info "Agent URL: $AGENT_URL"
    log_info "gRPC URL: $GRPC_URL"
    echo ""

    # Preliminary checks
    check_cuda
    check_nvidia_smi

    # Run test scenarios
    test_basic_functionality
    test_simple_gpu_load
    test_memory_patterns
    test_vllm_simulation
    test_concurrent_workloads
    test_grpc_api
    test_system_resources

    log_success "=== All test scenarios completed ==="
    log_info "Check the generated metric files for detailed analysis:"
    log_info "  - baseline_metrics.txt"
    log_info "  - current_metrics.txt"
}

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --verbose)
            VERBOSE=true
            shift
            ;;
        --duration)
            TEST_DURATION="$2"
            shift 2
            ;;
        --agent-url)
            AGENT_URL="$2"
            shift 2
            ;;
        --grpc-url)
            GRPC_URL="$2"
            shift 2
            ;;
        --help)
            echo "Usage: $0 [options]"
            echo "Options:"
            echo "  --verbose          Enable verbose output"
            echo "  --duration SECS    Test duration (default: 60)"
            echo "  --agent-url URL    GPU agent URL (default: http://localhost:9090)"
            echo "  --grpc-url URL     gRPC URL (default: localhost:50051)"
            echo "  --help             Show this help"
            exit 0
            ;;
        *)
            log_error "Unknown option: $1"
            exit 1
            ;;
    esac
done

# Run main function
main