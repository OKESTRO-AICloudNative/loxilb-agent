#!/bin/bash
#
# Diagnose libbpf Symbol Issue
# Check what symbols are actually in libbpf and what version we have
#

set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LIBBPF_DIR="$PROJECT_ROOT/gpu-ebpf/libbpf"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log_info() { echo -e "${BLUE}ℹ️  [INFO] $1${NC}"; }
log_success() { echo -e "${GREEN}✅ [SUCCESS] $1${NC}"; }
log_warning() { echo -e "${YELLOW}⚠️  [WARNING] $1${NC}"; }
log_error() { echo -e "${RED}❌ [ERROR] $1${NC}"; }

echo -e "${GREEN}"
cat <<'EOF'
🔍 libbpf Symbol Diagnosis
=========================

Investigating why bpf_object__load is missing from libbpf.a

EOF
echo -e "${NC}"

cd "$LIBBPF_DIR"

# Check libbpf version
log_info "Checking libbpf submodule version..."
if [[ -d ".git" ]]; then
    echo "Git commit: $(git rev-parse HEAD)"
    echo "Git tag: $(git describe --tags --always 2>/dev/null || echo 'no tags')"
    echo "Git branch: $(git branch --show-current 2>/dev/null || echo 'detached HEAD')"
else
    log_warning "Not a git repository - may be a released tarball"
fi

# Check what symbols are actually in libbpf.a
cd src
if [[ -f "libbpf.a" ]]; then
    log_info "Analyzing symbols in libbpf.a..."

    echo -e "\n${BLUE}Total symbols in libbpf.a:${NC}"
    symbol_count=$(nm libbpf.a 2>/dev/null | wc -l)
    echo "Symbol count: $symbol_count"

    echo -e "\n${BLUE}Looking for bpf_object* functions:${NC}"
    nm libbpf.a 2>/dev/null | grep "bpf_object" | head -10 || echo "No bpf_object* functions found"

    echo -e "\n${BLUE}Looking for similar loading functions:${NC}"
    nm libbpf.a 2>/dev/null | grep -E "(load|open)" | grep -i bpf | head -10 || echo "No load/open functions found"

    echo -e "\n${BLUE}All available bpf_* functions (first 20):${NC}"
    nm libbpf.a 2>/dev/null | grep " T " | grep "bpf_" | head -20 || echo "No bpf_ functions found"

    echo -e "\n${BLUE}Checking for libbpf version functions:${NC}"
    nm libbpf.a 2>/dev/null | grep -E "(version|libbpf_)" | head -10 || echo "No version functions found"

else
    log_error "libbpf.a not found"
    exit 1
fi

# Check header files for API version
log_info "Checking header files for API definitions..."
if [[ -f "bpf.h" ]]; then
    echo -e "\n${BLUE}Checking bpf.h for bpf_object__load:${NC}"
    grep -n "bpf_object__load" bpf.h || echo "bpf_object__load not found in bpf.h"
fi

if [[ -f "libbpf.h" ]]; then
    echo -e "\n${BLUE}Checking libbpf.h for bpf_object__load:${NC}"
    grep -n "bpf_object__load" libbpf.h || echo "bpf_object__load not found in libbpf.h"
fi

# Check if it's using old API
echo -e "\n${BLUE}Checking for older API functions that might be equivalent:${NC}"
nm libbpf.a 2>/dev/null | grep -E "(bpf_prog_load|bpf_load|load_bpf)" | head -10 || echo "No older load functions found"

# Check build configuration
log_info "Checking build configuration..."
if [[ -f "Makefile" ]]; then
    echo -e "\n${BLUE}Makefile CFLAGS:${NC}"
    grep "CFLAGS" Makefile | head -5 || echo "No CFLAGS found"
fi

# Check for feature detection
if [[ -f "features.c" ]]; then
    echo -e "\n${BLUE}Checking if bpf_object__load is conditionally compiled:${NC}"
    grep -n -A5 -B5 "bpf_object__load" features.c || echo "Not found in features.c"
fi

# Check all source files for the function
echo -e "\n${BLUE}Searching all source files for bpf_object__load definition:${NC}"
grep -r "bpf_object__load" . --include="*.c" --include="*.h" | head -10 || echo "Function not found in source files"

# Final recommendation
echo -e "\n${GREEN}🎯 DIAGNOSIS SUMMARY${NC}"
echo "================================================"

if nm libbpf.a 2>/dev/null | grep -q "bpf_prog_load\|bpf_load_program"; then
    log_warning "This appears to be an older libbpf version that uses different APIs"
    echo "Your submodule might need updating to a newer version that has bpf_object__load"
else
    log_error "Cannot determine libbpf API version - may need to update submodule"
fi

echo -e "\n${BLUE}RECOMMENDED ACTIONS:${NC}"
echo "1. Update libbpf submodule to latest version:"
echo "   git submodule update --remote gpu-ebpf/libbpf"
echo ""
echo "2. Or use a specific known-good version:"
echo "   cd gpu-ebpf/libbpf && git checkout v1.0.1"
echo ""
echo "3. Check what your system bpftool uses:"
echo "   ldd \$(which bpftool) | grep libbpf"