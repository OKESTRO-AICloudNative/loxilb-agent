#!/bin/bash
# Validate Prometheus metrics against METRICS_REFERENCE.md
# This script can be run by Ralph for automated validation
# Usage: ./scripts/validate_prometheus_metrics.sh

set -e

METRICS_ENDPOINT="http://localhost:9090/metrics"
REFERENCE_DOC="docs/METRIC/METRICS_REFERENCE.md"
OUTPUT_FILE="validation_report.txt"

echo "=== Prometheus Metrics Validation ===" | tee "$OUTPUT_FILE"
echo "Date: $(date)" | tee -a "$OUTPUT_FILE"
echo "" | tee -a "$OUTPUT_FILE"

# Check if agent is running
if ! curl -s "$METRICS_ENDPOINT" > /dev/null 2>&1; then
    echo "❌ Error: Agent not running or metrics endpoint not accessible" | tee -a "$OUTPUT_FILE"
    echo "Start agent: sudo ./loxilb-agent &" | tee -a "$OUTPUT_FILE"
    exit 1
fi

echo "✓ Agent is running" | tee -a "$OUTPUT_FILE"
echo "" | tee -a "$OUTPUT_FILE"

# Fetch metrics
METRICS_FILE="/tmp/metrics_$(date +%s).txt"
curl -s "$METRICS_ENDPOINT" > "$METRICS_FILE"
echo "✓ Fetched metrics from $METRICS_ENDPOINT" | tee -a "$OUTPUT_FILE"
echo "" | tee -a "$OUTPUT_FILE"

# Counter for validation
TOTAL_CHECKS=0
PASSED=0
FAILED=0
SKIPPED=0

# Function to validate metric exists
validate_metric() {
    local metric_name=$1
    local expected_type=$2
    local description=$3
    
    TOTAL_CHECKS=$((TOTAL_CHECKS + 1))
    
    echo "[$TOTAL_CHECKS] Checking: $metric_name" | tee -a "$OUTPUT_FILE"
    
    if grep -q "^# TYPE $metric_name $expected_type" "$METRICS_FILE"; then
        VALUE=$(grep "^${metric_name}" "$METRICS_FILE" | head -1 | awk '{print $2}')
        echo "    ✓ PASS - Type: $expected_type, Value: $VALUE" | tee -a "$OUTPUT_FILE"
        PASSED=$((PASSED + 1))
        return 0
    else
        echo "    ✗ FAIL - Metric not found or type mismatch" | tee -a "$OUTPUT_FILE"
        FAILED=$((FAILED + 1))
        return 1
    fi
}

# Function to validate metric has required labels
validate_labels() {
    local metric_name=$1
    shift
    local required_labels=("$@")
    
    TOTAL_CHECKS=$((TOTAL_CHECKS + 1))
    
    echo "[$TOTAL_CHECKS] Checking labels for: $metric_name" | tee -a "$OUTPUT_FILE"
    
    local all_labels_present=true
    for label in "${required_labels[@]}"; do
        if ! grep "^${metric_name}{" "$METRICS_FILE" | grep -q "$label="; then
            echo "    ✗ Missing label: $label" | tee -a "$OUTPUT_FILE"
            all_labels_present=false
        fi
    done
    
    if [ "$all_labels_present" = true ]; then
        echo "    ✓ PASS - All required labels present" | tee -a "$OUTPUT_FILE"
        PASSED=$((PASSED + 1))
        return 0
    else
        echo "    ✗ FAIL - Some labels missing" | tee -a "$OUTPUT_FILE"
        FAILED=$((FAILED + 1))
        return 1
    fi
}

echo "=== GPU Hardware Metrics (NVML) ===" | tee -a "$OUTPUT_FILE"
validate_metric "loxilb_agent_gpu_temperature_celsius" "gauge" "GPU temperature"
validate_metric "loxilb_agent_gpu_memory_total_bytes" "gauge" "GPU memory total"
validate_metric "loxilb_agent_gpu_memory_used_bytes" "gauge" "GPU memory used"
validate_metric "loxilb_agent_gpu_utilization_percent" "gauge" "GPU utilization"
validate_metric "loxilb_agent_gpu_power_draw_watts" "gauge" "GPU power draw"
validate_labels "loxilb_agent_gpu_temperature_celsius" "device_id"
echo "" | tee -a "$OUTPUT_FILE"

echo "=== CUDA Runtime Metrics (eBPF) ===" | tee -a "$OUTPUT_FILE"
validate_metric "loxilb_agent_ebpf_kernel_launches" "counter" "CUDA kernel launches"
validate_metric "loxilb_agent_ebpf_cuda_malloc_total" "counter" "CUDA malloc calls"
validate_metric "loxilb_agent_ebpf_cuda_free_total" "counter" "CUDA free calls"
validate_metric "loxilb_agent_ebpf_cuda_memcpy_total" "counter" "CUDA memcpy calls"
validate_labels "loxilb_agent_ebpf_kernel_launches" "pid" "namespace"
echo "" | tee -a "$OUTPUT_FILE"

echo "=== vLLM Inference Metrics ===" | tee -a "$OUTPUT_FILE"
if pgrep -f vllm > /dev/null 2>&1; then
    echo "✓ vLLM process detected" | tee -a "$OUTPUT_FILE"
    validate_metric "loxilb_agent_vllm_schedule_start_total" "counter" "vLLM schedule starts"
    validate_metric "loxilb_agent_vllm_request_arrived_total" "counter" "vLLM requests arrived"
    validate_metric "loxilb_agent_vllm_prefill_latency_seconds" "histogram" "Prefill latency"
    validate_metric "loxilb_agent_vllm_decode_latency_seconds" "histogram" "Decode latency"
else
    echo "⊘ vLLM not running - skipping vLLM metrics" | tee -a "$OUTPUT_FILE"
    SKIPPED=$((SKIPPED + 4))
fi
echo "" | tee -a "$OUTPUT_FILE"

# Check metric naming consistency
echo "=== Metric Naming Consistency ===" | tee -a "$OUTPUT_FILE"
TOTAL_CHECKS=$((TOTAL_CHECKS + 1))
echo "[$TOTAL_CHECKS] Checking naming convention (loxilb_agent_ prefix)" | tee -a "$OUTPUT_FILE"
UNPREFIXED=$(grep -E "^[a-z_]+{" "$METRICS_FILE" | grep -v "loxilb_agent_" | grep -v "^go_" | grep -v "^process_" | wc -l)
if [ "$UNPREFIXED" -eq 0 ]; then
    echo "    ✓ PASS - All metrics properly prefixed" | tee -a "$OUTPUT_FILE"
    PASSED=$((PASSED + 1))
else
    echo "    ✗ FAIL - Found $UNPREFIXED metrics without prefix" | tee -a "$OUTPUT_FILE"
    grep -E "^[a-z_]+{" "$METRICS_FILE" | grep -v "loxilb_agent_" | grep -v "^go_" | grep -v "^process_" | head -5 | tee -a "$OUTPUT_FILE"
    FAILED=$((FAILED + 1))
fi
echo "" | tee -a "$OUTPUT_FILE"

# Check label cardinality
echo "=== Label Cardinality Check ===" | tee -a "$OUTPUT_FILE"
TOTAL_CHECKS=$((TOTAL_CHECKS + 1))
echo "[$TOTAL_CHECKS] Checking for high-cardinality labels" | tee -a "$OUTPUT_FILE"

UNIQUE_PIDS=$(grep "loxilb_agent_" "$METRICS_FILE" | grep -o 'pid="[^"]*"' | sort -u | wc -l)
UNIQUE_DEVICES=$(grep "loxilb_agent_" "$METRICS_FILE" | grep -o 'device_id="[^"]*"' | sort -u | wc -l)

echo "    Unique PIDs: $UNIQUE_PIDS" | tee -a "$OUTPUT_FILE"
echo "    Unique device_ids: $UNIQUE_DEVICES" | tee -a "$OUTPUT_FILE"

if [ "$UNIQUE_PIDS" -lt 100 ] && [ "$UNIQUE_DEVICES" -lt 10 ]; then
    echo "    ✓ PASS - Cardinality within reasonable limits" | tee -a "$OUTPUT_FILE"
    PASSED=$((PASSED + 1))
else
    echo "    ⚠ WARNING - High cardinality detected" | tee -a "$OUTPUT_FILE"
    FAILED=$((FAILED + 1))
fi
echo "" | tee -a "$OUTPUT_FILE"

# Summary
echo "=== Validation Summary ===" | tee -a "$OUTPUT_FILE"
echo "Total checks: $TOTAL_CHECKS" | tee -a "$OUTPUT_FILE"
echo "Passed: $PASSED" | tee -a "$OUTPUT_FILE"
echo "Failed: $FAILED" | tee -a "$OUTPUT_FILE"
echo "Skipped: $SKIPPED" | tee -a "$OUTPUT_FILE"
echo "" | tee -a "$OUTPUT_FILE"

PASS_RATE=$(awk "BEGIN {print int(($PASSED / ($PASSED + $FAILED)) * 100)}")
echo "Pass rate: $PASS_RATE%" | tee -a "$OUTPUT_FILE"
echo "" | tee -a "$OUTPUT_FILE"

if [ "$FAILED" -eq 0 ]; then
    echo "✓ All validations passed!" | tee -a "$OUTPUT_FILE"
    echo "" | tee -a "$OUTPUT_FILE"
    echo "Report saved to: $OUTPUT_FILE"
    exit 0
else
    echo "✗ Some validations failed" | tee -a "$OUTPUT_FILE"
    echo "Review $OUTPUT_FILE for details" | tee -a "$OUTPUT_FILE"
    echo "" | tee -a "$OUTPUT_FILE"
    echo "Next steps:" | tee -a "$OUTPUT_FILE"
    echo "1. Check if metrics match docs/METRIC/METRICS_REFERENCE.md" | tee -a "$OUTPUT_FILE"
    echo "2. Update docs if implementation is correct" | tee -a "$OUTPUT_FILE"
    echo "3. Fix implementation if docs are correct" | tee -a "$OUTPUT_FILE"
    exit 1
fi
