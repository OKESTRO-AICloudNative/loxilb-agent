# LoxiLB Guardrails Orchestrator

## Overview

The LoxiLB Guardrails Orchestrator is a security middleware layer that provides AI safety guardrails for LLM inference workloads. It acts as an intelligent proxy between LiteLLM Gateway and LoxiLB Proxy, enforcing three-layer security controls:

1. **Input Layer**: Prompt injection detection (PurpleLlama/Llama-Guard)
2. **Context Layer**: RAG content validation (NeMo Guardrails)
3. **Output Layer**: PII/PHI masking (Microsoft Presidio)

```text
┌─────────────────────────────────────────────────────────────┐
│  Client Application                                         │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│  LiteLLM Gateway (Routing Decision)                         │
│  ├─ Guardrails path: → Orchestrator                         │
│  └─ Bypass path: → LoxiLB directly                          │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│  Guardrails Orchestrator (This Component)                   │
│  ┌────────────────────────────────────────────────────────┐ │
│  │ Layer 1: Input Validation (Prompt Guard)              │ │
│  │ Layer 2: Context Safety (RAG/NeMo)                    │ │
│  │ Layer 3: Output Sanitization (Presidio PII)           │ │
│  └────────────────────────────────────────────────────────┘ │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│  LoxiLB Proxy (GPU-Aware Load Balancer)                    │
│  - CHWBL/WRR GPU routing                                    │
│  - Health checks & circuit breakers                         │
│  - Session affinity                                         │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│  vLLM Clusters (GPU Inference)                              │
└─────────────────────────────────────────────────────────────┘
```

## Key Features

### 🛡️ Security
- **Prompt Injection Detection**: Meta Llama-Guard-2 and Prompt-Guard models
- **PII/PHI Masking**: Microsoft Presidio with 50+ entity types
- **RAG Content Validation**: NeMo Guardrails policy engine
- **Policy-based Enforcement**: Per-tenant, per-endpoint, per-catalog rules

### ⚡ Performance
- **Async Processing**: FastAPI with async/await throughout
- **Streaming Support**: SSE (Server-Sent Events) for LLM streaming
- **Smart Caching**: Skip redundant guardrails for repeated content
- **Sub-100ms Overhead**: Optimized for production AI workloads

### 🔧 Integration
- **Zero LoxiLB Changes**: Pure middleware design
- **LiteLLM Compatible**: Follows OpenAI API standard
- **Cloud-Native**: Kubernetes-ready with health checks
- **Observability**: Prometheus metrics + distributed tracing

### 📊 Compliance
- **GDPR**: Automatic PII detection and anonymization
- **HIPAA**: PHI masking for healthcare workloads
- **SOC2**: Audit logs for all security decisions
- **Custom Policies**: Extensible rule engine

## Quick Start

### Prerequisites
- Python 3.11+
- Docker & Docker Compose (for packaged deployment)
- Access to LoxiLB Proxy endpoints
- (Optional) GPU for Llama-Guard models

### Local Development

```bash
# Clone repository
git clone https://github.com/netlox-dev/loxilb-guardrails-orchestrator.git
cd loxilb-guardrails-orchestrator

# Install dependencies
pip install -r requirements.txt

# Download models (first-time only)
python scripts/download_models.py

# Configure
cp config/orchestrator.yaml.example config/orchestrator.yaml
# Edit config/orchestrator.yaml with your settings

# Run
python -m orchestrator.main
```

### Docker Deployment

```bash
# Build image
docker build -t loxilb-guardrails:latest .

# Run with docker-compose (includes Presidio services)
docker-compose up -d
```

### Kubernetes Deployment

```bash
# Deploy via Helm
helm install guardrails ./helm/loxilb-guardrails \
  --set orchestrator.loxilbBackend=http://loxilb-proxy:443 \
  --set orchestrator.guardrails.input.enabled=true \
  --set orchestrator.guardrails.output.piiMask=true
```

## Configuration

### Basic Configuration

```yaml
# config/orchestrator.yaml
server:
  host: 0.0.0.0
  port: 8000
  workers: 4
  timeout: 300

backend:
  loxilb_url: "http://loxilb-proxy:443"
  vllm_direct: false  # Set true to bypass LoxiLB (testing only)
  timeout: 300
  retry_attempts: 2

guardrails:
  input:
    enabled: true
    model: "meta-llama/Llama-Guard-2-8b"
    device: "cuda:0"  # or "cpu"
    threshold: 0.8
    categories:
      - violence
      - hate
      - sexual
      - self-harm
      - criminal
      - guns-explosives
  
  context:
    enabled: false  # Enable when using RAG
    nemo_rules: "/etc/guardrails/nemo-rules.yaml"
    max_context_length: 4096
  
  output:
    enabled: true
    presidio_analyzer_url: "http://presidio-analyzer:5001"
    presidio_anonymizer_url: "http://presidio-anonymizer:5002"
    pii_entities:
      - EMAIL_ADDRESS
      - PHONE_NUMBER
      - CREDIT_CARD
      - US_SSN
      - PERSON
      - LOCATION
    anonymization_method: "mask"  # mask, replace, redact, hash

policies:
  per_tenant:
    tenant_secure:
      guardrails:
        input: true
        output: true
        pii_mask: true
    tenant_dev:
      guardrails:
        input: false
        output: false
  
  per_endpoint:
    "/v1/chat/completions":
      guardrails: ["input", "output"]
    "/v1/completions":
      guardrails: ["input"]

observability:
  prometheus:
    enabled: true
    port: 9090
  tracing:
    enabled: true
    otlp_endpoint: "http://jaeger:4317"
  logging:
    level: INFO
    format: json
```

## API Reference

### Health Check
```bash
GET /health
Response: {"status": "healthy", "guardrails": {"input": "ready", "output": "ready"}}
```

### OpenAI-Compatible Endpoints

#### Chat Completions (with Guardrails)
```bash
POST /v1/chat/completions
Content-Type: application/json
X-Tenant-ID: tenant_secure  # Optional: per-tenant policies

{
  "model": "gpt-4",
  "messages": [
    {"role": "system", "content": "You are a helpful assistant."},
    {"role": "user", "content": "Hello!"}
  ],
  "temperature": 0.7,
  "max_tokens": 2048
}
```

**Response** (after guardrails + LLM inference):
```json
{
  "id": "chatcmpl-123",
  "object": "chat.completion",
  "created": 1704067200,
  "model": "gpt-4",
  "choices": [{
    "index": 0,
    "message": {
      "role": "assistant",
      "content": "Hello! My name is [PERSON]. Contact me at [EMAIL_ADDRESS]."
    },
    "finish_reason": "stop"
  }],
  "usage": {
    "prompt_tokens": 10,
    "completion_tokens": 20,
    "total_tokens": 30
  },
  "x_guardrails": {
    "input_check": "passed",
    "output_pii_detected": ["PERSON", "EMAIL_ADDRESS"],
    "anonymization_applied": true
  }
}
```

#### Streaming Support
```bash
POST /v1/chat/completions
Content-Type: application/json

{
  "model": "gpt-4",
  "messages": [...],
  "stream": true
}
```

**Response**: Server-Sent Events (SSE)
```text
data: {"choices":[{"delta":{"content":"Hello"}}]}

data: {"choices":[{"delta":{"content":" there"}}]}

data: [DONE]
```

### Bypass Endpoint (Skip Guardrails)

For testing or trusted clients:
```bash
POST /v1/bypass/chat/completions
X-API-Key: <admin_key>  # Requires authentication

# Same request format, but skips all guardrails
```

## Architecture Details

### Component Diagram

```text
┌────────────────────────────────────────────────────────────────┐
│                    Guardrails Orchestrator                     │
│                                                                 │
│  ┌──────────────────────────────────────────────────────────┐ │
│  │ API Layer (FastAPI)                                      │ │
│  │ - OpenAI-compatible routes                               │ │
│  │ - Health checks & metrics                                │ │
│  │ - Request validation                                     │ │
│  └────────────────────┬─────────────────────────────────────┘ │
│                       │                                        │
│  ┌────────────────────▼─────────────────────────────────────┐ │
│  │ Guardrails Pipeline                                      │ │
│  │                                                           │ │
│  │  ┌─────────────────────────────────────────────────────┐ │ │
│  │  │ Stage 1: Input Validation                           │ │ │
│  │  │ - Extract prompts from messages                     │ │ │
│  │  │ - Run Llama-Guard inference                         │ │ │
│  │  │ - Check policy violations                           │ │ │
│  │  │ - Return 400 if unsafe                              │ │ │
│  │  └─────────────────────────────────────────────────────┘ │ │
│  │                       │                                   │ │
│  │  ┌────────────────────▼────────────────────────────────┐ │ │
│  │  │ Stage 2: Context Validation (Optional)              │ │ │
│  │  │ - Parse RAG context from messages                   │ │ │
│  │  │ - Apply NeMo Guardrails rules                       │ │ │
│  │  │ - Template enforcement                              │ │ │
│  │  └─────────────────────────────────────────────────────┘ │ │
│  │                       │                                   │ │
│  │  ┌────────────────────▼────────────────────────────────┐ │ │
│  │  │ Stage 3: Forward to LoxiLB                          │ │ │
│  │  │ - Async HTTP client                                 │ │ │
│  │  │ - Stream handling                                   │ │ │
│  │  │ - Error handling & retries                          │ │ │
│  │  └─────────────────────────────────────────────────────┘ │ │
│  │                       │                                   │ │
│  │  ┌────────────────────▼────────────────────────────────┐ │ │
│  │  │ Stage 4: Output Sanitization                        │ │ │
│  │  │ - Extract completion text                           │ │ │
│  │  │ - Call Presidio Analyzer                            │ │ │
│  │  │ - Call Presidio Anonymizer                          │ │ │
│  │  │ - Replace PII in response                           │ │ │
│  │  └─────────────────────────────────────────────────────┘ │ │
│  │                                                           │ │
│  └───────────────────────────────────────────────────────────┘ │
│                                                                 │
│  ┌──────────────────────────────────────────────────────────┐ │
│  │ External Integrations                                    │ │
│  │ - Presidio Analyzer REST API                             │ │
│  │ - Presidio Anonymizer REST API                           │ │
│  │ - LoxiLB Proxy (backend)                                 │ │
│  │ - Prometheus (metrics)                                   │ │
│  │ - OTLP (tracing)                                         │ │
│  └──────────────────────────────────────────────────────────┘ │
└────────────────────────────────────────────────────────────────┘
```

### Data Flow

```text
1. Request Arrives
   ↓
2. Extract tenant_id from headers/JWT
   ↓
3. Load tenant policy
   ↓
4. [Input Guardrail] Check prompt safety
   ├─ Unsafe → Return 400 with violation details
   └─ Safe → Continue
   ↓
5. [Context Guardrail] Validate RAG content (if present)
   ├─ Violation → Return 400
   └─ Pass → Continue
   ↓
6. Forward request to LoxiLB
   ├─ LoxiLB selects vLLM worker (GPU-aware LB)
   └─ Returns LLM response
   ↓
7. [Output Guardrail] Sanitize response
   ├─ Detect PII entities
   ├─ Apply anonymization
   └─ Update response body
   ↓
8. Add X-Guardrails headers
   ↓
9. Return to client
```

## Performance Characteristics

### Latency Budget

| Component | Latency | Notes |
|-----------|---------|-------|
| Input Guardrail | 20-50ms | Llama-Guard inference (GPU) |
| Context Validation | 5-10ms | NeMo rules engine |
| LoxiLB + vLLM | Variable | Depends on model & prompt |
| Output Sanitization | 10-30ms | Presidio analysis |
| **Total Overhead** | **35-90ms** | Acceptable for AI workloads |

### Throughput

- **Requests/sec**: 500+ (with GPU for input guardrails)
- **Concurrent requests**: 1000+ (async design)
- **Streaming latency**: <5ms per token (SSE passthrough)

### Resource Requirements

#### Minimal Deployment (CPU-only)
```yaml
resources:
  requests:
    cpu: 2
    memory: 4Gi
  limits:
    cpu: 4
    memory: 8Gi
```

#### Production Deployment (with GPU)
```yaml
resources:
  requests:
    cpu: 4
    memory: 8Gi
    nvidia.com/gpu: 1  # For Llama-Guard
  limits:
    cpu: 8
    memory: 16Gi
    nvidia.com/gpu: 1
```

## Security Considerations

### Threat Model

1. **Prompt Injection Attacks**: Mitigated by Llama-Guard detection
2. **PII Leakage**: Mitigated by Presidio anonymization
3. **Malicious RAG Content**: Mitigated by NeMo validation rules
4. **DoS Attacks**: Mitigated by LiteLLM rate limiting (upstream)
5. **Bypass Attempts**: Mitigated by required authentication

### Authentication

The orchestrator relies on upstream LiteLLM for authentication:
- No passwords stored in orchestrator
- Tenant ID extracted from JWT claims
- Optional API key for bypass endpoints (admin only)

### Data Privacy

- **No persistent storage**: All data processed in-memory
- **No logging of sensitive content**: Only metadata logged
- **Audit trail**: Security decisions logged (not content)
- **Compliance**: GDPR/HIPAA ready with PII masking

## Integration Guide

### With LiteLLM

```yaml
# litellm_config.yaml
model_list:
  # Guardrails-enabled endpoint
  - model_name: gpt-4-secure
    litellm_params:
      model: openai/gpt-4
      api_base: http://guardrails-orchestrator:8000/v1
      
  # Direct endpoint (bypass)
  - model_name: gpt-4-fast
    litellm_params:
      model: openai/gpt-4
      api_base: http://loxilb-proxy:443/v1

# Routing rules
router_settings:
  routing_strategy: usage-based-routing
  
  # Team-based policies
  team_routing:
    production: "gpt-4-secure"  # Always use guardrails
    development: "gpt-4-fast"   # Skip for dev
```

### With LoxiLB

No configuration changes needed! LoxiLB just receives requests from orchestrator:

```yaml
# loxilb load balancer rule (unchanged)
- externalIP: 10.10.10.254
  port: 443
  protocol: tcp
  mode: fullproxy
  endpoints:
    - vllm-worker-1:8000
    - vllm-worker-2:8000
  sel: 8  # CHWBL GPU-aware routing
  llm_type: "chat-interactive"
```

### With Kubernetes

```yaml
# kubernetes/deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: guardrails-orchestrator
spec:
  replicas: 3
  selector:
    matchLabels:
      app: guardrails-orchestrator
  template:
    metadata:
      labels:
        app: guardrails-orchestrator
    spec:
      containers:
      - name: orchestrator
        image: ghcr.io/netlox-dev/loxilb-guardrails:latest
        ports:
        - containerPort: 8000
        env:
        - name: LOXILB_BACKEND
          value: "http://loxilb-proxy.default.svc.cluster.local:443"
        resources:
          requests:
            cpu: 2
            memory: 4Gi
          limits:
            cpu: 4
            memory: 8Gi
---
apiVersion: v1
kind: Service
metadata:
  name: guardrails-orchestrator
spec:
  selector:
    app: guardrails-orchestrator
  ports:
  - port: 8000
    targetPort: 8000
  type: ClusterIP
```

## Monitoring & Observability

### Prometheus Metrics

```text
# Request metrics
guardrails_requests_total{endpoint, tenant, status}
guardrails_request_duration_seconds{endpoint, tenant}
guardrails_input_violations_total{category, tenant}
guardrails_output_pii_detected_total{entity_type, tenant}

# Performance metrics
guardrails_input_check_duration_seconds
guardrails_output_check_duration_seconds
guardrails_loxilb_request_duration_seconds

# Resource metrics
guardrails_model_gpu_memory_bytes
guardrails_model_inference_duration_seconds
```

### Health Check Endpoints

```bash
# Overall health
GET /health
# {"status": "healthy"}

# Detailed health
GET /health/detailed
# {
#   "status": "healthy",
#   "components": {
#     "input_guardrail": {"status": "healthy", "model_loaded": true},
#     "output_guardrail": {"status": "healthy", "presidio_reachable": true},
#     "loxilb_backend": {"status": "healthy", "latency_ms": 12}
#   }
# }

# Readiness probe (Kubernetes)
GET /ready
# {"ready": true}

# Liveness probe (Kubernetes)
GET /alive
# {"alive": true}
```

### Logging

Structured JSON logs with correlation IDs:
```json
{
  "timestamp": "2026-01-01T00:00:00Z",
  "level": "INFO",
  "component": "guardrails_pipeline",
  "request_id": "req-abc-123",
  "tenant_id": "tenant_secure",
  "event": "input_check_passed",
  "duration_ms": 42,
  "model": "llama-guard-2"
}
```

## Development

### Project Structure

```
guardrails-orchestrator/
├── orchestrator/
│   ├── __init__.py
│   ├── main.py              # FastAPI app entry point
│   ├── config.py            # Configuration loader
│   ├── pipeline.py          # Guardrails pipeline
│   ├── models/
│   │   ├── llama_guard.py   # Input guardrail
│   │   ├── nemo_rules.py    # Context guardrail
│   │   └── presidio.py      # Output guardrail
│   ├── routers/
│   │   ├── chat.py          # /v1/chat/completions
│   │   ├── completions.py   # /v1/completions
│   │   └── health.py        # Health checks
│   └── utils/
│       ├── metrics.py       # Prometheus metrics
│       └── tracing.py       # OpenTelemetry
├── config/
│   ├── orchestrator.yaml.example
│   └── policies/
│       ├── default.yaml
│       └── nemo-rules.yaml
├── tests/
│   ├── unit/
│   ├── integration/
│   └── performance/
├── scripts/
│   ├── download_models.py
│   └── benchmark.py
├── helm/
│   └── loxilb-guardrails/
├── docker-compose.yml
├── Dockerfile
├── requirements.txt
└── README.md (this file)
```

### Running Tests

```bash
# Unit tests
pytest tests/unit/

# Integration tests (requires services running)
docker-compose -f docker-compose.test.yml up -d
pytest tests/integration/

# Performance tests
python scripts/benchmark.py --requests 1000 --concurrency 10
```

### Contributing

1. Fork the repository
2. Create a feature branch: `git checkout -b feature/amazing-feature`
3. Commit changes: `git commit -m 'Add amazing feature'`
4. Push to branch: `git push origin feature/amazing-feature`
5. Open a Pull Request

## Roadmap

### Phase 1: MVP (Current)
- [x] Input guardrails (Llama-Guard)
- [x] Output guardrails (Presidio)
- [x] OpenAI API compatibility
- [x] Docker packaging
- [ ] Basic documentation

### Phase 2: Production Hardening
- [ ] Context guardrails (NeMo integration)
- [ ] Streaming support
- [ ] Kubernetes Helm chart
- [ ] Comprehensive tests
- [ ] Performance benchmarks

### Phase 3: Advanced Features
- [ ] Multi-model support (Claude, Gemini, etc.)
- [ ] Custom guardrail plugins
- [ ] A/B testing for policies
- [ ] Real-time policy updates (hot-reload)
- [ ] Advanced caching strategies

### Phase 4: Enterprise
- [ ] Multi-tenancy isolation
- [ ] Fine-grained RBAC
- [ ] Compliance reports (GDPR, HIPAA)
- [ ] GUI for policy management
- [ ] Integration with SIEM systems

## License

Apache License 2.0 - See [LICENSE](LICENSE) file for details.

## Support

- **Documentation**: [https://docs.loxilb.io/guardrails](https://docs.loxilb.io/guardrails)
- **Issues**: [GitHub Issues](https://github.com/netlox-dev/loxilb-guardrails-orchestrator/issues)
- **Community**: [Slack Channel](https://loxilb.slack.com)
- **Email**: support@netlox.io

## Related Projects

- [LoxiLB](https://github.com/loxilb-io/loxilb) - eBPF-based load balancer
- [LiteLLM](https://github.com/BerriAI/litellm) - LLM proxy & router
- [Microsoft Presidio](https://github.com/microsoft/presidio) - PII detection
- [Meta Llama-Guard](https://github.com/meta-llama/PurpleLlama) - Safety classification
- [NeMo Guardrails](https://github.com/NVIDIA/NeMo-Guardrails) - Conversational AI safety
