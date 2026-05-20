#!/bin/bash
# Simple validation of metrics used in gpu-processes.json dashboard

METRICS_URL="http://gpu.loxilb.io:11111/metrics"

echo "=========================================="
echo "GPU Processes Dashboard Metrics Validation"
echo "=========================================="
echo ""

# Fetch all metrics once
echo "Fetching metrics from $METRICS_URL..."
METRICS=$(curl -s "$METRICS_URL")

if [ -z "$METRICS" ]; then
    echo "❌ ERROR: Could not fetch metrics from endpoint"
    exit 1
fi

echo "✅ Metrics endpoint is accessible"
echo ""

PASSED=0
FAILED=0

# Function to check if a metric exists
check_metric() {
    local metric_name="$1"
    local description="$2"
    
    echo "-------------------------------------------"
    echo "Checking: $description"
    echo "Metric: $metric_name"
    
    # Check if metric exists (look for TYPE or actual values)
    if echo "$METRICS" | grep -q "^# TYPE $metric_name\|^${metric_name}{"; then
        echo "✅ FOUND"
        
        # Show sample values
        sample_count=$(echo "$METRICS" | grep "^${metric_name}{" | wc -l)
        echo "   Sample count: $sample_count"
        
        if [ "$sample_count" -gt 0 ]; then
            echo "   Sample data:"
            echo "$METRICS" | grep "^${metric_name}{" | head -3 | sed 's/^/   /'
        fi
        
        PASSED=$((PASSED + 1))
    else
        echo "❌ NOT FOUND"
        FAILED=$((FAILED + 1))
    fi
    echo ""
}

# Check all metrics used in gpu-processes.json

# Panel 1-4: Overview metrics
check_metric "loxilb_agent_process_gpu_memory_bytes" "Process GPU Memory (Panels 1,2,5,6,9,10,11)"
check_metric "loxilb_agent_ebpf_kernel_launches" "eBPF Kernel Launches (Panels 3,7,9,12)"
check_metric "loxilb_agent_device_monitoring_enabled" "Device Monitoring Status (Panel 4)"

# Panel 8: Kernel execution time (histogram)
check_metric "loxilb_agent_kernel_execution_time_seconds_bucket" "Kernel Execution Time Histogram (Panel 8)"
check_metric "loxilb_agent_kernel_execution_time_seconds_sum" "Kernel Execution Time Sum (Panel 8)"
check_metric "loxilb_agent_kernel_execution_time_seconds_count" "Kernel Execution Time Count (Panel 8)"

echo "=========================================="
echo "VALIDATION SUMMARY"
echo "=========================================="
echo "✅ Found: $PASSED metrics"
echo "❌ Missing: $FAILED metrics"
echo "Total checked: $((PASSED + FAILED))"
echo ""

# Check for specific labels
echo "-------------------------------------------"
echo "Label Validation"
echo "-------------------------------------------"
echo ""

echo "Checking labels on loxilb_agent_process_gpu_memory_bytes:"
if echo "$METRICS" | grep "loxilb_agent_process_gpu_memory_bytes{" | head -1 | grep -q "device_id="; then
    echo "✅ device_id label found"
else
    echo "⚠️  device_id label missing"
fi

if echo "$METRICS" | grep "loxilb_agent_process_gpu_memory_bytes{" | head -1 | grep -q "namespace="; then
    echo "✅ namespace label found"
else
    echo "⚠️  namespace label missing"
fi

if echo "$METRICS" | grep "loxilb_agent_process_gpu_memory_bytes{" | head -1 | grep -q "pid="; then
    echo "✅ pid label found"
else
    echo "⚠️  pid label missing"
fi

if echo "$METRICS" | grep "loxilb_agent_process_gpu_memory_bytes{" | head -1 | grep -q "pod_name="; then
    echo "✅ pod_name label found"
else
    echo "⚠️  pod_name label missing"
fi

echo ""
echo "-------------------------------------------"
echo "Dashboard Query Status"
echo "-------------------------------------------"
echo ""

if [ $FAILED -eq 0 ]; then
    echo "✅ All required metrics are present"
    echo "✅ All dashboard queries should work correctly"
else
    echo "⚠️  Some metrics are missing:"
    echo ""
    if ! echo "$METRICS" | grep -q "kernel_execution_time"; then
        echo "  ❌ Panel 8 (Kernel Execution Time) will not work"
        echo "     - Missing: loxilb_agent_kernel_execution_time_seconds_bucket"
        echo "     - This is a histogram metric for kernel execution duration"
    fi
fi

echo ""
if [ $FAILED -gt 0 ]; then
    exit 1
else
    exit 0
fi
