#!/bin/bash
# Validate all Prometheus queries in gpu-processes.json dashboard

PROMETHEUS_URL="http://gpu.loxilb.io:11111"
FAILED=0
PASSED=0

echo "=========================================="
echo "GPU Processes Dashboard Query Validation"
echo "=========================================="
echo ""

# Function to test a query
test_query() {
    local query="$1"
    local description="$2"
    local panel_id="$3"
    
    echo "-------------------------------------------"
    echo "Panel $panel_id: $description"
    echo "Query: $query"
    echo ""
    
    # URL encode the query
    encoded_query=$(printf '%s' "$query" | jq -sRr @uri)
    
    # Test instant query
    response=$(curl -s "${PROMETHEUS_URL}/api/v1/query?query=${encoded_query}")
    status=$(echo "$response" | jq -r '.status')
    
    if [ "$status" == "success" ]; then
        result_type=$(echo "$response" | jq -r '.data.resultType')
        result_count=$(echo "$response" | jq -r '.data.result | length')
        
        echo "✅ PASSED - Status: $status"
        echo "   Result Type: $result_type"
        echo "   Results: $result_count items"
        
        # Show sample data
        if [ "$result_count" -gt 0 ]; then
            echo "   Sample:"
            echo "$response" | jq -r '.data.result[0]' | head -5
        else
            echo "   ⚠️  No data returned (query is valid but no metrics exist)"
        fi
        
        PASSED=$((PASSED + 1))
    else
        error=$(echo "$response" | jq -r '.error')
        echo "❌ FAILED - Status: $status"
        echo "   Error: $error"
        FAILED=$((FAILED + 1))
    fi
    echo ""
}

# Panel 1: Active GPU Processes
test_query \
    "count(loxilb_agent_process_gpu_memory_bytes > 0)" \
    "Active GPU Processes" \
    "1"

# Panel 2: Total Process Memory
test_query \
    "sum(loxilb_agent_process_gpu_memory_bytes)" \
    "Total Process Memory" \
    "2"

# Panel 3: Total Kernel Launches
test_query \
    "sum(loxilb_agent_ebpf_kernel_launches)" \
    "Total Kernel Launches" \
    "3"

# Panel 4: eBPF Device Monitoring
test_query \
    "loxilb_agent_device_monitoring_enabled" \
    "eBPF Device Monitoring Status" \
    "4"

# Panel 5: Process GPU Memory (Top 10)
test_query \
    "topk(10, loxilb_agent_process_gpu_memory_bytes)" \
    "Top 10 Process GPU Memory" \
    "5"

# Panel 6: GPU Memory by Namespace
test_query \
    "sum by (namespace) (loxilb_agent_process_gpu_memory_bytes)" \
    "GPU Memory by Namespace" \
    "6"

# Panel 7: Kernel Launches per Process
test_query \
    "topk(10, loxilb_agent_ebpf_kernel_launches)" \
    "Top 10 Kernel Launches per Process" \
    "7"

# Panel 8: Kernel Execution Time P95
test_query \
    "histogram_quantile(0.95, rate(loxilb_agent_kernel_execution_time_seconds_bucket[5m]))" \
    "Kernel Execution Time P95" \
    "8"

# Panel 8: Kernel Execution Time P50
test_query \
    "histogram_quantile(0.50, rate(loxilb_agent_kernel_execution_time_seconds_bucket[5m]))" \
    "Kernel Execution Time P50" \
    "8"

# Panel 9: Process Details Table - Memory
test_query \
    "loxilb_agent_process_gpu_memory_bytes" \
    "Process GPU Memory (Table)" \
    "9"

# Panel 9: Process Details Table - Kernel Launches
test_query \
    "loxilb_agent_ebpf_kernel_launches" \
    "Process Kernel Launches (Table)" \
    "9"

# Panel 10: Process Count per GPU
test_query \
    "count by (device_id) (loxilb_agent_process_gpu_memory_bytes > 0)" \
    "Process Count per GPU Device" \
    "10"

# Panel 11: Memory Usage per GPU
test_query \
    "sum by (device_id) (loxilb_agent_process_gpu_memory_bytes)" \
    "Memory Usage per GPU Device" \
    "11"

# Panel 12: Kernel Launches per GPU
test_query \
    "sum by (device_id) (loxilb_agent_ebpf_kernel_launches)" \
    "Kernel Launches per GPU Device" \
    "12"

# Summary
echo "=========================================="
echo "VALIDATION SUMMARY"
echo "=========================================="
echo "✅ Passed: $PASSED"
echo "❌ Failed: $FAILED"
echo "Total: $((PASSED + FAILED))"
echo ""

if [ $FAILED -eq 0 ]; then
    echo "🎉 All queries are valid!"
    exit 0
else
    echo "⚠️  Some queries failed validation"
    exit 1
fi
