# Code Review & Synchronization Plan

**Date:** 2025-12-21  
**Status:** 🔍 Review Document  
**Purpose:** Identify gaps between documentation and actual codebase, provide actionable synchronization steps

---

## Executive Summary

After reviewing the codebase, I've identified the following status:

### ✅ Already Implemented (Good Foundation)
1. **Event structure** (`lxb_trace_event.h`) - Well designed, 256 bytes
2. **Ring buffer consumer** (`lxb_ring_consumer.go`) - Complete with mmap, eventfd
3. **Span assembler** (`lxb_span_assembler.go`) - Event correlation working
4. **Catalog system** (`catalog.go`) - LLM workload catalogs exist
5. **API models** (`api/models/l_l_m_catalog.go`) - REST API schema ready

### ⚠️ Missing for Plugin Architecture (Need to Implement)
1. **Service catalog for deep inspection** - Current `catalog.go` is for LLM routing, not HTTP deep inspection
2. **Plugin interface** - No `PayloadParser` interface exists
3. **Plugin registry** - No parser registration system
4. **Parser implementations** - No OpenAI/MCP/GraphQL parsers
5. **tmpfs body capture** - Not implemented in C dataplane
6. **Enricher integration** - Span assembler doesn't call parsers

### 📋 Synchronization Strategy
- **Phase 1:** Extend catalog system for deep inspection config
- **Phase 2:** Implement plugin architecture in Go
- **Phase 3:** Add tmpfs body capture in C
- **Phase 4:** Connect everything (enricher → registry → parsers)

---

## Detailed Gap Analysis

### 1. Event Structure - ✅ ALIGNED (Minor Updates Needed)

#### Current State (`lxb_trace_event.h`)
```c
typedef struct __attribute__((packed)) {
  uint64_t trace_id_hi;
  uint64_t trace_id_lo;
  uint64_t span_id;
  uint64_t parent_span_id;
  
  uint64_t timestamp_ns;
  uint8_t  event_type;
  uint8_t  flags;
  uint16_t catalog_id;      // ✅ Already exists!
  uint32_t duration_us;
  
  char     http_method[16];
  char     http_target[96];
  char     http_host[48];
  uint16_t http_status_code;
  uint32_t content_length;
  char     content_type[32];
  
  // ... connection, TLS, error fields ...
  
  // Deep Inspection
  uint8_t  has_body_file;   // ✅ Already exists!
  char     body_file_path[24]; // ✅ Already exists!
  
} lxb_trace_event_t;  // Size: 256 bytes
```

**Documentation Says:** 304 bytes with 128-byte body_file_path  
**Reality:** 256 bytes with 24-byte body_file_path  

#### ✅ Recommendation: Keep Current Design
**Why:**
- 24 bytes is sufficient for filename: `/dev/shm/loxilb-trace-<16hex>-<16hex>.json` = ~45 chars
- But we only need the filename part: `loxilb-trace-<16hex>-<16hex>.json` = ~41 chars ✅ fits!
- 256 bytes is more cache-friendly (4 cache lines vs 5)

#### 🔧 Required Changes:

**Update documentation to match reality:**
```markdown
# In MCP_UNIFIED_DATAPLANE.md, update:

## Event Size
- Size: 256 bytes (not 304)
- body_file_path: 24 bytes (not 128)
- Rationale: Smaller = better cache locality, sufficient for filenames
```

**Update C code comments:**
```c
// File: loxilb-ebpf/common/lxb_trace_event.h

/* === Deep Inspection (8 bytes) === */
uint8_t  has_body_file;    // 1 if body saved to tmpfs
uint8_t  _pad4[7];         // Alignment padding

// Note: body_file_path moved to separate structure (not in hot path)
// Go consumer reconstructs path: /dev/shm/loxilb-trace/ + trace_id_hi + span_id + .json
```

**Alternative: Compute path in Go (RECOMMENDED):**
```go
// File: pkg/loxinet/lxb_ring_consumer.go

func (evt *TraceEvent) GetBodyFilePath() string {
	if !evt.HasBodyFile {
		return ""
	}
	
	// Reconstruct path from trace_id + span_id (no need to store in C!)
	return fmt.Sprintf("/dev/shm/loxilb-trace/%016x-%016x.json",
		evt.TraceIDHi, evt.SpanID)
}
```

**This saves 24 bytes!** → Event becomes 232 bytes (perfectly fits in 4 cache lines)

---

### 2. Service Catalog System - ⚠️ NEEDS EXTENSION

#### Current State (`pkg/loxinet/catalog.go`)

**What exists:**
```go
type LLMCatalog struct {
	CatalogName        string
	ScoringWeights     ScoringWeights     // For LLM load balancing
	OverloadThresholds OverloadThresholds // For backend selection
	Hysteresis         HysteresisConfig
}
```

**Purpose:** LLM workload routing (queue/swap/KV-cache based selection)

**What's missing:** Deep inspection configuration!

#### 🔧 Required Changes:

**Option 1: Extend LLMCatalog (RECOMMENDED)**
```go
// File: pkg/loxinet/catalog.go

type LLMCatalog struct {
	CatalogName        string
	Description        string
	Version            string
	
	// LLM Routing Configuration (existing)
	ScoringWeights     ScoringWeights
	OverloadThresholds OverloadThresholds
	Hysteresis         HysteresisConfig
	
	// NEW: Deep Inspection Configuration
	DeepInspection     *DeepInspectionConfig `yaml:"deep_inspection,omitempty"`
}

// DeepInspectionConfig controls payload parsing
type DeepInspectionConfig struct {
	Enabled       bool     `yaml:"enabled"`        // Enable deep inspection
	Protocol      string   `yaml:"protocol"`       // "openai", "mcp", "graphql"
	Parser        string   `yaml:"parser"`         // "openai_v1", "mcp_jsonrpc"
	SampleRate    uint8    `yaml:"sample_rate"`    // 0-100 (percentage)
	MaxBodySize   uint32   `yaml:"max_body_size"`  // KB
	Fields        []string `yaml:"fields"`         // Fields to extract
	PIIRedaction  bool     `yaml:"pii_redaction"`  // Enable PII redaction
	ParserTimeout string   `yaml:"parser_timeout"` // e.g., "2s"
}
```

**YAML Example:**
```yaml
# /etc/loxilb/llm-catalogs/openai-api.yaml
catalog_name: "openai-api"
description: "OpenAI API with deep inspection"
version: "1.0"

# LLM Routing (existing)
scoring_weights:
  queue_weight: 50
  swap_weight: 30
  kv_cache_weight: 20

overload_thresholds:
  queue_overload: 10
  queue_recovery: 5
  kv_cache_overload: 95
  kv_cache_recovery: 70

# NEW: Deep Inspection
deep_inspection:
  enabled: true
  protocol: "openai"
  parser: "openai_v1"
  sample_rate: 10  # 10% sampling
  max_body_size: 16  # 16 KB
  fields:
    - "model"
    - "temperature"
    - "max_tokens"
    - "stream"
  pii_redaction: true
  parser_timeout: "2s"
```

**Validation:**
```go
func (d *DeepInspectionConfig) Validate() error {
	if !d.Enabled {
		return nil  // Skip validation if disabled
	}
	
	if d.Protocol == "" {
		return fmt.Errorf("deep_inspection.protocol is required when enabled")
	}
	
	if d.SampleRate > 100 {
		return fmt.Errorf("sample_rate must be 0-100, got %d", d.SampleRate)
	}
	
	if d.MaxBodySize == 0 {
		d.MaxBodySize = 16  // Default 16 KB
	}
	
	if d.ParserTimeout == "" {
		d.ParserTimeout = "5s"  // Default 5s
	}
	
	return nil
}
```

---

### 3. Plugin Architecture - ❌ NOT IMPLEMENTED

#### What's Missing:
- `pkg/loxinet/payload_plugin.go` - PayloadParser interface
- `pkg/loxinet/payload_registry.go` - Plugin registry
- `pkg/plugins/plugins.go` - Auto-discovery
- `pkg/plugins/openai/openai_parser.go` - OpenAI parser
- `pkg/plugins/mcp/mcp_parser.go` - MCP parser
- `pkg/plugins/graphql/graphql_parser.go` - GraphQL parser

#### 🔧 Implementation Steps:

**Step 1: Create plugin interface**
```bash
# Create new files
touch pkg/loxinet/payload_plugin.go
touch pkg/loxinet/payload_registry.go
touch pkg/loxinet/payload_metrics.go
```

**Step 2: Create plugin directory**
```bash
mkdir -p pkg/plugins/openai
mkdir -p pkg/plugins/mcp
mkdir -p pkg/plugins/graphql

touch pkg/plugins/plugins.go
touch pkg/plugins/openai/openai_parser.go
touch pkg/plugins/openai/openai_parser_test.go
```

**Step 3: Implement from documentation**
Use code from:
- `MCP_UNIFIED_CONTROLPLANE_1_PLUGIN_ARCH.md` - Copy interfaces and registry
- `MCP_UNIFIED_CONTROLPLANE_2_PARSERS.md` - Copy parser implementations (once created)

---

### 4. tmpfs Body Capture - ❌ NOT IMPLEMENTED IN C

#### Current State:
```c
// loxilb-ebpf/common/sockproxy.c

int handle_on_message_complete(llhttp_t *parser) {
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;
    
    // ❌ No body capture logic exists
    // ❌ No tmpfs writing
    // ❌ No sampling decision
    
    return 0;
}
```

#### 🔧 Required Changes:

**Add body capture function:**
```c
// File: loxilb-ebpf/common/sockproxy.c

#ifdef HAVE_HTTP_TRACE

// Capture body to tmpfs (only for sampled requests)
static int capture_body_to_tmpfs(const lxb_trace_event_t *event,
                                  const char *body,
                                  size_t body_len) {
    char path[256];
    
    // Generate filename from trace_id + span_id
    snprintf(path, sizeof(path),
             "/dev/shm/loxilb-trace/%016llx-%016llx.json",
             event->trace_id_hi, event->span_id);
    
    // Open with secure flags: owner-only, fail if exists
    int fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
    if (fd < 0) {
        if (errno == EEXIST) {
            // Collision (very rare) - add timestamp suffix
            snprintf(path, sizeof(path),
                     "/dev/shm/loxilb-trace/%016llx-%016llx-%lx.json",
                     event->trace_id_hi, event->span_id, time(NULL));
            fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
        }
        
        if (fd < 0) {
            // Still failed - log and continue (don't break proxy)
            proxy_log(LOG_WARNING, "Failed to create trace file: %s\n", strerror(errno));
            return -1;
        }
    }
    
    // Write body
    ssize_t written = write(fd, body, body_len);
    close(fd);
    
    if (written != (ssize_t)body_len) {
        proxy_log(LOG_WARNING, "Partial write to trace file\n");
        unlink(path);  // Delete partial file
        return -1;
    }
    
    return 0;
}

// Sampling decision
static int should_sample(uint16_t catalog_id, uint8_t sample_rate) {
    if (sample_rate == 0) return 0;
    if (sample_rate >= 100) return 1;
    
    // Fast pseudo-random (good enough for sampling)
    uint32_t seed = (uint32_t)__builtin_ia32_rdtsc();
    return (seed % 100) < sample_rate;
}

// Modified message complete handler
int handle_on_message_complete(llhttp_t *parser) {
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;
    
    // ... existing code ...
    
#ifdef HAVE_HTTP_TRACE
    lxb_trace_event_t event = {0};
    
    // Populate event (existing code)
    event.trace_id_hi = pfe->trace_id_hi;
    event.span_id = pfe->span_id;
    event.catalog_id = pfe->catalog_id;  // From catalog lookup
    
    // NEW: Sampling decision
    uint8_t sample_rate = g_catalog_sample_rates[event.catalog_id];
    if (should_sample(event.catalog_id, sample_rate)) {
        event.flags |= LXB_FLAG_SAMPLED;
        
        // NEW: Body capture
        if (pfe->body_buf && pfe->body_len > 0) {
            if (capture_body_to_tmpfs(&event, pfe->body_buf, pfe->body_len) == 0) {
                event.has_body_file = 1;
            }
        }
    }
    
    // Emit event to ring buffer
    bpf_ringbuf_output(&lxb_trace_ring_buf, &event, sizeof(event), 0);
#endif
    
    return 0;
}

#endif /* HAVE_HTTP_TRACE */
```

**Add catalog configuration (shared memory):**
```c
// File: loxilb-ebpf/common/lxb_catalog.h

#ifndef __LXB_CATALOG_H__
#define __LXB_CATALOG_H__

#include <stdint.h>

#define LXB_MAX_CATALOGS 256

// Shared memory structure (written by Go, read by C)
typedef struct {
    uint16_t id;               // Catalog ID
    uint8_t  sample_rate;      // 0-100 (percentage)
    uint8_t  max_body_size_kb; // Max body size in KB
    uint8_t  _pad[4];
} lxb_catalog_config_t;

// Global array (mmap'd by Go control plane)
extern lxb_catalog_config_t g_catalog_configs[LXB_MAX_CATALOGS];

// Fast lookup cache (for hot path)
extern uint8_t g_catalog_sample_rates[LXB_MAX_CATALOGS];

#endif
```

---

### 5. Span Enricher Integration - ⚠️ NEEDS UPDATE

#### Current State (`lxb_span_assembler.go`)
```go
func (sa *SpanAssembler) ProcessEvent(evt *TraceEvent) {
    // ... create span ...
    
    // ❌ No deep inspection
    // ❌ No plugin registry call
    // ❌ No body file reading
    
    span.SetAttributes(/* basic HTTP attrs */)
    span.End()
}
```

#### 🔧 Required Changes:

**Add enrichment function:**
```go
// File: pkg/loxinet/lxb_span_enricher.go

package loxinet

import (
	"io/ioutil"
	"os"
	"time"
	
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	
	tk "github.com/loxilb-io/loxilib"
)

// EnrichSpanWithPayload adds payload-derived attributes to span
func EnrichSpanWithPayload(evt *TraceEvent, span trace.Span, catalogMgr *CatalogManager) {
	// Step 1: Check if sampled and has body
	if (evt.Flags & 0x01) == 0 {  // LXB_FLAG_SAMPLED
		return
	}
	if !evt.HasBodyFile {
		return
	}
	
	// Step 2: Get catalog config
	catalog, err := catalogMgr.GetCatalogByID(evt.CatalogID)
	if err != nil {
		tk.LogIt(tk.LogDebug, "[Enricher] Catalog %d not found: %v\n", evt.CatalogID, err)
		return
	}
	
	// Step 3: Check if deep inspection enabled
	if catalog.DeepInspection == nil || !catalog.DeepInspection.Enabled {
		return
	}
	
	// Step 4: Read body from tmpfs
	bodyPath := evt.GetBodyFilePath()
	body, err := ioutil.ReadFile(bodyPath)
	if err != nil {
		tk.LogIt(tk.LogWarning, "[Enricher] Failed to read body file %s: %v\n", bodyPath, err)
		return
	}
	defer os.Remove(bodyPath)  // Immediate cleanup (Layer 1)
	
	// Step 5: Get parser from registry
	registry := GetRegistry()
	parser, err := registry.GetParser(catalog.DeepInspection.Protocol)
	if err != nil {
		tk.LogIt(tk.LogWarning, "[Enricher] Parser not found for protocol=%s: %v\n",
			catalog.DeepInspection.Protocol, err)
		addGenericAttributes(span, catalog, body)  // Fallback
		return
	}
	
	// Step 6: Build parse request
	req := &ParseRequest{
		Body:        body,
		Headers:     extractHeaders(evt),
		Method:      evt.HTTPMethod,
		Path:        evt.HTTPTarget,
		ContentType: evt.ContentType,
		CatalogID:   evt.CatalogID,
		Config:      buildPluginConfig(catalog.DeepInspection),
	}
	
	// Step 7: Parse with timeout protection
	resp, err := registry.ParseWithTimeout(catalog.DeepInspection.Protocol, req)
	if err != nil {
		tk.LogIt(tk.LogWarning, "[Enricher] Parse failed for protocol=%s: %v\n",
			catalog.DeepInspection.Protocol, err)
		addGenericAttributes(span, catalog, body)  // Graceful fallback
		return
	}
	
	// Step 8: Add parsed attributes to span
	for key, value := range resp.Attributes {
		switch v := value.(type) {
		case string:
			span.SetAttributes(attribute.String(key, v))
		case int:
			span.SetAttributes(attribute.Int(key, v))
		case int64:
			span.SetAttributes(attribute.Int64(key, v))
		case float64:
			span.SetAttributes(attribute.Float64(key, v))
		case bool:
			span.SetAttributes(attribute.Bool(key, v))
		default:
			span.SetAttributes(attribute.String(key, fmt.Sprint(v)))
		}
	}
	
	// Step 9: Add parser metadata (optional)
	if len(resp.Metadata) > 0 {
		for key, value := range resp.Metadata {
			span.SetAttributes(attribute.String("parser."+key, value))
		}
	}
}

// Helper: Extract headers from event
func extractHeaders(evt *TraceEvent) map[string]string {
	// TODO: Store important headers in event struct or separate ring buffer
	return map[string]string{
		"Host":         evt.HTTPHost,
		"Content-Type": evt.ContentType,
	}
}

// Helper: Build plugin config from catalog
func buildPluginConfig(cfg *DeepInspectionConfig) PluginConfig {
	timeout, _ := time.ParseDuration(cfg.ParserTimeout)
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	
	return PluginConfig{
		Fields:       cfg.Fields,
		MaxBodySize:  int(cfg.MaxBodySize) * 1024,
		Timeout:      timeout,
		PIIRedaction: cfg.PIIRedaction,
	}
}

// Helper: Add generic attributes (fallback)
func addGenericAttributes(span trace.Span, catalog *LLMCatalog, body []byte) {
	span.SetAttributes(
		attribute.String("http.request.body.size", fmt.Sprintf("%d", len(body))),
		attribute.String("service.catalog", catalog.CatalogName),
	)
}
```

**Update span assembler to call enricher:**
```go
// File: pkg/loxinet/lxb_span_assembler.go

func (sa *SpanAssembler) ProcessEvent(evt *TraceEvent) {
	// ... existing span creation code ...
	
	// Add basic HTTP attributes (always)
	span.SetAttributes(
		attribute.String("http.method", evt.HTTPMethod),
		attribute.String("http.target", evt.HTTPTarget),
		attribute.Int("http.status_code", int(evt.HTTPStatusCode)),
		// ... other basic attrs ...
	)
	
	// NEW: Add deep inspection attributes (if available)
	EnrichSpanWithPayload(evt, span, sa.catalogMgr)
	
	span.End()
}
```

---

### 6. API Schema - ✅ ALIGNED (Extend for Plugins)

#### Current API (`api/models/l_l_m_catalog.go`)
- ✅ LLM catalog REST API exists
- ⚠️ No plugin management API

#### 🔧 Required Changes:

**Add plugin API models:**
```go
// File: api/models/plugin_metadata.go

package models

type PluginMetadata struct {
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	Protocol          string   `json:"protocol"`
	Description       string   `json:"description"`
	Author            string   `json:"author"`
	SupportedPaths    []string `json:"supported_paths"`
	SupportsStreaming bool     `json:"supports_streaming"`
	SupportsRedaction bool     `json:"supports_redaction"`
}

type PluginList struct {
	Parsers []PluginMetadata `json:"parsers"`
	Count   int              `json:"count"`
}
```

**Add Swagger definitions:**
```yaml
# File: api/swagger.yml

paths:
  /config/plugins:
    get:
      summary: List all registered payload parsers
      tags:
        - plugins
      responses:
        200:
          description: List of parsers
          schema:
            $ref: '#/definitions/PluginList'
  
  /config/plugins/{protocol}:
    get:
      summary: Get parser details
      tags:
        - plugins
      parameters:
        - name: protocol
          in: path
          required: true
          type: string
      responses:
        200:
          description: Parser metadata
          schema:
            $ref: '#/definitions/PluginMetadata'

definitions:
  PluginMetadata:
    type: object
    required:
      - name
      - version
      - protocol
    properties:
      name:
        type: string
      version:
        type: string
      protocol:
        type: string
      description:
        type: string
      supported_paths:
        type: array
        items:
          type: string
```

---

## Implementation Priority & Timeline

### Phase 1: Foundation (Week 1) - 3-4 days

**Goal:** Get plugin architecture working end-to-end

1. **Day 1: Plugin interface & registry**
   - [ ] Create `pkg/loxinet/payload_plugin.go`
   - [ ] Create `pkg/loxinet/payload_registry.go`
   - [ ] Create `pkg/plugins/plugins.go`
   - [ ] Write unit tests
   - [ ] Verify interface compliance

2. **Day 2: Catalog extension**
   - [ ] Extend `LLMCatalog` with `DeepInspectionConfig`
   - [ ] Update YAML schema
   - [ ] Update validation
   - [ ] Create test catalog: `openai-api.yaml`

3. **Day 3: Mock parser & enricher**
   - [ ] Create mock parser for testing
   - [ ] Implement `EnrichSpanWithPayload()`
   - [ ] Integrate with span assembler
   - [ ] End-to-end test (mock parser → span attrs)

4. **Day 4: Documentation sync**
   - [ ] Update event structure docs (256 bytes, not 304)
   - [ ] Update catalog schema docs
   - [ ] Create integration test guide

---

### Phase 2: C Dataplane (Week 2) - 3-4 days

**Goal:** Body capture working in sockproxy

1. **Day 1: Catalog shared memory**
   - [ ] Create `lxb_catalog.h`
   - [ ] Add mmap setup in Go
   - [ ] Write catalog config from Go to shared memory
   - [ ] Read config in C (test with printf)

2. **Day 2: tmpfs body capture**
   - [ ] Implement `capture_body_to_tmpfs()`
   - [ ] Add sampling decision logic
   - [ ] Integrate with `handle_on_message_complete()`
   - [ ] Test file creation (verify permissions)

3. **Day 3: Error handling & cleanup**
   - [ ] Add collision handling
   - [ ] Add error logging
   - [ ] Verify non-blocking (proxy continues on failure)
   - [ ] Performance test (measure overhead)

4. **Day 4: Integration testing**
   - [ ] End-to-end test: HTTP request → tmpfs file → Go reads
   - [ ] Verify file cleanup
   - [ ] Load testing (100K req/s, 10% sampling)

---

### Phase 3: OpenAI Parser (Week 3) - 3-4 days

**Goal:** First real parser working

1. **Day 1: OpenAI parser structure**
   - [ ] Create `pkg/plugins/openai/openai_parser.go`
   - [ ] Implement `Metadata()`
   - [ ] Implement `Validate()`
   - [ ] Register in `plugins.go`

2. **Day 2: Parsing logic**
   - [ ] Implement `Parse()` for OpenAI requests
   - [ ] Extract: model, temperature, max_tokens, messages
   - [ ] Provider detection (OpenAI, Claude, Mistral)
   - [ ] Unit tests

3. **Day 3: PII redaction**
   - [ ] Implement email/phone/CC redaction
   - [ ] Test with sample data
   - [ ] Performance test

4. **Day 4: Integration & validation**
   - [ ] End-to-end test with real OpenAI requests
   - [ ] Verify Jaeger attributes
   - [ ] Query examples

---

### Phase 4: Operations (Week 4) - 2-3 days

**Goal:** Production-ready deployment

1. **Day 1: REST API**
   - [ ] Implement GET `/config/plugins`
   - [ ] Implement GET `/config/plugins/{protocol}`
   - [ ] Update Swagger docs
   - [ ] API tests

2. **Day 2: Monitoring**
   - [ ] Add Prometheus metrics
   - [ ] Create Grafana dashboard
   - [ ] Add debug logging
   - [ ] Performance profiling

3. **Day 3: Deployment guide**
   - [ ] Setup scripts (tmpfs, systemd)
   - [ ] Configuration examples
   - [ ] Troubleshooting guide
   - [ ] User documentation

---

## Quick Start Checklist

### For Immediate Implementation:

```bash
# Step 1: Create plugin directory structure
mkdir -p pkg/plugins/openai
mkdir -p pkg/plugins/mcp
mkdir -p pkg/plugins/graphql

# Step 2: Copy interface definitions
# Create pkg/loxinet/payload_plugin.go
# (Copy from MCP_UNIFIED_CONTROLPLANE_1_PLUGIN_ARCH.md)

# Step 3: Create mock parser for testing
# Create pkg/plugins/mock/mock_parser.go

# Step 4: Extend catalog.go
# Add DeepInspectionConfig to LLMCatalog struct

# Step 5: Update lxb_span_assembler.go
# Add call to EnrichSpanWithPayload()

# Step 6: Test with mock parser
go test ./pkg/plugins/mock/...
go test ./pkg/loxinet/... -run TestEnrichment

# Step 7: Implement OpenAI parser
# Create pkg/plugins/openai/openai_parser.go

# Step 8: Add C dataplane body capture
# Update loxilb-ebpf/common/sockproxy.c

# Step 9: Integration test
./cicd/test_deep_inspection.sh

# Step 10: Performance test
./cicd/benchmark_deep_inspection.sh
```

---

## Common Pitfalls to Avoid

### 1. ❌ Don't Store Full Path in C Event
**Problem:** Wastes 128 bytes  
**Solution:** Compute path in Go from trace_id + span_id (saves 104 bytes!)

### 2. ❌ Don't Block Proxy on Parser Failures
**Problem:** Parser bugs crash proxy  
**Solution:** Always use timeout + panic recovery + graceful fallback

### 3. ❌ Don't Parse Everything
**Problem:** CPU overload  
**Solution:** Use sampling (5-10% for production)

### 4. ❌ Don't Keep Files Forever
**Problem:** tmpfs exhaustion  
**Solution:** 4-layer cleanup (immediate, reaper, monitor, systemd)

### 5. ❌ Don't Hardcode Catalog IDs
**Problem:** Configuration becomes rigid  
**Solution:** Use catalog names, resolve to IDs at runtime

---

## Testing Strategy

### Unit Tests
```bash
# Test plugin interface
go test ./pkg/loxinet/ -run TestPayloadPlugin

# Test registry
go test ./pkg/loxinet/ -run TestPluginRegistry

# Test OpenAI parser
go test ./pkg/plugins/openai/ -v
```

### Integration Tests
```bash
# Test body capture (C → tmpfs)
cd loxilb-ebpf && make test_body_capture

# Test enrichment (tmpfs → Go → parser)
go test ./pkg/loxinet/ -run TestEnrichmentIntegration

# Test end-to-end
./cicd/test_deep_inspection.sh
```

### Performance Tests
```bash
# Benchmark parser performance
go test ./pkg/plugins/openai/ -bench=. -benchmem

# Load test with deep inspection
wrk -t4 -c100 -d30s http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d @test_openai_request.json
```

---

## Summary

### Current Status

| Component | Status | Files |
|-----------|--------|-------|
| Event structure | ✅ Done | `lxb_trace_event.h` |
| Ring buffer | ✅ Done | `lxb_ring_consumer.go` |
| Span assembler | ✅ Done | `lxb_span_assembler.go` |
| Catalog system | ⚠️ Partial | `catalog.go` (LLM only) |
| Plugin interface | ❌ TODO | Need to create |
| Parser implementations | ❌ TODO | Need to create |
| tmpfs capture | ❌ TODO | Need to add to sockproxy |
| Enricher integration | ❌ TODO | Need to update assembler |

### Next Steps

1. **Create plugin architecture files** (3-4 days)
2. **Extend catalog system** (1 day)
3. **Implement OpenAI parser** (3-4 days)
4. **Add C dataplane capture** (3-4 days)
5. **Integration testing** (2-3 days)

**Total: ~15-20 days** for complete implementation

### Success Criteria

- [ ] Plugin registry working with at least 1 parser
- [ ] Body capture in C writing to tmpfs
- [ ] Span enricher calling parser successfully
- [ ] OpenAI requests showing enriched attributes in Jaeger
- [ ] <1% CPU overhead at 10% sampling
- [ ] All unit tests passing
- [ ] Integration test passing
- [ ] Documentation updated

---

**Ready to start implementation? Begin with Phase 1, Day 1!** 🚀
