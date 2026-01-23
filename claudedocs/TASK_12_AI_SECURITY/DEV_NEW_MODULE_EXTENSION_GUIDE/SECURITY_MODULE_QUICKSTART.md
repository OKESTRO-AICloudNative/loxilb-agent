# Security Module Integration - Quick Start Guide

**30-Minute Template for Adding New Security Modules**

---

## Prerequisites Checklist

```bash
✓ Go 1.23.0+ installed
✓ GCC 11+ installed
✓ protoc installed (brew install protobuf on macOS)
✓ Go protobuf tools installed:
  go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
  go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

---

## Step 1: Define Your Module (2 minutes)

**Replace `NEWSECURITY` with your module name throughout this guide.**

Example: `contentfilter`, `malwarescan`, `threatintel`

**Module Configuration:**

| Field | Value |
|-------|-------|
| Module Name | `newsecurity` |
| Default Port | `50053` (increment from last module) |
| Purpose | Describe what your module does |
| Shared Memory Path | `/dev/shm/loxilb_newsecurity_config` |

---

## Step 2: Copy Template Files (5 minutes)

```bash
# Set your module name
MODULE="newsecurity"

# Create directories
mkdir -p pkg/${MODULE}
mkdir -p pkg/loxinet/${MODULE}_pb
mkdir -p 3rdparty/${MODULE}-service/proto

# Copy configuration template
cp loxilb-ebpf/common/llamafirewall_config.h \
   loxilb-ebpf/common/${MODULE}_config.h

cp loxilb-ebpf/common/llamafirewall_config.c \
   loxilb-ebpf/common/${MODULE}_config.c

# Copy C bridge template
cp loxilb-ebpf/common/sockproxy_llamafirewall.h \
   loxilb-ebpf/common/sockproxy_${MODULE}.h

cp loxilb-ebpf/common/sockproxy_llamafirewall.c \
   loxilb-ebpf/common/sockproxy_${MODULE}.c

# Copy Go config template
cp pkg/llamafirewall/config.go \
   pkg/${MODULE}/config.go

# Copy Go bridge template
cp pkg/loxinet/ai_security.go \
   pkg/loxinet/${MODULE}.go

# Copy REST API template
cp api/restapi/handler/llamafirewall.go \
   api/restapi/handler/${MODULE}.go
```

---

## Step 3: Find and Replace (3 minutes)

**Use your editor's find-and-replace across all copied files:**

| Find | Replace |
|------|---------|
| `llamafirewall` | `newsecurity` |
| `LlamaFirewall` | `NewSecurity` |
| `LLAMAFIREWALL` | `NEWSECURITY` |
| `50052` | `50053` (or your port) |
| `/dev/shm/loxilb_llamafirewall_config` | `/dev/shm/loxilb_newsecurity_config` |

**Example using sed (macOS):**

```bash
# Replace in header files
sed -i '' 's/llamafirewall/newsecurity/g' loxilb-ebpf/common/newsecurity_config.h
sed -i '' 's/LlamaFirewall/NewSecurity/g' loxilb-ebpf/common/newsecurity_config.h
sed -i '' 's/LLAMAFIREWALL/NEWSECURITY/g' loxilb-ebpf/common/newsecurity_config.h

# Repeat for all copied files
```

---

## Step 4: Define Protocol (5 minutes)

**File:** `3rdparty/newsecurity-service/proto/newsecurity.proto`

```protobuf
syntax = "proto3";

package newsecurity;

option go_package = "github.com/loxilb-io/loxilb/pkg/loxinet/newsecurity_pb";

service SecurityService {
  rpc ScanContent(ScanRequest) returns (ScanResponse);
  rpc HealthCheck(HealthCheckRequest) returns (HealthCheckResponse);
}

message ScanRequest {
  string content = 1;
  map<string, string> metadata = 2;
}

message ScanResponse {
  Decision decision = 1;
  float score = 2;
  string reason = 3;
  Status status = 4;
}

enum Decision {
  DECISION_UNSPECIFIED = 0;
  DECISION_ALLOW = 1;
  DECISION_BLOCK = 2;
}

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_SUCCESS = 1;
  STATUS_ERROR = 2;
}

message HealthCheckRequest {
  string service = 1;
}

message HealthCheckResponse {
  string status = 1;
  string message = 2;
}
```

**Generate Go code:**

```bash
cd 3rdparty/newsecurity-service

# Generate
protoc --go_out=. --go_opt=paths=source_relative \
       --go-grpc_out=. --go-grpc_opt=paths=source_relative \
       proto/newsecurity.proto

# Copy to loxilb
cp proto/*.pb.go ../../pkg/loxinet/newsecurity_pb/
```

---

## Step 5: Create Test Server (5 minutes)

**File:** `3rdparty/newsecurity-service/server.py`

```python
#!/usr/bin/env python3
import asyncio
import logging
import grpc
from concurrent import futures
import newsecurity_pb2
import newsecurity_pb2_grpc

logging.basicConfig(level=logging.INFO)
LOG = logging.getLogger(__name__)

class SecurityServiceServicer(newsecurity_pb2_grpc.SecurityServiceServicer):
    async def ScanContent(self, request, context):
        LOG.info(f"Scanning {len(request.content)} bytes")
        
        # TODO: Add your security logic here
        # Example: Simple keyword detection
        if "badword" in request.content.lower():
            return newsecurity_pb2.ScanResponse(
                decision=newsecurity_pb2.DECISION_BLOCK,
                score=0.95,
                reason="Banned keyword detected",
                status=newsecurity_pb2.STATUS_SUCCESS
            )
        
        return newsecurity_pb2.ScanResponse(
            decision=newsecurity_pb2.DECISION_ALLOW,
            score=0.0,
            reason="No threats detected",
            status=newsecurity_pb2.STATUS_SUCCESS
        )
    
    async def HealthCheck(self, request, context):
        return newsecurity_pb2.HealthCheckResponse(
            status="SERVING",
            message="Healthy"
        )

async def serve(port=50053):
    server = grpc.aio.server(futures.ThreadPoolExecutor(max_workers=10))
    newsecurity_pb2_grpc.add_SecurityServiceServicer_to_server(
        SecurityServiceServicer(), server
    )
    server.add_insecure_port(f"[::]:{port}")
    await server.start()
    LOG.info(f"Server started on port {port}")
    await server.wait_for_termination()

if __name__ == "__main__":
    asyncio.run(serve())
```

**Install dependencies:**

```bash
cd 3rdparty/newsecurity-service
pip3 install grpcio grpcio-tools
python3 -m grpc_tools.protoc -I proto --python_out=. --grpc_python_out=. proto/newsecurity.proto
```

---

## Step 6: Update Build System (3 minutes)

**File:** `Makefile`

Add your module to build flags:

```makefile
# Add after existing HAVE_* flags
ifdef HAVE_NEWSECURITY
CFLAGS += -DHAVE_NEWSECURITY
endif
```

**File:** `loxilb-ebpf/common/sockproxy.c`

Add includes at top:

```c
#ifdef HAVE_NEWSECURITY
#include "newsecurity_config.h"
#include "sockproxy_newsecurity.h"
#endif
```

Add initialization in main:

```c
#ifdef HAVE_NEWSECURITY
    if (newsecurity_config_init() == 0) {
        if (newsecurity_config_is_enabled()) {
            newsecurity_config_shm_t *cfg = newsecurity_config_get();
            sockproxy_newsecurity_init(cfg->server_url);
        }
    }
#endif
```

---

## Step 7: Build and Test (5 minutes)

```bash
# 1. Build with your module
HAVE_NEWSECURITY=1 make build

# 2. Start test gRPC service
cd 3rdparty/newsecurity-service
python3 server.py &
GRPC_PID=$!
cd ../..

# 3. Start loxilb
./loxilb &
LOXILB_PID=$!
sleep 2

# 4. Enable via API
curl -X POST http://localhost:11111/config/newsecurity/enable \
  -H "Content-Type: application/json" \
  -d '{"enabled": true}'

# 5. Configure
curl -X POST http://localhost:11111/config/newsecurity/configure \
  -H "Content-Type: application/json" \
  -d '{
    "server_url": "localhost:50053",
    "timeout_sec": 10,
    "fail_closed": false,
    "threshold": 0.8
  }'

# 6. Test request (clean)
curl -X POST http://localhost:8080/api/test \
  -d "Clean request content"

# 7. Test request (blocked)
curl -X POST http://localhost:8080/api/test \
  -d "Request with badword content"

# 8. Check stats
curl http://localhost:11111/config/newsecurity/stats

# 9. Cleanup
kill $GRPC_PID $LOXILB_PID
```

---

## Step 8: Verify Hot-Reload (2 minutes)

```bash
# 1. Change configuration
curl -X POST http://localhost:11111/config/newsecurity/configure \
  -d '{"threshold": 0.5}'

# 2. Check logs - should see:
# [NewSecurity-Config] ♻️ Reloaded configuration: version=2

# 3. Verify new threshold applied
curl http://localhost:11111/config/newsecurity/status | jq .threshold
```

---

## Common Issues

### Issue 1: gRPC Service Not Responding

```bash
# Check if service is running
lsof -i :50053

# Test connection
grpcurl -plaintext localhost:50053 list

# Check logs
tail -f /var/log/loxilb.log | grep NewSecurity
```

### Issue 2: Shared Memory Not Found

```bash
# Check if file exists
ls -l /dev/shm/loxilb_newsecurity_config

# Check permissions
sudo chmod 644 /dev/shm/loxilb_newsecurity_config

# Manually create (for testing)
dd if=/dev/zero of=/dev/shm/loxilb_newsecurity_config bs=1024 count=4
```

### Issue 3: Build Errors

```bash
# Clean build
make clean
HAVE_NEWSECURITY=1 make build

# Check for missing includes
grep -r "newsecurity_config.h" loxilb-ebpf/common/

# Verify CGO exports
go tool cgo pkg/loxinet/newsecurity.go
```

### Issue 4: Circuit Breaker Opens Immediately

```bash
# Check circuit breaker thresholds
curl http://localhost:11111/config/newsecurity/status | jq .circuit_breaker_threshold

# Reset circuit breaker (in newsecurity.go)
# Or restart loxilb
```

---

## Production Checklist

Before deploying to production:

- [ ] Security: Use TLS for gRPC connections
- [ ] Performance: Load test with >1000 RPS
- [ ] Reliability: Test circuit breaker behavior
- [ ] Monitoring: Export metrics to Prometheus
- [ ] Documentation: Update Swagger API docs
- [ ] Testing: Add integration tests to CI/CD
- [ ] Logging: Ensure all errors are logged
- [ ] Config: Set production-ready defaults
- [ ] Deployment: Create Helm chart for gRPC service
- [ ] Alerting: Set up alerts for high error rates

---

## Next Steps

1. ✅ Module integrated and tested locally
2. 📝 Read full guide (Part 1 and Part 2) for details
3. 🔒 Implement your security logic in gRPC service
4. 🧪 Add unit tests and integration tests
5. 📊 Set up Prometheus metrics and dashboards
6. 🚀 Deploy to staging environment
7. ✅ Load test and tune performance
8. 🎉 Deploy to production

---

## Reference Commands

```bash
# Build with module
HAVE_NEWSECURITY=1 make build

# Enable module
curl -X POST localhost:11111/config/newsecurity/enable -d '{"enabled": true}'

# Check status
curl localhost:11111/config/newsecurity/status | jq

# View stats
curl localhost:11111/config/newsecurity/stats | jq

# Update config
curl -X POST localhost:11111/config/newsecurity/configure \
  -d '{"server_url": "new-server:50053", "threshold": 0.9}'

# Health check
curl localhost:11111/config/newsecurity/health

# Disable module
curl -X POST localhost:11111/config/newsecurity/enable -d '{"enabled": false}'
```

---

**Total Time:** ~30 minutes for basic integration

**For advanced features, see:**
- Full Guide Part 1: Configuration Layer Details
- Full Guide Part 2: Go Integration and REST API
- Reference: Presidio and LlamaFirewall implementations
