#!/bin/bash
# test_mcp_logic.sh
# Validates PromQL queries used in MCP Agent Tools against a live Prometheus instance.
#
# Usage: ./test_mcp_logic.sh [prometheus_url] [agent_instance_label]
# Example: ./test_mcp_logic.sh http://localhost:9090 "gpu.loxilb.io:11111"

PROMETHEUS_URL="${1:-http://localhost:9090}"
INSTANCE_LABEL="${2:-gpu.loxilb.io:11111}"
PROMETHEUS_API="${PROMETHEUS_URL}/api/v1/query"

# Colors
GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo -e "${YELLOW}MCP Logic Validation${NC}"
echo "Prometheus: $PROMETHEUS_URL"
echo "Instance:   $INSTANCE_LABEL"
echo "---------------------------------------------------"

FAILED=0

# Helper to run a query
check_query() {
    local name="$1"
    local query_template="$2"
    
    # Replace %s with instance label
    # Note: Using sed with | as delimiter to avoid issues with / in generic strings, 
    # but strictly speaking instance is usually simple. 
    # Logic: Go code uses fmt.Sprintf(template, instance), so we substitute %s manually.
    local query="${query_template/\%s/$INSTANCE_LABEL}"

    echo -n "Testing '$name' ... "

    # URL encode the query
    encoded_query=$(echo "$query" | jq -sRr @uri)
    
    response=$(curl -s "${PROMETHEUS_API}?query=${encoded_query}")
    
    status=$(echo "$response" | jq -r '.status')
    resultType=$(echo "$response" | jq -r '.data.resultType')
    results=$(echo "$response" | jq -r '.data.result | length')

    if [[ "$status" == "success" ]]; then
        if [[ "$results" -gt 0 ]]; then
            val=$(echo "$response" | jq -r '.data.result[0].value[1]')
            echo -e "${GREEN}OK${NC} (Val: $val)"
        else
             echo -e "${YELLOW}Empty Result${NC} (Query valid, no data)"
             echo "  Query: $query"
        fi
    else
        echo -e "${RED}FAILED${NC}"
        echo "  Query: $query"
        echo "  Error: $(echo "$response" | jq -r '.error')"
        ((FAILED++))
    fi
}

# --- Queries from pkg/mcp/tools/agents.go ---

# 1. GPU Summaries
check_query "gpu_util_pct" 'avg(loxilb_agent_gpu_utilization_percent{instance="%s"})'
check_query "memory_used_bytes" 'avg(loxilb_agent_gpu_memory_used_bytes{instance="%s"})'
check_query "temperature_c" 'max(loxilb_agent_gpu_temperature_celsius{instance="%s"})'

# 2. Health Score
check_query "health_score" 'avg(loxilb_agent_gpu_health_score_overall{instance="%s"})'

# 3. Request Throughput (The fix we applied)
check_query "throughput_rps" 'sum(rate(loxilb_agent_requests_total{instance="%s"}[5m]))'

# 4. Latency / Schedule Duration (The fix we applied)
check_query "latency_p95_s" 'histogram_quantile(0.95, sum(rate(loxilb_agent_schedule_duration_seconds_bucket{instance="%s"}[5m])) by (le))'

echo "---------------------------------------------------"
if [[ $FAILED -eq 0 ]]; then
    echo -e "${GREEN}All MCP logic queries pass syntax check!${NC}"
    exit 0
else
    echo -e "${RED}$FAILED queries failed syntax check.${NC}"
    exit 1
fi
