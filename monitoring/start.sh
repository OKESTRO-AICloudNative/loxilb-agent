#!/bin/bash
# loxilb-ebpf-agent Monitoring Stack Launcher
# Production-ready startup script for AI infrastructure

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

print_banner() {
    echo -e "${BLUE}"
    echo "╔═══════════════════════════════════════════════════════════════╗"
    echo "║        loxilb-ebpf-agent GPU Monitoring Stack                ║"
    echo "║              Production-Ready AI Infrastructure               ║"
    echo "╚═══════════════════════════════════════════════════════════════╝"
    echo -e "${NC}"
}

print_status() {
    echo -e "${GREEN}[✓]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[!]${NC} $1"
}

print_error() {
    echo -e "${RED}[✗]${NC} $1"
}

check_docker() {
    if ! command -v docker &> /dev/null; then
        print_error "Docker is not installed. Please install Docker first."
        exit 1
    fi

    if ! docker info &> /dev/null; then
        print_error "Docker daemon is not running. Please start Docker."
        exit 1
    fi

    print_status "Docker is available"
}

check_docker_compose() {
    if command -v docker-compose &> /dev/null; then
        COMPOSE_CMD="docker-compose"
    elif docker compose version &> /dev/null; then
        COMPOSE_CMD="docker compose"
    else
        print_error "Docker Compose is not installed. Please install Docker Compose."
        exit 1
    fi

    print_status "Docker Compose is available (using: $COMPOSE_CMD)"
}

check_gpu_agent() {
    if curl -s http://localhost:9090/metrics > /dev/null 2>&1; then
        print_status "GPU Agent is running at :9090"
        return 0
    else
        print_warning "GPU Agent not detected at :9090"
        print_warning "Start the agent with: sudo ./loxilb-agent --prometheus-addr :9090"
        return 1
    fi
}

start_stack() {
    local PROFILE=""

    if [[ "$1" == "--full" ]] || [[ "$1" == "-f" ]]; then
        PROFILE="--profile full"
        print_status "Starting full stack (including node-exporter)..."
    else
        print_status "Starting core stack (Prometheus + Grafana + Alertmanager)..."
    fi

    $COMPOSE_CMD $PROFILE up -d

    echo ""
    print_status "Waiting for services to be healthy..."

    # Wait for Prometheus
    echo -n "  Prometheus: "
    for i in {1..30}; do
        if curl -s http://localhost:9091/-/healthy > /dev/null 2>&1; then
            echo -e "${GREEN}Ready${NC}"
            break
        fi
        echo -n "."
        sleep 1
    done

    # Wait for Grafana
    echo -n "  Grafana: "
    for i in {1..30}; do
        if curl -s http://localhost:3000/api/health > /dev/null 2>&1; then
            echo -e "${GREEN}Ready${NC}"
            break
        fi
        echo -n "."
        sleep 1
    done

    # Wait for Alertmanager
    echo -n "  Alertmanager: "
    for i in {1..30}; do
        if curl -s http://localhost:9093/-/healthy > /dev/null 2>&1; then
            echo -e "${GREEN}Ready${NC}"
            break
        fi
        echo -n "."
        sleep 1
    done
}

print_access_info() {
    echo ""
    echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"
    echo -e "${GREEN}Monitoring Stack Started Successfully!${NC}"
    echo -e "${BLUE}═══════════════════════════════════════════════════════════════${NC}"
    echo ""
    echo "Access URLs:"
    echo -e "  ${GREEN}Grafana${NC}        http://localhost:3000  (admin/admin)"
    echo -e "  ${GREEN}Prometheus${NC}     http://localhost:9091"
    echo -e "  ${GREEN}Alertmanager${NC}   http://localhost:9093"
    echo ""
    echo "Dashboards:"
    echo "  • GPU Fleet Overview:    http://localhost:3000/d/gpu-overview"
    echo "  • GPU Process Metrics:   http://localhost:3000/d/gpu-processes"
    echo ""
    echo "Commands:"
    echo "  • View logs:   $COMPOSE_CMD logs -f"
    echo "  • Stop stack:  $COMPOSE_CMD down"
    echo "  • Check status: $COMPOSE_CMD ps"
    echo ""
}

stop_stack() {
    print_status "Stopping monitoring stack..."
    $COMPOSE_CMD down
    print_status "Stack stopped"
}

show_status() {
    echo ""
    $COMPOSE_CMD ps
    echo ""

    echo "Service Health:"
    echo -n "  Prometheus:   "
    if curl -s http://localhost:9091/-/healthy > /dev/null 2>&1; then
        echo -e "${GREEN}Healthy${NC}"
    else
        echo -e "${RED}Down${NC}"
    fi

    echo -n "  Grafana:      "
    if curl -s http://localhost:3000/api/health > /dev/null 2>&1; then
        echo -e "${GREEN}Healthy${NC}"
    else
        echo -e "${RED}Down${NC}"
    fi

    echo -n "  Alertmanager: "
    if curl -s http://localhost:9093/-/healthy > /dev/null 2>&1; then
        echo -e "${GREEN}Healthy${NC}"
    else
        echo -e "${RED}Down${NC}"
    fi

    echo -n "  GPU Agent:    "
    if curl -s http://localhost:9090/metrics > /dev/null 2>&1; then
        echo -e "${GREEN}Healthy${NC}"
    else
        echo -e "${YELLOW}Not detected${NC}"
    fi

    echo ""
}

show_help() {
    echo "Usage: $0 [COMMAND] [OPTIONS]"
    echo ""
    echo "Commands:"
    echo "  start       Start the monitoring stack (default)"
    echo "  stop        Stop the monitoring stack"
    echo "  restart     Restart the monitoring stack"
    echo "  status      Show stack status"
    echo "  logs        Show live logs"
    echo "  help        Show this help message"
    echo ""
    echo "Options:"
    echo "  --full, -f  Include node-exporter for host metrics"
    echo ""
    echo "Examples:"
    echo "  $0              # Start core stack"
    echo "  $0 start --full # Start with node-exporter"
    echo "  $0 logs         # View live logs"
    echo "  $0 stop         # Stop all services"
    echo ""
}

# Main
main() {
    print_banner
    check_docker
    check_docker_compose

    local CMD="${1:-start}"
    shift || true

    case "$CMD" in
        start)
            check_gpu_agent || true
            start_stack "$@"
            print_access_info
            ;;
        stop)
            stop_stack
            ;;
        restart)
            stop_stack
            start_stack "$@"
            print_access_info
            ;;
        status)
            show_status
            ;;
        logs)
            $COMPOSE_CMD logs -f
            ;;
        help|--help|-h)
            show_help
            ;;
        *)
            print_error "Unknown command: $CMD"
            show_help
            exit 1
            ;;
    esac
}

main "$@"
