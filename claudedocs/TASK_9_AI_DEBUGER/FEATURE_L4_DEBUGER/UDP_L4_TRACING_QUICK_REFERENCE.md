# UDP L4 Tracing Quick Reference

## UDP State Machine

```
CT_UDP_CNI (0x0)              First packet seen
     ↓
CT_UDP_UEST (0x1)            Unidirectional traffic (outbound only)
     ↓
CT_UDP_EST (0x2)             Bidirectional traffic OR threshold reached
     ↓                        
CT_UDP_QUIC_MIGRATING (0x4)  QUIC connection migrating (parallel path)
     ↓
CT_UDP_FINI (0x8)            l4fin received
     ↓
CT_UDP_CW (0x10)             Both directions closed
```

## Event Mapping

| Old State | New State | Event Type | Description |
|-----------|-----------|------------|-------------|
| CNI | UEST | CONN_NEW | First packets, unidirectional |
| CNI | EST | CONN_NEW | Bidirectional or DSR/SSNID detected |
| UEST | EST | CONN_NEW | Return traffic received |
| EST | QUIC_MIGRATING | STATE_CHANGE | QUIC migration detected |
| QUIC_MIGRATING | EST | STATE_CHANGE | Migration stabilized |
| EST | FINI | CONN_CLOSE | l4fin received (one direction) |
| FINI | CW | CONN_CLOSE | Both directions closed |

## Log Output Examples

### Normal UDP Connection
```
[L4_TRACE_PARSE] span=0000123456789abc event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→ESTABLISHED 
[L4_SPAN_NEW] Created new connection span: span_id=0000123456789abc proto=UDP src=192.168.1.100:5000 dst=10.0.0.1:53
[L4_SPAN_EST] Connection established: span_id=0000123456789abc duration_ms=5
[L4_TRACE_PARSE] span=0000123456789abc event=CONN_CLOSE proto=UDP state=ESTABLISHED→CLOSE_WAIT
[L4_SPAN_CLOSE] Connection closed: span_id=0000123456789abc reason=close duration_ms=1234 bytes_sent=512 bytes_recv=256
```

### QUIC Connection with Migration
```
[L4_TRACE_PARSE] span=0000abcdef123456 event=CONN_NEW proto=UDP state=CONNECTION_INITIATED→ESTABLISHED
[L4_SPAN_NEW] Created new connection span: span_id=0000abcdef123456 proto=UDP src=192.168.1.100:12345 dst=10.0.0.1:443
[L4_SPAN_BACKEND] Backend selected: span_id=0000abcdef123456 backend=10.0.0.10:443 id=1
[L4_TRACE_PARSE] span=0000abcdef123456 event=STATE_CHANGE proto=UDP state=ESTABLISHED→QUIC_MIGRATING
[L4_TRACE_PARSE] span=0000abcdef123456 event=STATE_CHANGE proto=UDP state=QUIC_MIGRATING→ESTABLISHED
[L4_SPAN_CLOSE] Connection closed: span_id=0000abcdef123456 reason=close duration_ms=45678 bytes_sent=1048576 bytes_recv=524288
```

## Jaeger Query Examples

### Find All UDP Connections
```
service=loxilb operation=l4.connection l4.protocol=UDP
```

### Find QUIC Connections
```
service=loxilb operation=l4.connection l4.protocol=UDP l4.quic_detected=true
```

### Find Failed UDP Connections
```
service=loxilb operation=l4.connection l4.protocol=UDP error=true
```

### Find Long-Running UDP Connections
```
service=loxilb operation=l4.connection l4.protocol=UDP minDuration=60s
```

## Common Issues and Debugging

### Issue: No UDP traces appearing

**Check:**
1. Build with L4 trace support: `make EXTRA_CFLAGS="-DHAVE_L4_TRACE"`
2. Tracing enabled: `loxicmd get l4trace` should show `Enabled: true`
3. Sampling rate: Set to 100% for testing: `loxicmd set l4trace-sampling --rate 100`
4. OTLP endpoint configured: Check `LOXILB_OTLP_ENDPOINT` environment variable

### Issue: Only seeing CNI state, not EST

**Explanation:** UDP requires bidirectional traffic or threshold to reach EST
- CNI → UEST: After 3 unidirectional packets
- UEST → EST: When return traffic received OR 6+ packets sent
- Direct CNI → EST: With DSR mode or bidirectional immediately

**Test:** Send traffic in both directions to trigger EST state

### Issue: QUIC connections not migrating correctly

**Check:**
1. QUIC support enabled: Build with `HAVE_DP_QUIC`
2. DCID extraction working: Check kernel logs for `[CT_UDP_SM] QUIC detected`
3. Backend pinning: Verify `[CT_UDP_SM] QUIC endpoint pinned` in logs

## Performance Considerations

### Ring Buffer Sizing
- Default: 2MB per worker
- Events: ~256 bytes each
- Capacity: ~8000 events per worker

### Sampling Recommendations
- **Development**: 100% sampling
- **Staging**: 50% sampling
- **Production (low traffic)**: 10-20% sampling
- **Production (high traffic)**: 1-5% sampling

### Memory Impact
- Per active connection: ~200 bytes (span tracking)
- Ring buffer: 2MB × worker count
- OTLP batch: ~25KB per 100 spans

## Testing Commands

### Enable UDP Tracing
```bash
loxicmd create l4trace --sampling 100
```

### Send Test UDP Traffic
```bash
# Simple UDP
echo "test" | nc -u 10.0.0.1 8080

# DNS Query
dig @10.0.0.1 example.com

# QUIC (if HAVE_DP_QUIC)
curl --http3 https://10.0.0.1:443/test
```

### Check Trace Status
```bash
loxicmd get l4trace
```

### Reset Statistics
```bash
loxicmd reset l4trace-stats
```

### Disable Tracing
```bash
loxicmd delete l4trace
```

## Code Locations

### Go Side
- Constants: [pkg/loxinet/lxb_l4_span_assembler.go](pkg/loxinet/lxb_l4_span_assembler.go#L57-L62)
- Event Processing: [pkg/loxinet/lxb_l4_span_assembler.go](pkg/loxinet/lxb_l4_span_assembler.go#L298)
- State Names: [pkg/loxinet/lxb_l4_ring_consumer.go](pkg/loxinet/lxb_l4_ring_consumer.go#L578)

### eBPF Side
- State Machine: [loxilb-ebpf/kernel/llb_kern_ct.c](loxilb-ebpf/kernel/llb_kern_ct.c#L906)
- Event Emission: [loxilb-ebpf/kernel/llb_kern_ct.c](loxilb-ebpf/kernel/llb_kern_ct.c#L1425)
- Event Type Logic: [loxilb-ebpf/kernel/llb_kern_ct.c](loxilb-ebpf/kernel/llb_kern_ct.c#L156)

## Comparison with TCP/SCTP

| Feature | TCP | SCTP | UDP |
|---------|-----|------|-----|
| Connection Setup | 3-way handshake | 4-way INIT | First packet |
| RTT Measurement | ✅ Yes | ❌ No | ❌ No |
| Retransmission Tracking | ✅ Yes | ✅ Yes | ❌ No |
| Explicit Close | FIN/RST | SHUTDOWN/ABORT | Implicit (timeout) |
| Migration Support | ❌ No | ❌ No | ✅ QUIC only |
| State Count | 9 states | 3 states | 6 states |

## State Transition Delays

UDP state transitions are **stateless** and depend on:
- **CNI → UEST**: After `CT_UDP_CONN_THRESHOLD` (3) packets
- **UEST → EST**: Immediate on return traffic OR after 2×threshold packets
- **EST → FINI**: On `l4fin` flag (application-controlled)
- **FINI → CW**: On `l4fin` from reverse direction

Unlike TCP (handshake-driven) or SCTP (chunk-based), UDP transitions are **packet-count driven** or **timeout-driven**.
