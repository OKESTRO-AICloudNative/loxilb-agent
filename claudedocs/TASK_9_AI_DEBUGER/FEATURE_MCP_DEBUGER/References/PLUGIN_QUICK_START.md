# Plugin Architecture - Quick Start Guide

**For:** Developers adding new protocol parsers  
**Time to first plugin:** ~2 hours

---

## 1. Create Your Parser (5 minutes)

```go
// File: pkg/plugins/myprotocol/myprotocol_parser.go

package myprotocol

import (
	"context"
	"github.com/loxilb-io/loxilb/pkg/loxinet"
)

type MyProtocolParser struct{}

// Required: Implement PayloadParser interface
var _ loxinet.PayloadParser = (*MyProtocolParser)(nil)

func (p *MyProtocolParser) Metadata() loxinet.PluginMetadata {
	return loxinet.PluginMetadata{
		Name:        "myprotocol_v1",
		Version:     "1.0.0",
		Protocol:    "myprotocol",  // MUST match catalog config
		Description: "My custom protocol parser",
		Author:      "Your Name",
	}
}

func (p *MyProtocolParser) Validate(body []byte) bool {
	// Quick check: Is this body valid for your protocol?
	return len(body) > 0  // TODO: Real validation
}

func (p *MyProtocolParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	// TODO: Parse body and extract attributes
	attrs := map[string]interface{}{
		"myprotocol.field1": "value1",
		"myprotocol.field2": 123,
	}
	
	return &loxinet.ParseResponse{
		Attributes: attrs,
	}, nil
}
```

---

## 2. Register Your Parser (2 minutes)

```go
// File: pkg/plugins/plugins.go

package plugins

import (
	"github.com/loxilb-io/loxilb/pkg/plugins/myprotocol"  // ADD THIS
)

func RegisterBuiltinPlugins() {
	registry := loxinet.GetRegistry()
	
	registry.Register(&openai.OpenAIParser{})
	registry.Register(&myprotocol.MyProtocolParser{})  // ADD THIS
}
```

---

## 3. Configure Catalog (3 minutes)

```yaml
# config/service-catalogs.yaml

catalogs:
  - id: 99
    name: "my-service"
    protocol: "myprotocol"  # MUST match parser Metadata().Protocol
    routing:
      path_prefix: "/api/"
    tracing:
      deep_inspection: true
      sample_rate: 10
      fields:
        - field1
        - field2
```

---

## 4. Test (5 minutes)

```bash
# Build loxilb
go build

# Check plugin is registered
curl http://localhost:11111/config/plugins | jq
# Should show: {"name": "myprotocol_v1", "protocol": "myprotocol", ...}

# Generate traffic
curl -X POST http://your-lb-vip/api/test \
  -d '{"test": "data"}'

# Check Jaeger for spans with attributes:
# - myprotocol.field1 = "value1"
# - myprotocol.field2 = 123
```

---

## Common Patterns

### Extract JSON Field

```go
func (p *MyParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(req.Body, &data); err != nil {
		return nil, err
	}
	
	attrs := map[string]interface{}{}
	if model, ok := data["model"].(string); ok {
		attrs["myprotocol.model"] = model
	}
	
	return &loxinet.ParseResponse{Attributes: attrs}, nil
}
```

### Handle Multiple Formats

```go
func (p *MyParser) Validate(body []byte) bool {
	// Try JSON
	var tmp map[string]interface{}
	if json.Unmarshal(body, &tmp) == nil {
		return true
	}
	
	// Try XML
	if strings.HasPrefix(string(body), "<?xml") {
		return true
	}
	
	return false
}
```

### Timeout Protection (Built-in)

```go
// Registry automatically applies timeout (5s default)
// No need to handle in your parser!
func (p *MyParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	// Just check context if doing long operations
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	
	// Your parsing logic...
	return &loxinet.ParseResponse{...}, nil
}
```

### PII Redaction

```go
func (p *MyParser) Parse(ctx context.Context, req *loxinet.ParseRequest) (*loxinet.ParseResponse, error) {
	// ... parse body ...
	
	var redactedBody []byte
	if req.Config.PIIRedaction {
		redactedBody = redactEmails(req.Body)
	}
	
	return &loxinet.ParseResponse{
		Attributes:   attrs,
		RedactedBody: redactedBody,
	}, nil
}
```

---

## Debugging

### Enable Debug Logs

```bash
# Set log level
export LOXILB_LOG_LEVEL=debug

# Check parser registration
grep "PluginRegistry" /var/log/loxilb/loxilb.log

# Check parse attempts
grep "PayloadEnricher" /var/log/loxilb/loxilb.log
```

### Test Parser Directly

```go
// your_parser_test.go

func TestMyParser(t *testing.T) {
	parser := &MyProtocolParser{}
	
	req := &loxinet.ParseRequest{
		Body: []byte(`{"test": "data"}`),
		Config: loxinet.PluginConfig{
			Fields: []string{"field1"},
		},
	}
	
	resp, err := parser.Parse(context.Background(), req)
	assert.NoError(t, err)
	assert.Equal(t, "value1", resp.Attributes["myprotocol.field1"])
}
```

---

## FAQ

**Q: My parser isn't being called. Why?**

A: Check:
1. Protocol in catalog matches parser: `catalog.protocol == parser.Metadata().Protocol`
2. Deep inspection enabled: `catalog.tracing.deep_inspection = true`
3. Traffic is sampled: `sample_rate > 0`
4. Body is being captured: Check tmpfs files: `ls /dev/shm/loxilb-trace/`

**Q: How do I handle streaming responses?**

A: Set `SupportsStreaming: true` in Metadata(). Parser will receive complete body after stream ends.

**Q: Can I have multiple parsers for the same protocol?**

A: No. Last registered parser wins. Use parser versioning in name instead.

**Q: How do I access HTTP headers?**

A: Headers are in `req.Headers` map. Currently limited to Host and Content-Type. Extend TraceEvent struct to add more.

---

## Next Steps

- See [MCP_9_PLUGIN_ARCHITECTURE.md](./MCP_9_PLUGIN_ARCHITECTURE.md) for full architecture
- See [pkg/plugins/openai/](../../pkg/plugins/openai/) for production example
- See [MCP_8_PAYLOAD_DEEP_INSPECTION.md](./MCP_8_PAYLOAD_DEEP_INSPECTION.md) for integration details
