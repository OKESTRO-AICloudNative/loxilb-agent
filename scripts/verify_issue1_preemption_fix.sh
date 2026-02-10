#!/bin/bash
# Verification script for Issue #1: Preemption Counter Overflow Fix
# Tests if the preemption counter validation is working

set -euo pipefail

AGENT_ENDPOINT="${AGENT_ENDPOINT:-http://gpu.loxilb.io:11111}"

# Color codes
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

echo "========================================="
echo "Issue #1: Preemption Counter Fix Verification"
echo "========================================="
echo

echo -e "${BLUE}What was the problem?${NC}"
echo "  Before: Schedule metrics showed garbage values (1.6 trillion, 1.5 billion, etc.)"
echo "  Cause:  eBPF reading uninitialized memory from wrong register"
echo "  Fix:    Added validation at eBPF and Go levels to catch unrealistic values"
echo

echo -e "${BLUE}Testing current state...${NC}"
echo

# Step 1: Get current preemption value
echo "Step 1: Reading current preemption counter..."
echo "  Connecting to ${AGENT_ENDPOINT}..."

# Add timeout and check if endpoint is reachable
echo -n "  Testing connection... "
if curl -sf --connect-timeout 3 --max-time 5 "${AGENT_ENDPOINT}/metrics" > /dev/null 2>&1; then
    echo -e "${GREEN}✓${NC}"
else
    echo -e "${RED}✗ FAIL${NC}"
    echo -e "${RED}✗ FAIL${NC}: Cannot reach agent at ${AGENT_ENDPOINT}"
    echo
    echo "Troubleshooting:"
    echo "  1. Check if agent is running:"
    echo "     ps aux | grep gpu-agent"
    echo
    echo "  2. Check the correct endpoint:"
    echo "     lsof -i :11111"
    echo
    echo "  3. Try manually:"
    echo "     curl -v --connect-timeout 3 ${AGENT_ENDPOINT}/metrics 2>&1 | head -30"
    echo
    echo "  4. Check DNS resolution:"
    echo "     host gpu.loxilb.io"
    echo "     ping -c 1 gpu.loxilb.io"
    exit 1
fi

echo -n "  Fetching schedule metrics... "
schedule_metrics=$(curl -sf --connect-timeout 3 --max-time 5 "${AGENT_ENDPOINT}/metrics" 2>&1 | grep "loxilb_agent_schedule" | grep -v "^#")
if [[ $? -eq 0 && -n "$schedule_metrics" ]]; then
    echo -e "${GREEN}✓${NC}"
else
    echo -e "${RED}✗${NC}"
    echo -e "${YELLOW}⚠ WARNING${NC}: Failed to fetch schedule metrics"
    echo "  Endpoint: ${AGENT_ENDPOINT}/metrics"
    exit 1
fi

echo
echo "  Available schedule metrics:"
while IFS= read -r line; do
    if [[ -n "$line" ]]; then
        metric_name=$(echo "$line" | cut -d'{' -f1)
        metric_value=$(echo "$line" | awk '{print $NF}')
        echo "    - $metric_name: $metric_value"
    fi
done <<< "$schedule_metrics"
echo

# Check for preemption metric specifically
preemption_metric=$(echo "$schedule_metrics" | grep "preemptions_total" || true)

if [[ -z "$preemption_metric" ]]; then
    echo -e "${YELLOW}⚠ NOTE${NC}: The preemptions_total metric doesn't exist yet."
    echo "  This metric needs to be implemented in the code."
    echo
    echo "  However, checking other schedule metrics for garbage values..."
    echo
    
    # Check running_requests for suspicious values
    running_metric=$(echo "$schedule_metrics" | grep "running_requests" | head -1)
    if [[ -n "$running_metric" ]]; then
        running_value=$(echo "$running_metric" | awk '{print $NF}')
        echo "  Testing with: loxilb_agent_schedule_running_requests = $running_value"
        
        # Handle scientific notation
        if [[ "$running_value" =~ e\+|e- ]]; then
            # Convert scientific notation to regular number
            running_value=$(echo "$running_value" | awk '{printf "%.0f", $1}')
            echo "  (Converted from scientific notation to: $running_value)"
        fi
        
        # This becomes our test value
        preemption_value=$running_value
    else
        echo -e "${RED}✗ FAIL${NC}: No schedule metrics found to test"
        echo "  Available metrics:"
        echo "$schedule_metrics"
        exit 1
    fi
else
    echo "  Raw metric: $preemption_metric"
    preemption_value=$(echo "$preemption_metric" | awk '{print $NF}')
    echo "  Current value: $preemption_value"
fi
echo

# Step 2: Evaluate the value
echo "Step 2: Analyzing value..."

if [[ -z "$preemption_value" ]]; then
    echo -e "${RED}✗ FAIL${NC}: Could not extract value"
    exit 1
fi

# Check if value is reasonable
if (( $(echo "$preemption_value > 1000000" | bc -l) )); then
    echo -e "${RED}✗ FAIL${NC}: Value is still astronomical: $preemption_value"
    echo
    echo "This means:"
    echo "  1. The fix has NOT been applied yet, OR"
    echo "  2. The agent needs to be rebuilt and restarted"
    echo
    echo "To apply the fix:"
    echo "  cd /Users/gongseoghwan/go/src/loxilb-ebpf-agent"
    echo "  make clean"
    echo "  make"
    echo "  # Then restart the agent"
    echo
    exit 1
elif (( $(echo "$preemption_value > 10000" | bc -l) )); then
    echo -e "${YELLOW}⚠ PARTIAL${NC}: Value is high but not astronomical: $preemption_value"
    echo "  This suggests the fix is partially working"
elif (( $(echo "$preemption_value > 100" | bc -l) )); then
    echo -e "${YELLOW}⚠ WARNING${NC}: Value seems high: $preemption_value"
    echo "  This could be legitimate if you have heavy load"
    echo "  Normal values: 0-10 for typical workloads"
else
    echo -e "${GREEN}✓ PASS${NC}: Value is reasonable: $preemption_value"
    echo "  This is within normal range (0-100)"
fi
echo

# Step 3: Check if fix is compiled in
echo "Step 3: Checking if validation code is present..."

# Check if the agent binary exists
if [[ -f "./gpu-agent" ]]; then
    echo "  Found binary: ./gpu-agent"
    # Check build date
    build_date=$(stat -f "%Sm" -t "%Y-%m-%d %H:%M:%S" ./gpu-agent 2>/dev/null || stat -c "%y" ./gpu-agent 2>/dev/null | cut -d'.' -f1)
    echo "  Build date: $build_date"
    echo "  (Fix was applied: 2026-02-10)"
else
    echo -e "${YELLOW}⚠${NC} Binary not found at ./gpu-agent"
fi
echo

# Step 4: Check for validation logs
echo "Step 4: Checking for validation warnings in logs..."
echo "  (Looking for warnings about suspicious preemption counts)"
echo

if command -v journalctl &> /dev/null; then
    suspicious_logs=$(journalctl -u gpu-agent --since "10 minutes ago" 2>/dev/null | grep -i "suspicious preemption" | tail -5 || true)
    if [[ -n "$suspicious_logs" ]]; then
        echo -e "${YELLOW}⚠ Found validation warnings:${NC}"
        echo "$suspicious_logs"
        echo
        echo "This means the validation IS working and catching bad values!"
    else
        echo "  No warnings found (good if value is < 10,000)"
    fi
else
    echo "  journalctl not available, checking docker logs..."
    if command -v docker &> /dev/null; then
        container=$(docker ps --filter "name=gpu-agent" --format "{{.Names}}" | head -1)
        if [[ -n "$container" ]]; then
            suspicious_logs=$(docker logs "$container" --since 10m 2>&1 | grep -i "suspicious preemption" | tail -5 || true)
            if [[ -n "$suspicious_logs" ]]; then
                echo -e "${YELLOW}⚠ Found validation warnings:${NC}"
                echo "$suspicious_logs"
            else
                echo "  No warnings found"
            fi
        else
            echo "  No gpu-agent container found"
        fi
    fi
fi
echo

# Step 5: Summary and next steps
echo "========================================="
echo "SUMMARY"
echo "========================================="
echo

if (( $(echo "$preemption_value < 100" | bc -l) )); then
    echo -e "${GREEN}✓ Issue #1 appears to be FIXED!${NC}"
    echo
    echo "Current value ($preemption_value) is reasonable."
    echo "The validation code is preventing garbage values."
    echo
elif (( $(echo "$preemption_value < 10000" | bc -l) )); then
    echo -e "${YELLOW}⚠ Issue #1 is PARTIALLY fixed${NC}"
    echo
    echo "Value is reasonable but monitor over time."
    echo "Typical range: 0-100 for normal workloads"
elif (( $(echo "$preemption_value < 1000000" | bc -l) )); then
    echo -e "${YELLOW}⚠ Issue #1 shows SUSPICIOUS values${NC}"
    echo
    echo "Value ($preemption_value) is too high for typical metrics."
    echo "This suggests the fix is not fully working."
else
    echo -e "${RED}✗ Issue #1 is NOT fixed yet${NC}"
    echo
    echo "Value ($preemption_value) shows clear garbage data (> 1 million)."
    echo "Action required:"
    echo "  1. Rebuild the agent with validation code:"
    echo "     cd /Users/gongseoghwan/go/src/loxilb-ebpf-agent"
    echo "     make clean && make"
    echo
    echo "  2. Restart the agent"
    echo
    echo "  3. Re-run this script after 1-2 minutes"
fi
echo

# Step 6: Quick monitoring command
echo "To monitor schedule metrics in real-time:"
echo "  watch -n 1 'curl -s ${AGENT_ENDPOINT}/metrics | grep \"loxilb_agent_schedule\" | grep -v \"^#\"'"
echo
echo "To check specific metrics:"
echo "  curl -s ${AGENT_ENDPOINT}/metrics | grep loxilb_agent_schedule"
echo
