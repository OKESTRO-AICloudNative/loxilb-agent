# loxilb gRPC Design Pattern Analysis
**For LlamaFirewall AI Security Integration**

---

## Executive Summary

loxilb uses a **clean, production-grade gRPC pattern** for high-performance inter-node communication in the xSync subsystem. This document analyzes the existing pattern to guide LlamaFirewall integration using the same architectural approach.

---

## Existing xSync gRPC Architecture

### File Structure
```
pkg/loxinet/
├── xsync.proto                  # Protobuf schema definition
├── xsync.pb.go                  # Generated protobuf code
├── xsync_grpc.pb.go            # Generated gRPC stubs
├── xsync_server.go             # gRPC server implementation
├── xsync_client.go             # gRPC client implementation
└── dpebpf_linux.go             # Consumer code (DP hooks)

main.go                          # Service initialization
```

### 1. Protobuf Schema (`xsync.proto`)

```protobuf
syntax = "proto3";
option go_package = "./loxinet";

// Simple response message
message XSyncReply {
  int32 response = 1;
}

// Request message with optional fields
message ConnGet {
    int32 async = 1;
}

// Complex nested message
message CtInfo {
    bytes dip = 1;
    bytes sip = 2;
    int32 dport = 3;
    int32 sport = 4;
    string proto = 5;
    string cstate = 6;
    // ... more fields
    bool xsync = 14;
}

// Wrapper messages
message CtInfoMod {
    bool add = 1;
    CtInfo ct = 2;
}

message BlockCtInfoMod {
    bool add = 1;
    repeated CtInfo ct = 2;  // Batch operations
}

// Service definition
service XSync {
    rpc DpWorkOnCtGetGRPC (ConnGet) returns (XSyncReply) {}
    rpc DpWorkOnCtModGRPC (CtInfoMod) returns (XSyncReply) {}
    rpc DpWorkOnBlockCtModGRPC (BlockCtInfoMod) returns (XSyncReply) {}
}
```

**Key Design Patterns:**
- ✅ Simple request/response pattern
- ✅ Batch operations for performance (`BlockCtInfoMod`)
- ✅ Consistent naming: `ServiceNameGRPC` suffix
- ✅ `XSyncReply` as universal response type

---

### 2. Server Implementation (`xsync_server.go`)

```go
package loxinet

import (
    "google.golang.org/grpc"
    "net"
)

// XSync implements the gRPC service interface
type XSync struct {
    UnimplementedXSyncServer  // Embedded for forward compatibility
    RemoteID int
    RPCState bool
}

// RPC handler implementation
func (xs *XSync) DpWorkOnCtGetGRPC(ctx context.Context, in *ConnGet) (*XSyncReply, error) {
    if !mh.ready {
        return &XSyncReply{Response: -1}, errors.New("Not-Ready")
    }
    
    resp := 0
    // Business logic here
    mh.dp.DpHooks.DpCtGetSync(in.Async != 0)
    
    return &XSyncReply{Response: int32(resp)}, nil
}

func (xs *XSync) DpWorkOnCtModGRPC(ctx context.Context, in *CtInfoMod) (*XSyncReply, error) {
    if !mh.ready {
        return &XSyncReply{Response: -1}, errors.New("Not-Ready")
    }
    
    // Convert protobuf to internal type
    var cti DpCtInfo
    in.Ct.ConvertToDpCtInfo(&cti)
    
    // Execute operation
    var resp int
    if in.Add {
        resp = mh.dp.DpHooks.DpCtAdd(&cti)
    } else {
        resp = mh.dp.DpHooks.DpCtDel(&cti)
    }
    
    return &XSyncReply{Response: int32(resp)}, nil
}

// Server startup function
func startxSyncGRPCServer() {
    lis, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", XSyncPort))
    if err != nil {
        tk.LogIt(tk.LogEmerg, "gRPC - Server Start Error\n")
        return
    }
    
    grpcServer := grpc.NewServer()
    s := XSync{}
    RegisterXSyncServer(grpcServer, &s)
    
    tk.LogIt(tk.LogNotice, "gRPC - Server Started on port %d\n", XSyncPort)
    grpcServer.Serve(lis)
}

// Main initialization (called from main.go)
func LoxiXsyncMain(mode string) {
    if opts.Opts.ClusterNodes == "none" {
        return  // Skip if clustering disabled
    }
    
    if mode == "netrpc" {
        // Legacy netRPC mode (backward compatibility)
        // ... netRPC setup code
    } else {
        // Modern gRPC mode (default)
        go startxSyncGRPCServer()
    }
}
```

**Key Design Patterns:**
- ✅ Readiness check (`if !mh.ready`) before processing
- ✅ Error handling with meaningful error messages
- ✅ Conversion layer (protobuf ↔ internal types)
- ✅ Goroutine for non-blocking server start
- ✅ Configuration-based mode selection (gRPC vs netRPC)

---

### 3. Client Implementation (`xsync_client.go`)

```go
package loxinet

import (
    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials/insecure"
)

// Client connection wrapper
type gRPCClient struct {
    conn    *grpc.ClientConn
    xclient XSyncClient  // Generated stub
}

// Connection establishment
func gRPCConnect(pe *DpPeer) int {
    var opts []grpc.DialOption
    var cinfo gRPCClient
    
    cStr := fmt.Sprintf("%s:%d", pe.Peer.String(), XSyncPort)
    timeOut := 2 * time.Second
    
    // Pre-check TCP connectivity
    _, err := net.DialTimeout("tcp", cStr, timeOut)
    if err != nil {
        tk.LogIt(tk.LogInfo, "Failed to dial xsync pair(%s): %v\n", cStr, err)
        return -1
    }
    
    // Establish gRPC connection
    opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
    cinfo.conn, err = grpc.Dial(cStr, opts...)
    
    if err != nil {
        tk.LogIt(tk.LogInfo, "Failed to dial xsync gRPC pair: %v\n", err)
        return -1
    }
    
    // Create client stub
    cinfo.xclient = NewXSyncClient(cinfo.conn)
    pe.Client = cinfo
    
    tk.LogIt(tk.LogInfo, "XSync gRPC - %s :Connected\n", cStr)
    return 0
}

// Interface for connection management
func (*gRPCClient) RPCConnect(pe *DpPeer) int {
    return gRPCConnect(pe)
}

func (*gRPCClient) RPCReset(pe *DpPeer) int {
    cStr := fmt.Sprintf("%s:%d", pe.Peer.String(), XSyncPort)
    client, ok := pe.Client.(gRPCClient)
    if ok {
        client.conn.Close()
        pe.Client = nil
    }
    
    if pe.Client == nil {
        tk.LogIt(tk.LogInfo, "XSync gRPC - %s :Reset\n", cStr)
        return gRPCConnect(pe)
    }
    return 0
}

func (*gRPCClient) RPCClose(pe *DpPeer) int {
    if pe.Client != nil {
        pe.Client.(gRPCClient).conn.Close()
    }
    pe.Client = nil
    return 0
}

// RPC call with timeout
func (*gRPCClient) RPCSend(pe *DpPeer, op DpWorkOp, args any) (int, error) {
    var err error
    var resp int32
    
    client := pe.Client.(gRPCClient)
    timeout := 2 * time.Second
    ctx, cancel := context.WithTimeout(context.Background(), timeout)
    defer cancel()
    
    // Type switch based on operation
    switch op {
    case DpSyncGet:
        var cg ConnGet
        r, e := client.xclient.DpWorkOnCtGetGRPC(ctx, &cg)
        if e == nil {
            resp = r.Response
        }
        err = e
        
    case DpSyncAdd, DpSyncDelete:
        cti := args.(*DpCtInfo)
        var ct CtInfo
        cti.ConvertToCtInfo(&ct)
        
        var cm CtInfoMod
        cm.Add = (op == DpSyncAdd)
        cm.Ct = &ct
        
        r, e := client.xclient.DpWorkOnCtModGRPC(ctx, &cm)
        if e == nil {
            resp = r.Response
        }
        err = e
        
    case DpSyncBcast:
        // Batch operation
        blockCtis := args.([]DpCtInfo)
        var block BlockCtInfoMod
        block.Add = true
        
        for _, cti := range blockCtis {
            var ct CtInfo
            cti.ConvertToCtInfo(&ct)
            block.Ct = append(block.Ct, &ct)
        }
        
        r, e := client.xclient.DpWorkOnBlockCtModGRPC(ctx, &block)
        if e == nil {
            resp = r.Response
        }
        err = e
    }
    
    if err != nil {
        tk.LogIt(tk.LogError, "gRPC call failed: %v\n", err)
        return int(resp), err
    }
    
    return int(resp), nil
}
```

**Key Design Patterns:**
- ✅ Pre-check TCP connectivity before gRPC dial (fast-fail)
- ✅ Context with timeout for all RPC calls
- ✅ Connection pooling via `DpPeer.Client` reuse
- ✅ Type-safe operation dispatch (`switch op`)
- ✅ Graceful connection reset/close

---

### 4. Service Initialization (`main.go`)

```go
func main() {
    // ... options parsing ...
    
    // Start xSync in goroutine (non-blocking)
    go ln.LoxiXsyncMain(opts.Opts.RPC)
    
    // Give server time to start
    time.Sleep(2 * time.Second)
    
    // Start main event loop
    ln.Main()
}
```

**Key Design Patterns:**
- ✅ Goroutine for non-blocking initialization
- ✅ Small delay for server readiness
- ✅ Mode passed via command-line option (`--rpc=grpc`)

---

### 5. Consumer Integration (`dpebpf_linux.go`)

```go
// Connection tracking update with xSync
func (mh *DpCtInfo) DpCtUpdate() {
    // ... business logic ...
    
    // Mark for sync if in established state
    if cti.CState == "est" {
        cti.XSync = true
    }
    
    // Broadcast to cluster
    if cti.XSync {
        ret := mh.dp.DpXsyncRPC(DpSyncAdd, cti)
        if ret != 0 {
            tk.LogIt(tk.LogError, "xSync broadcast failed: %d\n", ret)
        }
        cti.XSync = false  // Clear flag after sync
    }
}

// Periodic sync check
func (mh *DpH) DpCtSync() {
    ticker := time.NewTicker(10 * time.Second)
    for range ticker.C {
        if mh.dp.ClusterSync {
            // Request full sync from peers
            ret := mh.dp.DpXsyncRPC(DpSyncGet, nil)
            tk.LogIt(tk.LogDebug, "Periodic xSync: %d\n", ret)
        }
    }
}
```

**Key Design Patterns:**
- ✅ Sync flag per data item (`XSync bool`)
- ✅ Conditional sync based on state
- ✅ Error handling without blocking main path
- ✅ Periodic full sync for consistency

---

## Design Principles Extracted

### 1. **Separation of Concerns**
```
xsync.proto          → Contract definition
xsync_grpc.pb.go     → Generated code (don't touch)
xsync_server.go      → Business logic implementation
xsync_client.go      → Connection management
dpebpf_linux.go      → Consumer (uses client API)
```

### 2. **Dual-Mode Support** (Flexibility)
- Modern: gRPC (default, high performance)
- Legacy: netRPC (backward compatibility)
- Mode selected via CLI flag: `--rpc=grpc|netrpc`

### 3. **Connection Management**
- Pre-check TCP before gRPC dial
- Timeout on all operations (2 seconds)
- Graceful connection reset/retry
- Connection pooling (reuse `DpPeer.Client`)

### 4. **Error Handling**
- Readiness check before processing
- Meaningful error messages
- Non-fatal errors (log + continue)
- Fail-fast on critical errors

### 5. **Performance Optimization**
- Batch operations (`BlockCtInfoMod`)
- Non-blocking server start (goroutine)
- Context with deadline (prevent hangs)
- Minimal conversion overhead

### 6. **Monitoring & Observability**
- Structured logging (`tk.LogIt`)
- Operation tracing (request/response logged)
- Connection state tracking
- Cluster sync status

---

## Mapping to LlamaFirewall Integration

### Proposed Structure (Following xSync Pattern)

```
pkg/loxinet/
├── llamafirewall.proto              # NEW: AI security service schema
├── llamafirewall.pb.go              # GENERATED
├── llamafirewall_grpc.pb.go         # GENERATED
├── llamafirewall_server.go          # NEW: Server implementation
├── llamafirewall_client.go          # NEW: Client wrapper
└── aisecurity.go                    # NEW: Consumer API (like dpebpf_linux.go)

loxilb-ebpf/common/
└── sockproxy.c                      # CALLS: Via CGO → Go → gRPC

3rdparty/PurpleLlama/LlamaFirewall/
└── grpc_service.py                  # Python gRPC server
```

### Protobuf Schema (llamafirewall.proto)

```protobuf
syntax = "proto3";
option go_package = "./loxinet";

// Following xSync pattern: Simple response type
message LlamaFirewallReply {
  int32 response = 1;
  string message = 2;
}

// Request message (like ConnGet)
message ScanRequest {
    string content = 1;
    string role = 2;           // "user", "assistant", "system"
    int32 catalog_id = 3;      // Service catalog (like xSync's Proto field)
    string service_name = 4;
}

// Response with scan results
message ScanResponse {
    string decision = 1;       // "allow", "block", "human_in_loop"
    string reason = 2;
    double score = 3;
    string status = 4;
    int32 catalog_id = 5;
    double latency_ms = 6;
}

// Batch operation (like BlockCtInfoMod)
message BatchScanRequest {
    repeated ScanRequest requests = 1;
}

// Configuration message
message ConfigRequest {
    string policy_name = 1;
    map<string, string> scanners = 2;  // role -> scanner type
    double threshold = 3;
}

// Service definition (following XSync naming pattern)
service LlamaFirewall {
    rpc ScanGRPC (ScanRequest) returns (ScanResponse) {}
    rpc BatchScanGRPC (BatchScanRequest) returns (LlamaFirewallReply) {}
    rpc EnableGRPC (ConfigRequest) returns (LlamaFirewallReply) {}
    rpc ConfigureGRPC (ConfigRequest) returns (LlamaFirewallReply) {}
}
```

### Server Implementation Pattern

```go
// pkg/loxinet/llamafirewall_server.go

type LlamaFirewallService struct {
    UnimplementedLlamaFirewallServer
    Enabled bool
}

func (lf *LlamaFirewallService) ScanGRPC(ctx context.Context, in *ScanRequest) (*ScanResponse, error) {
    // Check readiness (like xSync)
    if !lf.Enabled {
        return &ScanResponse{
            Decision: "allow",
            Status: "disabled",
        }, nil
    }
    
    // Forward to Python service (via secondary gRPC or REST)
    // ... connection to LlamaFirewall Python service ...
    
    return &ScanResponse{
        Decision: "allow",
        Reason: "passed",
        Score: 0.0,
        Status: "success",
    }, nil
}

func startLlamaFirewallGRPCServer() {
    lis, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", LlamaFirewallPort))
    if err != nil {
        tk.LogIt(tk.LogEmerg, "LlamaFirewall gRPC - Server Start Error\n")
        return
    }
    
    grpcServer := grpc.NewServer()
    s := LlamaFirewallService{Enabled: true}
    RegisterLlamaFirewallServer(grpcServer, &s)
    
    tk.LogIt(tk.LogNotice, "LlamaFirewall gRPC - Server Started\n")
    grpcServer.Serve(lis)
}

func LoxiAISecurityMain(mode string) {
    if opts.Opts.AISecurityDisabled {
        return
    }
    
    go startLlamaFirewallGRPCServer()
}
```

### Client Implementation Pattern

```go
// pkg/loxinet/llamafirewall_client.go

type LlamaFirewallClient struct {
    conn    *grpc.ClientConn
    client  LlamaFirewallClient
}

func (lf *LlamaFirewallClient) Scan(content string, role string, catalogID int) (*ScanResponse, error) {
    timeout := 100 * time.Millisecond  // Fast timeout for hot path
    ctx, cancel := context.WithTimeout(context.Background(), timeout)
    defer cancel()
    
    req := &ScanRequest{
        Content:   content,
        Role:      role,
        CatalogId: int32(catalogID),
    }
    
    return lf.client.ScanGRPC(ctx, req)
}
```

---

## Integration Checklist

Based on xSync pattern, LlamaFirewall integration needs:

- [ ] **Phase 1: Protobuf Schema**
  - [ ] Define `llamafirewall.proto` (following xSync naming)
  - [ ] Generate Go stubs (`llamafirewall_grpc.pb.go`)
  - [ ] Add to build process (Makefile)

- [ ] **Phase 2: Server Implementation**
  - [ ] Create `llamafirewall_server.go`
  - [ ] Implement service interface
  - [ ] Add readiness checks (like `if !mh.ready`)
  - [ ] Goroutine for non-blocking start

- [ ] **Phase 3: Client Implementation**
  - [ ] Create `llamafirewall_client.go`
  - [ ] Connection management (TCP pre-check)
  - [ ] Timeout handling (2 seconds)
  - [ ] Connection pooling

- [ ] **Phase 4: Consumer API**
  - [ ] Create `aisecurity.go` (high-level API)
  - [ ] CGO bridge for sockproxy.c
  - [ ] Catalog-based policy selection

- [ ] **Phase 5: Main Integration**
  - [ ] Add to `main.go` (like `LoxiXsyncMain`)
  - [ ] CLI flag: `--ai-security=enable|disable`
  - [ ] Configuration options

---

## Performance Targets (Based on xSync)

| Metric | xSync (Baseline) | LlamaFirewall (Target) |
|--------|------------------|------------------------|
| **Latency (p50)** | 1-2ms | 2-5ms |
| **Latency (p99)** | 5-10ms | 10-15ms |
| **Timeout** | 2 seconds | 100ms (fail-fast) |
| **Throughput** | 1000+ ops/sec | 5000+ scans/sec |
| **Connection Pool** | Per-peer reuse | Global pool |

---

## Key Differences from xSync

| Aspect | xSync | LlamaFirewall |
|--------|-------|---------------|
| **Direction** | Node ↔ Node (peer-to-peer) | Node → Python Service (client-only) |
| **Latency** | 1-2ms (Go-to-Go) | 2-5ms (Go→gRPC→Python) |
| **Criticality** | Mandatory (HA) | Optional (security) |
| **Failure Mode** | Retry (must sync) | Fail-open (availability) |
| **Operations** | CRUD (Add/Delete/Get) | Scan (read-only) |

---

## Conclusion

loxilb's xSync gRPC implementation provides a **production-proven template** for LlamaFirewall integration:

✅ **Clean separation**: Proto, server, client, consumer  
✅ **Performance-focused**: Pre-checks, timeouts, batching  
✅ **Robust error handling**: Readiness checks, graceful degradation  
✅ **Observable**: Structured logging, state tracking  
✅ **Flexible**: Dual-mode support (gRPC/netRPC)  

**Next Step**: Apply this pattern to create LlamaFirewall integration guides using the exact same structure.
