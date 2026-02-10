#!/bin/bash
# Setup bpftime for GPU monitoring integration
# This script clones and builds bpftime with CUDA support

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
BPFTIME_DIR="$PROJECT_ROOT/3rdparty/bpftime"

echo "==> Setting up bpftime for GPU monitoring"

# Check if bpftime already exists
if [ -d "$BPFTIME_DIR" ]; then
    echo "bpftime directory already exists at $BPFTIME_DIR"
    read -p "Do you want to rebuild? (y/N): " rebuild
    if [ "$rebuild" != "y" ] && [ "$rebuild" != "Y" ]; then
        echo "Skipping bpftime setup"
        exit 0
    fi
fi

# Check CUDA installation
if ! command -v nvcc &> /dev/null; then
    echo "ERROR: CUDA toolkit not found. Please install CUDA first."
    echo "Download from: https://developer.nvidia.com/cuda-downloads"
    exit 1
fi

CUDA_VERSION=$(nvcc --version | grep "release" | sed 's/.*release \([0-9]*\.[0-9]*\).*/\1/')
CUDA_MAJOR=$(echo $CUDA_VERSION | cut -d. -f1)
echo "Found CUDA version: $CUDA_VERSION"

# Check CUDA version requirement
if [ "$CUDA_MAJOR" -lt 12 ]; then
    echo ""
    echo "⚠️  WARNING: CUDA $CUDA_VERSION detected, but Phase 1 MVP requires CUDA 12.0+"
    echo ""
    echo "bpftime GPU attachment uses CUDA 12.x APIs (cuGraphAddKernelNode_v2, etc.)"
    echo "that don't exist in CUDA 11.x"
    echo ""
    echo "Options:"
    echo "  1. Auto-install CUDA 12.6 toolkit (recommended)"
    echo "  2. Skip and use host-side monitoring only (works with CUDA $CUDA_VERSION)"
    echo ""
    read -p "Install CUDA 12.6 toolkit now? (Y/n): " install_cuda
    
    if [ "$install_cuda" = "n" ] || [ "$install_cuda" = "N" ]; then
        echo ""
        echo "Skipping CUDA upgrade. You can use host-side monitoring:"
        echo "  - Build: make -C gpu-ebpf"
        echo "  - Run: sudo ./loxilb-agent --enable-gpu"
        echo "  - Features: CUDA API monitoring, NVML metrics, process tracking"
        exit 0
    fi
    
    # Install CUDA 12.6 toolkit
    echo ""
    echo "==> Installing CUDA 12.6 toolkit (side-by-side with CUDA $CUDA_VERSION)"
    
    if command -v apt-get &> /dev/null; then
        # Add NVIDIA package repository if not already present
        if ! dpkg -l | grep -q cuda-keyring; then
            echo "Adding NVIDIA CUDA repository..."
            wget https://developer.download.nvidia.com/compute/cuda/repos/ubuntu2204/x86_64/cuda-keyring_1.1-1_all.deb
            sudo dpkg -i cuda-keyring_1.1-1_all.deb
            rm cuda-keyring_1.1-1_all.deb
            sudo apt-get update
        fi
        
        echo "Installing cuda-toolkit-12-6..."
        sudo apt-get install -y cuda-toolkit-12-6
        
        # Update CUDA_ROOT to point to CUDA 12.6
        CUDA_ROOT="/usr/local/cuda-12.6"
        export CUDA_ROOT
        export PATH="$CUDA_ROOT/bin:$PATH"
        export LD_LIBRARY_PATH="$CUDA_ROOT/lib64:$LD_LIBRARY_PATH"
        
        echo ""
        echo "✅ CUDA 12.6 installed successfully!"
        echo ""
        echo "Environment updated for this session:"
        echo "  export CUDA_ROOT=$CUDA_ROOT"
        echo "  export PATH=$CUDA_ROOT/bin:\$PATH"
        echo "  export LD_LIBRARY_PATH=$CUDA_ROOT/lib64:\$LD_LIBRARY_PATH"
        echo ""
        echo "To make this permanent, add to ~/.bashrc:"
        echo "  echo 'export CUDA_ROOT=/usr/local/cuda-12.6' >> ~/.bashrc"
        echo "  echo 'export PATH=\$CUDA_ROOT/bin:\$PATH' >> ~/.bashrc"
        echo "  echo 'export LD_LIBRARY_PATH=\$CUDA_ROOT/lib64:\$LD_LIBRARY_PATH' >> ~/.bashrc"
        echo ""
        
        # Verify installation
        if [ -x "$CUDA_ROOT/bin/nvcc" ]; then
            CUDA_VERSION=$($CUDA_ROOT/bin/nvcc --version | grep "release" | sed 's/.*release \([0-9]*\.[0-9]*\).*/\1/')
            CUDA_MAJOR=$(echo $CUDA_VERSION | cut -d. -f1)
            echo "Verified: nvcc version $CUDA_VERSION"
        else
            echo "⚠️  Warning: nvcc not found at $CUDA_ROOT/bin/nvcc"
            echo "Installation may have failed. Check /var/log/apt/"
        fi
    else
        echo "ERROR: Automated CUDA installation only supported on Ubuntu/Debian"
        echo "Please install CUDA 12.6 manually from:"
        echo "  https://developer.nvidia.com/cuda-downloads"
        exit 1
    fi
fi

# Find CUDA root
CUDA_ROOT=${CUDA_ROOT:-/usr/local/cuda}
if [ ! -d "$CUDA_ROOT" ]; then
    echo "CUDA_ROOT not found at $CUDA_ROOT"
    echo "Please set CUDA_ROOT environment variable"
    exit 1
fi

echo "Using CUDA_ROOT: $CUDA_ROOT"

# Create 3rdparty directory
mkdir -p "$PROJECT_ROOT/3rdparty"

# Clone bpftime if needed
if [ ! -d "$BPFTIME_DIR/.git" ]; then
    echo "==> Cloning bpftime repository with submodules"
    git clone --recursive https://github.com/eunomia-bpf/bpftime.git "$BPFTIME_DIR"
else
    cd "$BPFTIME_DIR"
    # Checkout stable v0.2.0 tag
    echo "==> Using bpftime v0.2.0 (stable release)"
    git fetch --all --tags
    git checkout v0.2.0
    
    # Initialize/update submodules (critical for libbpf)
    echo "==> Initializing bpftime submodules (libbpf, etc.)"
    git submodule update --init --recursive
fi

cd "$BPFTIME_DIR"

# Install dependencies
echo "==> Installing bpftime dependencies"
if command -v apt-get &> /dev/null; then
    # Add LLVM repository for Ubuntu 22.04
    if ! grep -q "llvm-toolchain" /etc/apt/sources.list.d/*.list 2>/dev/null; then
        echo "Adding LLVM 17 repository for Ubuntu 22.04..."
        wget -O - https://apt.llvm.org/llvm-snapshot.gpg.key | sudo apt-key add -
        sudo add-apt-repository -y "deb http://apt.llvm.org/jammy/ llvm-toolchain-jammy-17 main"
        sudo apt-get update
    fi
    
    sudo apt-get install -y \
        cmake \
        libelf-dev \
        zlib1g-dev \
        libzstd-dev \
        llvm-17 \
        llvm-17-dev \
        clang-17 \
        libboost-all-dev \
        binutils-dev \
        libyaml-cpp-dev
elif command -v yum &> /dev/null; then
    sudo yum install -y \
        cmake \
        elfutils-libelf-devel \
        zlib-devel \
        llvm-devel \
        clang \
        boost-devel \
        binutils-devel \
        yaml-cpp-devel
fi

# Find LLVM 17
echo "==> Locating LLVM 17"
LLVM_CONFIG=""
LLVM_DIR=""
for llvm_path in /usr/lib/llvm-17/bin/llvm-config /usr/bin/llvm-config-17 /usr/local/bin/llvm-config-17; do
    if [ -x "$llvm_path" ]; then
        LLVM_CONFIG="$llvm_path"
        LLVM_DIR="/usr/lib/llvm-17/lib/cmake/llvm"
        if [ ! -d "$LLVM_DIR" ]; then
            LLVM_DIR="$($llvm_path --cmakedir)"
        fi
        echo "Found LLVM 17 at: $LLVM_CONFIG"
        echo "Using LLVM CMake dir: $LLVM_DIR"
        break
    fi
done

if [ -z "$LLVM_CONFIG" ]; then
    echo "ERROR: LLVM 17 not found. Please install:"
    echo "  wget -O - https://apt.llvm.org/llvm-snapshot.gpg.key | sudo apt-key add -"
    echo "  sudo add-apt-repository 'deb http://apt.llvm.org/jammy/ llvm-toolchain-jammy-17 main'"
    echo "  sudo apt-get update"
    echo "  sudo apt-get install -y llvm-17 llvm-17-dev clang-17"
    exit 1
fi

LLVM_VERSION=$($LLVM_CONFIG --version)
LLVM_INCLUDE_DIRS=$($LLVM_CONFIG --includedir)
LLVM_LIBRARY_DIRS=$($LLVM_CONFIG --libdir)
CLANG_BINARY="/usr/lib/llvm-17/bin/clang"
CLANGXX_BINARY="/usr/lib/llvm-17/bin/clang++"
if [ ! -x "$CLANG_BINARY" ]; then
    CLANG_BINARY="clang-17"
    CLANGXX_BINARY="clang++-17"
fi

echo "Using LLVM version: $LLVM_VERSION"
echo "Using LLVM include dirs: $LLVM_INCLUDE_DIRS"
echo "Using LLVM library dirs: $LLVM_LIBRARY_DIRS"
echo "Using Clang: $CLANG_BINARY"

# Verify LLVM headers exist
if [ ! -f "$LLVM_INCLUDE_DIRS/llvm/Support/TargetSelect.h" ]; then
    echo "ERROR: LLVM headers not found at $LLVM_INCLUDE_DIRS"
    echo "Please ensure llvm-17-dev is properly installed:"
    echo "  sudo apt-get install --reinstall llvm-17-dev"
    exit 1
fi
echo "✓ LLVM headers verified"

# Check/Build Boost 1.84+ for Clang 17 compatibility
BOOST_PREFIX="$PROJECT_ROOT/3rdparty/boost-1.84.0"
BOOST_ROOT_DIR="$BOOST_PREFIX"

if [ -d "$BOOST_PREFIX/include/boost" ]; then
    echo "==> Found existing Boost 1.84 installation at $BOOST_PREFIX"
else
    echo "==> Building Boost 1.84 from source (required for Clang 17 compatibility)"
    echo "    This will take 10-15 minutes..."
    
    BOOST_VERSION="1.84.0"
    BOOST_VERSION_UNDERSCORE="1_84_0"
    BOOST_TARBALL="boost_${BOOST_VERSION_UNDERSCORE}.tar.gz"
    BOOST_URL="https://archives.boost.io/release/${BOOST_VERSION}/source/${BOOST_TARBALL}"
    BOOST_BUILD_DIR="$PROJECT_ROOT/3rdparty/boost_${BOOST_VERSION_UNDERSCORE}"
    
    mkdir -p "$PROJECT_ROOT/3rdparty"
    cd "$PROJECT_ROOT/3rdparty"
    
    # Remove any corrupted download
    if [ -f "$BOOST_TARBALL" ]; then
        if ! tar -tzf "$BOOST_TARBALL" >/dev/null 2>&1; then
            echo "Removing corrupted download..."
            rm -f "$BOOST_TARBALL"
        fi
    fi
    
    # Download Boost if not already present
    if [ ! -f "$BOOST_TARBALL" ]; then
        echo "Downloading Boost ${BOOST_VERSION} from archives.boost.io..."
        wget --progress=bar:force:noscroll "$BOOST_URL" || {
            echo "Primary URL failed, trying sourceforge mirror..."
            BOOST_URL_MIRROR="https://sourceforge.net/projects/boost/files/boost/${BOOST_VERSION}/${BOOST_TARBALL}/download"
            wget -O "$BOOST_TARBALL" --progress=bar:force:noscroll "$BOOST_URL_MIRROR" || {
                echo "ERROR: Failed to download Boost from both sources"
                exit 1
            }
        }
        
        # Verify download is valid gzip
        if ! tar -tzf "$BOOST_TARBALL" >/dev/null 2>&1; then
            echo "ERROR: Downloaded file is not a valid tar.gz archive"
            rm -f "$BOOST_TARBALL"
            exit 1
        fi
        echo "✓ Download verified"
    fi
    
    # Extract
    if [ ! -d "$BOOST_BUILD_DIR" ]; then
        echo "Extracting Boost..."
        tar -xzf "$BOOST_TARBALL"
    fi
    
    cd "$BOOST_BUILD_DIR"
    
    # Bootstrap and build
    if [ ! -f "./b2" ]; then
        echo "Bootstrapping Boost build system..."
        ./bootstrap.sh \
            --prefix="$BOOST_PREFIX" \
            --with-toolset=clang \
            --with-libraries=system,filesystem,thread,program_options,regex,iostreams,serialization
    fi
    
    echo "Building Boost (this will take 10-15 minutes)..."
    ./b2 -j$(nproc) \
        toolset=clang \
        cxxflags="-std=c++17" \
        variant=release \
        link=shared,static \
        threading=multi \
        --prefix="$BOOST_PREFIX" \
        install > /tmp/boost_build.log 2>&1 || {
            echo "ERROR: Boost build failed. Check /tmp/boost_build.log"
            tail -50 /tmp/boost_build.log
            exit 1
        }
    
    echo "✅ Boost ${BOOST_VERSION} built and installed to $BOOST_PREFIX"
    
    # Cleanup build directory to save space
    cd "$PROJECT_ROOT/3rdparty"
    rm -rf "$BOOST_BUILD_DIR" "$BOOST_TARBALL"
fi

export BOOST_ROOT="$BOOST_ROOT_DIR"
export BOOST_INCLUDEDIR="$BOOST_ROOT_DIR/include"
export BOOST_LIBRARYDIR="$BOOST_ROOT_DIR/lib"
echo "Using Boost: $BOOST_ROOT"

# Return to bpftime directory for cmake configuration
cd "$BPFTIME_DIR"

# Set environment to prioritize LLVM 17
export PATH="/usr/lib/llvm-17/bin:$PATH"
export LD_LIBRARY_PATH="/usr/lib/llvm-17/lib:${LD_LIBRARY_PATH:-}"

# Configure with CUDA support
echo "==> Configuring bpftime with CUDA support"
echo "Using custom Boost ${BOOST_VERSION:-1.84.0} for Clang 17 compatibility"
# cmake -Bbuild \
#     -DCMAKE_BUILD_TYPE=Release \
#     -DBPFTIME_ENABLE_CUDA_ATTACH=1 \
#     -DBPFTIME_CUDA_ROOT="$CUDA_ROOT" \
#     -DCMAKE_INSTALL_PREFIX="$BPFTIME_DIR/install" \
#     -DLLVM_DIR="$LLVM_DIR" \
#     -DCMAKE_C_COMPILER="$CLANG_BINARY" \
#     -DCMAKE_CXX_COMPILER="$CLANGXX_BINARY" \
#     -DCMAKE_PREFIX_PATH="$BOOST_ROOT;/usr/lib/llvm-17" \
#     -DBOOST_ROOT="$BOOST_ROOT" \
#     -DBOOST_INCLUDEDIR="$BOOST_INCLUDEDIR" \
#     -DBOOST_LIBRARYDIR="$BOOST_LIBRARYDIR" \
#     -DBoost_NO_SYSTEM_PATHS=ON \
#     -DBoost_NO_BOOST_CMAKE=ON \
#     -DBoost_USE_STATIC_LIBS=OFF \
#     -DCMAKE_CXX_FLAGS="-isystem $BOOST_INCLUDEDIR -I$LLVM_INCLUDE_DIRS" \
#     -DCMAKE_C_FLAGS="-isystem $BOOST_INCLUDEDIR -I$LLVM_INCLUDE_DIRS"

# cmake -Bbuild \
#     -DCMAKE_BUILD_TYPE=Release \
#     -DBPFTIME_ENABLE_CUDA_ATTACH=1 \
#     -DBPFTIME_CUDA_ROOT=/usr/local/cuda-12.6

cmake -Bbuild \
    -DCMAKE_BUILD_TYPE=Release \
    -DBPFTIME_ENABLE_CUDA_ATTACH=1 \
    -DBPFTIME_CUDA_ROOT=/usr/local/cuda-12.6 \
    -DCMAKE_INSTALL_PREFIX="$BPFTIME_DIR/install" \
    -DLLVM_DIR="$LLVM_DIR" \
    -DCMAKE_C_COMPILER="$CLANG_BINARY" \
    -DCMAKE_CXX_COMPILER="$CLANGXX_BINARY" \
    -DCMAKE_PREFIX_PATH="$BOOST_ROOT;/usr/lib/llvm-17" \
    -DBOOST_ROOT="$BOOST_ROOT" \
    -DBOOST_INCLUDEDIR="$BOOST_INCLUDEDIR" \
    -DBOOST_LIBRARYDIR="$BOOST_LIBRARYDIR" \
    -DCMAKE_CXX_FLAGS="-isystem $BOOST_INCLUDEDIR -I$LLVM_INCLUDE_DIRS" \
    -DCMAKE_C_FLAGS="-isystem $BOOST_INCLUDEDIR -I$LLVM_INCLUDE_DIRS"

# Build
echo "==> Building bpftime (this may take 10-15 minutes)"
cmake --build build -j$(nproc)

# Install to local prefix
echo "==> Installing bpftime to $BPFTIME_DIR/install"
# cmake --install build
cmake --build build --config Release --target install

# Verify installation
BPFTIME_USER_DIR="$HOME/.bpftime"
if [ -f "$BPFTIME_USER_DIR/libbpftime-agent.so" ] || [ -f "$BPFTIME_DIR/install/lib/libbpftime-runtime.so" ]; then
    echo "✅ bpftime built successfully!"
    echo ""
    echo "Installation summary:"
    if [ -f "$BPFTIME_USER_DIR/libbpftime-agent.so" ]; then
        echo "  - Runtime libraries: $BPFTIME_USER_DIR/"
        echo "  - Binaries: $BPFTIME_USER_DIR/{bpftime,bpftime_daemon,bpftimetool}"
    else
        echo "  - Runtime library: $BPFTIME_DIR/install/lib/libbpftime-runtime.so"
        echo "  - Headers: $BPFTIME_DIR/install/include/"
    fi
    echo "  - CUDA attachment: Enabled"
    echo "  - Boost: Custom 1.84.0 at $BOOST_ROOT"
    echo "  - LLVM: $LLVM_VERSION"
    echo ""
    echo "Next steps:"
    echo "  1. Build GPU eBPF programs: make -C gpu-ebpf ENABLE_GPU_DEVICE=1"
    echo "  2. Build agent: CGO_CFLAGS=\"-DENABLE_GPU_DEVICE\" make"
    echo "  3. Run agent: sudo ./loxilb-agent --enable-gpu --enable-gpu-device"
else
    echo "❌ bpftime build failed"
    echo "Check build logs at $BPFTIME_DIR/build/"
    exit 1
fi
