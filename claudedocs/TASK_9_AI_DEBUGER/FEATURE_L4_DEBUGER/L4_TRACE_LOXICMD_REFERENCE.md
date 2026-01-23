# L4 Trace loxicmd Quick Reference

## Overview
The L4 trace commands control distributed tracing for **TCP, SCTP, and UDP** connections in loxilb.

## Commands

### 1. Enable Tracing
```bash
loxicmd create l4trace --sampling <rate>
```

**Parameters:**
- `--sampling` or `-s`: Sampling rate (0-100 percent)
  - `100` = trace all connections (default)
  - `10` = trace 10% of connections (production mode)
  - `1` = trace 1% (minimal overhead)

**Examples:**
```bash
# Enable with 100% sampling
loxicmd create l4trace --sampling 100

# Enable with 10% sampling for production
loxicmd create l4trace --sampling 10

# With custom loxilb host
loxicmd create l4trace --sampling 50 --host http://10.0.0.1:11111
```

---

### 2. Get Status & Statistics
```bash
loxicmd get l4trace
```

**Output:**
```
=== L4 Connection Tracing Status ===
Enabled:         true
Sampling Rate:   100%
Config Version:  3

=== Statistics ===
Total Events:    15234
Sampled Events:  15234
Dropped Events:  12
TCP Events:      12500
SCTP Events:     2734
UDP Events:      5678

=== Connection Lifecycle ===
New:             1523
Established:     1520
Closed (Clean):  1450
Closed (Timeout):45
Closed (Reset):  28
Errors:          2
```

**Examples:**
```bash
# Get current status
loxicmd get l4trace

# Get status from remote loxilb
loxicmd get l4trace --host http://10.0.0.1:11111

# JSON output
loxicmd get l4trace --output json
```

---

### 3. Update Sampling Rate
```bash
loxicmd set l4trace-sampling --rate <rate>
```

**Parameters:**
- `--rate` or `-r`: New sampling rate (0-100 percent, required)

**Examples:**
```bash
# Increase to 100% sampling
loxicmd set l4trace-sampling --rate 100

# Reduce to 5% sampling
loxicmd set l4trace-sampling --rate 5

# Temporarily disable sampling (0%)
loxicmd set l4trace-sampling --rate 0
```

---

### 4. Reset Statistics
```bash
loxicmd reset l4trace-stats
```

**Purpose:** Clears all L4 tracing statistics counters (does not disable tracing)

**Examples:**
```bash
# Reset stats
loxicmd reset l4trace-stats

# Reset on remote host
loxicmd reset l4trace-stats --host http://10.0.0.1:11111
```

---

### 5. Disable Tracing
```bash
loxicmd delete l4trace
```

**Purpose:** Completely stops L4 connection tracing

**Examples:**
```bash
# Disable tracing
loxicmd delete l4trace

# Disable on remote host
loxicmd delete l4trace --host http://10.0.0.1:11111
```

---

## Statistics Explained

### Event Counters
| Field | Description |
|-------|-------------|
| **Total Events** | All L4 state changes detected |
| **Sampled Events** | Events that passed sampling filter |
| **Dropped Events** | Events lost due to ring buffer overflow |

### Protocol Breakdown
| Field | Description |
|-------|-------------|
| **TCP Events** | TCP connection state changes (SYN, ACK, FIN, RST) |
| **SCTP Events** | SCTP association state changes (INIT, ESTABLISHED, SHUTDOWN) |
| **UDP Events** | UDP pseudo-connection state changes (NEW, ESTABLISHED, TIMEOUT) |

### Lifecycle Events
| Field | Description |
|-------|-------------|
| **New** | New connections initiated |
| **Established** | Connections fully established (3-way handshake complete) |
| **Closed (Clean)** | Graceful connection closes (FIN/FINACK or SHUTDOWN) |
| **Closed (Timeout)** | Connections closed due to inactivity timeout |
| **Closed (Reset)** | Abrupt closes (RST or ABORT) |
| **Errors** | Malformed packets or internal errors |

---

## Common Workflows

### Development/Testing (Full Tracing)
```bash
# Enable 100% sampling
loxicmd create l4trace --sampling 100

# Run your tests...

# Check what was traced
loxicmd get l4trace

# View traces in Jaeger
open http://localhost:16686

# Disable when done
loxicmd delete l4trace
```

### Production (Sampled Tracing)
```bash
# Enable with low sampling to minimize overhead
loxicmd create l4trace --sampling 5

# Monitor periodically
watch -n 10 "loxicmd get l4trace"

# Adjust sampling based on load
loxicmd set l4trace-sampling --rate 2  # Reduce if overhead too high
loxicmd set l4trace-sampling --rate 10 # Increase for debugging
```

### Troubleshooting Specific Protocol
```bash
# Enable tracing
loxicmd create l4trace --sampling 100

# Generate traffic for specific protocol

# Check stats
loxicmd get l4trace | grep "UDP Events"
loxicmd get l4trace | grep "TCP Events"

# View logs
docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE.*UDP'
docker logs loxilb 2>&1 | grep 'L4_SPAN_NEW.*TCP'
```

---

## API Endpoints

The loxicmd commands correspond to these API endpoints:

| Command | HTTP Method | Endpoint |
|---------|-------------|----------|
| `create l4trace` | POST | `/config/l4trace/enable` |
| `get l4trace` | GET | `/config/l4trace/status` |
| `set l4trace-sampling` | PUT | `/config/l4trace/sampling` |
| `reset l4trace-stats` | POST | `/config/l4trace/stats/reset` |
| `delete l4trace` | POST | `/config/l4trace/disable` |

### Direct API Examples

```bash
# Enable tracing (100% sampling)
curl -X POST http://localhost:11111/config/l4trace/enable \
  -H "Content-Type: application/json" \
  -d '{"sampling_rate": 100}'

# Get status
curl http://localhost:11111/config/l4trace/status

# Update sampling rate
curl -X PUT http://localhost:11111/config/l4trace/sampling \
  -H "Content-Type: application/json" \
  -d '{"sampling_rate": 50}'

# Reset statistics
curl -X POST http://localhost:11111/config/l4trace/stats/reset

# Disable tracing
curl -X POST http://localhost:11111/config/l4trace/disable
```

---

## Viewing Traces

### Jaeger UI
1. Ensure Jaeger is running:
   ```bash
   docker run -d --name jaeger \
     -p 16686:16686 \
     -p 4318:4318 \
     jaegertracing/all-in-one:latest
   ```

2. Open Jaeger UI: http://localhost:16686

3. Search for:
   - **Service:** `loxilb`
   - **Operation:** `tcp_connection`, `udp_connection`, `sctp_connection`

### Log Analysis
```bash
# All L4 traces
docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE'

# TCP traces
docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE.*TCP'

# UDP traces
docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE.*UDP'

# SCTP traces
docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE.*SCTP'

# New connection spans
docker logs loxilb 2>&1 | grep 'L4_SPAN_NEW'

# Connection closes
docker logs loxilb 2>&1 | grep 'L4_SPAN_CLOSE'
```

---

## Performance Impact

| Sampling Rate | Overhead | Use Case |
|---------------|----------|----------|
| 100% | ~3-5% CPU | Development, testing, debugging |
| 10-20% | ~0.5-1% CPU | Production monitoring |
| 1-5% | ~0.1-0.3% CPU | Large scale production |
| 0% | Minimal | Tracing enabled but paused |

**Note:** Actual overhead depends on connection rate, packet rate, and system resources.

---

## Troubleshooting

### "Error: Invalid response format"
- **Cause:** loxicmd version mismatch with loxilb API
- **Fix:** Rebuild loxicmd: `cd cmd/loxicmd-enterprise && make clean && make`

### No traces appearing in Jaeger
- **Check:** Is Jaeger running? `docker ps | grep jaeger`
- **Check:** Is OTLP exporter configured in loxilb?
- **Check:** Are there actual connections? `loxicmd get l4trace`

### High CPU usage
- **Solution:** Reduce sampling rate: `loxicmd set l4trace-sampling --rate 5`
- **Solution:** Check dropped events: `loxicmd get l4trace | grep Dropped`

### Statistics not updating
- **Check:** Is tracing enabled? `loxicmd get l4trace | grep Enabled`
- **Check:** Is sampling rate > 0? `loxicmd get l4trace | grep Sampling`
- **Check:** Generate test traffic to verify

---

## Quick Test Script

Use the provided test script for a full workflow:
```bash
./test_l4trace_quick.sh
```

This script:
1. Enables tracing (100% sampling)
2. Displays initial statistics
3. Waits for traffic
4. Shows updated statistics
5. Changes sampling rate to 50%
6. Resets statistics
7. Disables tracing

---

## See Also

- [L4_TRACING_TEST_GUIDE.md](L4_TRACING_TEST_GUIDE.md) - Comprehensive testing guide
- [UDP_L4_TRACING_QUICK_REFERENCE.md](UDP_L4_TRACING_QUICK_REFERENCE.md) - UDP-specific details
- [L4_TRACE_COMPREHENSIVE_FIX.md](L4_TRACE_COMPREHENSIVE_FIX.md) - Implementation details
