#!/bin/bash
#
# install_gpu_agent.sh - Complete installation script for loxilb-ebpf-agent
# Copyright (c) 2024-2025 LoxiLB Authors
#
# Production-ready installation script that:
# - Validates system prerequisites
# - Sets up eBPF environment
# - Builds the GPU agent
# - Configures systemd service
# - Provides post-installation validation
#

set -e

# Configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
INSTALL_PREFIX="${INSTALL_PREFIX:-/usr/local}"
SERVICE_USER="${SERVICE_USER:-gpu-agent}"
CONFIG_DIR="/etc/gpu-agent"
DATA_DIR="/var/lib/gpu-agent"
LOG_DIR="/var/log/gpu-agent"

# Colors and formatting
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m'

# Global variables
ERRORS=0
WARNINGS=0
DRY_RUN=false
FORCE_INSTALL=false
SKIP_BUILD=false
SKIP_SERVICE=false

# Utility functions
print_banner() {
    echo -e "${BOLD}${BLUE}"
    echo "╔══════════════════════════════════════════════════════════╗"
    echo "║               LoxiLB GPU Agent Installer                ║"
    echo "║         eBPF-based GPU Monitoring for K8s LB           ║"
    echo "╚══════════════════════════════════════════════════════════╝"
    echo -e "${NC}"
}

print_step() {
    echo -e "\n${BOLD}${CYAN}[STEP]${NC} $1"
}

print_success() {
    echo -e "${GREEN}✓${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}⚠${NC} $1"
    ((WARNINGS++))
}

print_error() {
    echo -e "${RED}✗${NC} $1" >&2
    ((ERRORS++))
}

print_info() {
    echo -e "${BLUE}ℹ${NC} $1"
}

# Command line argument parsing
usage() {
    cat << EOF
Usage: $0 [OPTIONS]

Install loxilb-ebpf-agent with comprehensive system setup

OPTIONS:
    --prefix PATH         Install prefix (default: /usr/local)
    --user USER          Service user (default: gpu-agent)
    --config-dir DIR     Configuration directory (default: /etc/gpu-agent)
    --skip-build         Skip building the agent (use existing binary)
    --skip-service       Skip systemd service installation
    --force             Force installation (overwrite existing files)
    --dry-run           Show what would be done without executing
    --help              Show this help message

EXAMPLES:
    $0                          # Standard installation
    $0 --prefix /opt/gpu-agent  # Install to custom location
    $0 --dry-run                # Preview installation steps
    $0 --skip-service           # Install without systemd integration

REQUIREMENTS:
    - Linux kernel 5.8+ with eBPF support
    - NVIDIA drivers and CUDA runtime
    - Build tools (gcc, make, go 1.21+)
    - Root privileges for eBPF and system setup

EOF
    exit 0
}

# Parse command line arguments
parse_args() {
    while [[ $# -gt 0 ]]; do
        case $1 in
            --prefix)
                INSTALL_PREFIX="$2"
                shift 2
                ;;
            --user)
                SERVICE_USER="$2"
                shift 2
                ;;
            --config-dir)
                CONFIG_DIR="$2"
                shift 2
                ;;
            --skip-build)
                SKIP_BUILD=true
                shift
                ;;
            --skip-service)
                SKIP_SERVICE=true
                shift
                ;;
            --force)
                FORCE_INSTALL=true
                shift
                ;;
            --dry-run)
                DRY_RUN=true
                shift
                ;;
            --help|-h)
                usage
                ;;
            *)
                print_error "Unknown option: $1"
                echo "Run '$0 --help' for usage information"
                exit 1
                ;;
        esac
    done
}

# Dry run wrapper
execute() {
    if [ "$DRY_RUN" = true ]; then
        echo -e "${YELLOW}[DRY-RUN]${NC} Would execute: $*"
    else
        "$@"
    fi
}

# Check if running as root
check_root() {
    if [ "$EUID" -ne 0 ]; then
        print_error "This script must be run as root (use sudo)"
        exit 1
    fi
}

# Validate system prerequisites
validate_prerequisites() {
    print_step "Validating system prerequisites"

    # Check kernel version
    local kernel_version=$(uname -r | cut -d. -f1,2)
    local kernel_major=$(echo $kernel_version | cut -d. -f1)
    local kernel_minor=$(echo $kernel_version | cut -d. -f2)

    if [ "$kernel_major" -lt 5 ] || ([ "$kernel_major" -eq 5 ] && [ "$kernel_minor" -lt 8 ]); then
        print_error "Kernel version $kernel_version is too old (required: 5.8+)"
        return 1
    else
        print_success "Kernel version $kernel_version meets requirements"
    fi

    # Check eBPF support
    if ! grep -q bpf /proc/filesystems; then
        print_error "BPF filesystem support not available in kernel"
        return 1
    else
        print_success "BPF filesystem support available"
    fi

    # Check build dependencies
    local missing_deps=()

    for cmd in gcc make go clang bpftool; do
        if ! command -v $cmd &> /dev/null; then
            missing_deps+=($cmd)
        fi
    done

    if [ ${#missing_deps[@]} -gt 0 ]; then
        print_error "Missing build dependencies: ${missing_deps[*]}"
        print_info "Install with: sudo apt-get install ${missing_deps[*]// / } linux-tools-generic libbpf-dev"
        return 1
    else
        print_success "All build dependencies available"
    fi

    # Check Go version
    local go_version=$(go version 2>/dev/null | grep -o 'go[0-9]\+\.[0-9]\+' | head -1)
    if [ -n "$go_version" ]; then
        print_success "Go version: $go_version"
    else
        print_error "Go not found or version not detected"
        return 1
    fi

    # Check NVIDIA drivers
    if command -v nvidia-smi &> /dev/null; then
        local driver_version=$(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -1)
        print_success "NVIDIA driver version: $driver_version"
    else
        print_warning "nvidia-smi not found - ensure NVIDIA drivers are installed"
    fi

    # Check CUDA libraries
    local cuda_found=false
    for path in "/usr/local/cuda/lib64" "/usr/lib/x86_64-linux-gnu" "/usr/lib64"; do
        if [ -f "$path/libcudart.so" ]; then
            cuda_found=true
            print_success "CUDA runtime found at $path"
            break
        fi
    done

    if [ "$cuda_found" = false ]; then
        print_warning "CUDA runtime libraries not found in standard paths"
    fi

    return 0
}

# Setup system environment
setup_environment() {
    print_step "Setting up system environment"

    # Run environment setup script
    if [ -f "$SCRIPT_DIR/mkgpu_env.sh" ]; then
        print_info "Running environment setup script..."
        execute "$SCRIPT_DIR/mkgpu_env.sh" setup
    else
        print_error "Environment setup script not found: $SCRIPT_DIR/mkgpu_env.sh"
        return 1
    fi

    # Setup BPF filesystem
    if [ -f "$SCRIPT_DIR/mkgpu_bpffs.sh" ]; then
        print_info "Setting up BPF filesystem..."
        execute "$SCRIPT_DIR/mkgpu_bpffs.sh"
    else
        print_error "BPF filesystem script not found: $SCRIPT_DIR/mkgpu_bpffs.sh"
        return 1
    fi

    print_success "System environment configured"
}

# Build the GPU agent
build_agent() {
    if [ "$SKIP_BUILD" = true ]; then
        print_step "Skipping build (--skip-build specified)"

        if [ ! -f "$PROJECT_ROOT/gpu-agent" ]; then
            print_error "GPU agent binary not found and build skipped"
            return 1
        fi

        print_success "Using existing GPU agent binary"
        return 0
    fi

    print_step "Building GPU agent"

    # Navigate to project root
    cd "$PROJECT_ROOT"

    # Clean previous builds
    print_info "Cleaning previous builds..."
    execute make clean

    # Build eBPF subsystem
    print_info "Building eBPF subsystem..."
    execute make subsys

    # Build Go agent
    print_info "Building GPU agent binary..."
    execute make build

    # Verify binary exists
    if [ -f "$PROJECT_ROOT/gpu-agent" ]; then
        print_success "GPU agent built successfully"

        # Show binary info
        local binary_info=$(file "$PROJECT_ROOT/gpu-agent" | cut -d: -f2)
        print_info "Binary: $binary_info"
    else
        print_error "GPU agent binary not found after build"
        return 1
    fi

    return 0
}

# Create system user for the service
create_system_user() {
    print_step "Creating system user and directories"

    # Create service user
    if ! id "$SERVICE_USER" &>/dev/null; then
        print_info "Creating service user: $SERVICE_USER"
        execute useradd --system --no-create-home --shell /bin/false "$SERVICE_USER"
        print_success "Service user created: $SERVICE_USER"
    else
        print_success "Service user already exists: $SERVICE_USER"
    fi

    # Create directories
    local dirs=("$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR")
    for dir in "${dirs[@]}"; do
        if [ ! -d "$dir" ]; then
            print_info "Creating directory: $dir"
            execute mkdir -p "$dir"
        fi
        execute chown root:$SERVICE_USER "$dir"
        execute chmod 750 "$dir"
    done

    print_success "System directories configured"
}

# Install binary and utilities
install_binaries() {
    print_step "Installing binaries and utilities"

    # Install main binary
    print_info "Installing GPU agent binary to $INSTALL_PREFIX/bin/"
    execute mkdir -p "$INSTALL_PREFIX/bin"
    execute cp "$PROJECT_ROOT/gpu-agent" "$INSTALL_PREFIX/bin/"
    execute chmod 755 "$INSTALL_PREFIX/bin/gpu-agent"

    # Install utility scripts
    print_info "Installing utility scripts to $INSTALL_PREFIX/sbin/"
    execute mkdir -p "$INSTALL_PREFIX/sbin"

    local utils=("mkgpu_bpffs.sh" "mkgpu_env.sh" "gpu_agent_tool")
    for util in "${utils[@]}"; do
        if [ -f "$SCRIPT_DIR/$util" ]; then
            execute cp "$SCRIPT_DIR/$util" "$INSTALL_PREFIX/sbin/"
            execute chmod 755 "$INSTALL_PREFIX/sbin/$util"
            print_success "Installed: $util"
        else
            print_warning "Utility not found: $util"
        fi
    done
}

# Generate default configuration
create_configuration() {
    print_step "Creating default configuration"

    local config_file="$CONFIG_DIR/config.yaml"

    if [ -f "$config_file" ] && [ "$FORCE_INSTALL" != true ]; then
        print_warning "Configuration file exists, skipping: $config_file"
        return 0
    fi

    print_info "Generating configuration file: $config_file"

    execute tee "$config_file" > /dev/null << 'EOF'
# GPU Agent Configuration
# Copyright (c) 2024-2025 LoxiLB Authors

agent:
  # Logging configuration
  log_level: info                    # debug, info, warn, error
  log_file: /var/log/gpu-agent/gpu-agent.log
  metrics_interval: 5s               # Metrics collection interval

  # GPU monitoring settings
  gpu_ids: "all"                     # "all" or comma-separated list: "0,1,2"
  enable_process_tracking: true      # Track per-process GPU usage
  enable_device_monitoring: true     # Monitor device-level metrics

# eBPF configuration
ebpf:
  map_size_proc_stats: 10240         # Max tracked processes
  ringbuf_size_mb: 16               # Ring buffer size for events
  sampling_rate: 0.01               # Event sampling (1% = 0.01)
  enable_events: true               # Enable event streaming
  debug_level: 0                    # eBPF debug level (0-3)

# NVML/GPU driver integration
nvml:
  enabled: true                     # Enable NVIDIA GPU monitoring
  polling_interval: 1s              # Device stats polling interval
  temperature_threshold: 85         # Temperature warning threshold (°C)
  memory_threshold: 0.9             # Memory usage warning threshold (90%)

# Kubernetes integration
kubernetes:
  enabled: true                     # Enable K8s pod correlation
  kubeconfig: ""                    # Auto-detect if empty
  namespace: ""                     # Monitor all namespaces if empty
  resync_interval: 30s              # K8s cache resync interval

# loxilb integration
loxilb:
  grpc_endpoint: ""                 # loxilb gRPC endpoint (auto-discover if empty)
  health_check_interval: 100ms      # Health check query interval
  connection_timeout: 5s            # gRPC connection timeout
  enable_streaming: true            # Enable health update streaming

# Prometheus metrics export
prometheus:
  enabled: true                     # Enable Prometheus metrics
  listen_addr: ":9090"              # Metrics endpoint address
  metrics_path: "/metrics"          # Metrics HTTP path
  enable_debug_metrics: false      # Include debug/internal metrics

# Health scoring algorithm
health:
  # Weight factors for health score calculation (sum should be 1.0)
  gpu_utilization_weight: 0.3       # GPU utilization factor
  memory_available_weight: 0.4      # Available GPU memory factor
  temperature_weight: 0.2           # Thermal state factor
  error_rate_weight: 0.1           # Error rate factor

  # Health thresholds
  healthy_threshold: 0.8            # Route traffic if score > 0.8
  unhealthy_threshold: 0.3          # Avoid if score < 0.3
  critical_threshold: 0.1           # Do not route if score < 0.1

# Security settings
security:
  enable_tls: false                 # Enable TLS for gRPC
  cert_file: ""                     # TLS certificate file
  key_file: ""                      # TLS private key file
  ca_file: ""                       # CA certificate file
EOF

    execute chown root:$SERVICE_USER "$config_file"
    execute chmod 640 "$config_file"

    print_success "Configuration file created: $config_file"
}

# Create systemd service
create_systemd_service() {
    if [ "$SKIP_SERVICE" = true ]; then
        print_step "Skipping systemd service creation (--skip-service specified)"
        return 0
    fi

    print_step "Creating systemd service"

    local service_file="/etc/systemd/system/gpu-agent.service"

    print_info "Creating systemd service: $service_file"

    execute tee "$service_file" > /dev/null << EOF
[Unit]
Description=LoxiLB GPU Agent - eBPF GPU Monitoring for Load Balancing
Documentation=https://github.com/loxilb-io/loxilb-ebpf-agent
After=network.target nvidia-persistenced.service
Wants=network.target
Requires=nvidia-persistenced.service

[Service]
Type=simple
User=root
Group=$SERVICE_USER
ExecStartPre=$INSTALL_PREFIX/sbin/mkgpu_bpffs.sh
ExecStartPre=$INSTALL_PREFIX/sbin/mkgpu_env.sh validate
ExecStart=$INSTALL_PREFIX/bin/gpu-agent --config=$CONFIG_DIR/config.yaml
ExecReload=/bin/kill -HUP \$MAINPID
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
SyslogIdentifier=gpu-agent

# Security settings
NoNewPrivileges=yes
ProtectHome=yes
ProtectSystem=strict
ReadWritePaths=/var/log/gpu-agent /var/lib/gpu-agent /opt/loxilb/gpu-agent

# Resource limits
LimitNOFILE=65536
LimitNPROC=32768

# Environment
Environment=GPU_AGENT_CONFIG=$CONFIG_DIR/config.yaml
Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

[Install]
WantedBy=multi-user.target
EOF

    execute chmod 644 "$service_file"

    # Reload systemd and enable service
    execute systemctl daemon-reload

    if [ "$DRY_RUN" != true ]; then
        systemctl enable gpu-agent
        print_success "Systemd service enabled: gpu-agent"
    else
        print_info "[DRY-RUN] Would enable systemd service: gpu-agent"
    fi
}

# Post-installation validation
validate_installation() {
    print_step "Validating installation"

    local validation_errors=0

    # Check binary installation
    if [ -f "$INSTALL_PREFIX/bin/gpu-agent" ]; then
        print_success "GPU agent binary installed: $INSTALL_PREFIX/bin/gpu-agent"
    else
        print_error "GPU agent binary not found: $INSTALL_PREFIX/bin/gpu-agent"
        ((validation_errors++))
    fi

    # Check utilities
    for util in mkgpu_bpffs.sh mkgpu_env.sh gpu_agent_tool; do
        if [ -f "$INSTALL_PREFIX/sbin/$util" ]; then
            print_success "Utility installed: $util"
        else
            print_error "Utility not found: $INSTALL_PREFIX/sbin/$util"
            ((validation_errors++))
        fi
    done

    # Check configuration
    if [ -f "$CONFIG_DIR/config.yaml" ]; then
        print_success "Configuration file: $CONFIG_DIR/config.yaml"
    else
        print_error "Configuration file not found: $CONFIG_DIR/config.yaml"
        ((validation_errors++))
    fi

    # Check directories
    for dir in "$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR"; do
        if [ -d "$dir" ]; then
            print_success "Directory: $dir"
        else
            print_error "Directory not found: $dir"
            ((validation_errors++))
        fi
    done

    # Check systemd service
    if [ "$SKIP_SERVICE" != true ]; then
        if systemctl is-enabled gpu-agent &>/dev/null; then
            print_success "Systemd service enabled: gpu-agent"
        else
            print_error "Systemd service not enabled: gpu-agent"
            ((validation_errors++))
        fi
    fi

    # Run utility validation
    if [ -x "$INSTALL_PREFIX/sbin/gpu_agent_tool" ]; then
        if [ "$DRY_RUN" != true ]; then
            if "$INSTALL_PREFIX/sbin/gpu_agent_tool" --validate &>/dev/null; then
                print_success "GPU agent environment validation passed"
            else
                print_warning "GPU agent environment validation failed (agent not running)"
            fi
        fi
    fi

    return $validation_errors
}

# Show post-installation instructions
show_next_steps() {
    print_step "Installation Complete!"

    echo -e "\n${BOLD}${GREEN}✓ LoxiLB GPU Agent installed successfully${NC}\n"

    echo -e "${BOLD}Next Steps:${NC}"
    echo -e "  1. Review configuration: ${CYAN}$CONFIG_DIR/config.yaml${NC}"
    echo -e "  2. Start the service: ${CYAN}sudo systemctl start gpu-agent${NC}"
    echo -e "  3. Check service status: ${CYAN}sudo systemctl status gpu-agent${NC}"
    echo -e "  4. Monitor logs: ${CYAN}sudo journalctl -u gpu-agent -f${NC}"
    echo -e "  5. View metrics: ${CYAN}curl http://localhost:9090/metrics${NC}"

    echo -e "\n${BOLD}Utility Commands:${NC}"
    echo -e "  • Debug tool: ${CYAN}sudo $INSTALL_PREFIX/sbin/gpu_agent_tool --help${NC}"
    echo -e "  • System info: ${CYAN}sudo $INSTALL_PREFIX/sbin/gpu_agent_tool --system-info${NC}"
    echo -e "  • Watch stats: ${CYAN}sudo $INSTALL_PREFIX/sbin/gpu_agent_tool --watch${NC}"
    echo -e "  • Validate setup: ${CYAN}sudo $INSTALL_PREFIX/sbin/gpu_agent_tool --validate${NC}"

    echo -e "\n${BOLD}Configuration:${NC}"
    echo -e "  • Config file: ${CYAN}$CONFIG_DIR/config.yaml${NC}"
    echo -e "  • Log directory: ${CYAN}$LOG_DIR${NC}"
    echo -e "  • Data directory: ${CYAN}$DATA_DIR${NC}"

    if [ $WARNINGS -gt 0 ]; then
        echo -e "\n${YELLOW}⚠ Installation completed with $WARNINGS warnings${NC}"
        echo -e "Check the output above for details."
    fi

    if [ "$SKIP_SERVICE" != true ]; then
        echo -e "\n${BOLD}${GREEN}Ready to start:${NC} sudo systemctl start gpu-agent"
    fi
}

# Main installation function
main() {
    print_banner

    # Parse command line arguments
    parse_args "$@"

    # Check if running as root
    check_root

    print_info "Installation configuration:"
    print_info "  Install prefix: $INSTALL_PREFIX"
    print_info "  Service user: $SERVICE_USER"
    print_info "  Config directory: $CONFIG_DIR"
    print_info "  Skip build: $SKIP_BUILD"
    print_info "  Skip service: $SKIP_SERVICE"
    print_info "  Dry run: $DRY_RUN"

    if [ "$DRY_RUN" = true ]; then
        echo -e "\n${YELLOW}DRY RUN MODE - No changes will be made${NC}\n"
    fi

    # Execute installation steps
    if ! validate_prerequisites; then
        print_error "Prerequisites validation failed"
        exit 1
    fi

    if ! setup_environment; then
        print_error "Environment setup failed"
        exit 1
    fi

    if ! build_agent; then
        print_error "Build failed"
        exit 1
    fi

    create_system_user
    install_binaries
    create_configuration
    create_systemd_service

    if ! validate_installation; then
        print_error "Installation validation failed"
        exit 1
    fi

    show_next_steps

    print_success "Installation completed successfully!"
    exit 0
}

# Run main function with all arguments
main "$@"