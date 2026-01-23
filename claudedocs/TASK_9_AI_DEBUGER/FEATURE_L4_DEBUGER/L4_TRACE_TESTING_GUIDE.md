# L4 Connection Tracing - Quick Test Guide

## 1. Build with L4 Trace Support

```bash
# Set environment variable for L4 trace support
export HAVE_L4_TRACE=1

# Build loxilb with L4 tracing enabled
make clean
make build

# Verify build tags were used
# You should see: "Built with tags: -tags l4trace"
```

## 2. Start loxilb with L4 Tracing

```bash
# Enable L4 tracing via environment variable
export LOXILB_L4_TRACE_ENABLED=1

# Configure OTLP endpoint (shared with HTTP tracing)
export LOXILB_OTLP_ENDPOINT=localhost:4317
export LOXILB_OTLP_PROTOCOL=grpc
export LOXILB_OTLP_TLS_ENABLED=false

# Start loxilb with -E to preserve environment
sudo -E ./loxilb
```

**Expected logs:**
```
[INFO] [L4Trace] Initializing L4 Connection Tracing
[INFO] [OTLP] Initializing exporter: endpoint=localhost:4317 protocol=grpc tls=false
[INFO] [L4Trace] Pipeline started: ring_consumer → span_assembler → OTLP
[INFO] [L4Trace] Event processor started
[INFO] [L4Trace] Initialized successfully
```

## 3. Enable L4 Tracing via REST API

### Option A: Enable with 100% sampling (trace all connections)
```bash
curl -X POST http://localhost:11111/netlox/v1/config/l4trace/enable \
  -H "Content-Type: application/json" \
  -d '{
    "sampling_rate": 100
  }'
```

### Option B: Enable with 10% sampling (production mode)
```bash
curl -X POST http://localhost:11111/netlox/v1/config/l4trace/enable \
  -H "Content-Type: application/json" \
  -d '{
    "sampling_rate": 10
  }'
```

**Response:**
```json
{
  "result": "L4 connection tracing enabled (sampling: 100%)"
}
```

## 4. Check L4 Tracing Status

```bash
curl -X GET http://localhost:11111/netlox/v1/config/l4trace/status
```

**Response:**
```json
{
  "enabled": true,
  "sampling_rate": 100,
  "config_version": 1,
  "stats": {
    "total_events": 0,
    "sampled_events": 0,
    "dropped_events": 0,
    "tcp_events": 0,
    "sctp_events": 0,
    "conn_new": 0,
    "conn_established": 0,
    "conn_closed": 0,
    "conn_timeout": 0,
    "conn_reset": 0,
    "conn_error": 0
  }
}
```

## 5. Generate Test Traffic

### Create a simple TCP connection through loxilb:

```bash
# Example: Create a load balancer rule first
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "192.168.1.100",
      "port": 8080,
      "protocol": "tcp"
    },
    "endpoints": [
      {
        "endpointIP": "10.0.0.10",
        "targetPort": 80,
        "weight": 1
      }
    ]
  }'

# Generate traffic
curl http://192.168.1.100:8080
# Or use: ab -n 100 -c 10 http://192.168.1.100:8080/
```

## 6. Check Statistics After Traffic

```bash
curl -X GET http://localhost:11111/netlox/v1/config/l4trace/status | jq
```

You should see non-zero values in the stats:
- `tcp_events`: Number of TCP events captured
- `conn_new`: New connections
- `conn_established`: Successfully established connections
- `conn_closed`: Clean closes
- `sampled_events`: Events that passed sampling filter

## 7. Update Sampling Rate (Optional)

```bash
# Change to 50% sampling
curl -X PUT http://localhost:11111/netlox/v1/config/l4trace/sampling \
  -H "Content-Type: application/json" \
  -d '{
    "sampling_rate": 50
  }'
```

## 8. Reset Statistics

```bash
curl -X POST http://localhost:11111/netlox/v1/config/l4trace/stats/reset
```

## 9. Disable L4 Tracing

```bash
curl -X POST http://localhost:11111/netlox/v1/config/l4trace/disable
```

---

## Verification Checklist

✅ **Check 1: Build Success**
```bash
./loxilb --version
# Should show build info with l4trace tag
```

✅ **Check 2: eBPF Map Exists**
```bash
sudo bpftool map list | grep l4_trace
# Should show: l4_trace_cfg, l4_trace_ringbuf
```

✅ **Check 3: Config Map Content**
```bash
sudo bpftool map dump name l4_trace_cfg
# Should show: enabled, sampling_rate, version
```

✅ **Check 4: Ring Buffer Events**
```bash
# After generating traffic, check ring buffer
sudo bpftool map dump name l4_trace_ringbuf
```

✅ **Check 5: Statistics Increment**
```bash
# Before traffic
curl -s http://localhost:11111/netlox/v1/config/l4trace/status | jq .stats.tcp_events

# Generate traffic (e.g., curl through LB)

# After traffic
curl -s http://localhost:11111/netlox/v1/config/l4trace/status | jq .stats.tcp_events
# Should be > 0
```

---

## Expected Log Output

When L4 tracing is enabled, you should see logs like:

```
[INFO] [L4Trace] Config updated: version=1 enabled=true sampling=100%
[INFO] [API] L4 tracing enabled (sampling: 100%)
```

When processing connections:
```
[DEBUG] [L4Trace] TCP event: conn_new span_id=<span_id>
[DEBUG] [L4Trace] TCP event: conn_established span_id=<span_id>
[DEBUG] [L4Trace] Ring buffer event emitted: size=<bytes>
```

---

## Configuration Details

### L4TraceConfig Structure
```json
{
  "enabled": true,           // Enable/disable tracing
  "sampling_rate": 100,      // 0-100 percentage
  "version": 1               // Config version (auto-incremented)
}
```

### Sampling Behavior
- **sampling_rate = 100**: Trace ALL connections (dev/test)
- **sampling_rate = 10**: Trace 10% of connections (production)
- **sampling_rate = 0**: Trace nothing (effectively disabled)

### Statistics Counters
- `total_events`: All L4 state machine events
- `sampled_events`: Events that passed sampling filter
- `dropped_events`: Ring buffer overflows
- `tcp_events`: TCP-specific events
- `sctp_events`: SCTP-specific events
- `conn_new`: SYN received (TCP) or INIT (SCTP)
- `conn_established`: Connection handshake completed
- `conn_closed`: Clean FIN/shutdown
- `conn_timeout`: Idle timeout
- `conn_reset`: RST/ABORT
- `conn_error`: Protocol errors

---

## Troubleshooting

### Issue: "undefined: cmn" compile error
**Solution:** Already fixed - ensure `cmn` import exists in `lxb_l4_trace_config.go`

### Issue: API returns 404
**Check:** Ensure swagger code generation completed successfully
```bash
cd api && ./build_api.sh
```

### Issue: Statistics always zero
**Check:**
1. Verify eBPF programs loaded: `sudo bpftool prog list`
2. Check if traffic is actually going through loxilb
3. Verify sampling rate is not 0
4. Check logs for error messages

### Issue: Build fails with "linux/bpf.h not found"
**Solution:** Build inside Docker container or ensure kernel headers installed
```bash
sudo apt-get install linux-headers-$(uname -r)
```

---

## Next Steps: OTLP Integration (Phase 3)

To export traces to OpenTelemetry:

1. **Configure OTLP endpoint** (future implementation):
```bash
curl -X POST http://localhost:11111/netlox/v1/config/trace/otlp \
  -H "Content-Type: application/json" \
  -d '{
    "endpoint": "http://jaeger:4318/v1/traces",
    "headers": {
      "x-api-key": "your-key"
    },
    "tls_enabled": false
  }'
```

2. **Verify spans in Jaeger UI**: http://localhost:16686

---

## Quick Test Script

```bash
#!/bin/bash
# quick_test_l4trace.sh

API="http://localhost:11111/netlox/v1"

echo "1. Enabling L4 trace..."
curl -X POST $API/config/l4trace/enable -d '{"sampling_rate":100}' -H "Content-Type: application/json"

echo -e "\n2. Checking status..."
curl -s $API/config/l4trace/status | jq

echo -e "\n3. Generate some traffic through loxilb..."
echo "   (Manually curl through a load balancer or run: ab -n 100 http://your-lb-ip/)"

read -p "Press enter after generating traffic..."

echo -e "\n4. Checking statistics..."
curl -s $API/config/l4trace/status | jq .stats

echo -e "\n5. Resetting statistics..."
curl -X POST $API/config/l4trace/stats/reset

echo -e "\n6. Disabling L4 trace..."
curl -X POST $API/config/l4trace/disable

echo -e "\nTest complete!"
```

Make executable and run:
```bash
chmod +x quick_test_l4trace.sh
./quick_test_l4trace.sh
```
