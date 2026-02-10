#!/bin/bash
# Script to inspect and potentially fix shared memory issues

set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo -e "${GREEN}=== GPU Events Shared Memory Inspector ===${NC}"
echo ""

# Check if running as root
if [ "$EUID" -ne 0 ]; then 
    echo -e "${YELLOW}Warning: Not running as root. Some operations may fail.${NC}"
fi

# Function to print hex dump of shared memory
inspect_shm() {
    local shm_name="$1"
    local shm_path="/dev/shm/${shm_name}"
    
    echo -e "${GREEN}Inspecting: ${shm_path}${NC}"
    
    if [ ! -f "${shm_path}" ]; then
        echo -e "${RED}Shared memory file not found: ${shm_path}${NC}"
        return 1
    fi
    
    echo ""
    echo "File size:"
    ls -lh "${shm_path}"
    echo ""
    
    echo "First 512 bytes (header region):"
    xxd -l 512 "${shm_path}" || hexdump -C -n 512 "${shm_path}"
    echo ""
    
    echo "Magic number (first 4 bytes):"
    xxd -l 4 -p "${shm_path}" | head -c 8
    echo ""
    
    # Expected magic: 0x47505545 (GPU_EVENTS_MAGIC in little-endian: 45 55 50 47)
    local magic=$(xxd -l 4 -p "${shm_path}" | head -c 8)
    if [ "$magic" == "45555047" ]; then
        echo -e "${GREEN}✓ Magic number is correct (0x47505545)${NC}"
    else
        echo -e "${RED}✗ Magic number is incorrect: 0x${magic} (expected: 0x45555047 in little-endian)${NC}"
    fi
    echo ""
    
    # Version (bytes 4-7)
    echo "Version (bytes 4-7):"
    xxd -s 4 -l 4 -p "${shm_path}"
    echo ""
    
    # Max events (bytes 8-11)
    echo "Max events (bytes 8-11):"
    xxd -s 8 -l 4 -p "${shm_path}"
    echo ""
    
    # Producer position (atomic, bytes ~16-23 depending on alignment)
    echo "Producer position area (bytes 16-31):"
    xxd -s 16 -l 16 -p "${shm_path}"
    echo ""
}

# Function to clear shared memory
clear_shm() {
    local shm_name="$1"
    local shm_path="/dev/shm/${shm_name}"
    
    echo -e "${YELLOW}Clearing shared memory: ${shm_path}${NC}"
    
    if [ ! -f "${shm_path}" ]; then
        echo -e "${RED}Shared memory file not found: ${shm_path}${NC}"
        return 1
    fi
    
    # Kill any processes using it
    echo "Checking for processes using this shared memory..."
    fuser "${shm_path}" 2>/dev/null && {
        echo -e "${YELLOW}Killing processes...${NC}"
        fuser -k "${shm_path}" 2>/dev/null || true
        sleep 1
    }
    
    # Remove the shared memory file
    rm -f "${shm_path}"
    echo -e "${GREEN}✓ Shared memory cleared${NC}"
}

# Function to check for stale shared memory
check_stale() {
    echo -e "${GREEN}Checking for stale shared memory...${NC}"
    echo ""
    
    for shm in /dev/shm/gpu_* /dev/shm/bpftime_*; do
        if [ -f "$shm" ]; then
            echo "Found: $shm"
            echo "  Size: $(stat -c%s "$shm" 2>/dev/null || stat -f%z "$shm" 2>/dev/null) bytes"
            echo "  Modified: $(stat -c%y "$shm" 2>/dev/null || stat -f "%Sm" "$shm" 2>/dev/null)"
            
            # Check if any process is using it
            if fuser "$shm" >/dev/null 2>&1; then
                echo -e "  ${GREEN}Status: In use${NC}"
            else
                echo -e "  ${YELLOW}Status: Stale (no process using it)${NC}"
            fi
            echo ""
        fi
    done
}

# Main menu
case "${1:-inspect}" in
    inspect)
        inspect_shm "gpu_events_pubsub"
        ;;
    clear)
        clear_shm "gpu_events_pubsub"
        ;;
    clear-all)
        echo -e "${YELLOW}Clearing all GPU-related shared memory...${NC}"
        clear_shm "gpu_events_pubsub" || true
        clear_shm "bpftime_maps_shm" || true
        echo -e "${GREEN}✓ All cleared${NC}"
        ;;
    stale)
        check_stale
        ;;
    *)
        echo "Usage: $0 {inspect|clear|clear-all|stale}"
        echo ""
        echo "  inspect    - Inspect gpu_events_pubsub shared memory"
        echo "  clear      - Clear gpu_events_pubsub shared memory"
        echo "  clear-all  - Clear all GPU-related shared memory"
        echo "  stale      - Check for stale shared memory"
        exit 1
        ;;
esac
