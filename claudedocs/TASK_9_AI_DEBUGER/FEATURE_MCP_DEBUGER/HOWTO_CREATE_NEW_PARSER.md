# How to Create a New Protocol Parser for LoxiLB HTTP Analyzer

## Overview
This guide shows how to create a new parser for deep inspection of custom protocols (e.g., GraphQL, gRPC, custom REST APIs).

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│ 1. C Dataplane (lxb_catalog.h)                              │
│    Define parser enum constant                               │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│ 2. Go Parser Plugin (pkg/plugins/<protocol>/)               │
│    Implement PayloadParser interface                        │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│ 3. Registration (pkg/loxinet/lxb_ring_consumer.go)          │
│    Register parser with paths and catalog IDs               │
└─────────────────────────────────────────────────────────────┘
```

---

## Step 1: Add Parser Enum to C Code

**File:** `loxilb-ebpf/common/lxb_catalog.h`

```c
/**
 * Parser Type Enumeration
 */
#define LXB_PARSER_GENERIC  0
#define LXB_PARSER_OPENAI   1
#define LXB_PARSER_MCP      2
#define LXB_PARSER_GRAPHQL  3  // Existing
#define LXB_PARSER_MOCK     4
#define LXB_PARSER_GRPC     5  // ← Add new parser here
```

**Why:** This enum is used in catalog configuration to map services to parsers.

---

## Step 2: Create Parser Plugin

### 2.1 Create Package Directory

```bash
mkdir -p pkg/plugins/grpc
```

### 2.2 Create Parser Implementation

**File:** `pkg/plugins/grpc/grpc_parser.go`

```go
/*
 * Copyright (c) 2025 NetLOX Inc
 * SPDX short identifier: BSD-3-Clause
 */

// gRPC Protocol Parser - Deep inspection for gRPC/protobuf APIs
// Supports: Unary calls, streaming, metadata extraction, error codes
package grpc

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"strings"

	tk "github.com/loxilb-io/loxilib"
	"github.com/loxilb-io/loxilb/pkg/parser"
)

// GRPCParser implements PayloadParser for gRPC protocol
type GRPCParser struct {
	enableDebug bool // Set via LOXILB_TRACE_DEBUG env var
}

// NewGRPCParser creates a new gRPC parser with optional debug logging
func NewGRPCParser() *GRPCParser {
	debugEnabled := os.Getenv("LOXILB_TRACE_DEBUG") != ""
	if debugEnabled {
		tk.LogIt(tk.LogDebug, "[GRPCParser] Debug logging enabled\n")
	}
	return &GRPCParser{
		enableDebug: debugEnabled,
	}
}

// Parse implements PayloadParser interface
func (p *GRPCParser) Parse(ctx context.Context, req *parser.ParseRequest) (*parser.ParseResponse, error) {
	if p.enableDebug {
		tk.LogIt(tk.LogDebug, "[GRPCParser] Parsing %s request to %s (%d bytes)\n",
			req.Method, req.Path, len(req.Body))
	}

	attrs := make(map[string]interface{})
	attrs["grpc.body.size"] = len(req.Body)
	attrs["grpc.path"] = req.Path
	attrs["grpc.catalog_id"] = req.CatalogID

	// Extract gRPC method from path
	// Format: /package.Service/Method
	if req.Path != "" {
		parts := strings.Split(strings.TrimPrefix(req.Path, "/"), "/")
		if len(parts) == 2 {
			attrs["grpc.service"] = parts[0]
			attrs["grpc.method"] = parts[1]
		}
	}

	// Check Content-Type header for gRPC variant
	if contentType, ok := req.Headers["content-type"]; ok {
		if strings.Contains(contentType, "application/grpc") {
			attrs["grpc.content_type"] = contentType
			
			// Extract encoding (e.g., grpc+proto, grpc+json)
			if strings.Contains(contentType, "+proto") {
				attrs["grpc.encoding"] = "protobuf"
			} else if strings.Contains(contentType, "+json") {
				attrs["grpc.encoding"] = "json"
			}
		}
	}

	// Parse gRPC message framing
	// Format: [Compressed-Flag:1][Length:4][Data:Length]
	if len(req.Body) >= 5 {
		compressedFlag := req.Body[0]
		messageLen := binary.BigEndian.Uint32(req.Body[1:5])
		
		attrs["grpc.compressed"] = (compressedFlag == 1)
		attrs["grpc.message_length"] = messageLen
		
		if messageLen > 0 && len(req.Body) >= int(5+messageLen) {
			attrs["grpc.has_payload"] = true
			// Note: protobuf parsing would require schema, skip for now
		}
	}

	// Extract gRPC metadata from headers
	for key, value := range req.Headers {
		// gRPC metadata headers start with "grpc-"
		if strings.HasPrefix(key, "grpc-") {
			metaKey := strings.TrimPrefix(key, "grpc-")
			attrs[fmt.Sprintf("grpc.metadata.%s", metaKey)] = value
		}
	}

	if p.enableDebug {
		tk.LogIt(tk.LogDebug, "[GRPCParser] Extracted %d attributes\n", len(attrs))
	}

	return &parser.ParseResponse{
		Attributes: attrs,
	}, nil
}

// Metadata returns gRPC parser information
func (p *GRPCParser) Metadata() parser.PluginMetadata {
	return parser.PluginMetadata{
		Name:        "grpc_v1",
		Version:     "1.0.0",
		Protocol:    "grpc",
		Description: "gRPC protocol parser with message framing and metadata extraction",
		Author:      "LoxiLB Team",
		SupportedPaths: []string{
			"/grpc.health.v1.Health/Check",
			"/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo",
			// Add your gRPC service paths here
		},
		SupportsStreaming: true,
		SupportsRedaction: false,
	}
}

// Validate checks if body is valid gRPC format
func (p *GRPCParser) Validate(body []byte) bool {
	if len(body) < 5 {
		return false
	}
	
	// Check gRPC framing: compressed flag (0 or 1) + 4-byte length
	compressedFlag := body[0]
	if compressedFlag > 1 {
		return false // Invalid compressed flag
	}
	
	messageLen := binary.BigEndian.Uint32(body[1:5])
	expectedLen := int(5 + messageLen)
	
	// Body should be at least the frame header + message length
	return len(body) >= expectedLen
}
```

---

## Step 3: Register Parser

**File:** `pkg/loxinet/lxb_ring_consumer.go`

Add to `registerProductionParsers()`:

```go
func (rc *RingConsumer) registerProductionParsers() {
	// Existing parsers
	openaiParser := openai.NewOpenAIParser()
	mcpParser := mcp.NewMCPParser()
	
	// ← Add new parser here
	grpcParser := grpc.NewGRPCParser()

	// ... existing OpenAI and MCP registrations ...

	// Register gRPC parser for common gRPC paths
	rc.parserRegistry.RegisterPathParser("/grpc.", grpcParser)  // Matches /grpc.*
	rc.parserRegistry.RegisterPathParser("/api/v1/", grpcParser) // Custom gRPC gateway
	
	tk.LogIt(tk.LogInfo, "[RingConsumer] Registered gRPC parser for gRPC paths\n")

	// Catalog-based routing
	const (
		CATALOG_ID_OPENAI = 100
		CATALOG_ID_MCP    = 200
		CATALOG_ID_GRPC   = 300  // ← Add new catalog ID
	)

	rc.parserRegistry.RegisterCatalogParser(CATALOG_ID_OPENAI, openaiParser)
	rc.parserRegistry.RegisterCatalogParser(CATALOG_ID_MCP, mcpParser)
	rc.parserRegistry.RegisterCatalogParser(CATALOG_ID_GRPC, grpcParser)  // ← Register
	
	tk.LogIt(tk.LogInfo, "[RingConsumer] Registered catalog-based parsers (gRPC=%d)\n", CATALOG_ID_GRPC)
}
```

---

## Step 4: Add Import

**File:** `pkg/loxinet/lxb_ring_consumer.go`

```go
import (
	// ... existing imports ...
	"github.com/loxilb-io/loxilb/pkg/plugins/openai"
	"github.com/loxilb-io/loxilb/pkg/plugins/mcp"
	"github.com/loxilb-io/loxilb/pkg/plugins/grpc"  // ← Add import
)
```

---

## Step 5: Create Catalog Configuration

**File:** `/opt/loxilb/catalogs/grpc.yaml` (or mounted volume)

```yaml
trace_type: grpc_api
catalog_id: 300  # Must match CATALOG_ID_GRPC
path_prefix: /grpc.
sample_rate: 100  # 100% sampling
parser: grpc      # Must match parser name in code
tracing_enabled: true
max_body_size: 65536
```

---

## Step 6: Configure Service Mapping

Via REST API or configuration:

```bash
curl -X POST http://loxilb:11111/config/trace/service \
  -H "Content-Type: application/json" \
  -d '{
    "service_ip": "10.10.10.254",
    "service_port": 50051,
    "protocol": "tcp",
    "catalog_id": 300
  }'
```

---

## Step 7: Build and Test

```bash
# Rebuild loxilb
make clean
make build

# Start loxilb
./loxilb

# Send test gRPC request
grpcurl -plaintext -d '{"name": "test"}' \
  10.10.10.254:50051 \
  grpc.health.v1.Health/Check

# Check Jaeger for spans with grpc.* attributes
open http://jaeger:16686
```

---

## Parser Interface Requirements

Every parser MUST implement these three methods:

```go
type PayloadParser interface {
	// Parse extracts attributes from HTTP body
	Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error)
	
	// Metadata returns parser information (called once at startup)
	Metadata() PluginMetadata
	
	// Validate quick format check (should return in <1ms)
	Validate(body []byte) bool
}
```

---

## Parser Naming Conventions

| Component | Convention | Example |
|-----------|-----------|---------|
| **C Enum** | `LXB_PARSER_<NAME>` | `LXB_PARSER_GRPC` |
| **Package** | `pkg/plugins/<protocol>` | `pkg/plugins/grpc` |
| **Parser Struct** | `<Protocol>Parser` | `GRPCParser` |
| **Constructor** | `New<Protocol>Parser()` | `NewGRPCParser()` |
| **Catalog ID** | `CATALOG_ID_<NAME>` | `CATALOG_ID_GRPC` |
| **Attributes** | `<protocol>.<attribute>` | `grpc.method` |

---

## Testing Checklist

- [ ] Parser compiles without errors
- [ ] Parser registered in `registerProductionParsers()`
- [ ] C enum added to `lxb_catalog.h`
- [ ] Catalog configuration created
- [ ] Service mapping configured
- [ ] Test request sent
- [ ] Attributes appear in Jaeger
- [ ] Debug logs enabled (`LOXILB_TRACE_DEBUG=1`)
- [ ] No import cycles

---

## Example Parsers for Reference

- **Simple:** [lxb_mock_parser.go](pkg/loxinet/lxb_mock_parser.go) - JSON parsing
- **Medium:** [mcp_parser.go](pkg/plugins/mcp/mcp_parser.go) - JSON-RPC protocol
- **Complex:** [openai_parser.go](pkg/plugins/openai/openai_parser.go) - API with streaming

---

## Troubleshooting

**Problem:** Import cycle error  
**Solution:** Parsers must import `pkg/parser`, NOT `pkg/loxinet`

**Problem:** Parser not called  
**Solution:** Check path prefix matches service URL, verify catalog ID mapping

**Problem:** No attributes in Jaeger  
**Solution:** Enable debug logs, check `Parse()` returns non-nil attributes

**Problem:** Compilation error "undefined: grpc"  
**Solution:** Add import to `lxb_ring_consumer.go`

---

## Summary

1. **C Code:** Add enum to `lxb_catalog.h` (`#define LXB_PARSER_GRPC 5`)
2. **Go Plugin:** Create `pkg/plugins/grpc/grpc_parser.go` implementing `PayloadParser`
3. **Registration:** Add to `registerProductionParsers()` with paths and catalog ID
4. **Configuration:** Create catalog YAML with matching parser name
5. **Test:** Send requests, verify attributes in Jaeger

**Your new parser is ready!** 🚀
