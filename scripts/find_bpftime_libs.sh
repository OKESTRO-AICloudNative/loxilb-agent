#!/bin/bash
# find_bpftime_libs.sh: Find bpftime libraries for Phase 3 linking
# Usage: ./scripts/find_bpftime_libs.sh

set -e

echo "🔍 Finding bpftime libraries..."
echo ""

BPFTIME_ROOT="3rdparty/bpftime"

if [ ! -d "$BPFTIME_ROOT" ]; then
    echo "❌ bpftime directory not found at $BPFTIME_ROOT"
    exit 1
fi

# Check for build directory
if [ ! -d "$BPFTIME_ROOT/build" ]; then
    echo "❌ bpftime build directory not found"
    echo "   Run: cd $BPFTIME_ROOT && cmake -Bbuild -DBPFTIME_ENABLE_CUDA=ON ..."
    exit 1
fi

echo "📚 Searching for nv_attach_impl library..."
echo ""

# Common library names
LIB_PATTERNS=(
    "libbpftime_nv_attach_impl.so"
    "libbpftime_nv_attach_impl.a"
    "libnv_attach_impl.so"
    "libnv_attach_impl.a"
)

FOUND_LIBS=()
for pattern in "${LIB_PATTERNS[@]}"; do
    while IFS= read -r lib; do
        FOUND_LIBS+=("$lib")
        echo "✅ Found: $lib"
    done < <(find "$BPFTIME_ROOT/build" -name "$pattern" 2>/dev/null)
done

if [ ${#FOUND_LIBS[@]} -eq 0 ]; then
    echo "❌ No nv_attach_impl library found"
    echo ""
    echo "💡 The library might be built as part of bpftime-agent"
    echo "   Try checking:"
    find "$BPFTIME_ROOT/build" -name "*.so" -o -name "*.a" 2>/dev/null | grep -i attach || true
    echo ""
    echo "📝 Suggested fix: Link against libbpftime-agent.so directly"
    echo "   The nv_attach_impl might be included in the main library"
    exit 1
fi

echo ""
echo "📋 Library directories to add to CGO_LDFLAGS:"
for lib in "${FOUND_LIBS[@]}"; do
    DIR=$(dirname "$lib")
    echo "   -L$DIR -Wl,-rpath,$DIR"
done

echo ""
echo "📋 Libraries to link (-l flags):"
for lib in "${FOUND_LIBS[@]}"; do
    BASENAME=$(basename "$lib")
    # Remove lib prefix and .so/.a suffix
    LIBNAME=$(echo "$BASENAME" | sed 's/^lib//; s/\.(so|a)$//')
    echo "   -l$LIBNAME"
done

echo ""
echo "✅ Update Makefile CGO_LDFLAGS with these paths"
