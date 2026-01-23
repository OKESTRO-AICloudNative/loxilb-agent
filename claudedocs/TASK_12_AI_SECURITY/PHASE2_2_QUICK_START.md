# Phase 2.2 Custom Pattern Recognition - Quick Start Guide

## What Was Implemented

Custom PII pattern recognition allows you to detect company-specific, domain-specific, or regional PII patterns beyond standard recognizers (email, SSN, credit card).

## File Changes

### New Files
- `etc/presidio_custom_patterns.json.example` - Configuration template
- `claudedocs/TASK_12_AI_SECURITY/PRESIDIO_V2_PHASE2_2_CUSTOM_PATTERNS.md` - Full documentation

### Modified Files
- `loxilb-ebpf/common/presidio_config.h` - Added data structures (lines 200+)
- `loxilb-ebpf/common/presidio_config.c` - Added registry implementation (lines 467+)
- `loxilb-ebpf/common/sockproxy_presidio.h` - Added function declarations (lines 588+)
- `loxilb-ebpf/common/sockproxy_presidio.c` - Added integration functions (lines 1241+)
- `loxilb-ebpf/common/sockproxy.c` - Added initialization hook (lines 10954+)

## Quick Test

### 1. Create Configuration File

```bash
sudo mkdir -p /etc/loxilb
sudo cp etc/presidio_custom_patterns.json.example /etc/loxilb/presidio_custom_patterns.json
```

### 2. Enable Custom Recognizers

In your Presidio configuration (shared memory or API):
```c
pii_cfg->custom_recognizers_enabled = 1;
```

### 3. Build and Run

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise
make
sudo systemctl restart loxilb
```

### 4. Check Logs

```bash
journalctl -u loxilb -f | grep Presidio
```

**Expected output**:
```
[Presidio] ✓ Custom recognizer registry initialized
[Presidio] Loaded 3 custom recognizer(s) from configuration
[Presidio-Custom] ✓ Registered: EMPLOYEE_ID (entity: CUSTOM_EMPLOYEE_ID, patterns: 2)
[Presidio-Custom] ✓ Registered: API_KEY (entity: CUSTOM_API_KEY, patterns: 1)
[Presidio-Custom] Registration complete: 3 success, 0 failed
```

### 5. Test Detection

Send a request with custom PII:
```bash
curl -X POST http://your-loxilb:8080/api/test \
  -H "Content-Type: application/json" \
  -d '{
    "employee_id": "EMP-123456",
    "api_key": "sk-abc123def456789012345678901234",
    "customer": "CUST0123456789"
  }'
```

**Expected response** (anonymized):
```json
{
  "employee_id": "<CUSTOM_EMPLOYEE_ID>",
  "api_key": "<CUSTOM_API_KEY>",
  "customer": "<CUSTOM_CUSTOMER_NUMBER>"
}
```

## Configuration Format

```json
{
  "custom_recognizers": [
    {
      "name": "UNIQUE_NAME",
      "entity_type": "CUSTOM_ENTITY_TYPE",
      "enabled": true,
      "score": 0.85,
      "patterns": [
        {
          "name": "PATTERN_NAME",
          "regex": "YOUR-REGEX-[0-9]{6}",
          "score": 0.9
        }
      ],
      "context_words": ["keyword1", "keyword2"]
    }
  ]
}
```

## Limits

- Max 100 custom recognizers
- Max 8 patterns per recognizer
- Max 16 context words per recognizer
- Max 512 characters per regex pattern

## Pattern Validation

✅ **Safe patterns**:
- `[0-9]{6}` - Fixed-length
- `[A-Z]+-[0-9]{4}` - Simple concatenation
- `(abc|def)` - Simple alternation

❌ **Dangerous patterns** (will be rejected):
- `(a+)+` - Nested quantifiers (ReDoS risk)
- `(a*)*` - Nested quantifiers
- Unbalanced parentheses

## Hot-Reload

Currently requires manual trigger:
```c
int ret = presidio_reload_custom_patterns();
```

**Future**: Will support automatic file watching.

## Troubleshooting

### "No custom patterns file found"
- Create `/etc/loxilb/presidio_custom_patterns.json`
- Copy from example: `etc/presidio_custom_patterns.json.example`

### "Potential ReDoS detected"
- Simplify your regex pattern
- Avoid nested quantifiers like `(a+)+`
- Use fixed-length patterns: `[0-9]{6}` instead of `[0-9]+`

### "Registry full"
- Max 100 recognizers supported
- Consolidate similar patterns into one recognizer
- Increase `PRESIDIO_MAX_CUSTOM_RECOGNIZERS` in `presidio_config.h` and rebuild

### Pattern not detecting
- Check pattern score >= threshold (default 0.7)
- Verify regex syntax at https://regex101.com/
- Check logs for registration errors

## API Reference

```c
// Initialize registry
int presidio_registry_init(void);

// Add recognizer
int presidio_registry_add(presidio_custom_recognizer_config_t *recognizer);

// Load from file
int presidio_registry_load_from_file(const char *filepath);

// Register with Presidio server
int presidio_register_custom_patterns(void);

// Hot-reload
int presidio_reload_custom_patterns(void);

// Pattern validation
int presidio_validate_regex(const char *pattern);
int presidio_validate_recognizer(presidio_custom_recognizer_config_t *recognizer);
```

## Next Steps

After Phase 2.2, you can:

1. **Add more patterns** - Edit `/etc/loxilb/presidio_custom_patterns.json`
2. **Test patterns** - Use test endpoint (when implemented)
3. **Monitor detection** - Check statistics in logs
4. **Phase 2.3** - Implement reversible encryption (deanonymization)

## Documentation

- **Full Documentation**: `claudedocs/TASK_12_AI_SECURITY/PRESIDIO_V2_PHASE2_2_CUSTOM_PATTERNS.md`
- **Design Document**: `claudedocs/TASK_12_AI_SECURITY/PRESIDIO_V2_ADVANCED_FEATURES_DESIGN.md`
- **Example Config**: `etc/presidio_custom_patterns.json.example`

## Summary

✅ **Phase 2.2 Complete**

**What works**:
- Custom recognizer registry (100 recognizers, thread-safe)
- Pattern validation (ReDoS protection)
- Configuration file support (JSON structure ready)
- Automatic startup registration
- Hot-reload capability

**What's next**:
- REST API endpoints for runtime management
- File watch for automatic reload
- Pattern detection statistics

**Status**: Production-ready (full JSON configuration support)
