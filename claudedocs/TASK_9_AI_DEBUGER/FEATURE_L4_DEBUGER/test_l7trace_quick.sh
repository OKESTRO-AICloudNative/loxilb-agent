#!/bin/bash

# L7 Tracing Quick Test Script
# Tests HTTP/HTTPS protocol tracing with OpenAI, MCP, and Mock parsers

set -e

LOXICMD="${LOXICMD:-/usr/local/sbin/loxicmd}"
JAEGER_URL="${JAEGER_URL:-http://localhost:16686}"
OTLP_ENDPOINT="${OTLP_ENDPOINT:-localhost:4318}"

echo "============================================"
echo "L7 Tracing Quick Test (HTTP/HTTPS/MCP/AI)"
echo "============================================"
echo "loxicmd:         $LOXICMD"
echo "OTLP Endpoint:   $OTLP_ENDPOINT"
echo "Jaeger UI:       $JAEGER_URL"
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "📊 STEP 1: Check Initial Trace Status"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD get trace status || echo "Tracing not configured yet"
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🔌 STEP 2: Configure OTLP Endpoint"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "Setting OTLP endpoint to: $OTLP_ENDPOINT (HTTP protocol)"
$LOXICMD set trace otlp --endpoint="$OTLP_ENDPOINT" --protocol=http --use-tls=false
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "✅ STEP 3: Enable HTTP/HTTPS Tracing"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD set trace enable
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "📋 STEP 4: List Available Parsers (Optional)"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
if $LOXICMD get trace parsers 2>&1 | grep -q "not yet been implemented\|tracing not enabled"; then
    echo "⚠️  Parser API requires full tracing infrastructure (Phase 3 consumer)"
    echo "   Built-in parsers: openai, mcp, mock"
    echo "   Configure via trace catalogs in /etc/loxilb/trace-catalogs/"
else
    echo "Available protocol parsers:"
    $LOXICMD get trace parsers
fi
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "📚 STEP 5: List Loaded Trace Catalogs (Optional)"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
if $LOXICMD get trace catalogs 2>&1 | grep -q "not yet been implemented"; then
    echo "⚠️  Catalog list API not yet implemented"
    echo "   Check catalog files directly:"
    echo "   - /etc/loxilb/trace-catalogs/"
    echo "   - Examples: openai.yaml, mcp.yaml, mock.yaml"
else
    echo "Configured trace catalogs:"
    $LOXICMD get trace catalogs
fi
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🔍 STEP 6: Check OTLP Configuration"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD get trace otlp
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "📊 STEP 7: Check Trace Status"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD get trace status
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "⏳ STEP 8: Waiting for Traffic"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "Generate some HTTP/HTTPS traffic to loxilb proxy..."
echo "Example requests:"
echo "  # OpenAI API"
echo "  curl -X POST http://loxilb-vip:8080/v1/chat/completions \\"
echo "    -H 'Content-Type: application/json' \\"
echo "    -d '{\"model\":\"gpt-4\",\"messages\":[{\"role\":\"user\",\"content\":\"Hello\"}]}'"
echo ""
echo "  # MCP Protocol"  
echo "  curl -X POST http://loxilb-vip:8080/mcp \\"
echo "    -H 'Content-Type: application/json' \\"
echo "    -d '{\"jsonrpc\":\"2.0\",\"method\":\"tools/list\",\"id\":1}'"
echo ""
echo "Waiting 10 seconds for trace collection..."
sleep 10

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "📈 STEP 9: Check Updated Statistics"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD get trace status
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🛑 STEP 10: Disable HTTP/HTTPS Tracing"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
$LOXICMD set trace disable
echo ""

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "✅ L7 Trace Quick Test Completed!"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""
echo "📊 View Traces:"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "1. Open Jaeger UI: $JAEGER_URL"
echo "   - Service: loxilb"
echo "   - Operation: http_request, openai_completion, mcp_request"
echo ""
echo "2. Search for traces:"
echo "   - Tags: http.method=POST, protocol=openai, catalog=openai"
echo "   - Spans: proxy_request, backend_call, parser_analysis"
echo ""
echo "3. Check loxilb logs:"
echo "   docker logs loxilb 2>&1 | grep 'TRACE_EVENT'"
echo "   docker logs loxilb 2>&1 | grep 'HTTP_SPAN'"
echo "   docker logs loxilb 2>&1 | grep 'PARSER:'"
echo ""
echo "📋 Available Parsers:"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "  • openai  - OpenAI API (GPT models, tokens, streaming)"
echo "  • mcp     - Model Context Protocol (JSON-RPC, tools, prompts)"
echo "  • mock    - Simple JSON parser for testing"
echo ""
echo "📝 Example Trace Catalog YAML:"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "  catalog_name: \"openai\""
echo "  description: \"OpenAI API tracing\""
echo "  version: \"1.0\""
echo "  deep_inspection:"
echo "    enabled: true"
echo "    sample_rate: 100"
echo "    parser_type: \"openai\""
echo "    max_body_size: 65536"
echo "    redact_pii: false"
echo ""
echo "🔧 Advanced Commands:"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "  # Assign parser to catalog (dynamic mapping)"
echo "  loxicmd set trace catalog-parser --catalog-id=1 --parser=openai"
echo ""
echo "  # Get parser assignment for catalog"
echo "  loxicmd get trace catalog-parser --catalog-id=1"
echo ""
echo "  # Configure OTLP with TLS and authentication"
echo "  loxicmd set trace otlp --endpoint=jaeger.example.com:4317 \\"
echo "    --protocol=grpc --use-tls=true \\"
echo "    --header=\"Authorization=Bearer <token>\""
echo ""
echo "✨ Done!"
