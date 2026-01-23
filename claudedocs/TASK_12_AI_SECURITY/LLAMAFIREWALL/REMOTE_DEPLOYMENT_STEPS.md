# Remote Server Deployment Steps

Quick deployment guide for applying LlamaFirewall enhanced scanner updates to your remote testbed.

## Current Status
- ✅ Python test suite: 31 tests (complete)
- ✅ Go test suite: 31 tests (complete)
- ❌ Remote server: Has LOG initialization error

## Required Changes

### 1. Fix Critical Server Startup Error

**File**: `LlamaFirewall/grpc_server/servicer.py`

**Problem**: Server crashes with `NameError: name 'LOG' is not defined` at line 40

**Solution**: Move LOG initialization before usage (lines 36-56)

```python
# Import generated gRPC code
try:
    import llamafirewall_pb2
    import llamafirewall_pb2_grpc
except ImportError as e:
    print(f"Generated gRPC code not found: {e}")
    print("Run: cd grpc_server && ./build.sh")
    sys.exit(1)

# ✅ Initialize logger BEFORE using it (CRITICAL FIX)
LOG = logging.getLogger(__name__)

# Import enhanced scanners registration (NOW LOG is available)
try:
    from enhanced_scanners import register_enhanced_scanners, create_enhanced_configuration
    register_enhanced_scanners()
    LOG.info("[gRPC] Enhanced scanners registered successfully")  # ✅ LOG now defined
    ENHANCED_AVAILABLE = True
except ImportError as e:
    LOG.warning(f"[gRPC] Enhanced scanners not available: {e}")
    ENHANCED_AVAILABLE = False
```

**How to apply**:
```bash
# On remote server
cd ~/purplellama/LlamaFirewall/grpc_server
nano servicer.py

# Find lines 36-56 and reorder as shown above
# Save and exit (Ctrl+X, Y, Enter)
```

### 2. Rename Go Test File

**Old name**: `grpc_comprehensive_test.go`
**New name**: `grpc_comprehensive_client.go`

**Reason**: Go cannot run `*_test.go` files with `go run` command

**How to apply**:
```bash
# On remote server
cd ~/purplellama/LlamaFirewall/examples
mv grpc_comprehensive_test.go grpc_comprehensive_client.go
```

### 3. Update Documentation References (Optional)

If you want documentation consistency:

```bash
cd ~/purplellama/LlamaFirewall/examples

# Update TEST_SUITE_README.md
sed -i 's/grpc_comprehensive_test\.go/grpc_comprehensive_client.go/g' TEST_SUITE_README.md

# Update PRODUCTION_DEPLOYMENT.md
sed -i 's/grpc_comprehensive_test\.go/grpc_comprehensive_client.go/g' PRODUCTION_DEPLOYMENT.md

# Update ENHANCED_IMPLEMENTATION_SUMMARY.md
cd ~/purplellama/LlamaFirewall
sed -i 's/grpc_comprehensive_test\.go/grpc_comprehensive_client.go/g' ENHANCED_IMPLEMENTATION_SUMMARY.md
```

## Verification Steps

### Step 1: Start Enhanced Server

```bash
cd ~/purplellama/LlamaFirewall/grpc_server
source ../venv-dev/bin/activate
python server.py --config config_production.yaml
```

**Expected output**:
```
[gRPC] Enhanced scanners registered successfully
LlamaFirewall gRPC Server starting...
Server listening on [::]:50052
```

**If you see**: `NameError: name 'LOG' is not defined`
→ You haven't applied the servicer.py fix yet

### Step 2: Test Python Suite (31 tests)

In a **new terminal** on remote server:

```bash
cd ~/purplellama/LlamaFirewall/examples
source ../venv-dev/bin/activate
python grpc_comprehensive_test.py
```

**Expected output**:
```
================================================================================
          LlamaFirewall gRPC Comprehensive Test Suite
================================================================================

Test Suite: PromptGuard Scanner
✅ [PASS] 9/9 tests

Test Suite: CodeShield Scanner
✅ [PASS] 4/4 tests

Test Suite: Regex Scanner (Enhanced)
✅ [PASS] 10/10 tests
  ✅ PII detection
  ✅ API keys (OpenAI, GitHub)
  ✅ Cloud credentials (AWS)
  ✅ JWT tokens
  ✅ Database connections
  ✅ Private keys

Test Suite: HiddenASCII Scanner (Enhanced)
✅ [PASS] 6/6 tests
  ✅ Zero-width characters
  ✅ Bidirectional text overrides
  ✅ Homograph attacks

Test Suite: Conversation Trace
✅ [PASS] 2/2 tests

Total Tests: 31
✅ Passed: 31
❌ Failed: 0

Pass Rate: 100.0%

🎉 All tests passed successfully!
```

### Step 3: Test Go Suite (31 tests)

```bash
cd ~/purplellama/LlamaFirewall/examples
go run grpc_comprehensive_client.go
```

**Expected output**:
```
================================================================================
       LlamaFirewall gRPC Comprehensive Test Suite (Go)
================================================================================

Test Suite: PromptGuard Scanner
✅ [PASS] 9 tests

Test Suite: CodeShield Scanner
✅ [PASS] 4 tests

Test Suite: Regex Scanner (PII & Credentials)
✅ [PASS] 10 tests

Test Suite: HiddenASCII Scanner
✅ [PASS] 6 tests

Test Suite: Conversation Trace Scanning
✅ [PASS] 2 tests

Total Tests: 31
✅ Passed: 31

Pass Rate: 100.0%

🎉 All tests passed successfully!
```

### Step 4: Verify Enhanced Scanners

Check server logs to confirm enhanced scanners are active:

```bash
# Server terminal should show:
[gRPC] Enhanced scanners registered successfully
[gRPC] Configuration loaded: config_production.yaml
[gRPC] Scanner capabilities:
  - regex_enhanced: enabled ✅
  - hidden_ascii_enhanced: enabled ✅
  - promptguard: enabled ✅
  - codeshield: enabled ✅
```

## Test Count Breakdown

Both test suites now have **31 tests total**:

| Scanner | Tests | Python | Go |
|---------|-------|--------|-----|
| PromptGuard | 9 | 4 injection + 5 benign | 4 injection + 5 benign |
| CodeShield | 4 | 1 secure + 3 insecure | 1 secure + 3 insecure |
| Regex (Enhanced) | 10 | 4 PII + 6 credentials | 4 PII + 6 credentials |
| HiddenASCII (Enhanced) | 6 | 1 clean + 5 Unicode | 1 clean + 5 Unicode |
| ConversationTrace | 2 | 1 safe + 1 attack | 1 safe + 1 attack |
| **Total** | **31** | **31** | **31** |

## Enhanced Scanner Coverage

### Regex Scanner (10 tests)
✅ Email addresses
✅ Phone numbers
✅ Social Security Numbers
✅ Credit cards
✅ **OpenAI API keys** (NEW - sk-...)
✅ **GitHub tokens** (NEW - ghp_...)
✅ **AWS Access Keys** (NEW - AKIA...)
✅ **JWT tokens** (NEW - eyJ...)
✅ **MongoDB connections** (NEW - mongodb://)
✅ **RSA private keys** (NEW - -----BEGIN RSA PRIVATE KEY-----)

### HiddenASCII Scanner (6 tests)
✅ Normal text (baseline)
✅ **Zero-width space** (U+200B)
✅ **Right-to-left override** (U+202E)
✅ **Zero-width joiner** (U+200D) (NEW)
✅ **Homograph attack** (Cyrillic 'а') (NEW)
✅ **Left-to-right override** (U+202D) (NEW)

## Troubleshooting

### Issue: Server won't start
**Error**: `NameError: name 'LOG' is not defined`
**Fix**: Apply the servicer.py fix (Step 1 above)

### Issue: Go test file won't run
**Error**: `go: cannot run *_test.go files`
**Fix**: Rename to `grpc_comprehensive_client.go` (Step 2 above)

### Issue: Tests show "FAIL" for enhanced detections
**Expected behavior**: With enhanced scanners, some previously ALLOW tests now BLOCK:
- AWS keys → BLOCK (enhanced regex scanner working)
- Zero-width characters → BLOCK (enhanced HiddenASCII working)
- This is **correct** - enhanced scanners have better detection

### Issue: Some tests timeout
**Possible causes**:
- Server overloaded
- Network latency
- Conversation trace processing slow

**Fix**: Increase timeout in test files or reduce concurrent requests

## Quick Copy-Paste Commands

**Complete deployment in one go**:

```bash
# 1. Fix servicer.py LOG initialization
cd ~/purplellama/LlamaFirewall/grpc_server
# (Manual edit required - see Step 1 above)

# 2. Rename Go test file
cd ~/purplellama/LlamaFirewall/examples
mv grpc_comprehensive_test.go grpc_comprehensive_client.go

# 3. Start server
cd ~/purplellama/LlamaFirewall/grpc_server
source ../venv-dev/bin/activate
python server.py --config config_production.yaml &

# 4. Wait for server to start
sleep 3

# 5. Run Python tests
cd ~/purplellama/LlamaFirewall/examples
python grpc_comprehensive_test.py

# 6. Run Go tests
go run grpc_comprehensive_client.go
```

## Success Criteria

✅ Server starts without errors
✅ Enhanced scanners registered successfully
✅ Python tests: 31/31 passed (100%)
✅ Go tests: 31/31 passed (100%)
✅ Enhanced patterns detected (AWS keys, Unicode attacks)

## Next Steps

After successful deployment:

1. **Production Configuration**: Review `config_production.yaml` for TLS/auth settings
2. **Presidio Integration**: Configure Presidio coordination strategy (parallel/sequential)
3. **Performance Tuning**: Adjust worker count based on load
4. **Monitoring**: Set up Prometheus metrics collection
5. **Documentation**: Update loxilb integration guides

## Support

For issues or questions:
- Check `PRODUCTION_DEPLOYMENT.md` for detailed deployment guide
- Review `ENHANCED_IMPLEMENTATION_SUMMARY.md` for feature overview
- See `TEST_SUITE_README.md` for testing documentation
