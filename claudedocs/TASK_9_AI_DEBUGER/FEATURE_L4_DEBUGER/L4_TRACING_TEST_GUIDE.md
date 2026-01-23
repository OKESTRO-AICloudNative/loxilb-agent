# L4 Tracing Testing Guide

## Complete Guide to Test TCP/SCTP/UDP Connection Tracing

**Date:** 2025-12-26  
**Protocols:** TCP, SCTP, UDP  
**Build Tag Required:** `HAVE_L4_TRACE`

---

## Table of Contents
1. [Environment Setup](#environment-setup)
2. [TCP Testing](#tcp-testing)
3. [SCTP Testing](#sctp-testing)
4. [UDP Testing](#udp-testing)
5. [Jaeger Verification](#jaeger-verification)
6. [Troubleshooting](#troubleshooting)

---

## Environment Setup

### 1. Build with L4 Trace Support

```bash
cd loxilb-enterprise

# Build with L4 tracing enabled
make clean
make EXTRA_CFLAGS="-DHAVE_L4_TRACE"

# Verify build succeeded
ls -lh loxilb
```

### 2. Setup Jaeger (OTLP Backend)

**Option A: Docker Compose**
```yaml
# docker-compose.yml
version: '3.8'
services:
  jaeger:
    image: jaegertracing/all-in-one:latest
    ports:
      - "16686:16686"  # Jaeger UI
      - "4318:4318"    # OTLP HTTP receiver
    environment:
      - COLLECTOR_OTLP_ENABLED=true
```

```bash
docker-compose up -d jaeger
```

**Option B: Standalone Jaeger**
```bash
docker run -d --name jaeger \
  -p 16686:16686 \
  -p 4318:4318 \
  jaegertracing/all-in-one:latest
```

### 3. Configure LoxiLB Environment Variables

```bash
export LOXILB_L4_TRACE_ENABLED=1
export LOXILB_OTLP_ENDPOINT=http://localhost:4318/v1/traces
export LOXILB_OTLP_SERVICE_NAME=loxilb-test
```

### 4. Start LoxiLB

```bash
sudo ./loxilb --bgp=65100 --egr-hooks
```

### 5. Enable L4 Tracing via CLI

```bash
# Enable with 100% sampling (for testing)
loxicmd create l4trace --sampling 100

# Verify enabled
loxicmd get l4trace
```

**Expected Output:**
```
=== L4 Connection Tracing Status ===
Enabled:         true
Sampling Rate:   100%
Config Version:  1

=== Statistics ===
Total Events:    0
Sampled Events:  0
TCP Events:      0
SCTP Events:     0
UDP Events:      0
```

---

## TCP Testing

### Success Case 1: Simple HTTP Connection

**Setup:**
```bash
# Backend server
python3 -m http.server 8080 &

# LoxiLB load balancer rule
loxicmd create lb 10.0.0.100:80 --tcp=8080:127.0.0.1:8080
```

**Test:**
```bash
# Generate TCP connection
curl http://10.0.0.100/

# Or with multiple requests
for i in {1..10}; do
  curl -s http://10.0.0.100/ > /dev/null
  echo "Request $i completed"
done
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000123456789abc event=CONN_NEW proto=TCP state=CLOSED→SYN_SENT
[L4_SPAN_NEW] Created new connection span: span_id=0000123456789abc proto=TCP src=192.168.1.100:54321 dst=10.0.0.100:80
[L4_TRACE_PARSE] span=0000123456789abc event=STATE_CHANGE proto=TCP state=SYN_SENT→ESTABLISHED
[L4_SPAN_EST] Connection established: span_id=0000123456789abc duration_ms=5
[L4_SPAN_BACKEND] Backend selected: span_id=0000123456789abc backend=127.0.0.1:8080 id=1
[L4_TRACE_PARSE] span=0000123456789abc event=CONN_CLOSE proto=TCP state=ESTABLISHED→FIN_WAIT_1
[L4_SPAN_CLOSE] Connection closed: span_id=0000123456789abc reason=close duration_ms=234 bytes_sent=512 bytes_recv=1024
```

**Jaeger Verification:**
- Open: http://localhost:16686
- Service: `loxilb-test`
- Operation: `l4.connection`
- Tags: `l4.protocol=TCP`
- Should see spans with:
  - Duration: ~234ms
  - `l4.initial_state`: "SYN_SENT"
  - `l4.final_state`: "CLOSE_WAIT"
  - `l4.bytes_sent`: 512
  - `l4.bytes_recv`: 1024
  - `l4.established`: true

### Success Case 2: Long-Running TCP Connection

**Test:**
```bash
# Keep connection open for 5 minutes
nc 10.0.0.100 80 << EOF
GET / HTTP/1.1
Host: test
Connection: keep-alive

EOF
sleep 300
```

**Expected Behavior:**
- Initial `CONN_NEW` event immediately
- Periodic export every 5 minutes (with current stats)
- Final `CONN_CLOSE` event after 5 minutes

**Jaeger Verification:**
- Duration: ~300s (5 minutes)
- Multiple state transition events in span timeline
- Increasing byte counts over time

### Failure Case 1: Connection Timeout

**Setup:**
```bash
# Configure firewall to drop packets (simulate timeout)
loxicmd create lb 10.0.0.100:80 --tcp=8080:192.168.99.99:8080
```

**Test:**
```bash
# This will timeout (no backend available)
timeout 5 curl http://10.0.0.100/
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000abcdef123456 event=CONN_NEW proto=TCP state=CLOSED→SYN_SENT
[L4_TRACE_PARSE] span=0000abcdef123456 event=CONN_TIMEOUT proto=TCP state=SYN_SENT→CLOSED
[L4_SPAN_CLOSE] Connection closed: span_id=0000abcdef123456 reason=timeout duration_ms=5000
```

**Jaeger Verification:**
- Tags: `error=true`
- `l4.close_reason`: "timeout"
- `l4.error_code`: "SYN_TIMEOUT" or "CT_TIMEOUT"
- `l4.established`: false

### Failure Case 2: Connection Reset (RST)

**Setup:**
```bash
# Backend that immediately closes connections
# Use netcat with immediate close
nc -l 8080 -c "exit 1" &

loxicmd create lb 10.0.0.100:80 --tcp=8080:127.0.0.1:8080
```

**Test:**
```bash
curl http://10.0.0.100/
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000fedcba987654 event=CONN_NEW proto=TCP state=CLOSED→SYN_SENT
[L4_TRACE_PARSE] span=0000fedcba987654 event=STATE_CHANGE proto=TCP state=SYN_SENT→ESTABLISHED
[L4_TRACE_PARSE] span=0000fedcba987654 event=CONN_RESET proto=TCP state=ESTABLISHED→CLOSE_WAIT
[L4_SPAN_CLOSE] Connection closed: span_id=0000fedcba987654 reason=reset duration_ms=10
```

**Jaeger Verification:**
- Tags: `error=true`
- `l4.close_reason`: "reset"
- `l4.error_code`: "RST_SERVER" or "RST_CLIENT"
- Event timeline shows RST event

### Failure Case 3: No Backend Available

**Setup:**
```bash
# Create LB without any backends
loxicmd create lb 10.0.0.100:80 --tcp=8080
```

**Test:**
```bash
curl http://10.0.0.100/
```

**Expected Log Output:**
```
[L4_TRACE_EMIT] Pre-CT failure: NO_BACKEND span=0000111122223333
```

**Jaeger Verification:**
- Tags: `error=true`, `l4.flags=PRECT_FAILURE`
- `l4.error_code`: "NO_BACKEND"
- Very short duration (< 1ms)

---

## SCTP Testing

### Success Case: SCTP Association

**Setup:**
```bash
# SCTP server (requires sctp tools)
apt-get install lksctp-tools

# Start SCTP echo server
sctp_test -H 0.0.0.0 -P 9000 -l &

# LoxiLB rule
loxicmd create lb 10.0.0.100:9000 --sctp=9000:127.0.0.1:9000
```

**Test:**
```bash
# SCTP client
echo "test" | sctp_test -H 10.0.0.100 -P 9000 -s
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000aaa111bbb222 event=CONN_NEW proto=SCTP state=CLOSED→ESTABLISHED
[L4_SPAN_NEW] Created new connection span: span_id=0000aaa111bbb222 proto=SCTP src=192.168.1.100:45678 dst=10.0.0.100:9000
[L4_SPAN_EST] Connection established: span_id=0000aaa111bbb222 duration_ms=8
[L4_TRACE_PARSE] span=0000aaa111bbb222 event=CONN_CLOSE proto=SCTP state=ESTABLISHED→SHUTDOWN
[L4_SPAN_CLOSE] Connection closed: span_id=0000aaa111bbb222 reason=close duration_ms=156
```

**Jaeger Verification:**
- Service: `loxilb-test`
- Operation: `l4.connection`
- Tags: `l4.protocol=SCTP`
- `l4.initial_state`: "CLOSED"
- `l4.final_state`: "SHUTDOWN"

### Failure Case: SCTP ABORT

**Test:**
```bash
# Force ABORT by killing server during transfer
sctp_test -H 0.0.0.100 -P 9000 -s &
PID=$!

# Kill server mid-transfer
sleep 1 && kill -9 $PID
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000ccc333ddd444 event=CONN_RESET proto=SCTP state=ESTABLISHED→CLOSED
```

**Jaeger Verification:**
- Tags: `error=true`
- `l4.error_code`: "SCTP_ABORT"
- `l4.close_reason`: "reset"

**Note:** SCTP states > 255 (like SHUTC=0x200) will be truncated to lower 8 bits and may show as hex values.

---

## UDP Testing

### Success Case 1: Simple UDP Flow

**Setup:**
```bash
# UDP echo server
nc -ul 8053 &

# LoxiLB rule
loxicmd create lb 10.0.0.100:53 --udp=8053:127.0.0.1:8053
```

**Test:**
```bash
# Send UDP packets
echo "test query" | nc -u 10.0.0.100 53

# Generate bidirectional traffic
for i in {1..10}; do
  echo "query $i" | nc -u 10.0.0.100 53
done
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000555666777888 event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→UNIDIRECTIONAL_EST
[L4_SPAN_NEW] Created new connection span: span_id=0000555666777888 proto=UDP src=192.168.1.100:54321 dst=10.0.0.100:53
[L4_TRACE_PARSE] span=0000555666777888 event=STATE_CHANGE proto=UDP state=UNIDIRECTIONAL_EST→ESTABLISHED
[L4_SPAN_EST] Connection established: span_id=0000555666777888 duration_ms=15
[L4_SPAN_CLOSE] Connection closed: span_id=0000555666777888 reason=timeout duration_ms=30000
```

**Jaeger Verification:**
- Tags: `l4.protocol=UDP`
- `l4.initial_state`: "CONNECTION_INITIATED"
- `l4.final_state`: "ESTABLISHED"
- State transition: CNI → UEST → EST
- `l4.established`: true

### Success Case 2: DNS Query

**Setup:**
```bash
# DNS server
dnsmasq -d -p 8053 &

loxicmd create lb 10.0.0.100:53 --udp=8053:127.0.0.1:8053
```

**Test:**
```bash
# DNS query
dig @10.0.0.100 example.com

# Multiple queries
for domain in google.com facebook.com amazon.com; do
  dig @10.0.0.100 $domain +short
done
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000999aaabbbccc event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→ESTABLISHED
[L4_SPAN_NEW] Created new connection span: span_id=0000999aaabbbccc proto=UDP src=192.168.1.100:54321 dst=10.0.0.100:53
[L4_SPAN_BACKEND] Backend selected: span_id=0000999aaabbbccc backend=127.0.0.1:8053 id=1
```

**Jaeger Verification:**
- Very short duration (< 100ms for DNS)
- `l4.packets_sent`: 1-2 (query + possibly retry)
- `l4.packets_recv`: 1 (response)
- `net.host.port`: 53

### Success Case 3: QUIC Connection (if HAVE_DP_QUIC)

**Setup:**
```bash
# QUIC server (using curl with HTTP/3)
# Requires OpenSSL 3.x and curl with HTTP/3 support

# Start nginx with QUIC support
docker run -d -p 443:443/udp nginx-quic

loxicmd create lb 10.0.0.100:443 --udp=443:127.0.0.1:443
```

**Test:**
```bash
# QUIC/HTTP3 request
curl --http3 https://10.0.0.100/
```

**Expected Log Output:**
```
[CT_UDP_SM] QUIC packet detected
[CT_UDP_SM] DCID hash: 0x1234, length: 8
[CT_UDP_SM] QUIC endpoint pinned (new connection)
[L4_TRACE_PARSE] span=0000dddeeefff000 event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→ESTABLISHED
[L4_SPAN_NEW] Created new connection span: span_id=0000dddeeefff000 proto=UDP src=192.168.1.100:54321 dst=10.0.0.100:443
```

**Jaeger Verification:**
- Tags: `l4.protocol=UDP`, `l4.quic_detected=true`
- Custom attributes (if implemented):
  - `l4.dcid_hash`: "0x1234"
  - `l4.quic_migrated`: false (initially)

### Success Case 4: QUIC Migration

**Test:**
```bash
# Simulate network change during QUIC connection
# This requires QUIC client that supports migration

# Start long QUIC download
curl --http3 https://10.0.0.100/large-file &
PID=$!

# Change client IP/port (requires network manipulation)
# In practice, this happens when mobile device switches networks
```

**Expected Log Output:**
```
[CT_UDP_SM] QUIC MIGRATION DETECTED: Different 5-tuple, same DCID 0x1234
[CT_UDP_SM] Found original connection: rid=1, aid=1
[CT_UDP_SM] Migration setup complete: DCID 0x1234 now maps to new 5-tuple
[L4_TRACE_PARSE] span=0000newspanid111 event=STATE_CHANGE proto=UDP state=ESTABLISHED→QUIC_MIGRATING
[L4_TRACE_PARSE] span=0000newspanid111 event=STATE_CHANGE proto=UDP state=QUIC_MIGRATING→ESTABLISHED
```

**Jaeger Verification:**
- Two separate spans (old and new connections)
- Same backend for both spans
- Tags: `l4.quic_migrated=true`
- Second span shows migration event in timeline

### Failure Case 1: UDP Timeout (Unidirectional)

**Setup:**
```bash
# No backend responding
loxicmd create lb 10.0.0.100:53 --udp=8053:192.168.99.99:8053
```

**Test:**
```bash
# Send UDP packet to non-existent backend
echo "test" | nc -u -w 1 10.0.0.100 53
```

**Expected Log Output:**
```
[L4_TRACE_PARSE] span=0000timeout12345 event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→UNIDIRECTIONAL_EST
[L4_TRACE_PARSE] span=0000timeout12345 event=CONN_TIMEOUT proto=UDP state=UNIDIRECTIONAL_EST→CONNECTION_INITIATED
[L4_SPAN_CLOSE] Connection closed: span_id=0000timeout12345 reason=timeout duration_ms=30000
```

**Jaeger Verification:**
- Tags: `error=true`
- `l4.close_reason`: "timeout"
- `l4.established`: false (never reached EST)
- Long duration (CT timeout = 30s for UDP)

### Failure Case 2: No Backend Available

**Setup:**
```bash
loxicmd create lb 10.0.0.100:53 --udp
# No backends configured
```

**Test:**
```bash
echo "test" | nc -u 10.0.0.100 53
```

**Expected Log Output:**
```
[L4_TRACE_EMIT] Pre-CT failure: NO_BACKEND span=0000nobackend999
```

**Jaeger Verification:**
- Tags: `error=true`, `l4.flags=PRECT_FAILURE`
- `l4.error_code`: "NO_BACKEND"
- Very short duration (< 1ms)
- No state transitions (failed before CT entry)

---

## Jaeger Verification

### Accessing Jaeger UI

```bash
# Open browser
xdg-open http://localhost:16686

# Or if remote
ssh -L 16686:localhost:16686 user@loxilb-server
# Then open: http://localhost:16686
```

### Finding L4 Traces

1. **Select Service:** `loxilb-test` (or your service name)
2. **Select Operation:** `l4.connection`
3. **Add Tags:**
   - `l4.protocol=TCP` (or SCTP/UDP)
   - `error=true` (for failures only)
   - `l4.established=true` (for successful connections)

### Interpreting Span Details

**Span Overview:**
```
Service: loxilb-test
Operation: l4.connection
Duration: 234ms
Start Time: 2025-12-26 10:15:30
```

**Tags to Check:**
```yaml
l4.protocol: "TCP"
l4.span_id: "0000123456789abc"
net.peer.ip: "192.168.1.100"
net.peer.port: 54321
net.host.ip: "10.0.0.100"
net.host.port: 80
l4.zone: 0
l4.initial_state: "SYN_SENT"
l4.final_state: "CLOSE_WAIT"
l4.close_reason: "close"
l4.established: true
l4.duration_ms: 234
l4.bytes_sent: 512
l4.bytes_recv: 1024
l4.packets_sent: 15
l4.packets_recv: 18
l4.backend_ip: "127.0.0.1"
l4.backend_port: 8080
l4.backend_id: 1
error: false
```

**Process Events (Timeline):**
```
0ms     [state_transition] SYN_SENT → SYN_ACK
5ms     [state_transition] SYN_ACK → ESTABLISHED
234ms   [state_transition] ESTABLISHED → FIN_WAIT_1
240ms   [state_transition] FIN_WAIT_1 → CLOSE_WAIT
```

### Query Examples

**All TCP connections in last hour:**
```
service=loxilb-test operation=l4.connection l4.protocol=TCP
lookback=1h
```

**Failed connections:**
```
service=loxilb-test operation=l4.connection error=true
```

**Long connections (> 1 minute):**
```
service=loxilb-test operation=l4.connection minDuration=60s
```

**Connections to specific backend:**
```
service=loxilb-test operation=l4.connection l4.backend_ip="127.0.0.1"
```

**High traffic connections (> 1MB):**
```
service=loxilb-test operation=l4.connection l4.bytes_sent > 1048576
```

**QUIC migrations:**
```
service=loxilb-test operation=l4.connection l4.quic_migrated=true
```

### Comparing Protocols

**Create Comparison Query:**
```json
{
  "queries": [
    {"service": "loxilb-test", "tags": {"l4.protocol": "TCP"}},
    {"service": "loxilb-test", "tags": {"l4.protocol": "UDP"}},
    {"service": "loxilb-test", "tags": {"l4.protocol": "SCTP"}}
  ]
}
```

**Metrics to Compare:**
- Average duration per protocol
- Success rate (established=true)
- Error types distribution
- Backend selection patterns

---

## Troubleshooting

### No Traces Appearing

**Check 1: Tracing Enabled**
```bash
loxicmd get l4trace
# Should show: Enabled: true
```

**Check 2: OTLP Endpoint**
```bash
echo $LOXILB_OTLP_ENDPOINT
# Should output: http://localhost:4318/v1/traces
```

**Check 3: Jaeger Running**
```bash
curl http://localhost:16686
# Should return Jaeger UI HTML
```

**Check 4: Ring Buffer Not Full**
```bash
# Check kernel logs
dmesg | grep L4_TRACE_RING_FULL
# Should be empty
```

**Check 5: Sampling Rate**
```bash
loxicmd get l4trace
# Sampling Rate should be > 0
```

### Incorrect State Names

**Symptom:** Seeing "TCP_STATE_0x10" instead of "FIN_WAIT_1"

**Cause:** Constant mismatch between eBPF and Go

**Fix:** Check constants match in:
- `loxilb-ebpf/common/llb_dpapi.h`
- `pkg/loxinet/lxb_l4_span_assembler.go`
- `pkg/loxinet/lxb_l4_ring_consumer.go`

### SCTP States Showing as Hex

**Symptom:** "SCTP_STATE_0x00" instead of proper names

**Cause:** SCTP states > 255 overflow uint8 in trace events

**Expected Behavior:** Only states ≤ 255 show readable names:
- 0x0 = "CLOSED" ✅
- 0x40 = "ESTABLISHED" ✅
- 0x80 = "SHUTDOWN" ✅
- 0x200 = Truncated to 0x00 ⚠️

### Missing Backend Information

**Symptom:** `l4.backend_ip` is empty

**Cause:** NAT not applied or DSR mode

**Check:**
```bash
# Verify NAT flags in trace
# Should see: l4.flags: NAT_APPLIED
```

### UDP Not Reaching ESTABLISHED

**Symptom:** UDP stays in UNIDIRECTIONAL_EST

**Cause:** No return traffic

**Fix:**
- Verify backend is responding
- Check firewall rules
- Test with bidirectional protocol (DNS)

```bash
# Force bidirectional with nc
( sleep 1; echo "response" ) | nc -ul 8053 &
echo "request" | nc -u 127.0.0.1 8053
```

### High Memory Usage

**Symptom:** Memory growing over time

**Cause:** Ring buffer or span accumulation

**Check:**
```bash
# Monitor active spans
loxicmd get l4trace
# Active Spans should not grow indefinitely
```

**Mitigation:**
- Reduce sampling rate
- Check for connection leaks
- Verify spans are closing properly

---

## Performance Testing

### Load Test TCP

```bash
# Apache Bench
ab -n 10000 -c 100 http://10.0.0.100/

# wrk
wrk -t 4 -c 100 -d 30s http://10.0.0.100/
```

**Monitor:**
```bash
# Watch statistics
watch -n 1 'loxicmd get l4trace'

# Check for drops
dmesg | grep L4_TRACE | tail -20
```

### Load Test UDP

```bash
# iperf3 UDP
iperf3 -c 10.0.0.100 -u -b 100M -t 30

# DNS load test
dnsperf -s 10.0.0.100 -d queries.txt -c 100
```

### Verify Sampling

```bash
# Set 10% sampling
loxicmd set l4trace-sampling --rate 10

# Generate 1000 connections
for i in {1..1000}; do
  curl -s http://10.0.0.100/ > /dev/null
done

# Check sampled count
loxicmd get l4trace
# Sampled Events should be ~100 (10% of 1000)
```

---

## Expected Results Summary

### TCP Success Indicators
- ✅ State progression: CLOSED → SYN_SENT → ESTABLISHED → CLOSE_WAIT
- ✅ `l4.established=true`
- ✅ RTT measured (if available)
- ✅ Backend selected and NAT applied
- ✅ Bytes/packets > 0

### SCTP Success Indicators
- ✅ State progression: CLOSED → ESTABLISHED → SHUTDOWN
- ✅ `l4.protocol=SCTP`
- ✅ No error flags

### UDP Success Indicators
- ✅ State progression: CNI → UEST → EST
- ✅ Bidirectional traffic (packets in both directions)
- ✅ For QUIC: Migration tracked correctly

### Error Indicators
- ⚠️ `error=true` tag present
- ⚠️ `l4.established=false`
- ⚠️ `l4.close_reason` = "timeout"/"reset"/"error"
- ⚠️ `l4.error_code` set to specific error

---

## Automation Script

```bash
#!/bin/bash
# test_l4_tracing.sh

set -e

echo "=== L4 Tracing Test Suite ==="

# Setup
echo "1. Enabling L4 tracing..."
loxicmd create l4trace --sampling 100

# TCP Test
echo "2. Testing TCP..."
loxicmd create lb 10.0.0.100:80 --tcp=8080:127.0.0.1:8080
python3 -m http.server 8080 &
HTTP_PID=$!
sleep 1
curl -s http://10.0.0.100/ > /dev/null
kill $HTTP_PID

# UDP Test
echo "3. Testing UDP..."
loxicmd create lb 10.0.0.100:53 --udp=8053:127.0.0.1:8053
nc -ul 8053 &
NC_PID=$!
sleep 1
echo "test" | nc -u 10.0.0.100 53
kill $NC_PID

# Check results
echo "4. Checking statistics..."
loxicmd get l4trace

echo "5. Check Jaeger UI at: http://localhost:16686"
echo "   Service: loxilb-test"
echo "   Operation: l4.connection"

echo "=== Test Complete ==="
```

---

## Conclusion

This guide covers comprehensive testing of L4 tracing for TCP, SCTP, and UDP protocols. Follow each test case systematically and verify results in both logs and Jaeger UI to ensure proper functionality.

**Quick Checklist:**
- [ ] Build with `-DHAVE_L4_TRACE`
- [ ] Jaeger running on port 16686
- [ ] OTLP endpoint configured
- [ ] L4 tracing enabled via loxicmd
- [ ] TCP success case tested
- [ ] TCP error cases tested
- [ ] SCTP tested (if available)
- [ ] UDP success case tested
- [ ] UDP QUIC tested (if available)
- [ ] Traces visible in Jaeger
- [ ] All attributes correct
- [ ] Performance acceptable

**Support:** For issues, check logs with `dmesg | grep L4_TRACE` and verify configuration with `loxicmd get l4trace`.
