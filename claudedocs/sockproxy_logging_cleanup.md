# Sockproxy.c Production Logging Cleanup

## Overview
Clean up debug/trace logs from troubleshooting phase and implement production-grade audit logging.

## Current State Analysis
- **Total log statements**: ~200+
- **log_trace**: 30 instances (all in hot paths - REMOVE)
- **log_debug**: ~50 instances (excessive - REMOVE most)
- **log_info**: ~60 instances (convert to AUDIT for critical events)
- **log_warn**: ~15 instances (keep critical, standardize)
- **log_error**: ~50 instances (keep all, standardize format)

## Production Logging Strategy

### 1. Performance-Critical Paths (REMOVE ALL LOGGING)
Remove from:
- Burst read/write loops (lines 4971-5313)
- Cache operations (proxy_add_xmitcache, proxy_xmit_cache)
- SSL I/O hot paths (ssl-write, ssl-read iterations)
- Event notification callbacks (proxy_notify)
- Multiplexor forwarding loops

**Rationale**: These paths execute thousands of times per second. Any logging here impacts performance.

### 2. Audit Logging (Convert log_info → AUDIT prefix)
Keep and standardize for compliance/security:

**Security Events**:
- SSL/TLS connection establishment: `AUDIT: TLS connection established`
- Certificate selection: `AUDIT: SNI certificate selected for hostname='%s'`
- Authentication events: `AUDIT: Client authentication status`

**Health Management**:
- Endpoint health changes: `AUDIT: Endpoint health changed %s:%u ep[%d] %u→%u`
- Circuit breaker state: `AUDIT: Circuit breaker opened/closed ep[%d]`
- Drain policy changes: `AUDIT: Drain policy updated service=%s policy=%d`

**Session Management**:
- Sticky session creation: `AUDIT: Session created fd=%d key='%s' server=%d`
- Session expiry: `AUDIT: Session expired fd=%d key='%s' idle=%ld`
- Conversation mapping: `AUDIT: Conversation mapping created conv_id=%s ep=%d`

**Resource Management**:
- Cache backpressure events: `AUDIT: Cache backpressure triggered/released fd=%d size=%zu`
- Connection limits: `AUDIT: Connection limit reached for service %s:%u`

### 3. Error Logging (Standardize format)
Keep all errors but use consistent format:
```c
// System call failures
log_error("sockproxy: %s failed for %s:%u - %s",
          syscall_name, ip, port, strerror(errno));

// SSL errors
log_error("sockproxy: SSL %s failed fd=%d - %s",
          operation, fd, ERR_error_string(ERR_get_error(), NULL));

// Configuration errors
log_error("sockproxy: %s configuration invalid for %s:%u - %s",
          component, ip, port, reason);

// Resource errors
log_error("sockproxy: %s exhausted fd=%d current=%zu max=%zu",
          resource, fd, current_value, max_value);
```

### 4. Warning Logging (Keep critical, remove verbose)
**KEEP**:
- Unexpected backpressure states
- ALPN negotiation fallbacks
- Certificate load warnings
- Resource threshold warnings

**REMOVE**:
- Normal backpressure operations
- Routine retry attempts
- Expected state transitions

### 5. Debug Logging (Remove > 90%)
**KEEP ONLY**:
- Initialization/configuration: SSL context setup, server initialization
- Unusual conditions needing investigation
- Health check algorithm decisions

**REMOVE**:
- All hot path debug logs
- Event loop iterations
- Normal operational flows
- Data previews and hex dumps
- Emoji-decorated troubleshooting logs

## Cleanup Actions

### Phase 1: Remove Trace Logs (30 removals)
All `log_trace()` calls to be removed - they're only for debugging hot paths.

### Phase 2: Remove Debug Logs (~40 removals)
Remove from:
- Burst loops (DATA_READ, BURST_FORWARD, BURST_OK)
- Cache drain iterations (CACHE_DRAIN_START, CACHE_DRAIN_ITER, CACHE_ENTRY_FREE)
- Backpressure state changes (BACKPRESSURE_STILL_ACTIVE, ALREADY_PAUSED)
- Normal operations (http completed, Content-Length, Request path)
- LPM lookups (LPM match, LPM fallback)
- Notification events (NOTIFY, Backend fd received)

### Phase 3: Convert to Audit Logs (~20 conversions)
Change prefix from log_info/log_warn to AUDIT:
- `log_info("🔴 [BACKPRESSURE_TRIGGER]` → `log_info("AUDIT: Cache backpressure triggered`
- `log_info("EP health updated` → `log_info("AUDIT: Endpoint health changed`
- `log_info("Circuit breaker` → `log_info("AUDIT: Circuit breaker state`
- `log_info("STICKY-SESSION:` → `log_info("AUDIT: Session`
- `log_info("P0.3: New conversation` → `log_info("AUDIT: Conversation mapping`
- `log_info("SNI: Selected certificate` → `log_info("AUDIT: SNI certificate selected`

### Phase 4: Standardize Error Format (~50 updates)
Remove emoji, standardize message format:
- `❌ [CACHE_ADD_REJECT]` → `sockproxy: cache entry limit exceeded`
- `❌ [CACHE_MAX_OVERFLOW]` → `sockproxy: cache size overflow`
- `❌ [TRY_EPXMIT_OVERFLOW]` → `sockproxy: transmit cache overflow`
- System call errors: Add strerror(errno)
- SSL errors: Add ERR_error_string()

### Phase 5: Remove Emoji Decorations
Replace emoji prefixes with standard prefixes:
- `🔴/🟢/🔵` → Remove
- `📭/📬/📤` → Remove
- `✅/❌/⚠️` → Remove
- `🔄/🔍/📊` → Remove

## Implementation Notes

1. **Preserve Functionality**: Logging changes only, no logic changes
2. **Build Safety**: Must compile cleanly after each phase
3. **Test Validation**: Run basic functionality tests
4. **Performance**: Measure before/after for hot path improvements
5. **Compliance**: Audit logs meet security/compliance requirements

## Expected Outcomes

- **Performance**: 10-15% improvement in hot paths (burst loops, cache ops)
- **Log Volume**: 60-70% reduction in production log output
- **Clarity**: Clear separation of errors, audit events, and operational logs
- **Compliance**: Audit trail for security/health events
- **Maintainability**: Easier to debug without noise from debug logs
