#!/bin/bash
# Remote diagnostic: Check if prefill phase is ever true

echo "========================================="
echo "Checking vLLM Prefill Phase Detection"
echo "========================================="
echo ""

echo "Testing with various prompt lengths..."
echo ""

for prompt_len in "Hi" "Hello world" "This is a longer test prompt with many tokens" "$(python3 -c 'print("test " * 50)')"; do
    echo "Prompt: '${prompt_len:0:50}...'"
    curl -s http://localhost:8000/v1/completions \
        -H "Content-Type: application/json" \
        -d "{\"model\": \"facebook/opt-125m\", \"prompt\": \"$prompt_len\", \"max_tokens\": 5}" \
        > /dev/null
    sleep 0.5
done

echo ""
echo "Checking metrics after tests..."
curl -s http://localhost:11111/metrics | grep -E "(prefill|schedule|decode|forward)_duration_seconds_count"
echo ""

echo "If prefill_duration_seconds_count is still 0:"
echo "  → Prefill detection condition is always FALSE"
echo "  → Need to fix the detection logic"
echo ""
