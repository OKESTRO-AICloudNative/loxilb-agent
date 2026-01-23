# HTTP/HTTPS Payload Deep Inspection - Control Plane: Plugin Architecture

**Version:** 1.0 (Unified)  
**Date:** 2025-12-21  
**Status:** 🎯 Implementation Ready  
**Phase:** Control Plane - Part 1 of 4

---

## Executive Summary

This document defines the **plugin architecture** for the Go control plane, enabling extensible HTTP/HTTPS payload parsing. This architecture:

- ✅ **Decouples Parsers**: Each protocol (OpenAI, MCP, GraphQL) is a separate plugin
- ✅ **Enables Hot-Reload**: Register/deregister parsers at runtime
- ✅ **Protects Performance**: Timeout protection (5s default), panic recovery
- ✅ **Graceful Degradation**: Parser failures don't break tracing pipeline
- ✅ **Type Safety**: Strong interface contracts with compile-time validation
- ✅ **Testable**: Mock parsers for unit testing

**Related Documents:**
- **Data Plane:** `MCP_UNIFIED_DATAPLANE.md` (C/eBPF infrastructure)
- **Parsers:** `MCP_UNIFIED_CONTROLPLANE_2_PARSERS.md` (Implementation details)
- **Enrichment:** `MCP_UNIFIED_CONTROLPLANE_3_ENRICHMENT.md` (Span processing)
- **Operations:** `MCP_UNIFIED_CONTROLPLANE_4_OPERATIONS.md` (API, deployment)

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                    Service Catalog (YAML Config)                     │
│  catalogs:                                                           │
│    - id: 1                                                           │
│      protocol: "openai"         ← Links to plugin registry          │
│      parser: "openai_v1"        ← Specific parser version           │
│      tracing:                                                        │
│        deep_inspection: true    ← Enable/disable parsing            │
│        fields: ["model", ...]   ← Parser configuration              │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────┐
│               Plugin Registry (Singleton, Thread-Safe)               │
│  ┌──────────────────────────────────────────────────────────────┐   │
│  │  Map: protocol -> PayloadParser                              │   │
│  │    "openai"  -> &OpenAIParser{}                              │   │
│  │    "mcp"     -> &MCPParser{}                                 │   │
│  │    "graphql" -> &GraphQLParser{}                             │   │
│  └──────────────────────────────────────────────────────────────┘   │
│                                                                      │
│  API:                                                                │
│  • Register(parser PayloadParser) error                             │
│  • Deregister(protocol string) error                                │
│  • GetParser(protocol string) (PayloadParser, error)                │
│  • ParseWithTimeout(protocol, req) (resp, error)  ← Main API        │
│  • ListParsers() []PluginMetadata                                   │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
         ┌─────────────────┴─────────────────┬─────────────────┐
         ▼                                   ▼                 ▼
┌──────────────────┐            ┌──────────────────┐  ┌──────────────────┐
│  OpenAI Plugin   │            │   MCP Plugin     │  │  GraphQL Plugin  │
│  (Built-in)      │            │   (Built-in)     │  │  (Built-in)      │
├──────────────────┤            ├──────────────────┤  ├──────────────────┤
│ interface:       │            │ interface:       │  │ interface:       │
│ • Parse()        │            │ • Parse()        │  │ • Parse()        │
│ • Metadata()     │            │ • Metadata()     │  │ • Metadata()     │
│ • Validate()     │            │ • Validate()     │  │ • Validate()     │
└──────────────────┘            └──────────────────┘  └──────────────────┘
```

---

## 1. Core Plugin Interface

### File: `pkg/loxinet/payload_plugin.go`

```go
package loxinet

import (
	"context"
	"time"
)

// PayloadParser is the core interface all plugins must implement
type PayloadParser interface {
	// Parse extracts structured attributes from HTTP body
	// Context: Used for timeout control (5s default)
	// Request: Contains body, headers, catalog config
	// Response: Map of OpenTelemetry attribute keys to values
	// Error: Parser failures return error WITHOUT breaking tracing
	Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error)
	
	// Metadata returns plugin information (name, version, capabilities)
	// Called once during registration
	Metadata() PluginMetadata
	
	// Validate checks if payload is valid for this parser
	// Used for: auto-detection, early rejection, error prevention
	// Fast path: should return in <1ms
	Validate(body []byte) bool
}

// ParseRequest contains all data needed for parsing
type ParseRequest struct {
	// === HTTP Payload ===
	Body        []byte            // HTTP request/response body
	Headers     map[string]string // HTTP headers for context
	
	// === Request Metadata ===
	Method      string            // HTTP method (GET, POST, etc.)
	Path        string            // HTTP path (/v1/chat/completions)
	ContentType string            // Content-Type header
	
	// === Service Context ===
	CatalogID   uint16            // Service catalog ID
	
	// === Parser Configuration ===
	Config      PluginConfig      // Parser-specific config from catalog
}

// ParseResponse contains extracted attributes
type ParseResponse struct {
	// === OpenTelemetry Attributes ===
	// Keys should follow semantic conventions:
	// - "openai.model", "openai.temperature" (OpenAI)
	// - "mcp.method", "mcp.tool_name" (MCP)
	// - "graphql.operation_name" (GraphQL)
	Attributes map[string]interface{}
	
	// === Optional: Redacted Body ===
	// If PII redaction is enabled, parser can return sanitized body
	// Control plane will store this instead of original
	RedactedBody []byte
	
	// === Optional: Parser Metadata ===
	// Parser-specific metadata (e.g., detected provider, complexity score)
	Metadata map[string]string
}

// PluginConfig holds parser-specific configuration
type PluginConfig struct {
	// === Generic Configuration ===
	Fields         []string          // Fields to extract (empty = all)
	MaxBodySize    int               // Max body size to parse (bytes)
	Timeout        time.Duration     // Parse timeout (0 = default 5s)
	PIIRedaction   bool              // Enable PII redaction
	
	// === Parser-Specific Configuration ===
	// Parsers can access custom config via type assertion or map lookup
	// Example: config.Custom["openai_provider_detection"] = true
	Custom         map[string]interface{}
}

// PluginMetadata describes the plugin
type PluginMetadata struct {
	// === Basic Info ===
	Name           string   // "openai_v1"
	Version        string   // "1.0.0" (semantic versioning)
	Protocol       string   // "openai" (matches catalog protocol field)
	Description    string   // "OpenAI-compatible API parser"
	Author         string   // "LoxiLB Team"
	
	// === Path Matching ===
	// Paths this parser can handle (used for validation)
	SupportedPaths []string // ["/v1/chat/completions", "/v1/completions"]
	
	// === Capabilities ===
	SupportsStreaming bool   // Can parse streaming responses (SSE, chunked)
	SupportsRedaction bool   // Implements PII redaction
	
	// === Configuration Schema ===
	// JSON schema for validating Custom config
	// Enables dynamic validation and UI generation
	ConfigSchema   string  // JSON schema (optional)
}
```

---

## 2. Plugin Registry Implementation

### File: `pkg/loxinet/payload_registry.go`

```go
package loxinet

import (
	"context"
	"fmt"
	"sync"
	"time"
	
	tk "github.com/loxilb-io/loxilib"
)

// PluginRegistry manages all payload parsers
// Thread-safe: Use RWMutex for concurrent access
// Singleton: Access via GetRegistry()
type PluginRegistry struct {
	mu       sync.RWMutex
	parsers  map[string]PayloadParser // protocol -> parser
	metadata map[string]PluginMetadata // protocol -> metadata cache
}

// Global registry instance (singleton)
var globalRegistry = &PluginRegistry{
	parsers:  make(map[string]PayloadParser),
	metadata: make(map[string]PluginMetadata),
}

// GetRegistry returns the global plugin registry
// Safe to call from multiple goroutines
func GetRegistry() *PluginRegistry {
	return globalRegistry
}

// Register adds a parser to the registry
// Returns error if:
// - Invalid metadata (missing name or protocol)
// - Protocol conflict (existing parser with different version)
func (r *PluginRegistry) Register(parser PayloadParser) error {
	meta := parser.Metadata()
	
	// Validate metadata
	if meta.Name == "" {
		return fmt.Errorf("invalid plugin metadata: name is required")
	}
	if meta.Protocol == "" {
		return fmt.Errorf("invalid plugin metadata: protocol is required")
	}
	if meta.Version == "" {
		return fmt.Errorf("invalid plugin metadata: version is required")
	}
	
	r.mu.Lock()
	defer r.mu.Unlock()
	
	// Check for conflicts
	if existing, exists := r.parsers[meta.Protocol]; exists {
		existingMeta := existing.Metadata()
		
		// Allow re-registration if same version (idempotent)
		if existingMeta.Version == meta.Version {
			tk.LogIt(tk.LogInfo, "[PluginRegistry] Re-registering parser: %s v%s (idempotent)\n",
				meta.Name, meta.Version)
			r.parsers[meta.Protocol] = parser
			r.metadata[meta.Protocol] = meta
			return nil
		}
		
		// Warn about version conflict
		tk.LogIt(tk.LogWarning, "[PluginRegistry] Replacing parser: %s v%s -> v%s\n",
			meta.Protocol, existingMeta.Version, meta.Version)
	}
	
	// Register parser
	r.parsers[meta.Protocol] = parser
	r.metadata[meta.Protocol] = meta
	
	tk.LogIt(tk.LogInfo, "[PluginRegistry] Registered parser: %s v%s (protocol=%s)\n",
		meta.Name, meta.Version, meta.Protocol)
	
	return nil
}

// Deregister removes a parser from the registry
// Returns error if parser not found
func (r *PluginRegistry) Deregister(protocol string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	
	if _, exists := r.parsers[protocol]; !exists {
		return fmt.Errorf("parser not found for protocol: %s", protocol)
	}
	
	meta := r.metadata[protocol]
	
	delete(r.parsers, protocol)
	delete(r.metadata, protocol)
	
	tk.LogIt(tk.LogInfo, "[PluginRegistry] Deregistered parser: %s v%s (protocol=%s)\n",
		meta.Name, meta.Version, protocol)
	
	return nil
}

// GetParser retrieves a parser by protocol
// Thread-safe: Uses read lock
func (r *PluginRegistry) GetParser(protocol string) (PayloadParser, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	
	parser, exists := r.parsers[protocol]
	if !exists {
		return nil, fmt.Errorf("no parser registered for protocol: %s", protocol)
	}
	
	return parser, nil
}

// ListParsers returns all registered parsers
// Thread-safe: Returns a copy of metadata
func (r *PluginRegistry) ListParsers() []PluginMetadata {
	r.mu.RLock()
	defer r.mu.RUnlock()
	
	result := make([]PluginMetadata, 0, len(r.metadata))
	for _, meta := range r.metadata {
		result = append(result, meta)
	}
	
	return result
}

// ParseWithTimeout invokes parser with timeout protection
// This is the PRIMARY API used by span enricher
// Features:
// - Timeout protection (default 5s, configurable)
// - Panic recovery (parser bugs don't crash control plane)
// - Error logging (helps debug parser issues)
func (r *PluginRegistry) ParseWithTimeout(protocol string, req *ParseRequest) (*ParseResponse, error) {
	// Step 1: Get parser
	parser, err := r.GetParser(protocol)
	if err != nil {
		return nil, err
	}
	
	// Step 2: Determine timeout
	timeout := req.Config.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second  // Default: 5 seconds
	}
	
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	
	// Step 3: Run parser in goroutine (for timeout control)
	resultCh := make(chan *ParseResponse, 1)
	errorCh := make(chan error, 1)
	
	go func() {
		// Panic recovery
		defer func() {
			if r := recover(); r != nil {
				errorCh <- fmt.Errorf("parser panic: %v", r)
			}
		}()
		
		// Call parser
		resp, err := parser.Parse(ctx, req)
		if err != nil {
			errorCh <- err
			return
		}
		
		resultCh <- resp
	}()
	
	// Step 4: Wait for result or timeout
	select {
	case resp := <-resultCh:
		return resp, nil
		
	case err := <-errorCh:
		tk.LogIt(tk.LogWarning, "[PluginRegistry] Parser error for protocol=%s: %v\n", 
			protocol, err)
		return nil, err
		
	case <-ctx.Done():
		tk.LogIt(tk.LogWarning, "[PluginRegistry] Parser timeout for protocol=%s after %v\n",
			protocol, timeout)
		return nil, fmt.Errorf("parser timeout after %v", timeout)
	}
}

// ParseWithTimeoutOrDefault attempts parsing, returns empty attrs on failure
// Used when graceful degradation is desired (common case)
func (r *PluginRegistry) ParseWithTimeoutOrDefault(protocol string, req *ParseRequest) *ParseResponse {
	resp, err := r.ParseWithTimeout(protocol, req)
	if err != nil {
		// Return empty response on error
		return &ParseResponse{
			Attributes: make(map[string]interface{}),
		}
	}
	return resp
}
```

---

## 3. Plugin Auto-Discovery

### File: `pkg/plugins/plugins.go`

```go
package plugins

import (
	"github.com/loxilb-io/loxilb/pkg/loxinet"
	"github.com/loxilb-io/loxilb/pkg/plugins/openai"
	"github.com/loxilb-io/loxilb/pkg/plugins/mcp"
	"github.com/loxilb-io/loxilb/pkg/plugins/graphql"
	tk "github.com/loxilb-io/loxilib"
)

// RegisterBuiltinPlugins registers all built-in parsers
// Called automatically via init() on package load
// Order: OpenAI -> MCP -> GraphQL (alphabetical)
func RegisterBuiltinPlugins() {
	registry := loxinet.GetRegistry()
	
	// Register OpenAI parser
	if err := registry.Register(&openai.OpenAIParser{}); err != nil {
		tk.LogIt(tk.LogError, "[Plugins] Failed to register OpenAI parser: %v\n", err)
	}
	
	// Register MCP parser
	if err := registry.Register(&mcp.MCPParser{}); err != nil {
		tk.LogIt(tk.LogError, "[Plugins] Failed to register MCP parser: %v\n", err)
	}
	
	// Register GraphQL parser
	if err := registry.Register(&graphql.GraphQLParser{}); err != nil {
		tk.LogIt(tk.LogError, "[Plugins] Failed to register GraphQL parser: %v\n", err)
	}
	
	tk.LogIt(tk.LogInfo, "[Plugins] Registered %d built-in parsers\n", 
		len(registry.ListParsers()))
}

// init registers plugins on package load
// Called automatically by Go runtime before main()
func init() {
	RegisterBuiltinPlugins()
}
```

**Usage:**
```go
// In main.go, simply import the plugins package
import _ "github.com/loxilb-io/loxilb/pkg/plugins"

// Parsers are automatically registered before main() executes
```

---

## 4. Plugin Lifecycle

### Initialization Flow

```
Program Start
    ↓
pkg/plugins/init()  ← Auto-called by Go runtime
    ↓
RegisterBuiltinPlugins()
    ↓
┌───────────────────────────────────────┐
│ For each parser:                      │
│   1. Instantiate parser               │
│   2. Call parser.Metadata()           │
│   3. Validate metadata                │
│   4. registry.Register(parser)        │
│   5. Store in map[protocol]parser     │
└───────────────────────────────────────┘
    ↓
main() executes  ← All parsers ready
    ↓
Control plane starts
    ↓
Ring buffer consumer starts
    ↓
Events processed using registered parsers
```

---

### Hot-Reload Flow (Future Enhancement)

```
Runtime
    ↓
HTTP POST /config/plugins
    {
      "protocol": "custom_protocol",
      "parser_path": "/opt/loxilb/parsers/custom_parser.so"
    }
    ↓
Load parser from .so file (plugin.Open)
    ↓
Validate interface compliance
    ↓
registry.Register(newParser)
    ↓
Deregister old parser (if exists)
    ↓
New parser immediately available
```

**Note:** Hot-reload requires Go plugin support (Linux only, experimental)

---

## 5. Error Handling & Resilience

### 5.1 Parser Error Types

```go
// Parser-specific error types
type ParseError struct {
	Protocol string
	Stage    string  // "validate", "unmarshal", "extract", "redact"
	Err      error
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("parse error [%s/%s]: %v", e.Protocol, e.Stage, e.Err)
}

// Example usage in parser:
func (p *OpenAIParser) Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
	// Validate
	if !p.Validate(req.Body) {
		return nil, &ParseError{
			Protocol: "openai",
			Stage:    "validate",
			Err:      fmt.Errorf("invalid OpenAI request format"),
		}
	}
	
	// Unmarshal
	var openaiReq OpenAIRequest
	if err := json.Unmarshal(req.Body, &openaiReq); err != nil {
		return nil, &ParseError{
			Protocol: "openai",
			Stage:    "unmarshal",
			Err:      err,
		}
	}
	
	// ... extract fields ...
	
	return &ParseResponse{Attributes: attrs}, nil
}
```

---

### 5.2 Panic Recovery

```go
// Already implemented in ParseWithTimeout()
defer func() {
	if r := recover(); r != nil {
		errorCh <- fmt.Errorf("parser panic: %v", r)
		
		// Optional: Stack trace logging
		tk.LogIt(tk.LogError, "[PluginRegistry] Parser panic: %v\n", r)
		tk.LogIt(tk.LogError, "[PluginRegistry] Stack trace:\n%s\n", debug.Stack())
	}
}()
```

**Why important:**
- Parser bugs don't crash the entire control plane
- Allows debugging in production
- Enables graceful degradation

---

### 5.3 Timeout Protection

```go
// Configurable timeout per catalog
catalogs:
  - id: 1
    protocol: "openai"
    tracing:
      deep_inspection: true
      parser_timeout: "2s"  # Override default 5s
```

**Implementation:**
```go
func buildPluginConfig(catalog *ServiceCatalog) PluginConfig {
	timeout := 5 * time.Second  // Default
	if catalog.Tracing.ParserTimeout != "" {
		if d, err := time.ParseDuration(catalog.Tracing.ParserTimeout); err == nil {
			timeout = d
		}
	}
	
	return PluginConfig{
		Timeout:      timeout,
		Fields:       catalog.Tracing.Fields,
		PIIRedaction: catalog.Tracing.PIIRedaction,
		MaxBodySize:  catalog.Tracing.MaxBodySize * 1024,
	}
}
```

---

## 6. Testing Strategy

### 6.1 Interface Compliance Tests

```go
// File: pkg/loxinet/payload_plugin_test.go

package loxinet

import (
	"context"
	"testing"
	
	"github.com/stretchr/testify/assert"
)

// MockParser for testing
type MockParser struct {
	parseFunc    func(context.Context, *ParseRequest) (*ParseResponse, error)
	metadataFunc func() PluginMetadata
	validateFunc func([]byte) bool
}

func (m *MockParser) Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
	if m.parseFunc != nil {
		return m.parseFunc(ctx, req)
	}
	return &ParseResponse{Attributes: make(map[string]interface{})}, nil
}

func (m *MockParser) Metadata() PluginMetadata {
	if m.metadataFunc != nil {
		return m.metadataFunc()
	}
	return PluginMetadata{
		Name:     "mock",
		Version:  "1.0.0",
		Protocol: "mock",
	}
}

func (m *MockParser) Validate(body []byte) bool {
	if m.validateFunc != nil {
		return m.validateFunc(body)
	}
	return true
}

// Ensure MockParser implements PayloadParser
var _ PayloadParser = (*MockParser)(nil)

func TestPluginInterface(t *testing.T) {
	mock := &MockParser{}
	
	// Test Parse
	resp, err := mock.Parse(context.Background(), &ParseRequest{})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.NotNil(t, resp.Attributes)
	
	// Test Metadata
	meta := mock.Metadata()
	assert.Equal(t, "mock", meta.Name)
	assert.Equal(t, "1.0.0", meta.Version)
	
	// Test Validate
	assert.True(t, mock.Validate([]byte("{}")))
}
```

---

### 6.2 Registry Tests

```go
// File: pkg/loxinet/payload_registry_test.go

package loxinet

import (
	"context"
	"testing"
	"time"
	
	"github.com/stretchr/testify/assert"
)

func TestRegistryRegister(t *testing.T) {
	registry := &PluginRegistry{
		parsers:  make(map[string]PayloadParser),
		metadata: make(map[string]PluginMetadata),
	}
	
	mock := &MockParser{}
	
	// Test successful registration
	err := registry.Register(mock)
	assert.NoError(t, err)
	
	// Test retrieval
	parser, err := registry.GetParser("mock")
	assert.NoError(t, err)
	assert.Equal(t, mock, parser)
	
	// Test re-registration (idempotent)
	err = registry.Register(mock)
	assert.NoError(t, err)
}

func TestRegistryDeregister(t *testing.T) {
	registry := &PluginRegistry{
		parsers:  make(map[string]PayloadParser),
		metadata: make(map[string]PluginMetadata),
	}
	
	mock := &MockParser{}
	registry.Register(mock)
	
	// Test deregistration
	err := registry.Deregister("mock")
	assert.NoError(t, err)
	
	// Test retrieval after deregister
	_, err = registry.GetParser("mock")
	assert.Error(t, err)
	
	// Test double deregister
	err = registry.Deregister("mock")
	assert.Error(t, err)
}

func TestRegistryParseWithTimeout(t *testing.T) {
	registry := &PluginRegistry{
		parsers:  make(map[string]PayloadParser),
		metadata: make(map[string]PluginMetadata),
	}
	
	// Test 1: Successful parse
	mock := &MockParser{
		parseFunc: func(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
			return &ParseResponse{
				Attributes: map[string]interface{}{"key": "value"},
			}, nil
		},
	}
	registry.Register(mock)
	
	resp, err := registry.ParseWithTimeout("mock", &ParseRequest{})
	assert.NoError(t, err)
	assert.Equal(t, "value", resp.Attributes["key"])
	
	// Test 2: Timeout
	slowMock := &MockParser{
		parseFunc: func(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
			time.Sleep(10 * time.Second)  // Exceed timeout
			return nil, nil
		},
	}
	slowMock.metadataFunc = func() PluginMetadata {
		return PluginMetadata{Name: "slow", Version: "1.0.0", Protocol: "slow"}
	}
	registry.Register(slowMock)
	
	req := &ParseRequest{
		Config: PluginConfig{Timeout: 100 * time.Millisecond},
	}
	_, err = registry.ParseWithTimeout("slow", req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
	
	// Test 3: Panic recovery
	panicMock := &MockParser{
		parseFunc: func(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
			panic("intentional panic for testing")
		},
	}
	panicMock.metadataFunc = func() PluginMetadata {
		return PluginMetadata{Name: "panic", Version: "1.0.0", Protocol: "panic"}
	}
	registry.Register(panicMock)
	
	_, err = registry.ParseWithTimeout("panic", &ParseRequest{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "panic")
}

func TestRegistryListParsers(t *testing.T) {
	registry := &PluginRegistry{
		parsers:  make(map[string]PayloadParser),
		metadata: make(map[string]PluginMetadata),
	}
	
	// Register multiple parsers
	for i := 0; i < 3; i++ {
		mock := &MockParser{}
		mock.metadataFunc = func(i int) func() PluginMetadata {
			return func() PluginMetadata {
				return PluginMetadata{
					Name:     fmt.Sprintf("mock%d", i),
					Version:  "1.0.0",
					Protocol: fmt.Sprintf("proto%d", i),
				}
			}
		}(i)
		registry.Register(mock)
	}
	
	// List parsers
	parsers := registry.ListParsers()
	assert.Len(t, parsers, 3)
}
```

---

### 6.3 Concurrency Tests

```go
func TestRegistryConcurrency(t *testing.T) {
	registry := GetRegistry()
	
	// Concurrent register/deregister
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			
			mock := &MockParser{}
			mock.metadataFunc = func(i int) func() PluginMetadata {
				return func() PluginMetadata {
					return PluginMetadata{
						Name:     fmt.Sprintf("concurrent%d", i),
						Version:  "1.0.0",
						Protocol: fmt.Sprintf("concurrent%d", i),
					}
				}
			}(i)
			
			// Register
			registry.Register(mock)
			
			// Parse
			registry.ParseWithTimeout(fmt.Sprintf("concurrent%d", i), &ParseRequest{})
			
			// Deregister
			registry.Deregister(fmt.Sprintf("concurrent%d", i))
		}(i)
	}
	
	wg.Wait()
	
	// Should not crash or deadlock
}
```

---

## 7. Performance Optimization

### 7.1 Parser Pooling (Future Enhancement)

```go
// ParserPool reduces allocation overhead for frequent parsing
type ParserPool struct {
	protocol string
	pool     *sync.Pool
}

func NewParserPool(protocol string, newFunc func() PayloadParser) *ParserPool {
	return &ParserPool{
		protocol: protocol,
		pool: &sync.Pool{
			New: func() interface{} {
				return newFunc()
			},
		},
	}
}

func (p *ParserPool) Get() PayloadParser {
	return p.pool.Get().(PayloadParser)
}

func (p *ParserPool) Put(parser PayloadParser) {
	p.pool.Put(parser)
}

// Usage in registry:
func (r *PluginRegistry) ParseWithTimeoutPooled(protocol string, req *ParseRequest) (*ParseResponse, error) {
	pool, exists := r.parserPools[protocol]
	if !exists {
		return r.ParseWithTimeout(protocol, req)  // Fallback
	}
	
	parser := pool.Get()
	defer pool.Put(parser)
	
	// ... (rest of implementation)
}
```

**Benefits:**
- Reduces GC pressure
- Faster for high-frequency parsers (OpenAI)
- Reuses parser internal buffers

---

### 7.2 Lazy Loading

```go
// LazyParser wraps actual parser, loads on first use
type LazyParser struct {
	protocol   string
	loadOnce   sync.Once
	actualParser PayloadParser
	loadFunc   func() PayloadParser
}

func (l *LazyParser) Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error) {
	l.loadOnce.Do(func() {
		l.actualParser = l.loadFunc()
	})
	return l.actualParser.Parse(ctx, req)
}

// Benefits: Faster startup, lower memory if parser never used
```

---

## 8. Monitoring & Observability

### Prometheus Metrics

```go
// File: pkg/loxinet/payload_metrics.go

package loxinet

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// Parse call counters
	parseCallsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "loxilb_parser_calls_total",
			Help: "Total number of parser calls",
		},
		[]string{"protocol", "status"},  // status: success, error, timeout, panic
	)
	
	// Parse latency histogram
	parseLatency = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "loxilb_parser_duration_seconds",
			Help:    "Parser execution duration",
			Buckets: []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5},  // 1ms to 5s
		},
		[]string{"protocol"},
	)
	
	// Registry operations
	registryOperations = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "loxilb_registry_operations_total",
			Help: "Total number of registry operations",
		},
		[]string{"operation"},  // register, deregister, get
	)
)

// InstrumentParseWithTimeout wraps ParseWithTimeout with metrics
func (r *PluginRegistry) InstrumentParseWithTimeout(protocol string, req *ParseRequest) (*ParseResponse, error) {
	startTime := time.Now()
	
	resp, err := r.ParseWithTimeout(protocol, req)
	
	duration := time.Since(startTime).Seconds()
	parseLatency.WithLabelValues(protocol).Observe(duration)
	
	status := "success"
	if err != nil {
		if err.Error() == "timeout" {
			status = "timeout"
		} else if err.Error() == "panic" {
			status = "panic"
		} else {
			status = "error"
		}
	}
	parseCallsTotal.WithLabelValues(protocol, status).Inc()
	
	return resp, err
}
```

---

## Summary

### Deliverables

| Component | File | Status |
|-----------|------|--------|
| Plugin interface | `pkg/loxinet/payload_plugin.go` | ✅ Designed |
| Plugin registry | `pkg/loxinet/payload_registry.go` | ✅ Designed |
| Auto-discovery | `pkg/plugins/plugins.go` | ✅ Designed |
| Mock parser | `pkg/loxinet/payload_plugin_test.go` | ✅ Designed |
| Registry tests | `pkg/loxinet/payload_registry_test.go` | ✅ Designed |
| Metrics | `pkg/loxinet/payload_metrics.go` | ✅ Designed |

---

### Implementation Timeline

**Phase 1: Core Interface (1-2 days)**
- [ ] Define `PayloadParser` interface
- [ ] Define request/response types
- [ ] Define metadata types
- [ ] Unit tests for types

**Phase 2: Registry (2-3 days)**
- [ ] Implement `PluginRegistry`
- [ ] Implement timeout protection
- [ ] Implement panic recovery
- [ ] Unit tests for registry

**Phase 3: Discovery (1 day)**
- [ ] Implement auto-discovery
- [ ] Test init() flow
- [ ] Integration tests

**Phase 4: Metrics (1 day)**
- [ ] Implement Prometheus metrics
- [ ] Test metric collection
- [ ] Grafana dashboard

**Total: 5-7 days**

---

### Next Documents

- **Part 2:** `MCP_UNIFIED_CONTROLPLANE_2_PARSERS.md` - Parser implementations (OpenAI, MCP, GraphQL)
- **Part 3:** `MCP_UNIFIED_CONTROLPLANE_3_ENRICHMENT.md` - Span enrichment, cleanup layers
- **Part 4:** `MCP_UNIFIED_CONTROLPLANE_4_OPERATIONS.md` - REST API, deployment, monitoring

---

**End of Control Plane Plugin Architecture Document**
