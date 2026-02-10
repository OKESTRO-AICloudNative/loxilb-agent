#!/bin/bash
# Diagnose vLLM Prefill Tracking
# Usage: ./diagnose_prefill_tracking.sh [vllm_process_name]
#
# This script investigates why prefill markers may not be working

set -e

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
NC='\033[0m'

VLLM_PROCESS="${1:-python}"

print_header() {
    echo -e "\n${CYAN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
    echo -e "${CYAN}  $1${NC}"
    echo -e "${CYAN}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
}

print_section() {
    echo -e "\n${BLUE}▶ $1${NC}"
}

print_success() {
    echo -e "${GREEN}✅ $1${NC}"
}

print_fail() {
    echo -e "${RED}❌ $1${NC}"
}

print_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
}

print_info() {
    echo -e "   $1"
}

print_header "🔍 vLLM Prefill Tracking Diagnostic"

# Step 1: Find vLLM process
print_section "Step 1: Locate vLLM Process"

VLLM_PIDS=$(pgrep -f "$VLLM_PROCESS.*vllm" || true)

if [ -z "$VLLM_PIDS" ]; then
    print_fail "No vLLM process found matching '$VLLM_PROCESS'"
    print_info "Try: ps aux | grep vllm"
    exit 1
fi

VLLM_PID=$(echo "$VLLM_PIDS" | head -1)
print_success "Found vLLM process: PID $VLLM_PID"

# Step 2: Check if marker library is loaded
print_section "Step 2: Check Marker Library Loading"

if [ -f "/proc/$VLLM_PID/maps" ]; then
    MARKER_LIB=$(cat "/proc/$VLLM_PID/maps" | grep "libvllm_markers\|vllm_markers" || true)
    
    if [ -z "$MARKER_LIB" ]; then
        print_fail "libvllm_markers.so NOT loaded in vLLM process"
        print_info "vLLM must be started with: LD_PRELOAD=/path/to/libvllm_markers.so"
        print_info ""
        print_info "Example:"
        print_info "  export LD_PRELOAD=/opt/loxilb/lib/libvllm_markers.so"
        print_info "  python -m vllm.entrypoints.openai.api_server --model ..."
        
        # Show what IS loaded
        print_info ""
        print_info "Currently loaded libraries:"
        cat "/proc/$VLLM_PID/maps" | grep "\.so" | awk '{print $NF}' | sort -u | head -20 | while read lib; do
            print_info "  - $(basename $lib)"
        done
        
        exit 1
    else
        print_success "libvllm_markers.so is loaded"
        echo "$MARKER_LIB" | while read line; do
            lib_path=$(echo "$line" | awk '{print $NF}')
            print_info "  $(basename $lib_path): $lib_path"
        done
    fi
else
    print_warning "Cannot read /proc/$VLLM_PID/maps (need root)"
fi

# Step 3: Check for marker symbols
print_section "Step 3: Verify Marker Function Symbols"

# Find the marker library path
MARKER_LIB_PATH=$(find /opt/loxilb /usr/local/lib /usr/lib -name "libvllm_markers.so*" 2>/dev/null | head -1 || true)

if [ -z "$MARKER_LIB_PATH" ]; then
    # Try to find from process maps
    if [ -f "/proc/$VLLM_PID/maps" ]; then
        MARKER_LIB_PATH=$(cat "/proc/$VLLM_PID/maps" | grep "vllm_markers" | head -1 | awk '{print $NF}')
    fi
fi

if [ -n "$MARKER_LIB_PATH" ] && [ -f "$MARKER_LIB_PATH" ]; then
    print_info "Marker library: $MARKER_LIB_PATH"
    
    # Check for prefill symbols
    if command -v nm &> /dev/null; then
        PREFILL_SYMBOLS=$(nm -D "$MARKER_LIB_PATH" 2>/dev/null | grep "vllm_mark_prefill" || true)
        
        if [ -n "$PREFILL_SYMBOLS" ]; then
            print_success "Prefill marker symbols found:"
            echo "$PREFILL_SYMBOLS" | while read line; do
                print_info "  $line"
            done
        else
            print_fail "Prefill marker symbols NOT found"
            print_info "Library may be incorrectly compiled"
        fi
    else
        print_warning "nm command not available (install binutils)"
    fi
else
    print_warning "Could not locate libvllm_markers.so"
    print_info "Expected locations: /opt/loxilb/lib/, /usr/local/lib/, /usr/lib/"
fi

# Step 4: Check eBPF probe attachment
print_section "Step 4: Check eBPF Probe Attachment"

if command -v sudo &> /dev/null && command -v bpftool &> /dev/null; then
    # Check for both full name and truncated name (kernel truncates to 15 chars)
    # vllm_mark_prefill (17 chars) -> vllm_mark_prefi (15 chars)
    UPROBE_COUNT=$(sudo bpftool prog list 2>/dev/null | grep -cE "uprobe.*vllm.*prefi" || true)
    
    if [ "$UPROBE_COUNT" -gt 0 ]; then
        print_success "Found $UPROBE_COUNT prefill uprobes attached"
        sudo bpftool prog list 2>/dev/null | grep -E "uprobe.*vllm.*prefi" | while read line; do
            print_info "  $line"
        done
    else
        print_fail "No prefill uprobes attached"
        print_info "Agent may not be running or failed to attach"
        print_info "Check: sudo bpftool prog list | grep vllm"
    fi
else
    print_warning "Cannot check eBPF programs (need sudo + bpftool)"
fi

# Step 5: Test marker function calls
print_section "Step 5: Test Marker Function Invocation"

if [ -n "$MARKER_LIB_PATH" ] && [ -f "$MARKER_LIB_PATH" ]; then
    # Create test program
    TEST_PROG=$(mktemp /tmp/test_vllm_markers_XXXXX.c)
    TEST_BIN=$(mktemp /tmp/test_vllm_markers_XXXXX)
    
    cat > "$TEST_PROG" << 'EOF'
#include <stdint.h>
#include <stdio.h>

extern void vllm_mark_prefill_start(uint64_t, uint64_t, uint32_t);
extern void vllm_mark_prefill_end(uint64_t, uint64_t, uint32_t, uint64_t);

int main() {
    printf("Testing vLLM prefill markers...\n");
    
    // Simulate prefill phase
    vllm_mark_prefill_start(0x1234567890ABCDEF, 0xFEDCBA0987654321, 128);
    printf("Called vllm_mark_prefill_start()\n");
    
    // Simulate 10ms prefill
    for(volatile int i = 0; i < 10000000; i++);
    
    vllm_mark_prefill_end(0x1234567890ABCDEF, 0xFEDCBA0987654321, 128, 10000000);
    printf("Called vllm_mark_prefill_end()\n");
    
    printf("Markers called successfully!\n");
    return 0;
}
EOF

    if gcc "$TEST_PROG" -o "$TEST_BIN" -L$(dirname "$MARKER_LIB_PATH") -lvllm_markers -Wl,-rpath=$(dirname "$MARKER_LIB_PATH") 2>/dev/null; then
        print_info "Compiled test program"
        
        # Run test
        if "$TEST_BIN" 2>&1; then
            print_success "Marker functions can be called successfully"
        else
            print_fail "Test program failed to run"
        fi
        
        rm -f "$TEST_BIN"
    else
        print_warning "Could not compile test program (gcc not available or library issues)"
    fi
    
    rm -f "$TEST_PROG"
fi

# Step 6: Check Prometheus metrics
print_section "Step 6: Check Prometheus Metrics"

PROMETHEUS_ENDPOINT="${PROMETHEUS_ENDPOINT:-http://localhost:9090}"

if command -v curl &> /dev/null; then
    PREFILL_COUNT=$(curl -s "${PROMETHEUS_ENDPOINT}/api/v1/query?query=loxilb_agent_prefill_duration_seconds_count" 2>/dev/null | \
        jq -r '.data.result[0].value[1] // "0"' 2>/dev/null || echo "0")
    
    PREFILL_SUM=$(curl -s "${PROMETHEUS_ENDPOINT}/api/v1/query?query=loxilb_agent_prefill_duration_seconds_sum" 2>/dev/null | \
        jq -r '.data.result[0].value[1] // "0"' 2>/dev/null || echo "0")

    DECODE_COUNT=$(curl -s "${PROMETHEUS_ENDPOINT}/api/v1/query?query=loxilb_agent_decode_duration_seconds_count" 2>/dev/null | \
        jq -r '.data.result[0].value[1] // "0"' 2>/dev/null || echo "0")
    
    print_info "Prefill events tracked: $PREFILL_COUNT"
    print_info "Prefill total duration: ${PREFILL_SUM}s"
    print_info "Decode events tracked:  $DECODE_COUNT"
    
    if [ "$PREFILL_COUNT" = "0" ] && [ "$DECODE_COUNT" != "0" ]; then
        print_warning "Decode tracking works, but prefill tracking shows zero"
        print_info ""
        print_info "Possible reasons:"
        print_info "  1. vLLM uses continuous batching (prefill + decode in one pass)"
        print_info "  2. KV cache hits skip prefill phase entirely"
        print_info "  3. vLLM code doesn't call prefill markers"
        print_info "  4. Prefill happens too fast to measure (< 1ms)"
    elif [ "$PREFILL_COUNT" != "0" ]; then
        print_success "Prefill tracking is working!"
    fi
else
    print_warning "curl not available, cannot check Prometheus"
fi

# Step 7: Recommendations
print_section "Recommendations"

if [ -z "$MARKER_LIB" ]; then
    echo ""
    print_info "❗ CRITICAL: Marker library not loaded"
    print_info ""
    print_info "Fix by starting vLLM with:"
    print_info "  ${CYAN}export LD_PRELOAD=/opt/loxilb/lib/libvllm_markers.so${NC}"
    print_info "  ${CYAN}python -m vllm.entrypoints.openai.api_server --model facebook/opt-125m${NC}"
    print_info ""
elif [ "$PREFILL_COUNT" = "0" ]; then
    echo ""
    print_info "💡 Prefill tracking shows zero events (this may be normal)"
    print_info ""
    print_info "vLLM Optimization Behaviors:"
    print_info "  • ${YELLOW}KV Cache Hits${NC}: Prefill skipped if prompt cached"
    print_info "  • ${YELLOW}Continuous Batching${NC}: Prefill + decode merged into single pass"
    print_info "  • ${YELLOW}Chunked Prefill${NC}: Large prefills split into decode-sized chunks"
    print_info ""
    print_info "To force prefill, try:"
    print_info "  ${CYAN}curl -X POST http://localhost:8000/v1/completions \\${NC}"
    print_info "  ${CYAN}    -d '{\"prompt\":\"<very long unique text>\", \"max_tokens\":5}'${NC}"
    print_info ""
    print_info "Check vLLM logs for:"
    print_info "  ${CYAN}grep -i 'prefill\\|chunked\\|continuous' /var/log/vllm.log${NC}"
else
    echo ""
    print_success "All checks passed! Prefill tracking should be working."
fi

print_header "Diagnostic Complete"
