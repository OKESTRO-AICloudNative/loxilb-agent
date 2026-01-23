# Phase 2 Testing Guide: eBPF Bypass + Plugin Architecture

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Phase:** 2 - eBPF Bypass + Plugin Architecture (Weeks 5-10)  
**Related:** [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | [Phase 1 Testing](IPSEC_OFFLOAD_TESTING_PHASE1.md)

---

## Overview

This testing guide covers validation for **Phase 2: eBPF Bypass + Plugin Architecture**, which focuses on:
- eBPF fast-path bypass for ESP packets
- Plugin architecture for crypto offload
- Kernel plugin (baseline/fallback)
- GoCrypto plugin (user-space crypto)
- 2.5x throughput improvement target (10 → 25 Gbps)

**Goal:** Verify eBPF bypass correctly classifies ESP traffic and routes to appropriate crypto plugins with measurable performance gains.

---

## Prerequisites

### Phase 1 Completion

Before starting Phase 2 testing:
- ✅ Phase 1 tests all passed
- ✅ strongSwan API integration working
- ✅ Baseline performance measured (8-12 Gbps, 40-60µs latency)

### Additional Requirements

**eBPF Environment:**
- Linux kernel 5.10+ with eBPF support
- `bpftool` installed
- eBPF programs compiled (`make build` with subsys)

**Validation:**
```bash
# Check kernel version
uname -r  # Should be >= 5.10

# Check eBPF support
sudo bpftool prog list

# Verify eBPF subsystem loaded
sudo bpftool map list | grep ipsec
# Should show: ipsec_sa_map, ipsec_stats_map, ipsec_config_map
```

---

## Test Environment Setup

### Setup Script

```bash
#!/bin/bash
# cicd/ipsec-offload/phase2/setup_env.sh

echo "=== Phase 2 Test Environment Setup ==="

# Ensure Phase 1 environment is ready
source ../phase1/setup_env.sh

# Verify eBPF maps loaded
if ! sudo bpftool map list | grep -q ipsec_sa_map; then
    echo "ERROR: eBPF IPsec maps not loaded"
    echo "Run: sudo ./loxilb (should auto-load eBPF programs)"
    exit 1
fi

# Install additional tools for plugin testing
sudo apt install -y golang-go libaio-dev

# Verify plugin directory
sudo mkdir -p /usr/lib/loxilb/plugins/
sudo chmod 755 /usr/lib/loxilb/plugins/

echo "Phase 2 environment ready"
echo "Available plugins:"
ls -la /usr/lib/loxilb/plugins/
```

---

## Test Suite 1: eBPF Infrastructure Validation

### Test 1.1: eBPF Map Creation

**Objective:** Verify all IPsec eBPF maps created on loxilb startup

**Test Steps:**
```bash
# List all eBPF maps
sudo bpftool map list | grep ipsec
```

**Expected Output:**
```
123: hash  name ipsec_sa_map  flags 0x0
        key 4B  value 128B  max_entries 100000  memlock 12MB
124: hash  name ipsec_stats_map  flags 0x0
        key 4B  value 64B  max_entries 100000  memlock 6MB
125: array  name ipsec_config_map  flags 0x0
        key 4B  value 16B  max_entries 1  memlock 4KB
```

**Validation:**
```bash
# Check map IDs
SA_MAP_ID=$(sudo bpftool map list | grep ipsec_sa_map | awk '{print $1}' | tr -d ':')
STATS_MAP_ID=$(sudo bpftool map list | grep ipsec_stats_map | awk '{print $1}' | tr -d ':')
CONFIG_MAP_ID=$(sudo bpftool map list | grep ipsec_config_map | awk '{print $1}' | tr -d ':')

echo "SA Map ID: $SA_MAP_ID"
echo "Stats Map ID: $STATS_MAP_ID"
echo "Config Map ID: $CONFIG_MAP_ID"

[[ -n $SA_MAP_ID ]] && echo "✅ SA map exists" || echo "❌ SA map missing"
[[ -n $STATS_MAP_ID ]] && echo "✅ Stats map exists" || echo "❌ Stats map missing"
[[ -n $CONFIG_MAP_ID ]] && echo "✅ Config map exists" || echo "❌ Config map missing"
```

**Validation Criteria:**
- ✅ 3 maps created (sa, stats, config)
- ✅ Correct key/value sizes
- ✅ Max entries = 100000 for SA/stats

---

### Test 1.2: eBPF Program Attachment

**Objective:** Verify eBPF XDP program attached to interfaces

**Test Steps:**
```bash
# Check XDP programs
sudo bpftool net list
```

**Expected Output:**
```
xdp:
eth0(2) driver id 100
eth1(3) driver id 100
```

**Validation:**
```bash
# Get XDP program ID
XDP_PROG_ID=$(sudo bpftool net list | grep "eth0" | awk '{print $NF}')

# Dump XDP program info
sudo bpftool prog show id $XDP_PROG_ID

# Check for IPsec handler
sudo bpftool prog dump xlated id $XDP_PROG_ID | grep -i "ipsec\|esp"
```

**Validation Criteria:**
- ✅ XDP program attached to data interfaces
- ✅ Program contains ESP/IPsec handling code
- ✅ References to ipsec_sa_map in bytecode

---

### Test 1.3: Global IPsec Configuration in eBPF

**Objective:** Verify eBPF config map reflects API settings

**Test Steps:**

**1. Enable fast-path via API:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{
    "fast_path_enabled": true,
    "hw_offload_enabled": false,
    "anti_replay_enabled": true
  }'
```

**2. Verify eBPF config map:**
```bash
CONFIG_MAP_ID=$(sudo bpftool map list | grep ipsec_config_map | awk '{print $1}' | tr -d ':')

# Dump config map (key=0)
sudo bpftool map dump id $CONFIG_MAP_ID
```

**Expected Output:**
```
key: 00 00 00 00
value: 01 00 00 01 2c 01 dc 05 00 00 00 00 00 00 00 00
       ^^ fast_path_enabled=1
          ^^ hw_offload_enabled=0
             ^^ hw_type=0
                ^^ anti_replay=1
```

**Validation Criteria:**
- ✅ Config map contains 1 entry (key=0)
- ✅ fast_path_enabled byte = 0x01
- ✅ Configuration changes propagate from API to eBPF

---

## Test Suite 2: ESP Packet Detection and Classification

### Test 2.1: ESP Packet Detection in XDP

**Objective:** Verify eBPF detects ESP packets and extracts SPI

**Test Setup:**
```bash
# Create tunnel (Phase 1 API)
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "phase2-test1",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "0xABCD1234",
    "spi_out": "0xDCBA4321",
    "encryption": "aes-gcm-256",
    "selector": {"src_cidr": "10.0.0.0/24", "dst_cidr": "10.1.0.0/24", "protocol": 132}
  }'

# Generate ESP traffic
iperf3 -c 10.1.0.1 --sctp -t 10 &
```

**Monitoring:**
```bash
# Attach to XDP program with bpftrace
sudo bpftrace -e '
kprobe:dp_do_ipsec_esp {
  printf("ESP detected: SPI=0x%x\n", arg1);
}
'
```

**Expected Output:**
```
ESP detected: SPI=0xabcd1234
ESP detected: SPI=0xabcd1234
...
```

**Validation Criteria:**
- ✅ eBPF detects ESP packets (protocol 50)
- ✅ SPI extracted correctly from ESP header
- ✅ No false positives (non-ESP packets ignored)

---

### Test 2.2: SA Lookup in eBPF Map

**Objective:** Verify eBPF looks up SA from map using SPI

**Test Steps:**

**1. Add SA to eBPF map (via loxilb backend):**
```bash
# Tunnel creation should auto-populate SA map
# Verify SA exists in map
SA_MAP_ID=$(sudo bpftool map list | grep ipsec_sa_map | awk '{print $1}' | tr -d ':')

# Convert SPI to key format (little-endian)
# SPI 0xABCD1234 = key: 34 12 CD AB
sudo bpftool map lookup id $SA_MAP_ID key hex 34 12 cd ab
```

**Expected Output:**
```
key: 34 12 cd ab
value:
01 00 00 00  # tunnel_id
0a 64 64 0a  # local_ip (192.168.100.10)
14 64 64 14  # remote_ip (192.168.100.20)
02           # encryption (AES-GCM-256)
01           # auth
01           # mode (MODE_PLUGIN)
...
```

**2. Test lookup performance:**
```bash
# Benchmark map lookup
sudo bpftool prog run id $XDP_PROG_ID data_in /path/to/esp_packet.bin repeat 10000
# Should complete in <1ms
```

**Validation Criteria:**
- ✅ SA present in eBPF map after tunnel creation
- ✅ SPI lookup succeeds
- ✅ SA contains correct parameters
- ✅ Lookup latency <100ns per packet

---

### Test 2.3: Traffic Classification (Kernel vs Plugin)

**Objective:** Verify eBPF routes packets to correct handler based on SA mode

**Test Steps:**

**1. Create tunnel with kernel mode:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": false}'  # Kernel mode

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{"name": "kernel-mode", ..., "mode": "kernel"}'
```

**2. Generate traffic:**
```bash
iperf3 -c 10.1.0.1 --sctp -t 5 &
```

**3. Check eBPF action:**
```bash
# Trace pipeline actions
sudo bpftrace -e '
kprobe:dp_do_ipsec_esp {
  printf("Mode: %d, Action: %d\n", arg2, arg3);
}
'
# Expected: Mode=0 (kernel), Action=PIPE_IPSEC_KERNEL
```

**4. Switch to plugin mode:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": true}'

# Update SA mode in map (should happen automatically)
# Re-run traffic
iperf3 -c 10.1.0.1 --sctp -t 5
# Expected: Mode=1 (plugin), Action=PIPE_IPSEC_PLUGIN
```

**Validation Criteria:**
- ✅ Kernel mode → packets passed to XFRM
- ✅ Plugin mode → packets redirected to user-space
- ✅ Mode switch happens without tunnel deletion
- ✅ No packet drops during mode transition

---

## Test Suite 3: Plugin Architecture Validation

### Test 3.1: Plugin Registration

**Objective:** Verify plugin manager registers available plugins

**Test Steps:**

**1. Query available plugins via API:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/plugins | jq .
```

**Expected Response:**
```json
{
  "plugins": [
    {
      "name": "kernel",
      "available": true,
      "capabilities": {
        "supported_algorithms": ["all"],
        "max_throughput_gbps": 10,
        "hardware_accelerated": false,
        "supports_anti_replay": true,
        "max_sas": 100000
      }
    },
    {
      "name": "gocrypto",
      "available": true,
      "capabilities": {
        "supported_algorithms": ["aes-gcm-128", "aes-gcm-256", "aes-cbc"],
        "max_throughput_gbps": 25,
        "hardware_accelerated": false,
        "supports_anti_replay": true,
        "max_sas": 100000
      }
    }
  ],
  "active_plugin": "kernel"
}
```

**Validation Criteria:**
- ✅ Kernel plugin always present
- ✅ GoCrypto plugin detected
- ✅ Capabilities correctly reported
- ✅ Active plugin indicated

---

### Test 3.2: Plugin Selection

**Objective:** Verify plugin can be selected via API

**Test Steps:**

**1. Select GoCrypto plugin:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -H "Content-Type: application/json" \
  -d '{"plugin_name": "gocrypto"}'
```

**Expected Response:**
```json
{
  "result": "Success",
  "message": "Plugin switched to gocrypto",
  "active_plugin": "gocrypto"
}
```

**2. Verify selection:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/plugins | jq '.active_plugin'
# Expected: "gocrypto"
```

**3. Check eBPF SA mode updated:**
```bash
# SAs should now have mode=MODE_PLUGIN
SA_MAP_ID=$(sudo bpftool map list | grep ipsec_sa_map | awk '{print $1}' | tr -d ':')
sudo bpftool map dump id $SA_MAP_ID | grep "mode"
# Expected: mode byte = 0x01 (plugin)
```

**Validation Criteria:**
- ✅ Plugin selection succeeds
- ✅ Active plugin updated
- ✅ Existing SA modes updated
- ✅ Traffic switches to new plugin

---

### Test 3.3: Plugin Health Check

**Objective:** Verify plugin health checks detect failures

**Test Steps:**

**1. Trigger health check:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugins/gocrypto/healthcheck
```

**Expected Response:**
```json
{
  "plugin": "gocrypto",
  "healthy": true,
  "message": "Plugin operational",
  "last_check": "2026-01-16T10:30:00Z"
}
```

**2. Simulate plugin failure (for testing):**
```bash
# Kill plugin process (if separate process)
# Or inject error via test hook
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugins/gocrypto/inject-error \
  -d '{"error_type": "crypto_failure"}'

# Re-run health check
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugins/gocrypto/healthcheck
```

**Expected Response:**
```json
{
  "plugin": "gocrypto",
  "healthy": false,
  "message": "Crypto operation failed",
  "fallback_to": "kernel"
}
```

**3. Verify fallback:**
```bash
# Check active plugin
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/plugins | jq '.active_plugin'
# Expected: "kernel" (automatic fallback)
```

**Validation Criteria:**
- ✅ Health check detects plugin failures
- ✅ Automatic fallback to kernel plugin
- ✅ Traffic continues during fallback
- ✅ No packet loss (buffering or retry)

---

## Test Suite 4: GoCrypto Plugin Functional Testing

### Test 4.1: AES-GCM-256 Encryption/Decryption

**Objective:** Verify GoCrypto plugin correctly encrypts/decrypts AES-GCM

**Test Steps:**

**1. Create tunnel with GoCrypto plugin:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": true}'

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -d '{"plugin_name": "gocrypto"}'

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "gocrypto-test",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "0x11111111",
    "spi_out": "0x22222222",
    "encryption": "aes-gcm-256",
    "key_in": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
    "key_out": "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NjY1NDMyMTA=",
    "selector": {"src_cidr": "10.0.0.0/24", "dst_cidr": "10.1.0.0/24", "protocol": 132}
  }'
```

**2. Send test traffic:**
```bash
# Small payload for verification
echo "Test payload: SCTP data over IPsec" | nc -u 10.1.0.1 5001
```

**3. Capture and verify ESP packet:**
```bash
sudo tcpdump -i eth0 -n esp and host 192.168.100.20 -X -c 1 > esp_capture.txt

# Verify ESP structure:
# - IP header
# - ESP header (SPI=0x22222222)
# - IV (8 bytes for GCM)
# - Encrypted payload (not plaintext)
# - ICV (16 bytes for GCM)

grep "22 22 22 22" esp_capture.txt
# Should find SPI in ESP header
```

**4. Verify decryption on peer:**
```bash
# On VM2: Check application received plaintext
# tcpdump on lo interface should show plaintext SCTP
sudo tcpdump -i lo -n sctp and port 5001 -A -c 1
# Should see: "Test payload: SCTP data over IPsec"
```

**Validation Criteria:**
- ✅ ESP packets on wire (encrypted)
- ✅ Correct SPI in ESP header
- ✅ GCM IV present (8 bytes)
- ✅ Payload encrypted (no plaintext visible)
- ✅ ICV present (16 bytes)
- ✅ Peer decrypts successfully
- ✅ Application receives plaintext

---

### Test 4.2: Anti-Replay Protection

**Objective:** Verify GoCrypto plugin enforces anti-replay

**Test Steps:**

**1. Capture ESP packet:**
```bash
# Send traffic
echo "Packet 1" | nc -u 10.1.0.1 5001

# Capture ESP packet
sudo tcpdump -i eth0 -n esp -w replay_test.pcap -c 1
```

**2. Replay captured packet:**
```bash
# Replay same ESP packet 10 times
for i in {1..10}; do
  sudo tcpreplay -i eth0 replay_test.pcap
  sleep 0.1
done
```

**3. Check replay errors:**
```bash
curl -X GET http://192.168.100.20:11111/netlox/v1/config/ipsec/stats | jq '.errors.replay_errors'
# Expected: 9 (first packet accepted, 9 replays rejected)
```

**4. Verify logs:**
```bash
sudo grep "replay" /var/log/syslog | tail -10
# Expected: "[IPsec] Replay detected: seq=X already seen"
```

**Validation Criteria:**
- ✅ First packet accepted
- ✅ Replayed packets rejected
- ✅ Replay error counter incremented
- ✅ No application data duplication
- ✅ Sequence number window enforced (32)

---

### Test 4.3: Sequence Number Overflow Handling

**Objective:** Verify plugin handles sequence number overflow

**Test Setup:**
```bash
# Create tunnel with SA close to overflow
# (requires test hook to set seq_num near 2^32)

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels/gocrypto-test/test-hook \
  -d '{"set_seq_num": 4294967290}'  # Near 2^32 - 1
```

**Test Steps:**

**1. Send traffic to trigger overflow:**
```bash
# Send 10 packets
for i in {1..10}; do
  echo "Packet $i" | nc -u 10.1.0.1 5001
  sleep 0.1
done
```

**2. Check SA state:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/sa/0x11111111 | jq '.sequence_number'
# Should show overflow occurred (value < 10)
```

**3. Verify rekey triggered:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/stats | jq '.errors.seq_overflows'
# Expected: 1

sudo grep "sequence overflow" /var/log/syslog
# Expected: "[IPsec] Sequence overflow detected for SPI 0x11111111, initiating rekey"
```

**Validation Criteria:**
- ✅ Overflow detected at 2^32
- ✅ Rekey initiated automatically
- ✅ New SA established
- ✅ Traffic continues without interruption
- ✅ Old SA expires gracefully

---

## Test Suite 5: Performance Testing

### Test 5.1: Throughput Comparison (Kernel vs GoCrypto)

**Objective:** Measure throughput improvement from Phase 1 to Phase 2

**Test Steps:**

**1. Baseline (Phase 1 - Kernel XFRM):**
```bash
# Disable fast-path
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": false}'

# Run iperf3
iperf3 -c 10.1.0.1 --sctp -t 60 -i 5 | tee kernel_mode_throughput.txt

# Extract average throughput
awk '/sender/ {print $7, $8}' kernel_mode_throughput.txt
```

**2. GoCrypto Plugin:**
```bash
# Enable fast-path + GoCrypto
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": true}'

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -d '{"plugin_name": "gocrypto"}'

# Run iperf3
iperf3 -c 10.1.0.1 --sctp -t 60 -i 5 | tee gocrypto_throughput.txt

awk '/sender/ {print $7, $8}' gocrypto_throughput.txt
```

**3. Calculate improvement:**
```bash
#!/bin/bash
KERNEL_GBPS=$(grep "sender" kernel_mode_throughput.txt | awk '{print $7}')
GOCRYPTO_GBPS=$(grep "sender" gocrypto_throughput.txt | awk '{print $7}')

echo "Kernel Mode: $KERNEL_GBPS Gbps"
echo "GoCrypto Mode: $GOCRYPTO_GBPS Gbps"

IMPROVEMENT=$(echo "scale=2; ($GOCRYPTO_GBPS / $KERNEL_GBPS) * 100 - 100" | bc)
echo "Improvement: $IMPROVEMENT%"
```

**Expected Results:**
| Mode | Throughput | Target |
|------|-----------|--------|
| Kernel (Phase 1) | 10 Gbps | Baseline |
| GoCrypto (Phase 2) | 25 Gbps | 2.5x improvement (150%) |

**Validation Criteria:**
- ✅ GoCrypto >= 20 Gbps (minimum 2x improvement)
- ✅ Target 25 Gbps achieved
- ✅ No packet loss during test
- ✅ Consistent throughput (low variance)

---

### Test 5.2: Latency Comparison

**Objective:** Measure latency reduction from eBPF bypass

**Test Steps:**

**1. Kernel mode latency:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": false}'

ping -c 1000 -i 0.01 10.1.0.1 | tee kernel_latency.txt
# Extract p50, p95, p99
```

**2. GoCrypto mode latency:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled": true}'

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -d '{"plugin_name": "gocrypto"}'

ping -c 1000 -i 0.01 10.1.0.1 | tee gocrypto_latency.txt
```

**3. Analyze latency distribution:**
```bash
#!/bin/bash
# Extract min/avg/max/stddev
for file in kernel_latency.txt gocrypto_latency.txt; do
  echo "=== $file ==="
  grep "min/avg/max" $file
  
  # Calculate percentiles (requires parsing individual ping times)
  grep "time=" $file | awk -F'time=' '{print $2}' | awk '{print $1}' | sort -n > times.tmp
  
  COUNT=$(wc -l < times.tmp)
  P50=$(sed -n "$((COUNT * 50 / 100))p" times.tmp)
  P95=$(sed -n "$((COUNT * 95 / 100))p" times.tmp)
  P99=$(sed -n "$((COUNT * 99 / 100))p" times.tmp)
  
  echo "p50: $P50 ms"
  echo "p95: $P95 ms"
  echo "p99: $P99 ms"
  rm times.tmp
done
```

**Expected Results:**
| Mode | Avg Latency | p95 | p99 | Target |
|------|------------|-----|-----|--------|
| Kernel | 50µs | 60µs | 80µs | Baseline |
| GoCrypto | 30µs | 35µs | 45µs | 40% reduction |

**Validation Criteria:**
- ✅ GoCrypto avg latency <= 35µs
- ✅ 30-40% latency reduction
- ✅ p99 latency < 50µs
- ✅ Low jitter (stddev < 10µs)

---

### Test 5.3: CPU Utilization

**Objective:** Measure CPU efficiency improvement

**Test Steps:**

**1. Monitor CPU during kernel mode:**
```bash
# Start iperf3
iperf3 -c 10.1.0.1 --sctp -t 60 &

# Monitor CPU
sudo pidstat -u -p $(pgrep loxilb) 1 60 | tee kernel_cpu.txt

# Calculate average
awk '/Average/ {print "Avg CPU:", $4 "%"}' kernel_cpu.txt
```

**2. Monitor CPU during GoCrypto mode:**
```bash
# Switch to GoCrypto
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -d '{"plugin_name": "gocrypto"}'

# Start iperf3
iperf3 -c 10.1.0.1 --sctp -t 60 &

# Monitor CPU
sudo pidstat -u -p $(pgrep loxilb) 1 60 | tee gocrypto_cpu.txt

awk '/Average/ {print "Avg CPU:", $4 "%"}' gocrypto_cpu.txt
```

**Expected Results (@ 10 Gbps):**
| Mode | CPU Utilization | Target |
|------|----------------|--------|
| Kernel | 80% | Baseline |
| GoCrypto | 60% | 25% reduction |

**Validation Criteria:**
- ✅ CPU @ 10 Gbps <= 65%
- ✅ 20-25% CPU reduction
- ✅ Linear CPU scaling with throughput
- ✅ No CPU throttling

---

### Test 5.4: Packet Size Sensitivity

**Objective:** Measure performance across different packet sizes

**Test Steps:**
```bash
#!/bin/bash
# cicd/ipsec-offload/phase2/packet_size_test.sh

echo "=== Packet Size Performance Test ==="

for SIZE in 64 128 256 512 1024 1500; do
  echo "Testing packet size: $SIZE bytes"
  
  # Run iperf3 with specific MSS
  iperf3 -c 10.1.0.1 --sctp -t 10 -M $SIZE | grep "sender" | \
    awk -v size=$SIZE '{print size, $7, $8}'
done | tee packet_size_results.txt
```

**Expected Results:**
```
64 bytes:   5 Gbps
128 bytes:  10 Gbps
256 bytes:  18 Gbps
512 bytes:  23 Gbps
1024 bytes: 25 Gbps
1500 bytes: 25 Gbps (MTU limit)
```

**Validation Criteria:**
- ✅ Performance improves with packet size
- ✅ MTU-sized packets reach 25 Gbps
- ✅ Small packets (64B) >= 5 Gbps
- ✅ No packet loss at any size

---

## Test Suite 6: eBPF Statistics Validation

### Test 6.1: Per-SA Packet Counters

**Objective:** Verify eBPF statistics map tracks packets accurately

**Test Steps:**

**1. Reset statistics:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/stats/reset
```

**2. Send known traffic:**
```bash
# Send exactly 1000 packets
for i in {1..1000}; do
  echo "Packet $i" | nc -u 10.1.0.1 5001
  sleep 0.001
done
```

**3. Query statistics:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/sa/0x11111111 | jq '{packets_out: .packets_out, bytes_out: .bytes_out}'
```

**Expected:**
```json
{
  "packets_out": 1000,
  "bytes_out": 50000
}
```

**4. Verify eBPF map directly:**
```bash
STATS_MAP_ID=$(sudo bpftool map list | grep ipsec_stats_map | awk '{print $1}' | tr -d ':')

# Lookup stats (SPI 0x11111111 = key: 11 11 11 11)
sudo bpftool map lookup id $STATS_MAP_ID key hex 11 11 11 11 | hexdump -C
```

**Validation Criteria:**
- ✅ Packet count matches sent packets (±1%)
- ✅ Byte count accurate
- ✅ eBPF map matches API response
- ✅ Statistics survive loxilb restart (persisted)

---

### Test 6.2: Error Counter Validation

**Objective:** Verify error counters track decrypt/encrypt failures

**Test Steps:**

**1. Inject decryption error:**
```bash
# Corrupt ESP packet (wrong key)
# Capture packet
sudo tcpdump -i eth0 -n esp -w corrupt_test.pcap -c 1

# Modify ICV bytes (authentication failure)
# (requires pcap editing tool)

# Replay modified packet
sudo tcpreplay -i eth0 corrupt_test_modified.pcap
```

**2. Check error counters:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/stats | jq '.errors'
```

**Expected:**
```json
{
  "decrypt_errors": 1,
  "encrypt_errors": 0,
  "replay_errors": 0,
  "seq_overflows": 0
}
```

**Validation Criteria:**
- ✅ Decrypt error counted
- ✅ Error logged with details (SPI, timestamp)
- ✅ Traffic continues (one bad packet doesn't break SA)

---

## Test Suite 7: Plugin Failover and Recovery

### Test 7.1: Plugin Crash Recovery

**Objective:** Verify system recovers from plugin crash

**Test Steps:**

**1. Simulate plugin crash:**
```bash
# Kill GoCrypto plugin process (if separate)
# Or inject panic via test hook
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugins/gocrypto/inject-panic
```

**2. Verify automatic fallback:**
```bash
# Check active plugin (should fallback to kernel)
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/plugins | jq '.active_plugin'
# Expected: "kernel"
```

**3. Verify traffic continues:**
```bash
# Ongoing iperf3 should continue (may see brief interruption)
# Check connection still alive
iperf3 -c 10.1.0.1 --sctp -t 5
# Should succeed
```

**4. Check logs:**
```bash
sudo grep "plugin crash\|fallback" /var/log/syslog | tail -10
# Expected: "[IPsec] Plugin gocrypto crashed, falling back to kernel"
```

**Validation Criteria:**
- ✅ Plugin crash detected
- ✅ Automatic fallback to kernel
- ✅ Traffic interruption < 100ms
- ✅ No packet loss after fallback
- ✅ System remains stable

---

### Test 7.2: Plugin Re-enable After Recovery

**Objective:** Verify failed plugin can be re-enabled

**Test Steps:**

**1. After plugin crash (from 7.1):**
```bash
# Wait for plugin to recover (if auto-restart)
sleep 10

# Or manually restart plugin
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugins/gocrypto/restart
```

**2. Re-enable plugin:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/plugin \
  -d '{"plugin_name": "gocrypto"}'
```

**Expected Response:**
```json
{
  "result": "Success",
  "message": "Plugin switched to gocrypto",
  "active_plugin": "gocrypto"
}
```

**3. Verify traffic works:**
```bash
iperf3 -c 10.1.0.1 --sctp -t 10
# Should achieve GoCrypto performance again (25 Gbps)
```

**Validation Criteria:**
- ✅ Plugin restart succeeds
- ✅ Plugin selection succeeds
- ✅ Performance restored
- ✅ No lingering effects from crash

---

## Success Criteria Summary

### Phase 2 Complete When:

**Functional Requirements:**
- ✅ eBPF maps created and operational
- ✅ ESP packets detected and classified
- ✅ SA lookups succeed in eBPF
- ✅ Plugin architecture functional
- ✅ Kernel plugin (fallback) works
- ✅ GoCrypto plugin encrypts/decrypts correctly
- ✅ Anti-replay protection enforced
- ✅ Sequence overflow handled

**Performance Requirements:**
- ✅ **Throughput: 25 Gbps** (2.5x improvement from Phase 1)
- ✅ **Latency: 30µs average** (40% reduction)
- ✅ **CPU @ 10 Gbps: 60%** (25% reduction)
- ✅ Plugin switching: <1 second
- ✅ Zero packet loss during normal operation

**Reliability Requirements:**
- ✅ Plugin crash recovery: <100ms failover
- ✅ No memory leaks (24-hour soak test)
- ✅ Statistics accurate (±1%)
- ✅ 100% success rate for valid traffic

---

## Test Execution Checklist

```
Phase 2 Testing - eBPF Bypass + Plugin Architecture
====================================================

Environment Setup
[ ] Phase 1 tests passed
[ ] eBPF kernel version >= 5.10
[ ] bpftool installed
[ ] eBPF programs loaded

Test Suite 1: eBPF Infrastructure
[ ] 1.1 - eBPF map creation
[ ] 1.2 - XDP program attachment
[ ] 1.3 - Global configuration

Test Suite 2: ESP Detection
[ ] 2.1 - ESP packet detection
[ ] 2.2 - SA lookup in map
[ ] 2.3 - Traffic classification

Test Suite 3: Plugin Architecture
[ ] 3.1 - Plugin registration
[ ] 3.2 - Plugin selection
[ ] 3.3 - Health checks

Test Suite 4: GoCrypto Plugin
[ ] 4.1 - AES-GCM encryption/decryption
[ ] 4.2 - Anti-replay protection
[ ] 4.3 - Sequence overflow handling

Test Suite 5: Performance
[ ] 5.1 - Throughput comparison
[ ] 5.2 - Latency comparison
[ ] 5.3 - CPU utilization
[ ] 5.4 - Packet size sensitivity

Test Suite 6: eBPF Statistics
[ ] 6.1 - Per-SA packet counters
[ ] 6.2 - Error counter validation

Test Suite 7: Failover
[ ] 7.1 - Plugin crash recovery
[ ] 7.2 - Plugin re-enable

Performance Validation
[ ] Throughput: _____ Gbps (target: 25)
[ ] Latency: _____ µs (target: 30)
[ ] CPU @ 10 Gbps: _____ % (target: 60)
[ ] Improvement: _____ % (target: 150%)

Sign-off
[ ] All tests passed
[ ] Performance targets met
[ ] Documentation updated
[ ] Ready for Phase 3

Tester: _______________ Date: ___________
```

---

**Next:** [Phase 3 Testing Guide →](IPSEC_OFFLOAD_TESTING_PHASE3.md)
