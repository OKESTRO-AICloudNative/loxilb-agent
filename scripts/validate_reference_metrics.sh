#!/bin/bash
# validate_reference_metrics.sh
# Validates that every metric documented in METRICS_REFERENCE.md
# is actually exposed by the running agent.
#
# Usage: ./validate_reference_metrics.sh [agent_metrics_url] [reference_file]

AGENT_URL="${1:-http://localhost:11111/metrics}"
REF_FILE="${2:-../docs/METRIC/METRICS_REFERENCE.md}"

# Colors
GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo -e "${YELLOW}Metrics Reference Compliance Check${NC}"
echo "Agent URL: $AGENT_URL"
echo "Ref File:  $REF_FILE"
echo "---------------------------------------------------"

if [[ ! -f "$REF_FILE" ]]; then
    # Try relative path if script run from scripts/ dir
    REF_FILE="../docs/METRIC/METRICS_REFERENCE.md"
    if [[ ! -f "$REF_FILE" ]]; then
        # Try full path if provided
        REF_FILE="$2"
        if [[ ! -f "$REF_FILE" ]]; then
             echo -e "${RED}Error: Reference file not found.${NC}"
             exit 1
        fi
    fi
fi

# 1. Extract Metrics from Markdown
# Look for rows starting with | `loxilb_...
echo "Extracting metrics from documentation..."
# Use awk to extract content between first pair of backticks on lines containing loxilb_agent_
DOC_METRICS=$(grep "loxilb_agent_" "$REF_FILE" | grep "|" | grep "\`" | awk -F'`' '{print $2}' | sort | uniq)
COUNT_DOC=$(echo "$DOC_METRICS" | wc -l | tr -d ' ')
echo "Found $COUNT_DOC metrics in documentation."

# 2. Fetch Live Metrics
echo "Fetching live metrics..."
LIVE_METRICS=$(curl -s "$AGENT_URL" | grep -v '^#' | grep "loxilb_agent_" | cut -d'{' -f1 | cut -d' ' -f1 | sort | uniq)

if [[ -z "$LIVE_METRICS" ]]; then
    echo -e "${RED}Error: Failed to fetch metrics or no loxilb_agent metrics found.${NC}"
    exit 1
fi

COUNT_LIVE=$(echo "$LIVE_METRICS" | wc -l | tr -d ' ')
echo "Found $COUNT_LIVE active metrics on agent."

echo "---------------------------------------------------"

# 3. Compare
MISSING=0
FOUND=0

echo -e "${YELLOW}Checking documented metrics against live agent:${NC}"

# Iterate over documented metrics
while IFS= read -r metric; do
    if [[ -z "$metric" ]]; then continue; fi
    
    if echo "$LIVE_METRICS" | grep -q "^${metric}$"; then
        # echo -e "  [${GREEN}OK${NC}] $metric"
        ((FOUND++))
    else
        # Check for Histogram/Summary suffixes (_bucket, _sum, _count)
        if echo "$LIVE_METRICS" | grep -q "^${metric}_bucket$" || \
           echo "$LIVE_METRICS" | grep -q "^${metric}_sum$" || \
           echo "$LIVE_METRICS" | grep -q "^${metric}_count$"; then
            # echo -e "  [${GREEN}OK (Complex)${NC}] $metric"
            ((FOUND++))
        else
            echo -e "  [${RED}MISSING${NC}] $metric"
            ((MISSING++))
        fi
    fi
done <<< "$DOC_METRICS"

# 4. Check for Undocumented Metrics
echo -e "\n${YELLOW}Checking for undocumented live metrics:${NC}"
UNDOCUMENTED=0
while IFS= read -r metric; do
    if [[ -z "$metric" ]]; then continue; fi
    
    if ! echo "$DOC_METRICS" | grep -q "^${metric}$"; then
        # Histogram buckets/sums/counts are special cases
        # If foo_bucket exists but foo is documented, that's fine.
        base_metric=$(echo "$metric" | sed -E 's/(_bucket|_sum|_count)$//')
        
        if ! echo "$DOC_METRICS" | grep -q "^${base_metric}$"; then
            echo -e "  [${YELLOW}UNDOCUMENTED${NC}] $metric"
            ((UNDOCUMENTED++))
        fi
    fi
done <<< "$LIVE_METRICS"

echo "---------------------------------------------------"
echo -e "Summary:"
echo -e "  Documented:   $COUNT_DOC"
echo -e "  Found:        $FOUND"
if [[ $MISSING -gt 0 ]]; then
    echo -e "  ${RED}Missing:      $MISSING${NC}"
else
    echo -e "  ${GREEN}Missing:      0${NC}"
fi
echo -e "  Undocumented: $UNDOCUMENTED"

if [[ $MISSING -eq 0 ]]; then
    echo -e "\n${GREEN}SUCCESS: All documented metrics are present!${NC}"
    exit 0
else
    echo -e "\n${RED}FAILURE: Some documented metrics are missing.${NC}"
    exit 1
fi
