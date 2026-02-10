#!/bin/bash
# Check shared memory for vLLM markers

echo "Checking vLLM shared memory setup..."
echo

# Check if shared memory exists
echo "1. Checking /dev/shm for vLLM marker files..."
ls -lh /dev/shm/ | grep -E "vllm|marker" || echo "   No vLLM shared memory files found"
echo

# Check if agent has shared memory configured
echo "2. Checking loxilb-agent shared memory configuration..."
ps aux | grep loxilb-agent | grep -v grep
echo

# Send a test request to vLLM
echo "3. Sending test request to vLLM..."
response=$(curl -s -X POST http://localhost:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"facebook/opt-125m","prompt":"Hello world","max_tokens":10}' 2>&1)

if echo "$response" | grep -q "choices"; then
    echo "   ✅ Request successful"
    echo "   Response: $(echo "$response" | jq -r '.choices[0].text' 2>/dev/null || echo "$response" | head -c 100)"
else
    echo "   ❌ Request failed"
    echo "   Error: $response"
fi
echo

# Wait for metrics to update
echo "4. Waiting 5 seconds for metrics to propagate..."
sleep 5
echo

# Check if prefill metrics updated
echo "5. Checking if prefill metrics updated..."
prefill_count=$(curl -s http://localhost:11111/metrics 2>/dev/null | grep "loxilb_agent_prefill_requests_total" | grep -v "^#" | awk '{print $2}')

if [ -n "$prefill_count" ] && [ "$prefill_count" != "0" ]; then
    echo "   ✅ Prefill metrics ARE being tracked!"
    echo "   loxilb_agent_prefill_requests_total = $prefill_count"
elif [ -n "$prefill_count" ]; then
    echo "   ⚠️  Prefill metric exists but is still 0"
    echo "   loxilb_agent_prefill_requests_total = $prefill_count"
else
    echo "   ❌ Prefill metric does NOT exist"
    echo
    echo "   This means:"
    echo "   1. The marker library is loaded but not being called"
    echo "   2. Or the shared memory communication is broken"
    echo
    echo "   Debug steps:"
    echo "   a. Check agent logs for shared memory initialization:"
    echo "      journalctl -u loxilb-agent | grep -i 'shared memory'"
    echo
    echo "   b. Check if vLLM marker functions are defined:"
    echo "      nm -D /usr/local/lib/libvllm_markers.so | grep vllm_marker"
    echo
    echo "   c. Enable debug logging in agent and retry"
fi
echo

# Show all vLLM metrics
echo "6. Current vLLM metrics:"
curl -s http://localhost:11111/metrics 2>/dev/null | grep "loxilb_agent_" | grep -E "(prefill|decode|schedule)" | grep -v "^#" | head -20
