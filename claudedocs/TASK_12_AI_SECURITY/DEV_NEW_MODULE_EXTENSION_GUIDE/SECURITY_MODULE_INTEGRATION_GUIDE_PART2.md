# Security Module Integration Guide - Part 2

**Continued from Part 1**

---

## Go Integration Layer

### Step 6: Define Protocol Buffers

**File:** `3rdparty/newsecurity-service/proto/newsecurity.proto`

```protobuf
syntax = "proto3";

package newsecurity;

option go_package = "github.com/loxilb-io/loxilb/pkg/loxinet/newsecurity_pb";

// Security scanning service
service SecurityService {
  // Scan content for policy violations
  rpc ScanContent(ScanRequest) returns (ScanResponse);
  
  // Health check
  rpc HealthCheck(HealthCheckRequest) returns (HealthCheckResponse);
}

// Scan request
message ScanRequest {
  string content = 1;           // Content to scan
  string content_type = 2;      // MIME type (optional)
  map<string, string> metadata = 3;  // Additional metadata
}

// Scan response
message ScanResponse {
  Decision decision = 1;        // ALLOW or BLOCK
  float score = 2;              // Confidence score (0.0-1.0)
  string reason = 3;            // Explanation
  Status status = 4;            // Operation status
  repeated Violation violations = 5;  // Detected violations
}

// Decision enum
enum Decision {
  DECISION_UNSPECIFIED = 0;
  DECISION_ALLOW = 1;
  DECISION_BLOCK = 2;
}

// Status enum
enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_SUCCESS = 1;
  STATUS_ERROR = 2;
  STATUS_PARTIAL = 3;
}

// Violation details
message Violation {
  string type = 1;              // Violation type (e.g., "profanity", "pii")
  float confidence = 2;         // Confidence score
  int32 start_pos = 3;          // Start position in content
  int32 end_pos = 4;            // End position
  string matched_text = 5;      // Matched text snippet
}

// Health check request
message HealthCheckRequest {
  string service = 1;           // Service name
}

// Health check response
message HealthCheckResponse {
  string status = 1;            // "SERVING" or "NOT_SERVING"
  string message = 2;           // Optional message
}
```

**Generate Go code:**

```bash
cd 3rdparty/newsecurity-service
protoc --go_out=. --go_opt=paths=source_relative \
       --go-grpc_out=. --go-grpc_opt=paths=source_relative \
       proto/newsecurity.proto

# Copy generated files to loxilb-enterprise
cp proto/*.pb.go ../../pkg/loxinet/newsecurity_pb/
```

### Step 7: Implement Go gRPC Client

**File:** `pkg/loxinet/newsecurity.go`

```go
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 *
 * NewSecurity: Go Bridge Layer (CGO Exports)
 */

package loxinet

/*
#cgo CFLAGS: -I../../loxilb-ebpf/common
#include <stdlib.h>
#include <stdint.h>
#include <string.h>

// Scan result structure (must match C layer)
typedef struct {
    uint8_t decision;        // 0=unspecified, 1=allow, 2=block
    char *reason;            // Explanation (caller must free)
    float score;             // Confidence score (0.0-1.0)
    uint8_t status;          // 0=unspecified, 1=success, 2=error
    char error_msg[256];     // Error description
} newsecurity_scan_result_t;
*/
import "C"

import (
	"context"
	"fmt"
	"time"
	"unsafe"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	pb "github.com/loxilb-io/loxilb/pkg/loxinet/newsecurity_pb"
	tk "github.com/loxilb-io/loxilib"
)

// NewSecurityClient manages gRPC connection
type NewSecurityClient struct {
	conn          *grpc.ClientConn
	client        pb.SecurityServiceClient
	addr          string
	connected     bool
	lastConnError time.Time
	timeout       time.Duration
}

var globalNewSecurityClient *NewSecurityClient

// InitNewSecurityClient initializes gRPC connection
func InitNewSecurityClient(addr string) error {
	if globalNewSecurityClient != nil && globalNewSecurityClient.connected {
		return nil
	}

	globalNewSecurityClient = &NewSecurityClient{
		addr:      addr,
		connected: false,
		timeout:   10 * time.Second,
	}

	return globalNewSecurityClient.connect()
}

// connect establishes gRPC connection
func (nsc *NewSecurityClient) connect() error {
	if nsc.addr == "" {
		nsc.addr = "localhost:50053"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := grpc.DialContext(ctx, nsc.addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithBlock(),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: false,
		}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(10*1024*1024),
			grpc.MaxCallSendMsgSize(10*1024*1024),
		),
	)
	if err != nil {
		nsc.lastConnError = time.Now()
		tk.LogIt(tk.LogError, "[NewSecurity] Failed to connect to %s: %v\n", nsc.addr, err)
		return fmt.Errorf("failed to connect: %w", err)
	}

	nsc.client = pb.NewSecurityServiceClient(conn)
	nsc.conn = conn
	nsc.connected = true
	tk.LogIt(tk.LogInfo, "[NewSecurity] ✓ Connected to: %s\n", nsc.addr)
	return nil
}

// reconnectIfNeeded attempts reconnection
func (nsc *NewSecurityClient) reconnectIfNeeded() error {
	if nsc.connected {
		return nil
	}

	if time.Since(nsc.lastConnError) < 10*time.Second {
		return fmt.Errorf("reconnection rate limited")
	}

	return nsc.connect()
}

// Close closes connection
func (nsc *NewSecurityClient) Close() error {
	nsc.connected = false
	if nsc.conn != nil {
		return nsc.conn.Close()
	}
	return nil
}

// ============================================================================
// CGO EXPORTS FOR C LAYER
// ============================================================================

// llb_newsecurity_init - Initialize client connection
//
//export llb_newsecurity_init
func llb_newsecurity_init(serverURL *C.char) C.int {
	addr := C.GoString(serverURL)
	if addr == "" {
		addr = "localhost:50053"
	}

	if err := InitNewSecurityClient(addr); err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Init failed: %v\n", err)
		return -1
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity] Initialized with server: %s\n", addr)
	return 0
}

// llb_newsecurity_update_config - Update gRPC client (weak symbol callback)
//
//export llb_newsecurity_update_config
func llb_newsecurity_update_config(serverURL *C.char) C.int {
	if globalNewSecurityClient == nil {
		return llb_newsecurity_init(serverURL)
	}

	newAddr := C.GoString(serverURL)

	if globalNewSecurityClient.addr == newAddr {
		tk.LogIt(tk.LogDebug, "[NewSecurity] URL unchanged\n")
		return 0
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity] 🔄 Server URL changed: %s → %s\n",
		globalNewSecurityClient.addr, newAddr)

	if err := globalNewSecurityClient.Close(); err != nil {
		tk.LogIt(tk.LogWarning, "[NewSecurity] Error closing old connection: %v\n", err)
	}

	if err := InitNewSecurityClient(newAddr); err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Failed to reconnect: %v\n", err)
		return -1
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity] ✓ Reconnected to: %s\n", newAddr)
	return 0
}

// llb_newsecurity_scan - Scan content
//
//export llb_newsecurity_scan
func llb_newsecurity_scan(
	content *C.char,
	result *C.newsecurity_scan_result_t,
) C.int {
	if globalNewSecurityClient == nil {
		result.decision = 1 // ALLOW
		result.status = 2   // ERROR
		C.strcpy((*C.char)(unsafe.Pointer(&result.error_msg[0])),
			C.CString("Client not initialized"))
		return -1
	}

	if err := globalNewSecurityClient.reconnectIfNeeded(); err != nil {
		result.decision = 1 // ALLOW
		result.status = 2   // ERROR
		C.strcpy((*C.char)(unsafe.Pointer(&result.error_msg[0])),
			C.CString(fmt.Sprintf("Connection error: %v", err)))
		return -1
	}

	contentStr := C.GoString(content)

	ctx, cancel := context.WithTimeout(context.Background(),
		globalNewSecurityClient.timeout)
	defer cancel()

	req := &pb.ScanRequest{
		Content:     contentStr,
		ContentType: "text/plain",
		Metadata:    make(map[string]string),
	}

	resp, err := globalNewSecurityClient.client.ScanContent(ctx, req)
	if err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Scan failed: %v\n", err)
		result.decision = 1 // ALLOW (fail-open)
		result.status = 2   // ERROR
		result.score = 0.0
		result.reason = nil
		C.strcpy((*C.char)(unsafe.Pointer(&result.error_msg[0])),
			C.CString(err.Error()))
		return -1
	}

	// Map proto decision to C enum
	switch resp.Decision {
	case pb.Decision_DECISION_ALLOW:
		result.decision = 1
	case pb.Decision_DECISION_BLOCK:
		result.decision = 2
	default:
		result.decision = 0
	}

	// Map proto status to C enum
	switch resp.Status {
	case pb.Status_STATUS_SUCCESS:
		result.status = 1
	case pb.Status_STATUS_ERROR:
		result.status = 2
	case pb.Status_STATUS_PARTIAL:
		result.status = 3
	default:
		result.status = 0
	}

	result.score = C.float(resp.Score)

	// Allocate reason string (caller must free)
	if resp.Reason != "" {
		result.reason = C.CString(resp.Reason)
	} else {
		result.reason = nil
	}

	result.error_msg[0] = 0

	tk.LogIt(tk.LogDebug, "[NewSecurity] Scan result: decision=%d score=%.2f\n",
		result.decision, resp.Score)

	return 0
}

// llb_newsecurity_health_check - Check server health
//
//export llb_newsecurity_health_check
func llb_newsecurity_health_check() C.int {
	if globalNewSecurityClient == nil || !globalNewSecurityClient.connected {
		return -1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &pb.HealthCheckRequest{
		Service: "newsecurity",
	}

	resp, err := globalNewSecurityClient.client.HealthCheck(ctx, req)
	if err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Health check failed: %v\n", err)
		return -1
	}

	if resp.Status == "SERVING" {
		return 0
	}

	return -1
}

// llb_newsecurity_free_result - Free scan result memory
//
//export llb_newsecurity_free_result
func llb_newsecurity_free_result(result *C.newsecurity_scan_result_t) {
	if result.reason != nil {
		C.free(unsafe.Pointer(result.reason))
		result.reason = nil
	}
}

// llb_newsecurity_close - Close client connection
//
//export llb_newsecurity_close
func llb_newsecurity_close() C.int {
	if globalNewSecurityClient != nil {
		if err := globalNewSecurityClient.Close(); err != nil {
			return -1
		}
	}
	return 0
}
```

---

## REST API Layer

### Step 8: Implement REST API Handlers

**File:** `api/restapi/handler/newsecurity.go`

```go
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 *
 * NewSecurity REST API Handlers
 */
package handler

import (
	"github.com/go-openapi/runtime/middleware"
	"github.com/loxilb-io/loxilb/api/models"
	"github.com/loxilb-io/loxilb/api/restapi/operations"
	"github.com/loxilb-io/loxilb/pkg/newsecurity"
	tk "github.com/loxilb-io/loxilib"
)

// ConfigPostNewSecurityEnable - Enable/disable NewSecurity
func ConfigPostNewSecurityEnable(params operations.PostConfigNewsecurityEnableParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: NewSecurity Enable %s API called by IP: %s\n",
		params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr)

	if params.Attr.Enabled == nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage("enabled field is required")}
	}

	enabled := *params.Attr.Enabled

	cfgMgr := newsecurity.GlobalConfigMgr()
	if cfgMgr == nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage("NewSecurity not initialized")}
	}

	config, err := cfgMgr.GetConfig()
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}

	config.Enabled = enabled

	if err := cfgMgr.UpdateConfig(*config); err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Failed to update config: %v\n", err)
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity] ✓ NewSecurity %s\n",
		map[bool]string{true: "enabled", false: "disabled"}[enabled])
	return &ResultResponse{Result: "Success"}
}

// ConfigPostNewSecurityConfigure - Update configuration
func ConfigPostNewSecurityConfigure(params operations.PostConfigNewsecurityConfigureParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: NewSecurity Configure %s API called by IP: %s\n",
		params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr)

	cfgMgr := newsecurity.GlobalConfigMgr()
	if cfgMgr == nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage("NewSecurity not initialized")}
	}

	config, err := cfgMgr.GetConfig()
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}

	// Update fields from request
	if params.Attr.ServerURL != "" {
		config.ServerURL = params.Attr.ServerURL
	}
	if params.Attr.TimeoutSec != nil {
		config.TimeoutSec = int(*params.Attr.TimeoutSec)
	}
	if params.Attr.FailClosed != nil {
		config.FailClosed = *params.Attr.FailClosed
	}
	if params.Attr.Threshold != nil {
		config.Threshold = float32(*params.Attr.Threshold)
	}

	if err := cfgMgr.UpdateConfig(*config); err != nil {
		tk.LogIt(tk.LogError, "[NewSecurity] Failed to update config: %v\n", err)
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity] ✓ Configuration updated (server=%s, threshold=%.2f)\n",
		config.ServerURL, config.Threshold)
	return &ResultResponse{Result: "Success"}
}

// ConfigGetNewSecurityStatus - Get status
func ConfigGetNewSecurityStatus(params operations.GetConfigNewsecurityStatusParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: NewSecurity Status %s API called by IP: %s\n",
		params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr)

	cfgMgr := newsecurity.GlobalConfigMgr()
	if cfgMgr == nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage("NewSecurity not initialized")}
	}

	config, err := cfgMgr.GetConfig()
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}

	threshold := float64(config.Threshold)
	response := &models.NewSecurityStatusResponse{
		Enabled:       config.Enabled,
		ServerURL:     config.ServerURL,
		TimeoutSec:    int64(config.TimeoutSec),
		FailClosed:    config.FailClosed,
		Threshold:     &threshold,
		ScanRequests:  config.ScanRequests,
		ScanResponses: config.ScanResponses,
	}

	return operations.NewGetConfigNewsecurityStatusOK().WithPayload(response)
}

// ConfigGetNewSecurityStats - Get statistics
func ConfigGetNewSecurityStats(params operations.GetConfigNewsecurityStatsParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: NewSecurity Stats %s API called by IP: %s\n",
		params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr)

	// Get statistics from C layer via loxinet
	stats := GetNewSecurityStats()
	if stats == nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage("NewSecurity not initialized")}
	}

	response := &models.NewSecurityStatsResponse{
		RequestsScanned:      stats.RequestsScanned,
		ThreatsDetected:      stats.ThreatsDetected,
		RequestsBlocked:      stats.RequestsBlocked,
		ScanErrors:           stats.ScanErrors,
		CircuitBreakerOpens:  stats.CircuitBreakerOpens,
		CircuitBreakerRejects: stats.CircuitBreakerRejects,
	}

	return operations.NewGetConfigNewsecurityStatsOK().WithPayload(response)
}
```

---

## Testing and Validation

### Step 9: Create Test gRPC Service

**File:** `3rdparty/newsecurity-service/server.py`

```python
#!/usr/bin/env python3
"""
NewSecurity gRPC Test Server
Implements security scanning service for loxilb integration
"""

import asyncio
import logging
import grpc
from concurrent import futures

import newsecurity_pb2
import newsecurity_pb2_grpc

logging.basicConfig(level=logging.INFO)
LOG = logging.getLogger(__name__)


class SecurityServiceServicer(newsecurity_pb2_grpc.SecurityServiceServicer):
    """Security service implementation"""

    async def ScanContent(self, request, context):
        """Scan content for policy violations"""
        LOG.info(f"[Scan] Content length: {len(request.content)} bytes")

        # Simple demo logic - check for banned words
        banned_words = ["badword", "offensive", "spam"]
        content_lower = request.content.lower()

        violations = []
        for word in banned_words:
            if word in content_lower:
                start = content_lower.find(word)
                violations.append(newsecurity_pb2.Violation(
                    type=f"banned_word_{word}",
                    confidence=0.95,
                    start_pos=start,
                    end_pos=start + len(word),
                    matched_text=word
                ))

        # Determine decision
        if violations:
            decision = newsecurity_pb2.DECISION_BLOCK
            score = 0.95
            reason = f"Detected {len(violations)} violation(s)"
        else:
            decision = newsecurity_pb2.DECISION_ALLOW
            score = 0.0
            reason = "No violations detected"

        response = newsecurity_pb2.ScanResponse(
            decision=decision,
            score=score,
            reason=reason,
            status=newsecurity_pb2.STATUS_SUCCESS,
            violations=violations
        )

        LOG.info(f"[Scan] Decision: {decision}, Score: {score}")
        return response

    async def HealthCheck(self, request, context):
        """Health check"""
        return newsecurity_pb2.HealthCheckResponse(
            status="SERVING",
            message="NewSecurity service is healthy"
        )


async def serve(port=50053):
    """Start gRPC server"""
    server = grpc.aio.server(
        futures.ThreadPoolExecutor(max_workers=10),
        options=[
            ("grpc.max_send_message_length", 10 * 1024 * 1024),
            ("grpc.max_receive_message_length", 10 * 1024 * 1024),
        ],
    )

    newsecurity_pb2_grpc.add_SecurityServiceServicer_to_server(
        SecurityServiceServicer(), server
    )

    server.add_insecure_port(f"[::]:{port}")
    await server.start()
    LOG.info(f"[Server] NewSecurity gRPC server started on port {port}")

    try:
        await server.wait_for_termination()
    except KeyboardInterrupt:
        LOG.info("[Server] Shutting down...")
        await server.stop(grace=5)


if __name__ == "__main__":
    asyncio.run(serve())
```

### Step 10: Integration Testing

**Test Script:** `scripts/test_newsecurity_integration.sh`

```bash
#!/bin/bash
# Integration test for NewSecurity module

set -e

echo "=== NewSecurity Integration Test ==="

# 1. Start test gRPC service
echo "[1] Starting gRPC test service..."
cd 3rdparty/newsecurity-service
python3 server.py &
GRPC_PID=$!
sleep 2

# 2. Initialize config
echo "[2] Initializing configuration..."
curl -X POST http://localhost:11111/config/newsecurity/enable \
  -H "Content-Type: application/json" \
  -d '{"enabled": true}'

# 3. Configure settings
echo "[3] Configuring settings..."
curl -X POST http://localhost:11111/config/newsecurity/configure \
  -H "Content-Type: application/json" \
  -d '{
    "server_url": "localhost:50053",
    "timeout_sec": 10,
    "fail_closed": false,
    "threshold": 0.8
  }'

# 4. Check status
echo "[4] Checking status..."
curl -X GET http://localhost:11111/config/newsecurity/status

# 5. Send test requests
echo "[5] Sending test requests..."

# Clean request (should ALLOW)
curl -X POST http://localhost:8080/api/test \
  -H "Content-Type: text/plain" \
  -d "This is a clean request"

# Malicious request (should BLOCK)
curl -X POST http://localhost:8080/api/test \
  -H "Content-Type: text/plain" \
  -d "This contains badword content"

# 6. Check statistics
echo "[6] Checking statistics..."
curl -X GET http://localhost:11111/config/newsecurity/stats

# 7. Cleanup
echo "[7] Cleanup..."
kill $GRPC_PID

echo "=== Test Complete ==="
```

---

## Common Pitfalls

### Pitfall 1: Forgetting Version Increment

**Problem:** Config updates don't trigger reload.

**Solution:** Always increment `config_version` in Go's `UpdateConfig()`:

```go
nscm.config.config_version++
nscm.config.last_update_ts = C.uint64_t(time.Now().Unix())
```

### Pitfall 2: Memory Leaks in CGO

**Problem:** Strings allocated with `C.CString()` are never freed.

**Solution:** Always free CGO-allocated strings:

```go
cStr := C.CString(cfg.ServerURL)
defer C.free(unsafe.Pointer(cStr))
```

**And in C layer:**

```c
if (result->reason != nil) {
    llb_newsecurity_free_result(result);
}
```

### Pitfall 3: Circuit Breaker Not Tested

**Problem:** Circuit breaker opens unexpectedly in production.

**Solution:** Test circuit breaker behavior:

```bash
# Simulate service failure
pkill -9 newsecurity-service

# Send requests (should trigger circuit breaker)
for i in {1..10}; do
  curl http://localhost:8080/api/test -d "test"
done

# Check circuit breaker state
curl http://localhost:11111/config/newsecurity/stats | jq .circuit_breaker_opens
```

### Pitfall 4: File Descriptor Leaks

**Problem:** `/dev/shm` file descriptors not closed.

**Solution:** Always call cleanup functions:

```c
// In process shutdown
newsecurity_config_cleanup();
```

### Pitfall 5: Race Conditions in Hot-Reload

**Problem:** Config reload happens during request processing.

**Solution:** Use atomic operations and local copies:

```c
// Read version atomically
uint64_t current_version = shm_config->config_version;

// Copy entire struct before processing
memcpy(&local_config, shm_config, sizeof(newsecurity_config_shm_t));

// Use local_config for processing
```

---

## Checklist

### Before Going Live

- [ ] All configuration fields have defaults
- [ ] Circuit breaker thresholds tested
- [ ] Memory leaks checked (valgrind)
- [ ] gRPC connection pooling configured
- [ ] Hot-reload verified (no restarts needed)
- [ ] Error handling tested (service down, network error)
- [ ] Statistics exported to Prometheus
- [ ] REST API documented in Swagger
- [ ] Integration tests passing
- [ ] Load testing completed (>1000 RPS)

---

## Performance Tuning

### Configuration Parameters

```yaml
# Recommended production settings
enabled: true
server_url: "newsecurity-service.prod.svc.cluster.local:50053"
timeout_sec: 5           # Aggressive timeout
fail_closed: false       # Fail-open for availability
threshold: 0.9           # High confidence threshold

# Circuit breaker (prevent cascading failures)
circuit_breaker_threshold: 10          # Open after 10 failures
circuit_breaker_timeout_sec: 30        # Fast recovery
circuit_breaker_success_threshold: 5   # Require 5 successes

# Scanning scope
scan_requests: true
scan_responses: false    # Disable for performance
max_body_size: 65536     # 64KB limit
```

### gRPC Optimization

```go
// In newsecurity.go connect()
grpc.WithKeepaliveParams(keepalive.ClientParameters{
    Time:                30 * time.Second,  // Reduce keepalive frequency
    Timeout:             5 * time.Second,   // Fast failure detection
    PermitWithoutStream: false,             // Save bandwidth
}),
grpc.WithDefaultCallOptions(
    grpc.MaxCallRecvMsgSize(10*1024*1024), // 10MB max
    grpc.MaxCallSendMsgSize(10*1024*1024),
),
```

---

## Next Steps

1. Review Part 1 and Part 2 together
2. Adapt code templates to your specific use case
3. Implement gRPC service logic in Python/Go
4. Test hot-reload functionality
5. Load test with realistic traffic
6. Deploy to production

**Need help?** Reference the Presidio and LlamaFirewall implementations in the codebase.
