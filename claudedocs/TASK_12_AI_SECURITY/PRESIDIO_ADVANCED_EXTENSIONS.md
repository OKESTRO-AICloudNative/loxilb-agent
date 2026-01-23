# Presidio Advanced Extensions for loxilb

**Version:** 1.0  
**Date:** January 2, 2026  
**Status:** 🔬 Analysis & Roadmap

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [Current Implementation Analysis](#current-implementation-analysis)
3. [Presidio Framework Capabilities](#presidio-framework-capabilities)
4. [Advanced Extension Opportunities](#advanced-extension-opportunities)
5. [Priority Recommendations](#priority-recommendations)
6. [Implementation Roadmap](#implementation-roadmap)
7. [Technical Design](#technical-design)
8. [Use Cases & Benefits](#use-cases--benefits)

---

## Executive Summary

### Current State

loxilb has successfully integrated **Presidio Analyzer** for basic PII detection in HTTP traffic with the following capabilities:

✅ **Basic Text PII Detection** (EMAIL_ADDRESS, US_SSN, CREDIT_CARD, etc.)  
✅ **Real-time HTTP body scanning** (request/response)  
✅ **Multiple operation modes** (detect, mask, redact, anonymize)  
✅ **Circuit breaker protection** & **hot-reload configuration**  
✅ **URL pattern-based filtering** & **large body truncation**

### Presidio's Full Capabilities (Beyond Current Implementation)

The Presidio framework offers **4 major modules**, but loxilb currently uses only **1 module** (Analyzer):

| Module | Status | Capability | Use Case |
|--------|--------|------------|----------|
| **Presidio Analyzer** | ✅ Implemented | Text PII detection | HTTP body scanning |
| **Presidio Anonymizer** | ⚠️ Partial | Advanced anonymization operators | Encryption, hashing, pseudonymization |
| **Presidio Structured** | ❌ Not used | JSON/Tabular PII detection | Structured payload analysis |
| **Presidio Image Redactor** | ❌ Not used | OCR-based PII detection in images | Image/PDF content filtering |

### Key Findings

1. **Gap Analysis**: loxilb uses only ~25% of Presidio's capabilities
2. **Quick Wins**: Several features can be added with minimal code changes
3. **High-Value Extensions**: Structured data & custom recognizers are most valuable
4. **LLM Integration**: Custom recognizers using LLMs for context-aware detection

---

## Current Implementation Analysis

### What We Have (v1.0)

**Architecture Pattern:**
```
HTTP Traffic → sockproxy.c → sockproxy_presidio.c → pii_detection.go → Presidio gRPC
                                                          ↓
                                                    Simple masking only
```

**Capabilities:**
- ✅ Text scanning via `AnalyzeRequest` gRPC call
- ✅ Entity detection with confidence scores
- ✅ Simple masking: `john@example.com` → `[EMAIL_ADDRESS]`
- ✅ Entity types: 50+ predefined (EMAIL, SSN, CREDIT_CARD, PERSON, etc.)
- ✅ Language support: English (extensible to 20+ languages)

**Limitations:**
- ❌ No advanced anonymization (hash, encrypt, replace with fake data)
- ❌ No structured data support (JSON payloads treated as plain text)
- ❌ No custom entity recognizers (cannot detect domain-specific PII)
- ❌ No image/document PII scanning
- ❌ No deanonymization/pseudonymization (reversible anonymization)
- ❌ No context-aware detection (cannot use LLMs for better accuracy)

---

## Presidio Framework Capabilities

### 1. Presidio Analyzer (Currently Used ✅)

**What it does:**
- Detects PII entities in unstructured text
- Uses NER (Named Entity Recognition), regex, deny-lists, checksums
- Supports 50+ entity types across 20+ languages

**Advanced Features Not Yet Used:**
- ✨ **Custom Recognizers**: Create domain-specific entity detectors
- ✨ **Language Model Integration**: Ollama/Azure OpenAI for context-aware detection
- ✨ **Remote Recognizers**: Call external PII detection services
- ✨ **Ad-hoc Recognizers**: Define regex patterns via API (no code changes)
- ✨ **Context Enhancement**: Use surrounding words for better accuracy

**Example Custom Recognizer:**
```python
# Detect internal employee IDs: EMP-12345
class EmployeeIDRecognizer(PatternRecognizer):
    def __init__(self):
        patterns = [Pattern("employee_id", r"\bEMP-\d{5}\b", 0.9)]
        super().__init__(
            supported_entity="EMPLOYEE_ID",
            patterns=patterns,
            context=["employee", "staff", "personnel"]
        )
```

---

### 2. Presidio Anonymizer (Partially Used ⚠️)

**What it does:**
- Transforms detected PII entities using various operators
- Supports both anonymization (one-way) and deanonymization (reversible)

**Current Implementation:**
- We only use basic masking: `john@example.com` → `[EMAIL_ADDRESS]`
- No integration with Presidio Anonymizer service

**Available Operators (Not Used):**

| Operator | Example | Use Case | Reversible |
|----------|---------|----------|------------|
| **Replace** | `john@example.com` → `<EMAIL>` | Simple redaction | ❌ No |
| **Redact** | `SSN: 123-45-6789` → `SSN: ` | Complete removal | ❌ No |
| **Hash** | `john@example.com` → `a3f5d8e7...` | Deterministic anonymization | ❌ No |
| **Encrypt** | `john@example.com` → `dGVzdEB0ZXN0` | Secure storage | ✅ Yes (decrypt) |
| **Mask** | `4111-1111-1111-1111` → `****-****-****-1111` | Partial hiding | ❌ No |
| **Custom Lambda** | `john@example.com` → `j***@e***.com` | Custom logic | ❌ No |
| **Fake (Faker)** | `john@example.com` → `alice@sample.org` | Realistic replacement | ❌ No |
| **AHDS Surrogate** | `John Doe, DOB: 1990-01-01` → `Jane Smith, DOB: 1992-03-15` | Medically-appropriate surrogates | ⚠️ Partial |

**Why This Matters:**
- **Encryption**: Store PII securely, decrypt when authorized
- **Hashing**: Enable PII matching without exposing data
- **Faker**: Generate test data that looks real (for demos/testing)
- **AHDS Surrogate**: Healthcare-specific anonymization (maintains clinical meaning)

---

### 3. Presidio Structured (Not Used ❌)

**What it does:**
- Detects PII in **structured data** (JSON, CSV, Pandas DataFrames)
- Maps column names/JSON keys to PII entity types
- Anonymizes entire datasets while preserving structure

**Why This is Critical for loxilb:**

**Problem:** Current implementation treats JSON payloads as plain text:
```json
{
  "user": {
    "name": "John Doe",
    "email": "john@example.com",
    "ssn": "123-45-6789"
  }
}
```

**Current behavior:**
- Scans entire JSON as one blob
- Detects `john@example.com`, `John Doe`, `123-45-6789`
- Masks inline: `{"user":{"name":"[PERSON]","email":"[EMAIL_ADDRESS]",...}}`
- **Issue**: Malformed JSON after masking (quotes, structure broken)

**With Presidio Structured:**
- Parses JSON structure
- Identifies keys: `user.name` → PERSON, `user.email` → EMAIL, `user.ssn` → US_SSN
- Replaces values: `{"user":{"name":"<REDACTED>","email":"<REDACTED>","ssn":"<REDACTED>"}}`
- **Result**: Valid JSON output, preserves structure

**Example Code:**
```python
from presidio_structured import StructuredEngine, JsonAnalysisBuilder

engine = StructuredEngine(data_processor=JsonDataProcessor())
json_analysis = JsonAnalysisBuilder().generate_analysis(sample_json)
anonymized_json = engine.anonymize(sample_json, json_analysis, operators)
```

**Benefits for loxilb:**
- ✅ Handle OpenAI/Anthropic API requests (JSON payloads)
- ✅ Preserve data structure (valid JSON in/out)
- ✅ Faster detection (parse once, scan keys)
- ✅ Better accuracy (key names provide context: `email` field → EMAIL_ADDRESS)

---

### 4. Presidio Image Redactor (Not Used ❌)

**What it does:**
- Uses OCR (Tesseract) to extract text from images
- Detects PII in extracted text
- Redacts PII by drawing boxes over detected regions
- Supports standard images (PNG, JPG) and DICOM medical images

**Use Cases:**
- User uploads profile picture with driver's license in background
- PDF documents embedded in multipart/form-data
- Screenshots containing sensitive information
- Medical imaging with patient identifiers

**Example:**
```python
from presidio_image_redactor import ImageRedactorEngine
from PIL import Image

engine = ImageRedactorEngine()
image = Image.open("id_card.jpg")
redacted_image = engine.redact(image, fill=(0, 0, 0))  # Black boxes
redacted_image.save("redacted.jpg")
```

**Integration with loxilb:**
- Scan `multipart/form-data` uploads
- Detect `Content-Type: image/*` or `application/pdf`
- Extract text via OCR, scan for PII, replace with redacted version
- Return modified image in HTTP response

**Limitations:**
- ⚠️ High latency (~500ms-2s per image due to OCR)
- ⚠️ Requires Tesseract OCR (external dependency)
- ⚠️ May not work well for low-quality images
- 💡 **Recommendation**: Optional feature, enabled per-URL pattern

---

## Advanced Extension Opportunities

### Extension 1: Advanced Anonymization Operators ⭐⭐⭐⭐⭐

**Priority:** HIGH  
**Effort:** LOW (1-2 weeks)  
**Impact:** HIGH (major feature upgrade)

**What to Add:**

1. **Encryption/Decryption Operator**
   - Encrypt PII at ingress, decrypt at egress (for authorized users)
   - Use AES-256-GCM (already in Presidio Anonymizer)
   - Store encrypted PII in logs/databases safely

2. **Hashing Operator**
   - Hash PII deterministically (same input → same hash)
   - Enable PII correlation without exposing data
   - Use SHA-256 or bcrypt

3. **Faker Operator**
   - Replace PII with realistic fake data
   - Use Faker library: `john@example.com` → `alice.smith@sample.org`
   - Useful for testing, demos, data masking

**Implementation:**

**Step 1: Integrate Presidio Anonymizer Service**
```python
# presidio-anonymizer/app.py (already exists)
from presidio_anonymizer import AnonymizerEngine

engine = AnonymizerEngine()
result = engine.anonymize(
    text="My email is john@example.com",
    analyzer_results=entities,  # From Analyzer
    operators={
        "EMAIL_ADDRESS": OperatorConfig("encrypt", {"key": "WmZq4t7w!z%C*F)J"})
    }
)
```

**Step 2: Update loxilb gRPC Protocol**
```protobuf
// Add Anonymize RPC to presidio.proto
service PIIAnonymizer {
  rpc Anonymize(AnonymizeRequest) returns (AnonymizeReply);
}

message AnonymizeRequest {
  string text = 1;
  repeated PIIEntity entities = 2;  // From Analyzer
  map<string, OperatorConfig> operators = 3;
}

message OperatorConfig {
  string operator_type = 1;  // "encrypt", "hash", "mask", "replace"
  map<string, string> params = 2;
}
```

**Step 3: Extend pii_detection.go**
```go
// Add anonymizer client
type PresidioClient struct {
    analyzerClient    PIIAnalyzerClient
    anonymizerClient  PIIAnonymizerClient  // NEW
    // ...
}

//export llb_presidio_anonymize
func llb_presidio_anonymize(
    text *C.char, 
    entities unsafe.Pointer,  // pii_entity_t array
    operatorType C.int,        // ENCRYPT, HASH, MASK, etc.
) unsafe.Pointer {
    // Call Anonymizer service instead of simple masking
}
```

**Step 4: Update C Configuration**
```c
// presidio_config.h
#define PRESIDIO_OP_REPLACE    0
#define PRESIDIO_OP_REDACT     1
#define PRESIDIO_OP_HASH       2
#define PRESIDIO_OP_ENCRYPT    3  // NEW
#define PRESIDIO_OP_MASK       4  // NEW
#define PRESIDIO_OP_FAKE       5  // NEW

typedef struct {
    uint8_t operator_type;    // Which operator to use
    char encryption_key[64];  // For ENCRYPT operator
    char hash_algorithm[16];  // "sha256" or "bcrypt"
    // ...
} presidio_config_shm_t;
```

**Use Case Example:**
```bash
# Configure encryption for SSN
curl -X POST http://localhost:11111/config/pii/configure \
  -d '{
    "mode": "anonymize",
    "operators": {
      "US_SSN": {"type": "encrypt", "key": "your-32-byte-key"},
      "EMAIL_ADDRESS": {"type": "hash", "algorithm": "sha256"},
      "CREDIT_CARD": {"type": "mask", "chars_to_mask": 12, "from_end": false}
    }
  }'

# Request: {"ssn": "123-45-6789", "email": "john@example.com"}
# Response: {"ssn": "dGVzdA==", "email": "5e884898da..."}
```

---

### Extension 2: Structured Data Support (JSON/CSV) ⭐⭐⭐⭐⭐

**Priority:** HIGH  
**Effort:** MEDIUM (2-3 weeks)  
**Impact:** HIGH (critical for API gateway use case)

**What to Add:**
- JSON-aware PII detection
- Preserve JSON structure after anonymization
- Support nested objects and arrays
- CSV/tabular data support (for batch uploads)

**Why This Matters:**

**Current Problem:**
```json
// Input
{"user": {"name": "John Doe", "email": "john@example.com"}}

// Current output (BROKEN JSON)
{"user": {"name": "[PERSON]", "email": "[EMAIL_ADDRESS]}}
                  ↑ Missing quotes, structure corrupted
```

**With Structured Support:**
```json
// Output (VALID JSON)
{"user": {"name": "<REDACTED>", "email": "<REDACTED>"}}
```

**Implementation:**

**Step 1: Deploy Presidio Structured Analyzer**
```python
# presidio-structured-analyzer/app.py (NEW SERVICE)
from presidio_structured import StructuredEngine, JsonAnalysisBuilder
import grpc

class PIIStructuredAnalyzerServicer:
    def AnalyzeJSON(self, request, context):
        json_data = json.loads(request.json_text)
        analysis = JsonAnalysisBuilder().generate_analysis(json_data)
        anonymized = engine.anonymize(json_data, analysis, operators)
        return AnalyzeJSONReply(anonymized_json=json.dumps(anonymized))
```

**Step 2: Update loxilb Detection Logic**
```c
// sockproxy_presidio.c
pii_scan_result_t* presidio_scan_http_body(
    const char *url,
    const char *body,
    size_t body_len,
    int direction,
    int catalog_id
) {
    // Detect Content-Type
    const char *content_type = http_get_header(req, "Content-Type");
    
    if (strstr(content_type, "application/json")) {
        // Use structured JSON analyzer
        return presidio_scan_json(body, body_len);
    } else {
        // Use regular text analyzer
        return presidio_scan_text(body, body_len);
    }
}
```

**Step 3: Add JSON-specific gRPC Call**
```go
//export llb_presidio_scan_json
func llb_presidio_scan_json(jsonContent *C.char, catalogID C.int) unsafe.Pointer {
    req := &AnalyzeJSONRequest{
        JsonText: C.GoString(jsonContent),
        CatalogID: int32(catalogID),
    }
    
    reply, _ := globalPresidioClient.structuredClient.AnalyzeJSON(ctx, req)
    
    // Return anonymized JSON (structure preserved)
    return C.CString(reply.AnonymizedJson)
}
```

**REST API Configuration:**
```bash
# Enable structured mode for JSON APIs
curl -X POST http://localhost:11111/config/pii/configure \
  -d '{
    "scan_mode": "structured",
    "content_types": ["application/json"],
    "json_operators": {
      "user.name": {"type": "replace", "new_value": "<REDACTED>"},
      "user.email": {"type": "hash"}
    }
  }'
```

---

### Extension 3: Custom Entity Recognizers ⭐⭐⭐⭐

**Priority:** MEDIUM-HIGH  
**Effort:** MEDIUM (2-3 weeks)  
**Impact:** HIGH (enables domain-specific PII detection)

**What to Add:**
- User-defined PII patterns (regex, deny-lists)
- Domain-specific entities (e.g., EMPLOYEE_ID, PATIENT_ID, API_KEY)
- Dynamic recognizer loading via REST API

**Use Cases:**
- Detect internal identifiers: `EMP-12345`, `CUST-98765`
- Detect API keys: `sk-proj-abc123...`
- Detect domain-specific formats: `ORDER-2024-001234`

**Implementation:**

**Step 1: Add Ad-hoc Recognizer Support to gRPC**
```protobuf
// presidio.proto
message AnalyzeRequest {
  string text = 1;
  string language = 2;
  repeated string entities = 3;
  float score_threshold = 4;
  repeated AdHocRecognizer ad_hoc_recognizers = 5;  // NEW
}

message AdHocRecognizer {
  string name = 1;
  string entity_type = 2;
  repeated Pattern patterns = 3;
  repeated string context_words = 4;
}

message Pattern {
  string name = 1;
  string regex = 2;
  float score = 3;
}
```

**Step 2: Update REST API**
```bash
# Add custom recognizer via API
curl -X POST http://localhost:11111/config/pii/recognizers \
  -d '{
    "name": "Employee ID Recognizer",
    "entity_type": "EMPLOYEE_ID",
    "patterns": [
      {"regex": "\\bEMP-\\d{5}\\b", "score": 0.9}
    ],
    "context": ["employee", "staff", "personnel"]
  }'
```

**Step 3: Store Custom Recognizers in Shared Memory**
```c
// presidio_config.h
#define PRESIDIO_MAX_CUSTOM_RECOGNIZERS 16

typedef struct {
    char name[64];
    char entity_type[32];
    char regex_pattern[256];
    float score;
    char context_words[10][32];  // Up to 10 context words
    uint8_t enabled;
} custom_recognizer_t;

typedef struct {
    // ... existing fields ...
    custom_recognizer_t custom_recognizers[PRESIDIO_MAX_CUSTOM_RECOGNIZERS];
    uint8_t custom_recognizer_count;
} presidio_config_shm_t;
```

**Step 4: Pass Custom Recognizers to Presidio**
```go
func llb_presidio_scan(content *C.char, language *C.char, catalogID C.int) unsafe.Pointer {
    // Read custom recognizers from shared memory
    config := presidio.GlobalConfigMgr().GetConfig()
    
    adHocRecognizers := make([]*AdHocRecognizer, 0)
    for _, cr := range config.CustomRecognizers {
        if cr.Enabled {
            adHocRecognizers = append(adHocRecognizers, &AdHocRecognizer{
                Name: cr.Name,
                EntityType: cr.EntityType,
                Patterns: []*Pattern{{Regex: cr.RegexPattern, Score: cr.Score}},
                ContextWords: cr.ContextWords,
            })
        }
    }
    
    req := &AnalyzeRequest{
        Text: C.GoString(content),
        Language: "en",
        AdHocRecognizers: adHocRecognizers,  // NEW
    }
    
    reply, _ := globalPresidioClient.analyzerClient.Analyze(ctx, req)
    // ...
}
```

---

### Extension 4: LLM-Based Context-Aware Detection ⭐⭐⭐⭐

**Priority:** MEDIUM  
**Effort:** HIGH (3-4 weeks)  
**Impact:** VERY HIGH (next-generation PII detection)

**What to Add:**
- Use LLMs (Ollama, Azure OpenAI) for context-aware PII detection
- Detect PII that regex/NER cannot find (e.g., "my mother's maiden name is Smith")
- Higher accuracy for ambiguous cases

**How It Works:**

Presidio supports **LangExtract** recognizers that use LLMs:

```python
from presidio_analyzer.predefined_recognizers import OllamaLangExtractRecognizer

# Use Ollama (local model)
recognizer = OllamaLangExtractRecognizer()
recognizer.load()

# Or use Azure OpenAI (cloud model)
from presidio_analyzer.predefined_recognizers import AzureOpenAILangExtractRecognizer
recognizer = AzureOpenAILangExtractRecognizer(
    model_id="gpt-4",
    azure_endpoint="https://your-resource.openai.azure.com/",
    api_key="your-api-key"
)
```

**Example Detection:**

**Input:**
```
My account number is 1234567890. 
My mother's maiden name is Johnson. 
I live at 123 Main Street, but my neighbor is at 125 Main Street.
```

**Regular Presidio (regex/NER):**
- ✅ Detects: `1234567890` (ACCOUNT_NUMBER)
- ❌ Misses: `Johnson` (not enough context to know it's PII)
- ❌ Misses: `123 Main Street` vs `125 Main Street` (which is the user's address?)

**Presidio + LLM:**
- ✅ Detects: `1234567890` (ACCOUNT_NUMBER)
- ✅ Detects: `Johnson` (PERSON - mother's maiden name)
- ✅ Detects: `123 Main Street` (LOCATION - user's address)
- ✅ Ignores: `125 Main Street` (neighbor's address, not user's PII)

**Implementation for loxilb:**

**Step 1: Deploy Ollama Locally (for privacy)**
```bash
# Install Ollama
curl -fsSL https://ollama.com/install.sh | sh

# Pull a model (e.g., Mistral 7B)
ollama pull mistral

# Presidio will call Ollama API internally
```

**Step 2: Update Presidio Analyzer Configuration**
```yaml
# presidio-analyzer/nlp_recognizers.yaml
recognizers:
  - name: "OllamaLangExtractRecognizer"
    enabled: true
    supported_entity: "ALL"
    supported_language: "en"
    ollama_model: "mistral"
    ollama_endpoint: "http://localhost:11434"
```

**Step 3: Add LLM Toggle to loxilb Config**
```bash
curl -X POST http://localhost:11111/config/pii/configure \
  -d '{
    "llm_detection": {
      "enabled": true,
      "provider": "ollama",
      "model": "mistral",
      "endpoint": "http://localhost:11434",
      "fallback_to_regex": true
    }
  }'
```

**Performance Considerations:**
- ⚠️ **Latency**: LLM inference adds 200-500ms per request
- 💡 **Solution**: Use LLM selectively (e.g., only for specific URLs)
- 💡 **Optimization**: Batch multiple texts in one LLM call

---

### Extension 5: Image/Document PII Redaction ⭐⭐⭐

**Priority:** LOW-MEDIUM  
**Effort:** HIGH (4-5 weeks)  
**Impact:** MEDIUM (niche use case, but valuable)

**What to Add:**
- OCR-based text extraction from images
- Redact PII by drawing black boxes over detected text
- Support multipart/form-data uploads

**Use Cases:**
- User uploads profile picture with ID card visible
- PDF documents with sensitive information
- Screenshots containing PII

**Implementation:**

**Step 1: Deploy Presidio Image Redactor**
```bash
docker run -d -p 5003:3000 mcr.microsoft.com/presidio-image-redactor
```

**Step 2: Detect Image Content-Type**
```c
// sockproxy_presidio.c
if (strstr(content_type, "image/") || strstr(content_type, "application/pdf")) {
    // Extract image from multipart/form-data
    char *image_data = extract_multipart_image(body, body_len);
    
    // Send to Image Redactor service
    pii_scan_result_t *result = presidio_redact_image(image_data, image_len);
    
    // Replace original image with redacted version
    replace_http_body(req, result->redacted_image_data, result->image_len);
}
```

**Step 3: Add Image Redactor gRPC Call**
```go
//export llb_presidio_redact_image
func llb_presidio_redact_image(imageData *C.char, imageLen C.size_t) unsafe.Pointer {
    req := &RedactImageRequest{
        ImageData: C.GoBytes(unsafe.Pointer(imageData), C.int(imageLen)),
        FillColor: &RGBColor{R: 0, G: 0, B: 0},  // Black boxes
    }
    
    reply, _ := globalPresidioClient.imageRedactorClient.Redact(ctx, req)
    
    // Return redacted image
    return unsafe.Pointer(&reply.RedactedImage[0])
}
```

**Limitations:**
- ⚠️ **Tesseract OCR required** (external dependency)
- ⚠️ **High latency** (500ms-2s per image)
- ⚠️ **Accuracy depends on image quality**
- 💡 **Recommendation**: Optional feature, enabled only for specific endpoints

---

## Priority Recommendations

### Immediate (Next 1-2 Months)

| Extension | Priority | Effort | Value | Notes |
|-----------|----------|--------|-------|-------|
| **Advanced Anonymization Operators** | ⭐⭐⭐⭐⭐ | LOW | HIGH | Encryption, hashing, Faker |
| **Structured Data Support** | ⭐⭐⭐⭐⭐ | MEDIUM | HIGH | JSON/CSV support critical for APIs |
| **Custom Entity Recognizers** | ⭐⭐⭐⭐ | MEDIUM | HIGH | Domain-specific PII patterns |

### Medium-Term (3-6 Months)

| Extension | Priority | Effort | Value | Notes |
|-----------|----------|--------|-------|-------|
| **LLM-Based Detection** | ⭐⭐⭐⭐ | HIGH | VERY HIGH | Next-gen accuracy, but high latency |
| **Deanonymization/Pseudonymization** | ⭐⭐⭐ | MEDIUM | MEDIUM | Reversible anonymization |

### Long-Term (6+ Months)

| Extension | Priority | Effort | Value | Notes |
|-----------|----------|--------|-------|-------|
| **Image/Document Redaction** | ⭐⭐⭐ | HIGH | MEDIUM | Niche use case, high complexity |
| **Multi-Language Support** | ⭐⭐ | LOW | LOW | Extend beyond English (20+ languages) |

---

## Implementation Roadmap

### Phase 1: Advanced Anonymization (Weeks 1-2)

**Goal:** Add encryption, hashing, and Faker operators

**Tasks:**
1. Deploy Presidio Anonymizer service (Docker)
2. Update `presidio.proto` to add `Anonymize` RPC
3. Extend `pii_detection.go` with anonymizer client
4. Add operator configuration to shared memory
5. Update REST API for operator selection
6. Test encryption/decryption round-trip

**Deliverables:**
- ✅ Encryption operator working
- ✅ Hash operator working
- ✅ Faker operator working
- ✅ REST API for operator configuration
- ✅ Documentation & examples

---

### Phase 2: Structured Data Support (Weeks 3-5)

**Goal:** Add JSON-aware PII detection

**Tasks:**
1. Deploy Presidio Structured analyzer (Python service)
2. Add Content-Type detection in `sockproxy_presidio.c`
3. Implement `presidio_scan_json()` function
4. Update Go bridge for structured analysis
5. Test with complex nested JSON payloads
6. Handle JSON marshaling errors gracefully

**Deliverables:**
- ✅ JSON structure preserved after anonymization
- ✅ Nested object support
- ✅ Array support
- ✅ CSV/tabular data support (bonus)
- ✅ Documentation & examples

---

### Phase 3: Custom Recognizers (Weeks 6-8)

**Goal:** Enable user-defined PII patterns

**Tasks:**
1. Add ad-hoc recognizer support to gRPC protocol
2. Create REST API for recognizer management
3. Store custom recognizers in shared memory
4. Pass custom recognizers to Presidio Analyzer
5. Test with various regex patterns
6. Add validation for regex syntax

**Deliverables:**
- ✅ API for adding custom recognizers
- ✅ Regex pattern validation
- ✅ Context word support
- ✅ Hot-reload without restart
- ✅ Documentation & examples

---

### Phase 4: LLM Integration (Weeks 9-12)

**Goal:** Add context-aware detection using Ollama

**Tasks:**
1. Deploy Ollama locally for testing
2. Configure Presidio with LangExtract recognizer
3. Add LLM toggle to loxilb configuration
4. Implement fallback to regex (if LLM fails)
5. Optimize latency (batching, caching)
6. Benchmark performance impact

**Deliverables:**
- ✅ Ollama integration working
- ✅ Azure OpenAI integration (optional)
- ✅ Latency < 500ms for typical requests
- ✅ Fallback mechanism
- ✅ Documentation & examples

---

## Technical Design

### System Architecture (After Extensions)

```
┌─────────────────────────────────────────────────────────────────┐
│                       REST API Layer (Go)                       │
│  /config/pii/operators, /config/pii/recognizers, /config/pii/llm│
└──────────────────────┬──────────────────────────────────────────┘
                       ↓
┌─────────────────────────────────────────────────────────────────┐
│           Shared Memory Configuration (Hot-Reload)              │
│  - Operators config (encrypt key, hash algo, etc.)             │
│  - Custom recognizers (regex patterns, entity types)           │
│  - LLM config (provider, model, endpoint)                      │
└──────────────────────┬──────────────────────────────────────────┘
                       ↓
┌─────────────────────────────────────────────────────────────────┐
│                  C Layer - HTTP Proxy                           │
│  - Content-Type detection (text vs JSON vs image)              │
│  - Route to appropriate scanner                                │
└──────────────────────┬──────────────────────────────────────────┘
                       ↓
┌─────────────────────────────────────────────────────────────────┐
│                Go Bridge Layer (CGO Exports)                    │
│  - llb_presidio_scan (text)                                    │
│  - llb_presidio_scan_json (structured)                         │
│  - llb_presidio_anonymize (operators)                          │
│  - llb_presidio_redact_image (images)                          │
└──────────────────────┬──────────────────────────────────────────┘
                       ↓
┌─────────────────────────────────────────────────────────────────┐
│              Presidio Services (gRPC)                           │
│  1. Presidio Analyzer      → localhost:50052                   │
│  2. Presidio Anonymizer    → localhost:50053 (NEW)             │
│  3. Presidio Structured    → localhost:50054 (NEW)             │
│  4. Presidio Image Redactor → localhost:50055 (NEW)            │
│  5. Ollama (LLM)           → localhost:11434 (OPTIONAL)        │
└─────────────────────────────────────────────────────────────────┘
```

---

### Data Flow: JSON Request with Encryption

```
1. HTTP Request: POST /v1/chat/completions
   Content-Type: application/json
   Body: {"user": {"name": "John", "ssn": "123-45-6789"}}

2. sockproxy_presidio.c detects Content-Type: application/json
   → Route to presidio_scan_json()

3. llb_presidio_scan_json() (Go) calls Presidio Structured
   → Parses JSON, identifies keys: user.name, user.ssn
   → Detects: user.name → PERSON, user.ssn → US_SSN

4. Apply operators (from shared memory config):
   - PERSON → Replace with <REDACTED>
   - US_SSN → Encrypt with AES-256

5. llb_presidio_anonymize() (Go) calls Presidio Anonymizer
   → Returns: {"user": {"name": "<REDACTED>", "ssn": "dGVzdA=="}}

6. Replace HTTP body, update Content-Length header

7. Forward to upstream (OpenAI API receives encrypted SSN)
```

---

## Use Cases & Benefits

### Use Case 1: Healthcare API Gateway

**Scenario:** Hospital uses loxilb as API gateway for patient record system

**Requirements:**
- ✅ Detect PHI (Protected Health Information)
- ✅ Encrypt SSN, patient ID, medical record numbers
- ✅ Preserve JSON structure for API compatibility
- ✅ Use AHDS Surrogate for realistic data masking

**Configuration:**
```bash
curl -X POST /config/pii/configure -d '{
  "scan_mode": "structured",
  "operators": {
    "US_SSN": {"type": "encrypt", "key": "hospital-master-key"},
    "PATIENT_ID": {"type": "ahds_surrogate"},
    "MEDICAL_LICENSE": {"type": "hash", "algorithm": "bcrypt"}
  },
  "url_patterns": [
    {"pattern": "/api/v1/patients/*", "is_exclude": false}
  ]
}'
```

**Benefit:** Comply with HIPAA regulations, secure PHI at rest and in transit

---

### Use Case 2: LLM Proxy for Enterprise

**Scenario:** Company uses loxilb as proxy for OpenAI API

**Requirements:**
- ✅ Detect employee IDs, internal project names
- ✅ Use LLM for context-aware detection
- ✅ Replace PII with fake data (maintain prompt quality)
- ✅ Log anonymized prompts for audit

**Configuration:**
```bash
curl -X POST /config/pii/recognizers -d '{
  "name": "Employee ID",
  "entity_type": "EMPLOYEE_ID",
  "patterns": [{"regex": "\\bEMP-\\d{5}\\b", "score": 0.95}]
}'

curl -X POST /config/pii/configure -d '{
  "llm_detection": {
    "enabled": true,
    "provider": "ollama",
    "model": "mistral"
  },
  "operators": {
    "EMPLOYEE_ID": {"type": "replace", "new_value": "EMP-XXXXX"},
    "PERSON": {"type": "fake"},
    "INTERNAL_PROJECT": {"type": "replace", "new_value": "<PROJECT>"}
  }
}'
```

**Benefit:** Prevent data leakage to OpenAI, maintain audit trail

---

### Use Case 3: Document Upload Portal

**Scenario:** Government website allows citizens to upload ID documents

**Requirements:**
- ✅ Redact PII in uploaded images (driver's license, passport)
- ✅ OCR to extract text from images
- ✅ Black out SSN, address, photo
- ✅ Return redacted image for review

**Configuration:**
```bash
curl -X POST /config/pii/configure -d '{
  "scan_mode": "image",
  "image_operators": {
    "US_SSN": {"type": "redact", "fill_color": [0, 0, 0]},
    "ADDRESS": {"type": "redact", "fill_color": [0, 0, 0]},
    "PERSON": {"type": "redact", "fill_color": [0, 0, 0]}
  },
  "url_patterns": [
    {"pattern": "/upload/id-verification", "is_exclude": false}
  ]
}'
```

**Benefit:** Protect citizen privacy, comply with data protection laws

---

## Summary

### Current vs. Extended Capabilities

| Feature | Current (v1.0) | After Extensions |
|---------|---------------|------------------|
| **Text PII Detection** | ✅ 50+ entities | ✅ 50+ entities + custom |
| **Anonymization** | ⚠️ Simple masking only | ✅ Encrypt, hash, fake, AHDS |
| **Structured Data** | ❌ JSON treated as text | ✅ JSON-aware, structure preserved |
| **Custom Recognizers** | ❌ Not supported | ✅ Regex, deny-lists, ad-hoc |
| **LLM Detection** | ❌ Not supported | ✅ Ollama, Azure OpenAI |
| **Image/Document** | ❌ Not supported | ✅ OCR + redaction |
| **Deanonymization** | ❌ Not supported | ✅ Decrypt, pseudonymization |
| **Multi-Language** | ⚠️ English only | ✅ 20+ languages (Presidio) |

### Key Takeaways

1. **Presidio is Underutilized**: loxilb uses only ~25% of Presidio's capabilities
2. **Quick Wins Available**: Advanced operators can be added in 1-2 weeks
3. **Structured Data is Critical**: JSON support essential for API gateway use case
4. **LLM Integration is Future**: Next-gen accuracy, but requires performance tuning
5. **Extensibility is Key**: Custom recognizers enable domain-specific PII detection

### Recommended Priority

1. **Phase 1 (Weeks 1-2)**: Advanced anonymization operators ⭐⭐⭐⭐⭐
2. **Phase 2 (Weeks 3-5)**: Structured data support ⭐⭐⭐⭐⭐
3. **Phase 3 (Weeks 6-8)**: Custom entity recognizers ⭐⭐⭐⭐
4. **Phase 4 (Weeks 9-12)**: LLM-based detection ⭐⭐⭐⭐

---

**Document Version:** 1.0  
**Last Updated:** January 2, 2026  
**Author:** AI Security Team  
**Status:** 🔬 Analysis Complete, Ready for Implementation Planning
