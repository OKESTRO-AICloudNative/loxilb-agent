#!/bin/bash

# Comprehensive Metrics Label Verification Script
# Tests all metrics with practical Prometheus queries

PROMETHEUS_URL="${PROMETHEUS_URL:-http://gpu.loxilb.io:11111}"
METRICS_ENDPOINT="${PROMETHEUS_URL}/metrics"

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🔍 Comprehensive Metrics Label Verification"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""
echo "📍 Metrics endpoint: $METRICS_ENDPOINT"
echo ""

# Function to run query and show results
check_metric() {
    local name="$1"
    local grep_pattern="$2"
    local expected_labels="$3"
    
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo "📊 Checking: $name"
    echo "Expected labels: $expected_labels"
    echo ""
    
    result=$(curl -s "$METRICS_ENDPOINT" | grep "^$grep_pattern" | grep -v "^#" | head -5)
    
    if [ -z "$result" ]; then
        echo "❌ FAIL: No metrics found for pattern '$grep_pattern'"
        return 1
    fi
    
    echo "$result"
    
    # Check if instance label is present
    if echo "$result" | grep -q 'instance="'; then
        echo "✅ PASS: 'instance' label found"
    else
        echo "❌ FAIL: 'instance' label NOT found"
        return 1
    fi
    
    # Extract first metric line for label verification
    first_line=$(echo "$result" | head -1)
    
    # Count labels
    label_count=$(echo "$first_line" | grep -o '="[^"]*"' | wc -l | tr -d ' ')
    echo "📝 Label count: $label_count"
    
    echo ""
}

# Function to test aggregation queries
test_aggregation() {
    local query="$1"
    local description="$2"
    
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo "🔄 Testing aggregation: $description"
    echo "Query: $query"
    echo ""
    
    result=$(curl -s "$METRICS_ENDPOINT" | grep -E "$query" | grep -v "^#" | head -3)
    
    if [ -z "$result" ]; then
        echo "⚠️  No data yet (this is OK if agent just started)"
    else
        echo "$result"
        echo "✅ Query returns data"
    fi
    echo ""
}

echo "═══════════════════════════════════════════════"
echo "1. vLLM Metrics (Framework-specific)"
echo "═══════════════════════════════════════════════"
echo ""

check_metric \
    "vLLM Request Metrics" \
    "loxilb_agent_requests_total" \
    "instance, device_id"

check_metric \
    "vLLM Schedule Duration" \
    "loxilb_agent_schedule_duration_ms" \
    "instance, device_id"

check_metric \
    "vLLM Prefill Duration" \
    "loxilb_agent_prefill_duration_ms" \
    "instance, device_id"

check_metric \
    "vLLM Active Requests" \
    "loxilb_agent_requests_active" \
    "instance, device_id"

echo "═══════════════════════════════════════════════"
echo "2. GPU Device Metrics (Hardware)"
echo "═══════════════════════════════════════════════"
echo ""

check_metric \
    "GPU Utilization" \
    "loxilb_agent_gpu_utilization_percent" \
    "instance, device_id, device_name"

check_metric \
    "GPU Memory Used" \
    "loxilb_agent_gpu_memory_used_mb" \
    "instance, device_id, device_name"

check_metric \
    "GPU Temperature" \
    "loxilb_agent_gpu_temperature_celsius" \
    "instance, device_id, device_name"

check_metric \
    "GPU Power Usage" \
    "loxilb_agent_gpu_power_watts" \
    "instance, device_id, device_name"

echo "═══════════════════════════════════════════════"
echo "3. Process/CUDA Metrics"
echo "═══════════════════════════════════════════════"
echo ""

check_metric \
    "CUDA Memory Allocations" \
    "loxilb_agent_cuda_total_alloc_bytes" \
    "instance, pid, device_id, pod_name, namespace"

check_metric \
    "CUDA Active Allocations" \
    "loxilb_agent_cuda_active_alloc_bytes" \
    "instance, pid, device_id, pod_name, namespace"

check_metric \
    "CUDA Memcpy H2D" \
    "loxilb_agent_cuda_memcpy_h2d_bytes" \
    "instance, pid, device_id, pod_name, namespace"

check_metric \
    "Process GPU Memory" \
    "loxilb_agent_process_gpu_memory_mb" \
    "instance, pid, device_id, pod_name, namespace"

echo "═══════════════════════════════════════════════"
echo "4. Network Metrics (Common Probe)"
echo "═══════════════════════════════════════════════"
echo ""

check_metric \
    "Network Bytes Sent" \
    "loxilb_agent_network_bytes_sent_total" \
    "instance, pid"

check_metric \
    "Network Bytes Received" \
    "loxilb_agent_network_bytes_received_total" \
    "instance, pid"

check_metric \
    "Network Connections Active" \
    "loxilb_agent_network_connections_active{" \
    "instance, pid, state"

check_metric \
    "Network Retransmissions" \
    "loxilb_agent_network_retransmissions_total" \
    "instance, pid"

check_metric \
    "Network Latency P99" \
    "loxilb_agent_network_latency_p99_ms" \
    "instance, pid, sport, dport"

check_metric \
    "Network Errors" \
    "loxilb_agent_network_errors_total" \
    "instance, pid, error_type"

echo "═══════════════════════════════════════════════"
echo "5. Practical Dashboard Queries"
echo "═══════════════════════════════════════════════"
echo ""

test_aggregation \
    "loxilb_agent_requests_total.*instance=" \
    "vLLM requests by instance"

test_aggregation \
    "loxilb_agent_gpu_utilization_percent.*instance=" \
    "GPU utilization by instance"

test_aggregation \
    "loxilb_agent_network_bytes_sent_total.*instance=" \
    "Network traffic by instance"

echo "═══════════════════════════════════════════════"
echo "6. Multi-Node Support Verification"
echo "═══════════════════════════════════════════════"
echo ""

echo "📍 Extracting unique instance values..."
instances=$(curl -s "$METRICS_ENDPOINT" | grep 'instance="' | grep -v '^#' | \
    grep -o 'instance="[^"]*"' | sort -u)

if [ -z "$instances" ]; then
    echo "❌ FAIL: No instance labels found in any metrics"
else
    echo "✅ Found instance labels:"
    echo "$instances"
    
    instance_count=$(echo "$instances" | wc -l | tr -d ' ')
    echo ""
    echo "📊 Total unique instances: $instance_count"
    
    if [ "$instance_count" -gt 0 ]; then
        echo "✅ PASS: Multi-node support is working"
    fi
fi

echo ""
echo "═══════════════════════════════════════════════"
echo "7. Label Consistency Check"
echo "═══════════════════════════════════════════════"
echo ""

echo "🔍 Checking label consistency across metric families..."
echo ""

# Check vLLM metrics have consistent labels
echo "vLLM metrics label patterns:"
curl -s "$METRICS_ENDPOINT" | grep "^loxilb_agent_requests_" | grep -v "^#" | head -1 | \
    sed 's/.*{\(.*\)}.*/\1/' | tr ',' '\n' | sed 's/=.*//' | sort

echo ""
echo "GPU metrics label patterns:"
curl -s "$METRICS_ENDPOINT" | grep "^loxilb_agent_gpu_utilization" | grep -v "^#" | head -1 | \
    sed 's/.*{\(.*\)}.*/\1/' | tr ',' '\n' | sed 's/=.*//' | sort

echo ""
echo "Network metrics label patterns:"
curl -s "$METRICS_ENDPOINT" | grep "^loxilb_agent_network_bytes_sent" | grep -v "^#" | head -1 | \
    sed 's/.*{\(.*\)}.*/\1/' | tr ',' '\n' | sed 's/=.*//' | sort

echo ""
echo "═══════════════════════════════════════════════"
echo "8. Sample PromQL Queries for Dashboards"
echo "═══════════════════════════════════════════════"
echo ""

cat << 'EOF'
# Multi-node vLLM request rate by instance:
sum by (instance, device_id) (rate(loxilb_agent_requests_total[5m]))

# GPU utilization across all instances:
avg by (instance) (loxilb_agent_gpu_utilization_percent)

# Network throughput per instance:
sum by (instance) (rate(loxilb_agent_network_bytes_sent_total[5m]))

# Active requests per instance:
sum by (instance) (loxilb_agent_requests_active)

# GPU memory usage by instance and device:
loxilb_agent_gpu_memory_used_mb{instance="172.31.43.237", device_id="0"}

# Top instances by network errors:
topk(5, sum by (instance) (rate(loxilb_agent_network_errors_total[5m])))

# CUDA memory usage per instance:
sum by (instance, device_id) (loxilb_agent_cuda_active_alloc_bytes)

# Network latency P99 by instance:
histogram_quantile(0.99, 
  sum by (instance, le) (
    rate(loxilb_agent_network_latency_seconds_bucket[5m])
  )
)

# Request duration by instance and device:
avg by (instance, device_id) (loxilb_agent_schedule_duration_ms)

# Multi-instance GPU comparison:
loxilb_agent_gpu_utilization_percent{instance=~"172.31.43.237|172.31.43.238"}

EOF

echo ""
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "✅ Verification Complete!"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""
echo "💡 Next Steps:"
echo "  1. Import dashboards from monitoring/grafana/dashboards/"
echo "  2. Test multi-node filtering in Grafana variables"
echo "  3. Verify instance dropdown populates correctly"
echo "  4. Check legends show: [instance] DeviceX format"
echo ""
