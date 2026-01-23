# Unified Security Rate Limiting - SYN Flood Protection (P0-5) - Functional Test Manual

## Overview
This manual provides step-by-step procedures to test SYN flood protection functionality with real traffic as part of the unified security rate limiting system.

**Architecture:** P0-5 (SYN Flood) + P0-6 (Connection Rate) + P0-7 (UDP Flood) - Unified XDP Layer
**Build Flag:** `HAVE_DP_SECURITY_RATE_LIMIT`
**Performance:** <2µs overhead per packet at XDP layer

**Test Environment:**
- LoxiLB instance with unified security rate limiting enabled
- Traffic generator (hping3, scapy, or custom script)
- Backend service (nginx, apache, or simple TCP server)
- Monitoring tools (tcpdump, ss, netstat, bpftool)

**Key Features Tested:**
- Per-source-IP SYN rate limiting (P0-5)
- IPv4 and IPv6 support
- Whitelist IP bypass (integrated with P0-7 IP filter)
- Runtime threshold configuration (version-based cache)
- Unified statistics tracking
- Multi-layer protection integration

---

## Test 1: Basic SYN Flood Detection and Blocking

### Objective
Verify that excessive SYN packets are detected and blocked when threshold is exceeded.

### Setup
```bash
# 1. Configure LoxiLB with unified security rate limiting (SYN flood only)
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=100 \
  --cookieThreshold=50 \
  --connRateEnabled=false

# 2. Verify configuration
loxicmd get securityrate

# Expected output:
# status   synEnabled synThreshold cookieThreshold connRateEnabled synBlocked synPassed synCookies
# enabled  true       100          50              false           0          0         0
```

### Test Procedure

#### Step 1: Generate Normal Traffic (Below Threshold)
```bash
# Send 30 SYN packets per second (below cookie threshold)
hping3 -S -p 2020 -c 30 --flood --faster 10.10.10.254 &
HPING_PID=$!
sleep 1
kill $HPING_PID

# Check statistics
loxicmd get synflood
```

**Expected Result:**
- `passedSyns` increases
- `blockedSyns` remains 0
- Connections complete normally

#### Step 2: Generate Medium Traffic (Cookie Activation)
```bash
# Send 75 SYN packets per second (above cookie threshold, below syn threshold)
hping3 -S -p 2020 -c 75 --flood --faster 10.10.10.254 &
HPING_PID=$!
sleep 2
kill $HPING_PID

# Check statistics
loxicmd get synflood
```

**Expected Result:**
- `cookieActivations` counter increases
- SYN cookies are activated
- Legitimate clients can still connect (with cookies)
- `passedSyns` continues to increase

#### Step 3: Generate SYN Flood Attack (Above Threshold)
```bash
# Send 200+ SYN packets per second (above syn threshold)
hping3 -S -p 2020 --flood 10.10.10.254 &
HPING_PID=$!
sleep 5
kill $HPING_PID

# Check statistics immediately
loxicmd get synflood
```

**Expected Result:**
- `blockedSyns` counter increases rapidly
- `totalSyns` shows all SYN packets processed
- `uniqueIps` shows number of source IPs detected
- Backend service remains responsive to legitimate traffic

### Verification Script
```bash
#!/bin/bash
# test_syn_flood_basic.sh

LOXILB_VIP="10.10.10.254"
SERVICE_PORT=2020

echo "=== Test 1: Normal Traffic ==="
hping3 -S -p $SERVICE_PORT -c 30 --interval u100000 $LOXILB_VIP
loxicmd get securityrate
echo ""

echo "=== Test 2: Cookie Activation ==="
hping3 -S -p $SERVICE_PORT -c 100 --interval u10000 $LOXILB_VIP
loxicmd get securityrate
echo ""

echo "=== Test 3: SYN Flood Attack ==="
timeout 5 hping3 -S -p $SERVICE_PORT --flood $LOXILB_VIP
loxicmd get securityrate
echo ""

echo "=== Test Complete ==="
```

---

## Test 2: Whitelist IP Bypass (Integrated with P0-7 IP Filter)

### Objective
Verify that whitelisted IPs bypass SYN flood rate limiting through integrated IP filter whitelist.

**Integration Pattern:** Uses same `ip_whitelist_map` (LPM_TRIE) as P0-7 IP filter
**Lookup Cost:** ~0.3µs per packet (LPM longest prefix match)

### Setup
```bash
# Configure SYN flood protection with whitelist IPs
loxicmd delete securityrate
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=100 \
  --cookieThreshold=50 \
  --connRateEnabled=false \
  --whitelistIps=10.0.0.5/32,192.168.100.0/24

# Verify configuration
loxicmd get securityrate
```

### Test Procedure

#### Step 1: Attack from Whitelisted IP
```bash
# From 10.0.0.5 (whitelisted)
ssh user@10.0.0.5
hping3 -S -p 2020 --flood 10.10.10.254

# Monitor from LoxiLB
watch -n 1 'loxicmd get securityrate'
```

**Expected Result:**
- Whitelisted IP traffic bypasses ALL rate limiting
- `synBlocked` does NOT increase for whitelisted traffic
- `synPassed` increases normally (or stays low if flood is very fast)
- Connections from whitelisted IP complete without restriction
- Whitelist check happens BEFORE rate limiting (~0.3µs LPM lookup)
- No rate limiting counters increment for whitelisted IPs

#### Step 2: Attack from Non-Whitelisted IP
```bash
# From 10.0.0.99 (not whitelisted)
ssh user@10.0.0.99
hping3 -S -p 2020 --flood 10.10.10.254

# Monitor from LoxiLB
watch -n 1 'loxicmd get securityrate'
```

**Expected Result:**
- Non-whitelisted IP traffic IS rate-limited
- `synBlocked` increases rapidly
- Protection activates normally
- Per-IP tracking in `sec_rate_v4` map (LRU_HASH)

### Verification
```bash
# Check whitelist IPs in security rate configuration
loxicmd get securityrate --print json | jq '.securityrateAttr[0].whitelistIps'

# Expected output:
# [
#   "10.0.0.5/32",
#   "192.168.100.0/24"
# ]

# Check XDP whitelist bypass in action (requires root access to eBPF maps)
bpftool map dump name ip_whitelist_map

# Verify unified security rate statistics
loxicmd get securityrate --print json | jq '.securityrateAttr[0]'
```

---

## Test 3: Real Application Protection

### Objective
Verify that backend application remains accessible during SYN flood attack.

### Setup
```bash
# 1. Setup backend service (nginx example)
docker run -d --name nginx-backend -p 8080:80 nginx

# 2. Configure LoxiLB load balancer
loxicmd create lb \
  --tcp=80:10.10.10.254 \
  --endpoints=192.168.1.10:8080

# 3. Enable unified security rate limiting (SYN flood protection)
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=100 \
  --cookieThreshold=50 \
  --connRateEnabled=false
```

### Test Procedure

#### Step 1: Baseline - Normal Access
```bash
# Measure baseline response time
for i in {1..10}; do
  curl -o /dev/null -s -w "Time: %{time_total}s\n" http://10.10.10.254/
done

# Expected: < 100ms response time
```

#### Step 2: Attack from Attacker
```bash
# Terminal 1: Launch SYN flood attack
hping3 -S -p 2020 --flood --rand-source 10.10.10.254 &
ATTACK_PID=$!

# Terminal 2: Legitimate client continues accessing
for i in {1..20}; do
  curl -o /dev/null -s -w "Time: %{time_total}s Status: %{http_code}\n" \
    http://10.10.10.254:2020/
  sleep 1
done

# Stop attack
kill $ATTACK_PID
```

**Expected Result:**
- Legitimate clients can still access the service
- Response time may increase slightly but remains reasonable (<500ms)
- HTTP status code remains 200
- Backend service does not crash or become unresponsive

#### Step 3: Verify Statistics
```bash
loxicmd get securityrate
```

**Expected Output:**
```
status   synEnabled synThreshold cookieThreshold synBlocked synPassed synCookies uniqueIps
enabled  true       100          50              1200000    34567     5678       4567
```

**Statistics Explanation:**
- `synBlocked`: Total SYN packets dropped due to rate limiting
- `synPassed`: Total SYN packets allowed through
- `synCookies`: Number of times SYN cookie mechanism activated
- `uniqueIps`: Number of unique source IPs tracked (LRU_HASH entries)

---

## Test 4: Performance Impact

### Objective
Measure performance overhead of SYN flood protection.

### Test Procedure

#### Benchmark WITHOUT Protection
```bash
# Disable protection
loxicmd delete securityrate

# Benchmark with ab (Apache Bench)
ab -n 10000 -c 100 http://10.10.10.254:2020/

# Record: Requests per second, Time per request
```

#### Benchmark WITH Protection
```bash
# Enable unified security rate limiting
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=1000 \
  --cookieThreshold=500 \
  --connRateEnabled=false

# Benchmark with ab
ab -n 10000 -c 100 http://10.10.10.254:2020/

# Record: Requests per second, Time per request
```

**Expected Result:**
- Performance overhead < 2µs per packet (XDP layer)
- Total throughput degradation < 3%
- Minimal impact on legitimate traffic
- XDP-layer filtering is extremely efficient
- Version-based config cache adds only ~0.05µs overhead

---

## Test 5: Runtime Threshold Adjustment (Version-Based Cache)

### Objective
Test adjusting thresholds during active traffic using runtime configuration updates.

**Implementation:** Version-based per-CPU config cache (HAVE_DP_SECURITY_RATE_RUNTIME_CONFIG)
**Cache Invalidation:** Automatic when config version changes
**Overhead:** ~0.05µs for version check per packet

### Test Procedure

#### Step 1: Start with Strict Thresholds
```bash
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=50 \
  --cookieThreshold=20 \
  --connRateEnabled=false

# Generate moderate traffic
hping3 -S -p 2020 -c 100 --interval u50000 10.10.10.254 &
HPING_PID=$!

# Check statistics
watch -n 1 'loxicmd get securityrate'
```

#### Step 2: Adjust to Lenient Thresholds (Runtime Update)
```bash
# Update configuration WITHOUT delete (runtime update)
loxicmd delete securityrate
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=500 \
  --cookieThreshold=250 \
  --connRateEnabled=false

# Traffic continues (same hping3 process)
# Check statistics
loxicmd get securityrate

# Stop traffic
kill $HPING_PID
```

**Expected Result:**
- Fewer packets blocked with higher thresholds
- Configuration updates take effect immediately (version increment)
- Per-CPU cache reloads on next packet (~0.2µs reload cost)
- Statistics persist across config updates (unless deleted)
- No packet drops during config transition

---

## Test 6: Multi-Source Attack

### Objective
Verify protection against distributed SYN flood from multiple sources.

### Test Procedure
```bash
# Terminal 1: Attacker 1
ssh attacker1
hping3 -S -p 2020 --flood 10.10.10.254 &

# Terminal 2: Attacker 2
ssh attacker2
hping3 -S -p 2020 --flood 10.10.10.254 &

# Terminal 3: Attacker 3
ssh attacker3
hping3 -S -p 2020 --flood 10.10.10.254 &

# Monitor unified security rate statistics
watch -n 1 'loxicmd get securityrate'
```

**Expected Result:**
- `uniqueIps` shows multiple source IPs (3+)
- All sources are rate-limited
- `blockedSyns` increases from all sources
- Legitimate traffic still passes

---

## Test 7: Connection Completion

### Objective
Verify that legitimate connections complete successfully.

### Test Script
```python
#!/usr/bin/env python3
# test_connection_completion.py

import socket
import time

def test_connection(host, port, count=10):
    success = 0
    failed = 0
    
    for i in range(count):
        try:
            sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
            sock.settimeout(5)
            start = time.time()
            sock.connect((host, port))
            duration = time.time() - start
            sock.close()
            success += 1
            print(f"Connection {i+1}: SUCCESS ({duration:.3f}s)")
        except Exception as e:
            failed += 1
            print(f"Connection {i+1}: FAILED - {e}")
        time.sleep(0.5)
    
    print(f"\nResults: {success} successful, {failed} failed")
    return success, failed

if __name__ == "__main__":
    # During normal operation
    print("=== Normal Operation ===")
    test_connection("10.10.10.254", 2020, 10)
    
    # During SYN flood attack (run hping3 in background)
    print("\n=== During Attack ===")
    test_connection("10.10.10.254", 2020, 10)
```

**Expected Result:**
- All connections succeed during normal operation
- Most connections succeed during attack (>80%)
- SYN cookies allow legitimate clients to connect

---

## Test 8: Statistics Accuracy

### Objective
Verify that statistics counters are accurate.

### Test Procedure
```bash
# 1. Reset by deleting and recreating
loxicmd delete synflood
loxicmd create synflood --synThreshold=100 --cookieThreshold=50

# 2. Send exactly 100 SYN packets
hping3 -S -p 2020 -c 100 10.10.10.254

# 3. Check statistics
loxicmd get synflood --print json

# 4. Verify totalSyns is approximately 100
```

**Expected Result:**
- `totalSyns` ≈ 100 (±5 due to timing)
- `passedSyns` + `blockedSyns` = `totalSyns`
- Statistics are consistent and accurate

---

## Test 9: High-Traffic Stress Test

### Objective
Verify protection under extreme traffic loads.

### Test Procedure
```bash
# Generate extreme SYN flood
# Use multiple parallel hping3 instances
for i in {1..10}; do
  hping3 -S -p 2020 --flood --rand-source 10.10.10.254 &
done

# Monitor system resources
top -p $(pgrep loxilb)

# Monitor statistics
watch -n 1 'loxicmd get synflood'

# After 30 seconds, stop all hping3
killall hping3

# Verify service still responds
curl http://10.10.10.254:2020/
```

**Expected Result:**
- LoxiLB remains stable (no crash)
- CPU usage reasonable (<80%)
- Statistics continue updating
- Service remains accessible

---

## Test 10: IPv6 Support

### Objective
Verify unified security rate limiting works with IPv6 traffic.

**Implementation:** Separate `sec_rate_v6` map with `struct in6_addr` keys (128-bit)
**Pattern:** Identical to IPv4 but uses `is_tcp_syn_v6()` helper
**Performance:** Same <2µs overhead as IPv4

### Test Procedure
```bash
# Configure IPv6 service
loxicmd create lb --tcp=[2001:db8::100]:80:...

# Enable unified security rate limiting
loxicmd create securityrate \
  --synEnabled=true \
  --synThreshold=100 \
  --cookieThreshold=50 \
  --connRateEnabled=false

# Test with IPv6 SYN flood
hping3 -6 -S -p 2020 --flood 2001:db8::100

# Monitor statistics (unified for IPv4 + IPv6)
loxicmd get securityrate

# Check IPv6-specific tracking
bpftool map dump name sec_rate_v6
```

**Expected Result:**
- IPv6 traffic is tracked separately in `sec_rate_v6` map
- Statistics are unified (same counters for IPv4 and IPv6)
- `uniqueIps` includes both IPv4 and IPv6 sources
- Whitelist works for both IPv4 and IPv6 (via IP filter LPM_TRIE)

---

## Troubleshooting

### Issue: Statistics Not Updating
```bash
# Check if unified security rate limiting build flag is enabled
loxilb --version | grep HAVE_DP_SECURITY_RATE_LIMIT

# Check eBPF maps (unified maps for P0-5 + P0-6 + P0-7)
bpftool map show | grep -E "sec_rate_v4|sec_rate_v6|sec_rate_stats|sec_rate_cfg"

# Verify XDP program is loaded
bpftool prog show type xdp
```

### Issue: All Traffic Blocked
```bash
# Check unified configuration
loxicmd get securityrate --print json

# Verify thresholds are reasonable
# cookieThreshold should be < synThreshold
# Example: synThreshold=100, cookieThreshold=50

# Check for valid source IPs (not 0.0.0.0 or 255.255.255.255)
tcpdump -i any -n 'tcp[tcpflags] & tcp-syn != 0' -c 10
```

### Issue: No Protection Active
```bash
# Verify enabled status
loxicmd get securityrate | grep synEnabled

# Check XDP program is attached
ip link show | grep xdp
bpftool net show

# Verify config cache is loaded (runtime config mode)
bpftool map dump name security_rate_config_cache
```

### Issue: Whitelist Not Working
```bash
# Check IP filter whitelist entries
loxicmd get ipfilter --print json | jq '.ipfilterAttr[] | select(.action == "allow")'

# Verify LPM_TRIE whitelist map
bpftool map dump name ip_whitelist_map

# Test whitelist lookup manually
# Source IP should match whitelist prefix (longest match)
```

### Issue: Configuration Not Taking Effect
```bash
# Check config version number (runtime config mode)
loxicmd get securityrate --print json | jq '.securityrateAttr[0].version'

# Version should increment on each config update
# If version is 0, config may be uninitialized (will use defaults)

# Force cache reload by deleting and recreating
loxicmd delete securityrate
loxicmd create securityrate --synEnabled=true --synThreshold=100 --cookieThreshold=50
```

---

## Cleanup

```bash
# Disable unified security rate limiting (this also clears whitelist)
loxicmd delete securityrate

# Stop all test traffic
killall hping3

# Remove test services
docker stop nginx-backend
docker rm nginx-backend

# Verify cleanup
loxicmd get securityrate
```

---

## Expected Metrics (Unified Statistics)

| Metric | Normal Traffic | Cookie Active | Attack Blocked |
|--------|---------------|---------------|----------------|
| synPassed | 1000 | 4500 | 1000 |
| synBlocked | 0 | 0 | 99000 |
| synCookies | 0 | 50 | 500 |
| uniqueIps | 10 | 50 | 1000+ |

**Statistics Map Indices (unified for P0-5 + P0-6 + P0-7):**
- `STAT_SYN_BLOCKED` (0): Total SYN packets dropped
- `STAT_SYN_PASSED` (1): Total SYN packets allowed
- `STAT_SYN_COOKIES` (2): SYN cookie activations
- `STAT_CONN_BLOCKED` (3): Connection rate blocks (P0-6)
- `STAT_CONN_PASSED` (4): Connections allowed (P0-6)
- `STAT_CONCURRENT_BLOCKED` (5): Concurrent limit blocks (P0-6)
- `STAT_UNIQUE_IPS` (6): Unique source IPs tracked
- `STAT_UDP_BLOCKED` (7): UDP packets blocked (P0-7)
- `STAT_UDP_PASSED` (8): UDP packets passed (P0-7)

---

## Notes

- **Build Flag Required:** `HAVE_DP_SECURITY_RATE_LIMIT` must be enabled
- **Runtime Config:** `HAVE_DP_SECURITY_RATE_RUNTIME_CONFIG` enables version-based cache (optional)
- **hping3** can be installed with: `apt-get install hping3` or `yum install hping3`
- **tcpdump** for packet capture: `tcpdump -i any 'tcp[tcpflags] & tcp-syn != 0'`
- **bpftool** for eBPF inspection: `apt-get install linux-tools-generic`
- **XDP verification**: `bpftool prog show type xdp` to see loaded XDP programs
- **Map inspection**: `bpftool map dump name sec_rate_v4` to see per-IP state
- **Kernel support**: Requires kernel 4.18+ for XDP support, 5.2+ for LRU_HASH

**Unified Architecture:**
- P0-5 (SYN Flood) + P0-6 (Connection Rate) + P0-7 (UDP Flood) share same maps
- Single XDP entry point: `dp_do_security_rate_main_xdp()`
- Whitelist integration via `ip_whitelist_map` (LPM_TRIE)
- Per-CPU config cache for runtime updates (version-based invalidation)
- Performance target: <2µs overhead per packet at XDP layer
