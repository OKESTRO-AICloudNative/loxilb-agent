#!/bin/bash
#
# eBPF BTF Loading Failure Diagnostic Script
# Comprehensive analysis for loxilb-ebpf-agent BTF loading issues
#
# Usage: ./diagnose_ebpf_btf.sh [--verbose] [--fix-mode] [--save-logs]
#

set -euo pipefail

# Script configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
GPU_EBPF_DIR="$PROJECT_ROOT/gpu-ebpf"
KERNEL_DIR="$GPU_EBPF_DIR/kernel"
LIBBPF_DIR="$GPU_EBPF_DIR/libbpf"

# Output configuration
VERBOSE=${VERBOSE:-0}
FIX_MODE=${FIX_MODE:-0}
SAVE_LOGS=${SAVE_LOGS:-0}
LOG_FILE=""
TEMP_DIR=""

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
CYAN='\033[0;36m'
NC='\033[0m' # No Color

# Emojis for visual clarity
EMOJI_ERROR="❌"
EMOJI_SUCCESS="✅"
EMOJI_WARNING="⚠️"
EMOJI_INFO="ℹ️"
EMOJI_SEARCH="🔍"
EMOJI_GEAR="⚙️"
EMOJI_FIX="🔧"
EMOJI_ROCKET="🚀"

# Parse command line arguments
parse_args() {
    while [[ $# -gt 0 ]]; do
        case $1 in
            --verbose|-v)
                VERBOSE=1
                shift
                ;;
            --fix-mode|--fix)
                FIX_MODE=1
                shift
                ;;
            --save-logs|--logs)
                SAVE_LOGS=1
                shift
                ;;
            --help|-h)
                show_help
                exit 0
                ;;
            *)
                echo "Unknown argument: $1"
                show_help
                exit 1
                ;;
        esac
    done
}

show_help() {
    cat <<EOF
eBPF BTF Loading Failure Diagnostic Script

USAGE:
    $0 [OPTIONS]

OPTIONS:
    --verbose, -v       Enable verbose output with detailed debugging
    --fix-mode, --fix   Attempt to fix identified issues automatically
    --save-logs, --logs Save diagnostic output to timestamped log file
    --help, -h          Show this help message

EXAMPLES:
    $0                      # Basic diagnosis
    $0 --verbose            # Detailed analysis
    $0 --fix-mode --logs    # Fix issues and save logs

DESCRIPTION:
    Comprehensive diagnosis of eBPF BTF loading failures in loxilb-ebpf-agent.
    Analyzes libbpf versions, build environment, runtime context, and provides
    actionable debugging steps.
EOF
}

# Logging functions
log() {
    local level="$1"
    local message="$2"
    local emoji="$3"
    local color="$4"

    local timestamp=$(date '+%Y-%m-%d %H:%M:%S')
    local output="${emoji} [${timestamp}] ${level}: ${message}"

    echo -e "${color}${output}${NC}"

    if [[ $SAVE_LOGS -eq 1 && -n "$LOG_FILE" ]]; then
        echo "[${timestamp}] ${level}: ${message}" >> "$LOG_FILE"
    fi
}

log_info() { log "INFO" "$1" "$EMOJI_INFO" "$BLUE"; }
log_success() { log "SUCCESS" "$1" "$EMOJI_SUCCESS" "$GREEN"; }
log_warning() { log "WARNING" "$1" "$EMOJI_WARNING" "$YELLOW"; }
log_error() { log "ERROR" "$1" "$EMOJI_ERROR" "$RED"; }
log_debug() { [[ $VERBOSE -eq 1 ]] && log "DEBUG" "$1" "$EMOJI_SEARCH" "$CYAN"; }

# Setup functions
setup_logging() {
    if [[ $SAVE_LOGS -eq 1 ]]; then
        local timestamp=$(date '+%Y%m%d_%H%M%S')
        LOG_FILE="$PROJECT_ROOT/ebpf_diagnosis_${timestamp}.log"
        log_info "Saving diagnostic logs to: $LOG_FILE"
    fi
}

setup_temp_dir() {
    TEMP_DIR=$(mktemp -d)
    log_debug "Created temporary directory: $TEMP_DIR"

    # Cleanup on exit
    trap 'cleanup_temp_dir' EXIT
}

cleanup_temp_dir() {
    if [[ -n "$TEMP_DIR" && -d "$TEMP_DIR" ]]; then
        rm -rf "$TEMP_DIR"
        log_debug "Cleaned up temporary directory: $TEMP_DIR"
    fi
}

# System information gathering
check_system_info() {
    log_info "Gathering system information..."

    echo -e "\n${PURPLE}🖥️  SYSTEM INFORMATION${NC}"
    echo "================================================"

    local kernel_version=$(uname -r)
    local arch=$(uname -m)
    local os_info=""

    if [[ -f /etc/os-release ]]; then
        os_info=$(grep PRETTY_NAME /etc/os-release | cut -d'"' -f2)
    fi

    echo "Kernel Version: $kernel_version"
    echo "Architecture: $arch"
    echo "OS: $os_info"
    echo "User: $(whoami)"
    echo "Current Directory: $(pwd)"
    echo "Script Directory: $SCRIPT_DIR"
    echo "Project Root: $PROJECT_ROOT"

    # Check eBPF support
    if [[ -d /sys/fs/bpf ]]; then
        log_success "eBPF filesystem mounted at /sys/fs/bpf"
    else
        log_warning "eBPF filesystem not found - may need mounting"
    fi

    # Check BTF support
    if [[ -f /sys/kernel/btf/vmlinux ]]; then
        local btf_size=$(stat -c%s /sys/kernel/btf/vmlinux)
        log_success "Kernel BTF available at /sys/kernel/btf/vmlinux (${btf_size} bytes)"
    else
        log_error "Kernel BTF not found - CO-RE programs may fail"
    fi

    log_debug "System info check completed"
}

# Check project structure
check_project_structure() {
    log_info "Checking project structure..."

    echo -e "\n${PURPLE}📁 PROJECT STRUCTURE${NC}"
    echo "================================================"

    local required_paths=(
        "$PROJECT_ROOT"
        "$GPU_EBPF_DIR"
        "$KERNEL_DIR"
        "$KERNEL_DIR/gpu_mon.c"
        "$KERNEL_DIR/gpu_libdp.c"
        "$KERNEL_DIR/gpu_libdp.h"
        "$KERNEL_DIR/Makefile"
    )

    local missing_paths=()

    for path in "${required_paths[@]}"; do
        if [[ -e "$path" ]]; then
            log_success "Found: $path"
        else
            log_error "Missing: $path"
            missing_paths+=("$path")
        fi
    done

    if [[ ${#missing_paths[@]} -gt 0 ]]; then
        log_error "Missing ${#missing_paths[@]} required files/directories"
        return 1
    fi

    # Check for built objects
    if [[ -f "$KERNEL_DIR/gpu_mon.o" ]]; then
        local obj_size=$(stat -c%s "$KERNEL_DIR/gpu_mon.o")
        local obj_time=$(stat -c%y "$KERNEL_DIR/gpu_mon.o")
        log_success "eBPF object exists: gpu_mon.o (${obj_size} bytes, ${obj_time})"
    else
        log_warning "eBPF object not found - build may be needed"
    fi

    if [[ -f "$KERNEL_DIR/libgpudp.a" ]]; then
        local lib_size=$(stat -c%s "$KERNEL_DIR/libgpudp.a")
        local lib_time=$(stat -c%y "$KERNEL_DIR/libgpudp.a")
        log_success "Static library exists: libgpudp.a (${lib_size} bytes, ${lib_time})"
    else
        log_warning "Static library not found - build may be needed"
    fi

    log_debug "Project structure check completed"
    return 0
}

# Check libbpf installation and versions
check_libbpf_versions() {
    log_info "Analyzing libbpf versions and compatibility..."

    echo -e "\n${PURPLE}📚 LIBBPF VERSION ANALYSIS${NC}"
    echo "================================================"

    # Check submodule libbpf
    if [[ -d "$LIBBPF_DIR" ]]; then
        log_success "libbpf submodule found at $LIBBPF_DIR"

        cd "$LIBBPF_DIR"
        local submodule_commit=$(git rev-parse HEAD 2>/dev/null || echo "unknown")
        local submodule_tag=$(git describe --tags --exact-match 2>/dev/null || git describe --tags 2>/dev/null || echo "unknown")

        echo "Submodule commit: $submodule_commit"
        echo "Submodule tag: $submodule_tag"

        if [[ -f "$LIBBPF_DIR/libbpf.a" ]]; then
            local lib_size=$(stat -c%s "$LIBBPF_DIR/libbpf.a")
            log_success "Built libbpf.a found (${lib_size} bytes)"
        else
            log_warning "libbpf.a not built - build required"
        fi

        cd "$PROJECT_ROOT"
    else
        log_error "libbpf submodule not found"
    fi

    # Check system libbpf
    echo -e "\n${CYAN}System libbpf installations:${NC}"

    # Check pkg-config
    if command -v pkg-config >/dev/null 2>&1; then
        if pkg-config --exists libbpf; then
            local pkg_version=$(pkg-config --modversion libbpf)
            local pkg_cflags=$(pkg-config --cflags libbpf)
            local pkg_libs=$(pkg-config --libs libbpf)
            log_success "pkg-config libbpf: $pkg_version"
            log_debug "CFLAGS: $pkg_cflags"
            log_debug "LIBS: $pkg_libs"
        else
            log_warning "libbpf not found via pkg-config"
        fi
    else
        log_warning "pkg-config not available"
    fi

    # Check system libraries
    for lib_path in /usr/lib/x86_64-linux-gnu/libbpf.so* /usr/lib64/libbpf.so* /usr/local/lib/libbpf.so*; do
        if [[ -f "$lib_path" ]]; then
            local lib_version=""
            if command -v readelf >/dev/null 2>&1; then
                lib_version=$(readelf -V "$lib_path" 2>/dev/null | grep "Version:" | head -1 | awk '{print $2}' || echo "unknown")
            fi
            log_info "System library: $lib_path (version: $lib_version)"
        fi
    done

    # Check development packages
    if command -v dpkg >/dev/null 2>&1; then
        local deb_packages=$(dpkg -l | grep -E "libbpf|bpf" | grep -v "^rc" || true)
        if [[ -n "$deb_packages" ]]; then
            echo -e "\n${CYAN}Debian/Ubuntu BPF packages:${NC}"
            echo "$deb_packages"
        fi
    fi

    if command -v rpm >/dev/null 2>&1; then
        local rpm_packages=$(rpm -qa | grep -E "libbpf|bpf" || true)
        if [[ -n "$rpm_packages" ]]; then
            echo -e "\n${CYAN}RPM BPF packages:${NC}"
            echo "$rpm_packages"
        fi
    fi

    log_debug "libbpf version analysis completed"
}

# Check build tools and environment
check_build_tools() {
    log_info "Checking build tools and environment..."

    echo -e "\n${PURPLE}🔨 BUILD ENVIRONMENT${NC}"
    echo "================================================"

    local tools=(
        "clang:clang --version"
        "clang-14:/usr/bin/clang-14 --version"
        "llc:llc --version"
        "bpftool:bpftool version"
        "gcc:gcc --version"
        "make:make --version"
        "git:git --version"
        "go:go version"
    )

    local missing_tools=()

    for tool_spec in "${tools[@]}"; do
        local tool_name="${tool_spec%%:*}"
        local tool_cmd="${tool_spec##*:}"

        if command -v "${tool_cmd%% *}" >/dev/null 2>&1; then
            local version_output=$($tool_cmd 2>&1 | head -1 || echo "version unavailable")
            log_success "$tool_name: $version_output"
        else
            log_error "$tool_name: not found"
            missing_tools+=("$tool_name")
        fi
    done

    if [[ ${#missing_tools[@]} -gt 0 ]]; then
        log_warning "Missing tools: ${missing_tools[*]}"
    fi

    # Check LLVM system includes
    if command -v clang >/dev/null 2>&1; then
        echo -e "\n${CYAN}Clang BPF system includes:${NC}"
        local clang_includes=$(clang -v -E - </dev/null 2>&1 | sed -n '/<...> search starts here:/,/End of search list./{ s| \(/.*\)|-idirafter \1|p }')
        if [[ -n "$clang_includes" ]]; then
            log_success "Found clang system includes"
            [[ $VERBOSE -eq 1 ]] && echo "$clang_includes"
        else
            log_warning "Could not determine clang system includes"
        fi
    fi

    log_debug "Build tools check completed"
}

# Analyze eBPF object in detail
analyze_ebpf_object() {
    log_info "Analyzing eBPF object file..."

    echo -e "\n${PURPLE}🎯 EBPF OBJECT ANALYSIS${NC}"
    echo "================================================"

    local obj_file="$KERNEL_DIR/gpu_mon.o"

    if [[ ! -f "$obj_file" ]]; then
        log_error "eBPF object not found: $obj_file"
        log_info "Building eBPF object..."

        cd "$KERNEL_DIR"
        if make gpu_mon.o; then
            log_success "Successfully built eBPF object"
        else
            log_error "Failed to build eBPF object"
            return 1
        fi
        cd "$PROJECT_ROOT"
    fi

    # File basic info
    local obj_size=$(stat -c%s "$obj_file")
    local obj_time=$(stat -c%y "$obj_file")
    echo "Object file: $obj_file"
    echo "Size: $obj_size bytes"
    echo "Modified: $obj_time"

    # ELF sections analysis
    if command -v readelf >/dev/null 2>&1; then
        echo -e "\n${CYAN}ELF sections:${NC}"
        readelf -S "$obj_file" | grep -E "\[.*\]|\.text|\.data|\.rodata|\.maps|\.BTF|license" || true

        # BTF section specific check
        if readelf -S "$obj_file" | grep -q "\.BTF"; then
            log_success "BTF section found in object"
        else
            log_error "BTF section missing from object"
        fi
    fi

    # Programs and maps analysis
    if command -v bpftool >/dev/null 2>&1; then
        echo -e "\n${CYAN}eBPF programs:${NC}"
        local prog_info=$(bpftool prog show pinned 2>/dev/null || echo "No pinned programs")
        echo "$prog_info"

        echo -e "\n${CYAN}Direct object inspection:${NC}"
        local obj_inspect=$(bpftool gen object "$TEMP_DIR/test_obj" "$obj_file" 2>&1 || true)
        if [[ $? -eq 0 ]]; then
            log_success "Object passes bpftool generation"
        else
            log_warning "Object inspection issues: $obj_inspect"
        fi
    fi

    log_debug "eBPF object analysis completed"
}

# Test direct eBPF loading
test_direct_loading() {
    log_info "Testing direct eBPF loading with bpftool..."

    echo -e "\n${PURPLE}⚡ DIRECT LOADING TEST${NC}"
    echo "================================================"

    local obj_file="$KERNEL_DIR/gpu_mon.o"
    local test_pin="/sys/fs/bpf/test_gpu_mon"

    if [[ ! -f "$obj_file" ]]; then
        log_error "eBPF object not found for testing: $obj_file"
        return 1
    fi

    # Cleanup any existing test pins
    sudo rm -f "$test_pin"* 2>/dev/null || true

    # Test loading with bpftool
    echo -e "${CYAN}Testing bpftool loading...${NC}"
    if sudo bpftool prog load "$obj_file" "$test_pin" 2>&1; then
        log_success "Direct bpftool loading: SUCCESS"

        # Check loaded program
        local prog_info=$(sudo bpftool prog show pinned "$test_pin" 2>/dev/null || echo "Program info unavailable")
        echo "$prog_info"

        # Cleanup
        sudo rm -f "$test_pin" 2>/dev/null || true
        log_debug "Cleaned up test program"
    else
        log_error "Direct bpftool loading: FAILED"
        return 1
    fi

    log_debug "Direct loading test completed"
}

# Test application loading
test_application_loading() {
    log_info "Testing application eBPF loading..."

    echo -e "\n${PURPLE}🚀 APPLICATION LOADING TEST${NC}"
    echo "================================================"

    # Check if gpu-agent binary exists
    local agent_binary=""
    for path in "$PROJECT_ROOT/gpu-agent" "$PROJECT_ROOT/bin/gpu-agent" "$PROJECT_ROOT/build/gpu-agent"; do
        if [[ -f "$path" && -x "$path" ]]; then
            agent_binary="$path"
            break
        fi
    done

    if [[ -z "$agent_binary" ]]; then
        log_warning "gpu-agent binary not found - attempting to build..."

        cd "$PROJECT_ROOT"
        if make build 2>&1; then
            log_success "Built gpu-agent successfully"
            # Try to find it again
            for path in "$PROJECT_ROOT/gpu-agent" "$PROJECT_ROOT/bin/gpu-agent" "$PROJECT_ROOT/build/gpu-agent"; do
                if [[ -f "$path" && -x "$path" ]]; then
                    agent_binary="$path"
                    break
                fi
            done
        else
            log_error "Failed to build gpu-agent"
            return 1
        fi
        cd "$PROJECT_ROOT"
    fi

    if [[ -n "$agent_binary" ]]; then
        log_info "Found agent binary: $agent_binary"

        # Test initialization only (dry run)
        echo -e "${CYAN}Testing eBPF initialization...${NC}"
        local init_output=""

        # Try to run with minimal initialization
        if sudo timeout 10s "$agent_binary" --test-mode --ebpf-only 2>&1 | tee "$TEMP_DIR/init_test.log"; then
            log_success "Application eBPF initialization: SUCCESS"
        else
            local exit_code=$?
            init_output=$(cat "$TEMP_DIR/init_test.log")

            if [[ $exit_code -eq 124 ]]; then
                log_warning "Initialization test timed out (may be normal)"
            else
                log_error "Application eBPF initialization: FAILED (exit code: $exit_code)"
            fi

            # Analyze error output
            if echo "$init_output" | grep -q "Failed to load BPF object"; then
                log_error "Confirmed: bpf_object__load() failure in application"

                # Extract specific error details
                local error_details=$(echo "$init_output" | grep -E "Failed to load|error|errno|EINVAL|EPERM" | tail -5)
                if [[ -n "$error_details" ]]; then
                    echo -e "\n${RED}Error details:${NC}"
                    echo "$error_details"
                fi
            fi
        fi

        # Display full log for analysis
        if [[ $VERBOSE -eq 1 && -f "$TEMP_DIR/init_test.log" ]]; then
            echo -e "\n${CYAN}Full initialization log:${NC}"
            cat "$TEMP_DIR/init_test.log"
        fi
    else
        log_error "Could not find or build gpu-agent binary"
        return 1
    fi

    log_debug "Application loading test completed"
}

# Runtime environment analysis
analyze_runtime_environment() {
    log_info "Analyzing runtime environment..."

    echo -e "\n${PURPLE}🌍 RUNTIME ENVIRONMENT${NC}"
    echo "================================================"

    # User and permissions
    echo "Current user: $(whoami)"
    echo "Effective UID: $(id -u)"
    echo "Groups: $(groups)"

    # eBPF capabilities
    if command -v capsh >/dev/null 2>&1; then
        local caps=$(capsh --print 2>/dev/null || echo "capabilities unavailable")
        echo -e "\n${CYAN}Current capabilities:${NC}"
        echo "$caps"
    fi

    # Check required permissions
    local perm_checks=(
        "/sys/fs/bpf:eBPF filesystem"
        "/sys/kernel/debug:Debug filesystem"
        "/sys/kernel/btf/vmlinux:Kernel BTF"
        "/proc/sys/kernel/bpf_stats_enabled:BPF stats"
    )

    echo -e "\n${CYAN}Permission checks:${NC}"
    for check in "${perm_checks[@]}"; do
        local path="${check%%:*}"
        local desc="${check##*:}"

        if [[ -r "$path" ]]; then
            log_success "$desc: readable"
        else
            log_warning "$desc: not readable ($path)"
        fi
    done

    # Environment variables
    echo -e "\n${CYAN}Relevant environment variables:${NC}"
    env | grep -E "(BPF|CUDA|LD_|PATH)" | sort || true

    # Memory limits
    local memlock_limit=$(ulimit -l)
    echo -e "\n${CYAN}Resource limits:${NC}"
    echo "MEMLOCK limit: $memlock_limit"

    if [[ "$memlock_limit" != "unlimited" && "$memlock_limit" -lt 65536 ]]; then
        log_warning "MEMLOCK limit may be too low for eBPF: $memlock_limit"
    else
        log_success "MEMLOCK limit OK: $memlock_limit"
    fi

    log_debug "Runtime environment analysis completed"
}

# Generate recommendations and fixes
generate_recommendations() {
    log_info "Generating recommendations and potential fixes..."

    echo -e "\n${PURPLE}💡 RECOMMENDATIONS${NC}"
    echo "================================================"

    # Check issues and provide solutions
    local issues_found=0

    # 1. libbpf version mismatch
    echo -e "${CYAN}1. libbpf Version Compatibility:${NC}"
    if [[ ! -f "$KERNEL_DIR/libgpudp.a" ]]; then
        echo "   ${EMOJI_ERROR} Static library not built"
        echo "   ${EMOJI_FIX} Fix: cd $KERNEL_DIR && make clean && make"
        issues_found=$((issues_found + 1))
    elif [[ ! -f "$LIBBPF_DIR/libbpf.a" ]]; then
        echo "   ${EMOJI_ERROR} libbpf submodule not built"
        echo "   ${EMOJI_FIX} Fix: cd $LIBBPF_DIR && make"
        issues_found=$((issues_found + 1))
    else
        echo "   ${EMOJI_SUCCESS} Build artifacts present"
    fi

    # 2. BTF requirements
    echo -e "\n${CYAN}2. BTF and CO-RE Support:${NC}"
    if [[ ! -f /sys/kernel/btf/vmlinux ]]; then
        echo "   ${EMOJI_ERROR} Kernel BTF not available"
        echo "   ${EMOJI_FIX} Fix: Install kernel with BTF support or CONFIG_DEBUG_INFO_BTF=y"
        issues_found=$((issues_found + 1))
    else
        echo "   ${EMOJI_SUCCESS} Kernel BTF available"
    fi

    # 3. Debug logging
    echo -e "\n${CYAN}3. Enhanced Debug Logging:${NC}"
    if ! grep -q "libbpf_set_print" "$KERNEL_DIR/gpu_libdp.c"; then
        echo "   ${EMOJI_WARNING} Debug logging not enabled"
        echo "   ${EMOJI_FIX} Add libbpf_set_print() before bpf_object__load()"
        cat <<'EOF'

   Add this code to gpu_libdp.c before line 344:

   static int libbpf_print_fn(enum libbpf_print_level level, const char *format, va_list args) {
       if (level == LIBBPF_DEBUG) return 0;
       return vfprintf(stderr, format, args);
   }

   // In gpu_dp_init(), before bpf_object__load():
   libbpf_set_print(libbpf_print_fn);

EOF
        issues_found=$((issues_found + 1))
    else
        echo "   ${EMOJI_SUCCESS} Debug logging appears to be configured"
    fi

    # 4. Permissions
    echo -e "\n${CYAN}4. Runtime Permissions:${NC}"
    local memlock_limit=$(ulimit -l)
    if [[ "$memlock_limit" != "unlimited" && "$memlock_limit" -lt 65536 ]]; then
        echo "   ${EMOJI_WARNING} MEMLOCK limit may be insufficient: $memlock_limit"
        echo "   ${EMOJI_FIX} Fix: ulimit -l unlimited (or add to /etc/security/limits.conf)"
        issues_found=$((issues_found + 1))
    else
        echo "   ${EMOJI_SUCCESS} Memory limits OK"
    fi

    # Summary
    echo -e "\n${PURPLE}📋 SUMMARY${NC}"
    echo "================================================"

    if [[ $issues_found -eq 0 ]]; then
        log_success "No critical issues found - root cause may be subtle libbpf integration problem"
        echo ""
        echo "Next steps:"
        echo "1. Add enhanced debug logging to gpu_libdp.c"
        echo "2. Run application to get specific error details"
        echo "3. Compare libbpf versions between build and runtime"
    else
        log_warning "Found $issues_found potential issues"
        echo ""
        echo "Recommended action order:"
        echo "1. Fix build and dependency issues"
        echo "2. Add debug logging"
        echo "3. Test again with verbose output"
    fi

    log_debug "Recommendations generated"
}

# Auto-fix mode implementation
apply_auto_fixes() {
    if [[ $FIX_MODE -ne 1 ]]; then
        return 0
    fi

    log_info "Applying automatic fixes..."

    echo -e "\n${PURPLE}🔧 AUTO-FIX MODE${NC}"
    echo "================================================"

    local fixes_applied=0

    # Fix 1: Build missing artifacts
    if [[ ! -f "$KERNEL_DIR/libgpudp.a" || ! -f "$KERNEL_DIR/gpu_mon.o" ]]; then
        log_info "Rebuilding eBPF artifacts..."

        cd "$KERNEL_DIR"
        if make clean && make; then
            log_success "Successfully rebuilt eBPF artifacts"
            fixes_applied=$((fixes_applied + 1))
        else
            log_error "Failed to rebuild eBPF artifacts"
        fi
        cd "$PROJECT_ROOT"
    fi

    # Fix 2: Set memory limits
    local memlock_limit=$(ulimit -l)
    if [[ "$memlock_limit" != "unlimited" && "$memlock_limit" -lt 65536 ]]; then
        log_info "Increasing MEMLOCK limit..."
        if ulimit -l unlimited 2>/dev/null; then
            log_success "Increased MEMLOCK limit to unlimited"
            fixes_applied=$((fixes_applied + 1))
        else
            log_warning "Could not increase MEMLOCK limit (may need root)"
        fi
    fi

    # Fix 3: Initialize submodules
    if [[ ! -d "$LIBBPF_DIR/.git" ]]; then
        log_info "Initializing libbpf submodule..."

        cd "$PROJECT_ROOT"
        if git submodule update --init --recursive; then
            log_success "Initialized libbpf submodule"
            fixes_applied=$((fixes_applied + 1))
        else
            log_error "Failed to initialize libbpf submodule"
        fi
    fi

    if [[ $fixes_applied -gt 0 ]]; then
        log_success "Applied $fixes_applied automatic fixes"
    else
        log_info "No automatic fixes needed"
    fi
}

# Main diagnosis flow
main() {
    echo -e "${GREEN}"
    cat <<'EOF'
🔬 eBPF BTF Loading Failure Diagnostic Script
================================================

Comprehensive analysis for loxilb-ebpf-agent
BTF loading issues and integration problems.

EOF
    echo -e "${NC}"

    # Parse arguments
    parse_args "$@"

    # Setup
    setup_logging
    setup_temp_dir

    # Run diagnostic phases
    local phases=(
        "check_system_info"
        "check_project_structure"
        "check_libbpf_versions"
        "check_build_tools"
        "analyze_ebpf_object"
        "test_direct_loading"
        "analyze_runtime_environment"
        "test_application_loading"
        "generate_recommendations"
        "apply_auto_fixes"
    )

    local failed_phases=0

    for phase in "${phases[@]}"; do
        if ! $phase; then
            log_warning "Phase $phase completed with issues"
            failed_phases=$((failed_phases + 1))
        fi
        echo ""
    done

    # Final summary
    echo -e "\n${GREEN}🎯 DIAGNOSIS COMPLETE${NC}"
    echo "================================================"

    if [[ $failed_phases -eq 0 ]]; then
        log_success "All diagnostic phases completed successfully"
    else
        log_warning "$failed_phases diagnostic phases had issues"
    fi

    if [[ $SAVE_LOGS -eq 1 && -n "$LOG_FILE" ]]; then
        log_info "Full diagnostic log saved to: $LOG_FILE"
    fi

    echo -e "\n${CYAN}Next Steps:${NC}"
    echo "1. Review recommendations above"
    echo "2. Apply suggested fixes"
    echo "3. Add debug logging to gpu_libdp.c"
    echo "4. Run application with verbose output"
    echo "5. Compare specific error messages"
    echo ""
    echo "For additional help, run: $0 --help"
}

# Run main function
main "$@"