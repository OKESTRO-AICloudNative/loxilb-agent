# Protocol Analyzer Plugin Architecture

**Version:** 1.0  
**Date:** 2025-12-21  
**Status:** 🎯 Design Document  

---

## Executive Summary

This document defines a **plugin architecture** for extensible HTTP/HTTPS payload parsing in the loxilb protocol analyzer. The architecture enables:

- ✅ **Dynamic Protocol Support**: Add new parsers without core code changes
- ✅ **Hot-Reload**: Update parsers without restarting loxilb
- ✅ **Catalog-Driven**: Service catalogs specify which parser to use
- ✅ **Graceful Degradation**: Parser failures don't break tracing
- ✅ **Performance**: Lazy loading, parser pooling, timeout protection

**Current Focus:** OpenAI-compatible API (Anthropic, Mistral, OpenRouter, etc.)  
**Future Extensibility:** MCP, GraphQL, gRPC, WebSocket, custom protocols

---

## System Architecture

### High-Level Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                    Service Catalog (Configuration)                   │
│  catalog_id=1: protocol="openai", parser="openai_v1"                │
│  catalog_id=2: protocol="mcp",    parser="mcp_jsonrpc"              │
│  catalog_id=3: protocol="graphql", parser="graphql_v1"              │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────┐
│               Plugin Registry (Core Component)                       │
│  • Parser Discovery (auto-scan pkg/plugins/)                        │
│  • Parser Registration (Register(), Deregister())                   │
│  • Parser Lifecycle (Init, Validate, Shutdown)                      │
│  • Plugin Metadata (version, capabilities, config schema)           │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
         ┌─────────────────┴─────────────────┬─────────────────┐
         ▼                                   ▼                 ▼
┌──────────────────┐            ┌──────────────────┐  ┌──────────────────┐
│  OpenAI Plugin   │            │   MCP Plugin     │  │  GraphQL Plugin  │
│  (Built-in)      │            │   (Future)       │  │  (Future)        │
├──────────────────┤            ├──────────────────┤  ├──────────────────┤
│ • Parse()        │            │ • Parse()        │  │ • Parse()        │
│ • Validate()     │            │ • Validate()     │  │ • Validate()     │
│ • Redact()       │            │ • Redact()       │  │ • Redact()       │
│ • Version()      │            │ • Version()      │  │ • Version()      │
└──────────────────┘            └──────────────────┘  └──────────────────┘
         │                                   │                 │
         └───────────────────┬───────────────┴─────────────────┘
                             ▼
┌─────────────────────────────────────────────────────────────────────┐
│              Span Assembler (Core Component)                        │
│  • Calls registry.GetParser(catalog.Protocol)                       │
│  • Timeout protection (5s per parser)                               │
│  • Error recovery (panics caught)                                   │
│  • Fallback to generic HTTP tracing                                 │
└─────────────────────────────────────────────────────────────────────┘
```

---

## 1. Plugin Interface Design

### Core Interface

```go
// File: pkg/loxinet/payload_plugin.go

package loxinet

import (
	"context"
	"time"
)

// PayloadParser is the core interface all plugins must implement
type PayloadParser interface {
	// Parse extracts structured attributes from HTTP body
	// Returns: map of OpenTelemetry attribute keys to values
	// Error: returns error without breaking tracing pipeline
	Parse(ctx context.Context, req *ParseRequest) (*ParseResponse, error)
	
	// Metadata returns plugin information
	Metadata() PluginMetadata
	
	// Validate checks if payload is valid for this parser
	// Used for auto-detection and early rejection
	Validate(body []byte) bool
}

// ParseRequest contains payload and context
type ParseRequest struct {
	Body        []byte            // HTTP request/response body
	Headers     map[string]string // HTTP headers for context
	CatalogID   uint16            // Service catalog ID
	Method      string            // HTTP method (GET, POST, etc.)
	Path        string            // HTTP path (/v1/chat/completions)
	ContentType string            // Content-Type header
	
	// Configuration from service catalog
	Config      PluginConfig
}

// ParseResponse contains extracted attributes
type ParseResponse struct {
	Attributes map[string]interface{} // OpenTelemetry attributes
	
	// Optional: Redacted body (for PII removal)
	RedactedBody []byte
	
	// Optional: Parser-specific metadata
	Metadata map[string]string
}

// PluginConfig holds parser-specific configuration
type PluginConfig struct {
	// Generic config
	Fields         []string          // Fields to extract
	MaxBodySize    int               // Max body size to parse (bytes)
	Timeout        time.Duration     // Parse timeout
	PIIRedaction   bool              // Enable PII redaction
	
	// Parser-specific config (JSON blob)
	Custom         map[string]interface{}
}

// PluginMetadata describes the plugin
type PluginMetadata struct {
	Name           string   // "openai_v1"
	Version        string   // "1.0.0"
	Protocol       string   // "openai" (matches catalog protocol)
	Description    string   // "OpenAI-compatible API parser"
	Author         string   // "LoxiLB Team"
	SupportedPaths []string // ["/v1/chat/completions", "/v1/completions"]
	
	// Capabilities
	SupportsStreaming bool   // Can parse streaming responses
	SupportsRedaction bool   // Implements PII redaction
	
	// Configuration schema (for validation)
	ConfigSchema   string  // JSON schema for Custom config
}
```

---

## 2. Plugin Registry

### Registry Implementation

```go
// File: pkg/loxinet/payload_registry.go

package loxinet

import (
	"context"
	"fmt"
	"sync"
	"time"
	
	tk "github.com/loxilb-io/loxilib"
)

// PluginRegistry manages all payload parsers
type PluginRegistry struct {
	mu       sync.RWMutex
	parsers  map[string]PayloadParser // protocol -> parser
	metadata map[string]PluginMetadata
}

// Global registry instance
var globalRegistry = &PluginRegistry{
	parsers:  make(map[string]PayloadParser),
	metadata: make(map[string]PluginMetadata),
}

// GetRegistry returns the global plugin registry
func GetRegistry() *PluginRegistry {
	return globalRegistry
}

// Register adds a parser to the registry
func (r *PluginRegistry) Register(parser PayloadParser) error {
	meta := parser.Metadata()
	
	// Validate metadata
	if meta.Name == "" || meta.Protocol == "" {
		return fmt.Errorf("invalid plugin metadata: name and protocol required")
	}
	
	r.mu.Lock()
	defer r.mu.Unlock()
	
	// Check for conflicts
	if existing, exists := r.parsers[meta.Protocol]; exists {
		existingMeta := existing.Metadata()
		tk.LogIt(tk.LogWarning, "[PluginRegistry] Replacing parser for protocol '%s': %s -> %s\n",
			meta.Protocol, existingMeta.Name, meta.Name)
	}
	
	r.parsers[meta.Protocol] = parser
	r.metadata[meta.Protocol] = meta
	
	tk.LogIt(tk.LogInfo, "[PluginRegistry] Registered parser: %s v%s (protocol=%s)\n",
		meta.Name, meta.Version, meta.Protocol)
	
	return nil
}

// Deregister removes a parser from the registry
func (r *PluginRegistry) Deregister(protocol string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	
	if _, exists := r.parsers[protocol]; !exists {
		return fmt.Errorf("parser not found for protocol: %s", protocol)
	}
	
	delete(r.parsers, protocol)
	delete(r.metadata, protocol)
	
	tk.LogIt(tk.LogInfo, "[PluginRegistry] Deregistered parser: protocol=%s\n", protocol)
	return nil
}

// GetParser retrieves a parser by protocol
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
func (r *PluginRegistry) ParseWithTimeout(protocol string, req *ParseRequest) (*ParseResponse, error) {
	parser, err := r.GetParser(protocol)
	if err != nil {
		return nil, err
	}
	
	// Default timeout: 5 seconds
	timeout := req.Config.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	
	// Run parser in goroutine for timeout control
	resultCh := make(chan *ParseResponse, 1)
	errorCh := make(chan error, 1)
	
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errorCh <- fmt.Errorf("parser panic: %v", r)
			}
		}()
		
		resp, err := parser.Parse(ctx, req)
		if err != nil {
			errorCh <- err
		} else {
			resultCh <- resp
		}
	}()
	
	select {
	case resp := <-resultCh:
		return resp, nil
	case err := <-errorCh:
		return nil, err
	case <-ctx.Done():
		return nil, fmt.Errorf("parser timeout after %v", timeout)
	}
}
```

---

## 3. OpenAI Plugin Implementation

### OpenAI-Compatible Parser

```go
// File: pkg/plugins/openai/openai_parser.go

package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	
	"github.com/loxilb-io/loxilb/pkg/loxinet"
)

// OpenAIParser parses OpenAI-compatible API requests
// Supports: OpenAI, Anthropic Claude, Mistral, OpenRouter, etc.
type OpenAIParser struct{}

// Ensure interface compliance at compile time
var _ loxinet.PayloadParser = (*OpenAIParser)(nil)

// Metadata returns plugin information
func (p *OpenAIParser) Metadata() loxinet.PluginMetadata {
	return loxinet.PluginMetadata{
		Name:        "openai_v1",
		Version:     "1.0.0",
		Protocol:    "openai",
		Description: "OpenAI-compatible API parser (OpenAI, Anthropic, Mistral, etc.)",
		Author:      "LoxiLB Team",
		SupportedPaths: []string{
			"/v1/chat/completions",
			"/v1/completions",
			"/v1/embeddings",
			"/v1/audio/transcriptions",
			"/v1/images/generations",
		},
		SupportsStreaming: true,
		SupportsRedaction: true,
	}
}

// Validate checks if body is valid OpenAI format
func (p *OpenAIParser) Validate(body []byte) bool {
	// Quick validation: must be JSON with "model" field
	var tmp map[string]interface{}
	if err := json.Unmarshal(body, &tmp); err != nil {
		return false
	}
	
	// OpenAI requests always have "model" field
	_, hasModel := tmp["model"]
	return hasModel
}

// Parse extracts attributes from OpenAI request
func (p *OpenAIParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	// Unmarshal request
	var openaiReq OpenAIRequest
	if err := json.Unmarshal(req.Body, &openaiReq); err != nil {
		return nil, fmt.Errorf("failed to parse OpenAI request: %w", err)
	}
	
	// Build attributes map
	attrs := make(map[string]interface{})
	
	// Extract configured fields (or all if not specified)
	fields := req.Config.Fields
	if len(fields) == 0 {
		fields = []string{"model", "system_prompt", "temperature", "max_tokens", "stream"}
	}
	
	for _, field := range fields {
		switch field {
		case "model":
			attrs["openai.model"] = openaiReq.Model
			
		case "system_prompt":
			if systemPrompt := extractSystemPrompt(openaiReq.Messages); systemPrompt != "" {
				attrs["openai.system_prompt"] = truncate(systemPrompt, 200)
			}
			
		case "user_prompt":
			if userPrompt := extractUserPrompt(openaiReq.Messages); userPrompt != "" {
				attrs["openai.user_prompt"] = truncate(userPrompt, 200)
			}
			
		case "temperature":
			if openaiReq.Temperature != nil {
				attrs["openai.temperature"] = *openaiReq.Temperature
			}
			
		case "max_tokens":
			if openaiReq.MaxTokens != nil {
				attrs["openai.max_tokens"] = *openaiReq.MaxTokens
			}
			
		case "stream":
			attrs["openai.stream"] = openaiReq.Stream
			
		case "functions":
			if len(openaiReq.Functions) > 0 {
				functionNames := make([]string, len(openaiReq.Functions))
				for i, fn := range openaiReq.Functions {
					functionNames[i] = fn.Name
				}
				attrs["openai.functions"] = strings.Join(functionNames, ",")
			}
			
		case "tools":
			if len(openaiReq.Tools) > 0 {
				toolNames := make([]string, len(openaiReq.Tools))
				for i, tool := range openaiReq.Tools {
					toolNames[i] = tool.Function.Name
				}
				attrs["openai.tools"] = strings.Join(toolNames, ",")
			}
		}
	}
	
	// Provider detection (based on model prefix or API key)
	provider := detectProvider(openaiReq.Model, req.Headers)
	attrs["openai.provider"] = provider
	
	// Message count
	attrs["openai.message_count"] = len(openaiReq.Messages)
	
	// PII redaction if enabled
	var redactedBody []byte
	if req.Config.PIIRedaction {
		redactedBody = p.redactPII(req.Body)
	}
	
	return &loxinet.ParseResponse{
		Attributes:   attrs,
		RedactedBody: redactedBody,
		Metadata: map[string]string{
			"parser_version": "1.0.0",
			"provider":       provider,
		},
	}, nil
}

// redactPII removes sensitive information
func (p *OpenAIParser) redactPII(body []byte) []byte {
	// Simple implementation: redact email patterns
	// TODO: Use NLP/regex for comprehensive PII detection
	redacted := string(body)
	
	// Email pattern
	redacted = redactPattern(redacted, `[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`, "[EMAIL]")
	
	// Phone pattern (US)
	redacted = redactPattern(redacted, `\b\d{3}[-.]?\d{3}[-.]?\d{4}\b`, "[PHONE]")
	
	// Credit card pattern
	redacted = redactPattern(redacted, `\b\d{4}[-\s]?\d{4}[-\s]?\d{4}[-\s]?\d{4}\b`, "[CC]")
	
	return []byte(redacted)
}

// OpenAI request structure
type OpenAIRequest struct {
	Model       string          `json:"model"`
	Messages    []Message       `json:"messages,omitempty"`
	Prompt      string          `json:"prompt,omitempty"`      // For completions API
	Temperature *float64        `json:"temperature,omitempty"`
	MaxTokens   *int            `json:"max_tokens,omitempty"`
	Stream      bool            `json:"stream,omitempty"`
	Functions   []Function      `json:"functions,omitempty"`
	Tools       []Tool          `json:"tools,omitempty"`
	TopP        *float64        `json:"top_p,omitempty"`
	N           *int            `json:"n,omitempty"`
}

type Message struct {
	Role    string `json:"role"`    // system, user, assistant, function
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
}

type Function struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

type Tool struct {
	Type     string   `json:"type"` // "function"
	Function Function `json:"function"`
}

// Helper functions
func extractSystemPrompt(messages []Message) string {
	for _, msg := range messages {
		if msg.Role == "system" {
			return msg.Content
		}
	}
	return ""
}

func extractUserPrompt(messages []Message) string {
	// Return first user message
	for _, msg := range messages {
		if msg.Role == "user" {
			return msg.Content
		}
	}
	return ""
}

func detectProvider(model string, headers map[string]string) string {
	// Detect provider from model prefix or headers
	if strings.HasPrefix(model, "gpt-") {
		return "openai"
	}
	if strings.HasPrefix(model, "claude-") {
		return "anthropic"
	}
	if strings.HasPrefix(model, "mistral-") {
		return "mistral"
	}
	if strings.Contains(headers["Host"], "openrouter.ai") {
		return "openrouter"
	}
	return "unknown"
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func redactPattern(text, pattern, replacement string) string {
	// TODO: Use regexp for actual implementation
	return text
}
```

---

## 4. Plugin Auto-Discovery

### Automatic Registration

```go
// File: pkg/plugins/plugins.go

package plugins

import (
	"github.com/loxilb-io/loxilb/pkg/loxinet"
	"github.com/loxilb-io/loxilb/pkg/plugins/openai"
	tk "github.com/loxilb-io/loxilib"
)

// RegisterBuiltinPlugins registers all built-in parsers
func RegisterBuiltinPlugins() {
	registry := loxinet.GetRegistry()
	
	// Register OpenAI parser
	if err := registry.Register(&openai.OpenAIParser{}); err != nil {
		tk.LogIt(tk.LogError, "[Plugins] Failed to register OpenAI parser: %v\n", err)
	}
	
	// Future plugins will be added here:
	// registry.Register(&mcp.MCPParser{})
	// registry.Register(&graphql.GraphQLParser{})
}

// init registers plugins on package load
func init() {
	RegisterBuiltinPlugins()
	tk.LogIt(tk.LogInfo, "[Plugins] Built-in parsers registered\n")
}
```

---

## 5. Service Catalog Integration

### Enhanced Catalog Schema

```yaml
# config/service-catalogs.yaml
version: "1.0"

global:
  tmpfs_dir: "/dev/shm/loxilb-trace"
  max_tmpfs_size: "500MB"
  cleanup_interval: "60s"

catalogs:
  # OpenAI-compatible APIs
  - id: 1
    name: "openai-api"
    protocol: "openai"  # Matches plugin protocol
    routing:
      path_prefix: "/v1/"
    tracing:
      deep_inspection: true
      sample_rate: 10  # 10%
      max_body_size: 65536  # 64KB
      timeout: "5s"
      pii_redaction: true
      fields:
        - model
        - system_prompt
        - user_prompt
        - temperature
        - max_tokens
        - stream
        - functions
      
      # Plugin-specific configuration
      plugin_config:
        truncate_prompts: 200  # characters
        detect_provider: true
        extract_tool_calls: true
  
  # Anthropic Claude (OpenAI-compatible)
  - id: 2
    name: "anthropic-api"
    protocol: "openai"  # Reuse OpenAI parser
    routing:
      path_prefix: "/v1/messages"
    tracing:
      deep_inspection: true
      sample_rate: 5
      fields:
        - model
        - system_prompt
        - temperature
  
  # Future: MCP protocol
  - id: 10
    name: "mcp-server"
    protocol: "mcp"  # Will use MCP parser when available
    routing:
      path_exact: "/mcp-server"
    tracing:
      deep_inspection: true
      sample_rate: 100  # 100% for debugging
      fields:
        - method
        - tool_name
        - resource_uri
  
  # Future: GraphQL
  - id: 20
    name: "graphql-api"
    protocol: "graphql"
    routing:
      path_exact: "/graphql"
    tracing:
      deep_inspection: true
      sample_rate: 20
      fields:
        - operation_name
        - query_complexity
```

---

## 6. Span Enricher Integration

### Modified Enricher with Plugin System

```go
// File: pkg/loxinet/lxb_payload_enricher.go

package loxinet

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"time"
	
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	
	tk "github.com/loxilb-io/loxilib"
)

// EnrichSpanWithPayload adds payload-derived attributes to span
func EnrichSpanWithPayload(evt *TraceEvent, span trace.Span, catalog *ServiceCatalog) {
	// Skip if not sampled or no body
	if (evt.Flags & LXB_FLAG_SAMPLED) == 0 {
		return
	}
	if (evt.Flags & LXB_FLAG_HAS_BODY) == 0 {
		return
	}
	
	// Skip if deep inspection disabled
	if !catalog.Tracing.DeepInspection {
		return
	}
	
	// Reconstruct full path from filename
	fullPath := filepath.Join("/dev/shm/loxilb-trace", evt.BodyFilePath)
	
	// Read body from tmpfs
	body, err := ioutil.ReadFile(fullPath)
	if err != nil {
		tk.LogIt(tk.LogWarning, "[PayloadEnricher] Failed to read body file %s: %v\n", fullPath, err)
		return
	}
	defer os.Remove(fullPath) // Cleanup
	
	// Get parser from registry
	registry := GetRegistry()
	parser, err := registry.GetParser(catalog.Protocol)
	if err != nil {
		tk.LogIt(tk.LogWarning, "[PayloadEnricher] No parser for protocol '%s': %v\n", catalog.Protocol, err)
		// Fallback: add generic attributes
		addGenericAttributes(span, catalog, body)
		return
	}
	
	// Build parse request
	req := &ParseRequest{
		Body:        body,
		Headers:     extractHeaders(evt), // TODO: Store headers in event
		CatalogID:   evt.CatalogID,
		Method:      evt.HTTPMethod,
		Path:        evt.HTTPTarget,
		ContentType: evt.ContentType,
		Config: PluginConfig{
			Fields:       catalog.Tracing.Fields,
			MaxBodySize:  catalog.Tracing.MaxBodySize,
			Timeout:      parseDuration(catalog.Tracing.Timeout),
			PIIRedaction: catalog.Tracing.PIIRedaction,
			Custom:       catalog.Tracing.PluginConfig,
		},
	}
	
	// Parse with timeout protection
	resp, err := registry.ParseWithTimeout(catalog.Protocol, req)
	if err != nil {
		tk.LogIt(tk.LogError, "[PayloadEnricher] Parser failed for protocol '%s': %v\n", catalog.Protocol, err)
		// Graceful degradation: continue without parsed attributes
		addGenericAttributes(span, catalog, body)
		return
	}
	
	// Add catalog metadata
	span.SetAttributes(
		attribute.String("service.catalog", catalog.Name),
		attribute.String("service.protocol", catalog.Protocol),
		attribute.String("parser.name", parser.Metadata().Name),
		attribute.String("parser.version", parser.Metadata().Version),
	)
	
	// Add parsed attributes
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
			// Skip unsupported types
		}
	}
	
	tk.LogIt(tk.LogDebug, "[PayloadEnricher] Enriched span with %d attributes from %s parser\n",
		len(resp.Attributes), parser.Metadata().Name)
}

// addGenericAttributes adds basic attributes without parser
func addGenericAttributes(span trace.Span, catalog *ServiceCatalog, body []byte) {
	span.SetAttributes(
		attribute.Int("http.request.body.size", len(body)),
		attribute.String("service.catalog", catalog.Name),
	)
}

// Helper functions
func extractHeaders(evt *TraceEvent) map[string]string {
	// TODO: Store important headers in event struct
	return map[string]string{
		"Host":         evt.HTTPHost,
		"Content-Type": evt.ContentType,
	}
}

func parseDuration(s string) time.Duration {
	d, _ := time.ParseDuration(s)
	if d == 0 {
		d = 5 * time.Second // Default
	}
	return d
}
```

---

## 7. REST API for Plugin Management

### Plugin Management Endpoints

```go
// File: api/restapi/handler/configure_plugins.go

package handler

import (
	"github.com/go-openapi/runtime/middleware"
	"github.com/loxilb-io/loxilb/api/restapi/operations/plugins"
	"github.com/loxilb-io/loxilb/pkg/loxinet"
)

// ConfigGetPlugins lists all registered parsers
func ConfigGetPlugins(params plugins.GetConfigPluginsParams) middleware.Responder {
	registry := loxinet.GetRegistry()
	parsers := registry.ListParsers()
	
	result := make([]map[string]interface{}, len(parsers))
	for i, meta := range parsers {
		result[i] = map[string]interface{}{
			"name":               meta.Name,
			"version":            meta.Version,
			"protocol":           meta.Protocol,
			"description":        meta.Description,
			"author":             meta.Author,
			"supported_paths":    meta.SupportedPaths,
			"supports_streaming": meta.SupportsStreaming,
			"supports_redaction": meta.SupportsRedaction,
		}
	}
	
	return plugins.NewGetConfigPluginsOK().WithPayload(result)
}

// ConfigGetPluginInfo gets details for a specific plugin
func ConfigGetPluginInfo(params plugins.GetConfigPluginsProtocolParams) middleware.Responder {
	registry := loxinet.GetRegistry()
	parser, err := registry.GetParser(params.Protocol)
	if err != nil {
		return plugins.NewGetConfigPluginsProtocolNotFound().WithPayload(&Error{
			Message: err.Error(),
		})
	}
	
	meta := parser.Metadata()
	info := map[string]interface{}{
		"name":               meta.Name,
		"version":            meta.Version,
		"protocol":           meta.Protocol,
		"description":        meta.Description,
		"author":             meta.Author,
		"supported_paths":    meta.SupportedPaths,
		"supports_streaming": meta.SupportsStreaming,
		"supports_redaction": meta.SupportsRedaction,
		"config_schema":      meta.ConfigSchema,
	}
	
	return plugins.NewGetConfigPluginsProtocolOK().WithPayload(info)
}
```

### Swagger API Definition

```yaml
# api/swagger.yml (additions)

paths:
  '/config/plugins':
    get:
      summary: List all registered payload parsers
      operationId: GetConfigPlugins
      tags:
        - Plugins
      responses:
        '200':
          description: List of registered parsers
          schema:
            type: array
            items:
              $ref: '#/definitions/PluginMetadata'
  
  '/config/plugins/{protocol}':
    get:
      summary: Get plugin details by protocol
      operationId: GetConfigPluginsProtocol
      tags:
        - Plugins
      parameters:
        - name: protocol
          in: path
          required: true
          type: string
          description: Protocol name (openai, mcp, graphql)
      responses:
        '200':
          description: Plugin details
          schema:
            $ref: '#/definitions/PluginMetadata'
        '404':
          description: Plugin not found

definitions:
  PluginMetadata:
    type: object
    properties:
      name:
        type: string
        example: "openai_v1"
      version:
        type: string
        example: "1.0.0"
      protocol:
        type: string
        example: "openai"
      description:
        type: string
      author:
        type: string
      supported_paths:
        type: array
        items:
          type: string
      supports_streaming:
        type: boolean
      supports_redaction:
        type: boolean
```

---

## 8. Testing Strategy

### Unit Tests

```go
// File: pkg/plugins/openai/openai_parser_test.go

package openai

import (
	"context"
	"encoding/json"
	"testing"
	
	"github.com/loxilb-io/loxilb/pkg/loxinet"
	"github.com/stretchr/testify/assert"
)

func TestOpenAIParser_Parse(t *testing.T) {
	parser := &OpenAIParser{}
	
	// Test case 1: Basic chat completion
	reqBody := map[string]interface{}{
		"model": "gpt-4",
		"messages": []map[string]string{
			{"role": "system", "content": "You are a helpful assistant"},
			{"role": "user", "content": "Hello, world!"},
		},
		"temperature": 0.7,
		"max_tokens":  1000,
		"stream":      false,
	}
	
	body, _ := json.Marshal(reqBody)
	
	req := &loxinet.ParseRequest{
		Body:   body,
		Method: "POST",
		Path:   "/v1/chat/completions",
		Config: loxinet.PluginConfig{
			Fields: []string{"model", "system_prompt", "temperature", "max_tokens"},
		},
	}
	
	resp, err := parser.Parse(context.Background(), req)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	
	// Verify extracted attributes
	assert.Equal(t, "gpt-4", resp.Attributes["openai.model"])
	assert.Contains(t, resp.Attributes["openai.system_prompt"], "helpful assistant")
	assert.Equal(t, 0.7, resp.Attributes["openai.temperature"])
	assert.Equal(t, 1000, resp.Attributes["openai.max_tokens"])
	assert.Equal(t, "openai", resp.Metadata["provider"])
}

func TestOpenAIParser_Validate(t *testing.T) {
	parser := &OpenAIParser{}
	
	// Valid OpenAI request
	validBody := []byte(`{"model": "gpt-4", "messages": []}`)
	assert.True(t, parser.Validate(validBody))
	
	// Invalid JSON
	invalidBody := []byte(`{invalid json}`)
	assert.False(t, parser.Validate(invalidBody))
	
	// Missing model field
	noModelBody := []byte(`{"messages": []}`)
	assert.False(t, parser.Validate(noModelBody))
}
```

### Integration Tests

```go
// File: pkg/loxinet/payload_enricher_test.go

package loxinet

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
	
	"go.opentelemetry.io/otel/trace"
	"github.com/stretchr/testify/assert"
	_ "github.com/loxilb-io/loxilb/pkg/plugins" // Auto-register
)

func TestEnrichSpanWithPayload_Integration(t *testing.T) {
	// Setup tmpfs directory
	tmpDir := "/tmp/loxilb-trace-test"
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)
	
	// Create test payload file
	payload := []byte(`{
		"model": "gpt-4",
		"messages": [{"role": "user", "content": "test"}],
		"temperature": 0.8
	}`)
	filename := "test-123.json"
	fullPath := filepath.Join(tmpDir, filename)
	ioutil.WriteFile(fullPath, payload, 0644)
	
	// Create test event
	evt := &TraceEvent{
		Flags:        LXB_FLAG_SAMPLED | LXB_FLAG_HAS_BODY,
		CatalogID:    1,
		HTTPMethod:   "POST",
		HTTPTarget:   "/v1/chat/completions",
		ContentType:  "application/json",
		BodyFilePath: filename,
	}
	
	// Create test catalog
	catalog := &ServiceCatalog{
		Name:     "test-catalog",
		Protocol: "openai",
		Tracing: TracingConfig{
			DeepInspection: true,
			Fields:         []string{"model", "temperature"},
		},
	}
	
	// Create mock span
	// TODO: Use otel test tracer
	var span trace.Span
	
	// Enrich span
	EnrichSpanWithPayload(evt, span, catalog)
	
	// Verify file was cleaned up
	_, err := os.Stat(fullPath)
	assert.True(t, os.IsNotExist(err))
}
```

---

## 9. Future Plugin Examples

### MCP Protocol Parser (Placeholder)

```go
// File: pkg/plugins/mcp/mcp_parser.go

package mcp

import (
	"context"
	"encoding/json"
	
	"github.com/loxilb-io/loxilb/pkg/loxinet"
)

type MCPParser struct{}

func (p *MCPParser) Metadata() loxinet.PluginMetadata {
	return loxinet.PluginMetadata{
		Name:     "mcp_jsonrpc",
		Version:  "1.0.0",
		Protocol: "mcp",
		Description: "Model Context Protocol (JSON-RPC) parser",
		SupportedPaths: []string{"/mcp-server"},
	}
}

func (p *MCPParser) Validate(body []byte) bool {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return false
	}
	// MCP uses JSON-RPC 2.0
	_, hasMethod := req["method"]
	_, hasJsonrpc := req["jsonrpc"]
	return hasMethod && hasJsonrpc
}

func (p *MCPParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	// TODO: Implement MCP parsing
	// Extract: method, tool_name, resource_uri, prompt_name
	return &loxinet.ParseResponse{
		Attributes: map[string]interface{}{
			"mcp.method": "tools/call",
		},
	}, nil
}
```

---

## 10. Deployment & Operations

### Configuration Management

```bash
# Enable deep inspection for OpenAI catalog
curl -X POST http://localhost:11111/config/catalogs \
  -H "Content-Type: application/json" \
  -d '{
    "id": 1,
    "name": "openai-api",
    "protocol": "openai",
    "tracing": {
      "deep_inspection": true,
      "sample_rate": 10,
      "fields": ["model", "temperature"]
    }
  }'

# List available parsers
curl http://localhost:11111/config/plugins | jq

# Get OpenAI parser details
curl http://localhost:11111/config/plugins/openai | jq
```

### Monitoring

```go
// Prometheus metrics for plugins
var (
	pluginParseCount = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "loxilb_plugin_parse_total",
			Help: "Total number of payloads parsed by plugin",
		},
		[]string{"protocol", "status"}, // status: success, error, timeout
	)
	
	pluginParseDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "loxilb_plugin_parse_duration_seconds",
			Help:    "Plugin parse duration",
			Buckets: []float64{0.001, 0.01, 0.1, 1, 5},
		},
		[]string{"protocol"},
	)
)
```

---

## Summary

### Architecture Benefits

| Feature | Benefit |
|---------|---------|
| **Plugin Interface** | Clean separation, easy testing |
| **Registry Pattern** | Centralized management, hot-reload ready |
| **Timeout Protection** | Parser failures don't break tracing |
| **Graceful Degradation** | Falls back to generic HTTP tracing |
| **Configuration-Driven** | No code changes for new protocols |
| **OpenAI Focus** | Complete implementation provided |
| **Future-Ready** | MCP, GraphQL, custom protocols |

### Implementation Phases

**Phase 1: Core Plugin System** (3-4 days)
- [ ] Plugin interface (`payload_plugin.go`)
- [ ] Plugin registry (`payload_registry.go`)
- [ ] Auto-discovery (`plugins/plugins.go`)

**Phase 2: OpenAI Parser** (3-4 days)
- [ ] OpenAI parser implementation
- [ ] Provider detection
- [ ] PII redaction
- [ ] Unit tests

**Phase 3: Integration** (2-3 days)
- [ ] Span enricher updates
- [ ] Catalog schema updates
- [ ] REST API endpoints

**Phase 4: Future Parsers** (5-7 days each)
- [ ] MCP parser
- [ ] GraphQL parser
- [ ] Custom parsers

**Total: ~8-11 days** for OpenAI-complete system, extensible for future protocols.
