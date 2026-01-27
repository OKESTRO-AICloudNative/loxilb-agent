#!/bin/bash
# check_bpftime_deps.sh: Verify bpftime dependencies for Phase 3 compilation
# Usage: ./scripts/check_bpftime_deps.sh

set -e

BPFTIME_ROOT="3rdparty/bpftime"
echo "🔍 Checking bpftime dependencies for Phase 3..."
echo ""

# Function to check if file exists
check_file() {
    local file=$1
    local desc=$2
    if [ -f "$file" ]; then
        echo "✅ $desc"
        echo "   Found: $file"
        return 0
    else
        echo "❌ $desc"
        echo "   Missing: $file"
        return 1
    fi
}

# Check bpftime root
if [ ! -d "$BPFTIME_ROOT" ]; then
    echo "❌ bpftime directory not found at $BPFTIME_ROOT"
    echo "   Fix: ln -s ~/go/src/bpftime 3rdparty/bpftime"
    exit 1
fi

echo "✅ bpftime directory found"
echo ""

# Check required headers
echo "📋 Required Headers:"
check_file "$BPFTIME_ROOT/attach/nv_attach_impl/nv_attach_impl.hpp" "nv_attach_impl.hpp"
check_file "$BPFTIME_ROOT/attach/nv_attach_impl/nv_attach_private_data.hpp" "nv_attach_private_data.hpp"
check_file "$BPFTIME_ROOT/attach/base_attach_impl/base_attach_impl.hpp" "base_attach_impl.hpp"
check_file "$BPFTIME_ROOT/vm/compat/include/ebpf_inst.h" "ebpf_inst.h"
echo ""

# Find spdlog
echo "🔍 Searching for spdlog..."
SPDLOG_PATHS=(
    "$BPFTIME_ROOT/build/_deps/spdlog-src/include/spdlog/spdlog.h"
    "$BPFTIME_ROOT/third_party/spdlog/include/spdlog/spdlog.h"
    "$BPFTIME_ROOT/build/third_party/spdlog/include/spdlog/spdlog.h"
    "$HOME/.bpftime/include/spdlog/spdlog.h"
)

SPDLOG_FOUND=""
for path in "${SPDLOG_PATHS[@]}"; do
    if [ -f "$path" ]; then
        SPDLOG_FOUND="$path"
        SPDLOG_INCLUDE_DIR=$(dirname $(dirname "$path"))
        echo "✅ spdlog found: $path"
        echo "   Include dir: $SPDLOG_INCLUDE_DIR"
        break
    fi
done

if [ -z "$SPDLOG_FOUND" ]; then
    echo "❌ spdlog not found in common locations"
    echo ""
    echo "🔍 Searching entire bpftime directory..."
    SPDLOG_SEARCH=$(find "$BPFTIME_ROOT" -name "spdlog.h" 2>/dev/null | head -1)
    if [ -n "$SPDLOG_SEARCH" ]; then
        echo "✅ Found: $SPDLOG_SEARCH"
        SPDLOG_INCLUDE_DIR=$(dirname $(dirname "$SPDLOG_SEARCH"))
        echo "   Include dir: $SPDLOG_INCLUDE_DIR"
        echo ""
        echo "📝 Add to gpu-ebpf/kernel/Makefile:"
        echo "   CXXFLAGS += -I$SPDLOG_INCLUDE_DIR"
    else
        echo "❌ spdlog not found anywhere in bpftime"
        echo ""
        echo "💡 Solution: Rebuild bpftime to fetch dependencies"
        echo "   cd 3rdparty/bpftime"
        echo "   rm -rf build"
        echo "   cmake -Bbuild -DBPFTIME_ENABLE_CUDA=ON ..."
        echo "   cmake --build build"
        exit 1
    fi
fi

echo ""
echo "✅ All dependencies found! Ready to build Phase 3."
echo ""
echo "📦 To build:"
echo "   make clean && make ENABLE_GPU_DEVICE=1"
