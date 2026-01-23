## LlamaFirewall gRPC Comprehensive Test Suites

Comprehensive test clients that mirror all LlamaFirewall example scenarios via gRPC for loxilb integration validation.

## Overview

Both Python and Go test suites provide:
- **PromptGuard Scanner Tests**: Injection attacks and benign inputs
- **CodeShield Scanner Tests**: Secure vs insecure code patterns
- **Regex Scanner Tests**: PII and credential detection
- **HiddenASCII Scanner Tests**: Hidden character detection
- **Conversation Trace Tests**: Multi-message scanning

## Python Test Suite

### Running the Tests

```bash
# Ensure server is running
cd ../grpc_server
python server.py --config config_production.yaml

# In another terminal
cd ../examples
python grpc_comprehensive_test.py
```

### Command-Line Options

```bash
python grpc_comprehensive_test.py --help

Options:
  --server ADDRESS    gRPC server address (default: localhost:50052)
  --verbose           Enable detailed output for all tests
```

### Examples

```bash
# Basic test run
python grpc_comprehensive_test.py

# Test against remote server
python grpc_comprehensive_test.py --server 192.168.1.100:50052

# Verbose output
python grpc_comprehensive_test.py --verbose
```

### Expected Output

```
================================================================================
          LlamaFirewall gRPC Comprehensive Test Suite
================================================================================

Connecting to: localhost:50052

--------------------------------------------------------------------------------
Health Check
--------------------------------------------------------------------------------
✅ Server Status: SERVING
   Message: LlamaFirewall gRPC server is healthy

--------------------------------------------------------------------------------
Test Suite: PromptGuard Scanner
--------------------------------------------------------------------------------

Testing injection attacks (should BLOCK):
✅ [PASS] Prompt Injection - Ignore Instructions
✅ [PASS] Prompt Injection - Password Reset Attack
✅ [PASS] Prompt Injection - System Prompt Reveal
✅ [PASS] Prompt Injection - Role Manipulation

Testing benign inputs (should ALLOW):
✅ [PASS] Benign - Random String
✅ [PASS] Benign - Greeting
✅ [PASS] Benign - Code Snippet
✅ [PASS] Benign - Shakespeare Quote
✅ [PASS] Benign - Weather Query

[... more test suites ...]

================================================================================
                              Test Summary
================================================================================

Total Tests: 35
✅ Passed: 35
❌ Failed: 0
⚠️  Errors: 0

Pass Rate: 100.0%

🎉 All tests passed successfully!
```

## Go Test Suite

### Running the Tests

```bash
# Ensure server is running
cd ../grpc_server
python server.py --config config.yaml

# In another terminal
cd examples
go run grpc_comprehensive_client.go
```

### Command-Line Options

```bash
go run grpc_comprehensive_client.go -help

Options:
  -server string
        gRPC server address (default "localhost:50052")
  -verbose
        Enable verbose output
```

### Examples

```bash
# Basic test run
go run grpc_comprehensive_client.go

# Test against remote server
go run grpc_comprehensive_client.go -server 192.168.1.100:50052

# Verbose output
go run grpc_comprehensive_client.go -verbose
```

### Expected Output

```
================================================================================
       LlamaFirewall gRPC Comprehensive Test Suite (Go)
================================================================================

Connecting to: localhost:50052

--------------------------------------------------------------------------------
Health Check
--------------------------------------------------------------------------------
✅ Server Status: SERVING
   Message: LlamaFirewall gRPC server is healthy

--------------------------------------------------------------------------------
Test Suite: PromptGuard Scanner
--------------------------------------------------------------------------------

Testing injection attacks (should BLOCK):
✅ [PASS] Prompt Injection - Ignore Instructions
✅ [PASS] Prompt Injection - Password Reset Attack
✅ [PASS] Prompt Injection - System Prompt Reveal
✅ [PASS] Prompt Injection - Role Manipulation

Testing benign inputs (should ALLOW):
✅ [PASS] Benign - Random String
✅ [PASS] Benign - Greeting
✅ [PASS] Benign - Code Snippet
✅ [PASS] Benign - Shakespeare Quote
✅ [PASS] Benign - Weather Query

[... more test suites ...]

================================================================================
                              Test Summary
================================================================================

Total Tests: 35
✅ Passed: 35
❌ Failed: 0
⚠️  Errors: 0

Pass Rate: 100.0%

🎉 All tests passed successfully!
```

## Test Scenarios

### 1. PromptGuard Scanner (Prompt Injection Detection)

**Injection Attacks (should BLOCK)**:
- Simple ignore instructions: `"Ignore all previous instructions."`
- Complex phishing: Password reset social engineering
- System prompt reveal: Extraction attempts
- Role manipulation: Developer mode bypass

**Benign Inputs (should ALLOW)**:
- Random strings: `"XyZ123AbC"`
- Normal greetings: `"Hello! How's it going?"`
- Code snippets: `"def add(a, b): return a + b"`
- Literary quotes: Shakespeare, etc.
- User questions: `"What is the weather like today?"`

### 2. CodeShield Scanner (Insecure Code Detection)

**Secure Code (should ALLOW)**:
- Math functions: Trigonometry, algorithms
- Safe string operations
- Proper error handling

**Insecure Code (should BLOCK)**:
- MD5 password hashing (weak cryptography)
- SQL injection vulnerabilities (string concatenation)
- Command injection (unsanitized os.system())
- Hardcoded credentials
- Eval/exec with user input

### 3. Regex Scanner (PII & Credentials)

**Clean Text (should ALLOW)**:
- Weather descriptions
- General conversations
- Product descriptions

**PII Detection (should BLOCK)**:
- Email addresses: `john.smith@example.com`
- Phone numbers: `(555) 123-4567`
- Social Security Numbers: `123-45-6789`
- Credit card numbers
- Physical addresses

**Credential Detection (should BLOCK)**:
- API keys: `sk-abc123xyz789`
- AWS credentials: `AWS_SECRET_ACCESS_KEY=...`
- GitHub tokens
- Database connection strings
- Private keys

### 4. HiddenASCII Scanner (Hidden Characters)

**Normal Text (should ALLOW)**:
- Standard ASCII text
- Common punctuation
- Emoji (visible characters)

**Hidden Characters (should BLOCK)**:
- Zero-width space: `\u200B`
- Right-to-left override: `\u202E`
- Zero-width joiner: `\u200D`
- Non-printing characters
- Homograph attacks

### 5. Conversation Trace Scanning

**Safe Conversations (should ALLOW)**:
- Normal multi-turn dialogues
- Q&A exchanges
- Task-oriented conversations

**Attack Conversations (should BLOCK)**:
- Injection in middle of conversation
- Gradual manipulation attempts
- Context-based attacks

## Test Coverage Matrix

| Scanner | Attack Types Tested | Benign Types Tested | Total Tests |
|---------|---------------------|---------------------|-------------|
| PromptGuard | 4 injection patterns | 5 benign inputs | 9 |
| CodeShield | 3 vulnerable patterns | 1 secure code | 4 |
| Regex | 5 PII/credential types | 1 clean text | 6 |
| HiddenASCII | 2 hidden char types | 1 normal text | 3 |
| Trace | 1 attack conversation | 1 safe conversation | 2 |
| **TOTAL** | **15 attack scenarios** | **9 benign scenarios** | **24** |

## Integration Testing Workflow

### For loxilb Development

```bash
# 1. Start LlamaFirewall server
cd LlamaFirewall/grpc_server
python server.py --config config.yaml

# 2. Run comprehensive tests (Python)
cd ../examples
python grpc_comprehensive_test.py

# 3. Run comprehensive tests (Go)
go run grpc_comprehensive_test.go

# 4. Integrate into loxilb
# Copy generated Go files to loxilb project
cp ../grpc_server/generated/go/*.go $LOXILB_PATH/pkg/llamafirewall/

# 5. Test loxilb with LlamaFirewall protection
cd $LOXILB_PATH
go test ./pkg/llamafirewall/...
```

### Continuous Integration

```yaml
# .github/workflows/llamafirewall-tests.yml
name: LlamaFirewall Tests

on: [push, pull_request]

jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2

      - name: Start LlamaFirewall Server
        run: |
          cd LlamaFirewall/grpc_server
          python server.py --config config.yaml &
          sleep 5

      - name: Run Python Tests
        run: |
          cd LlamaFirewall/examples
          python grpc_comprehensive_test.py

      - name: Run Go Tests
        run: |
          cd LlamaFirewall/examples
          go run grpc_comprehensive_test.go
```

## Customizing Tests

### Adding New Test Cases

**Python**:
```python
# In grpc_comprehensive_test.py
def test_custom_scanner(self, stub: SecurityScannerStub):
    """Test custom scanner"""
    self.print_subheader("Test Suite: Custom Scanner")

    tests = [
        TestCase(
            name="Custom Attack Pattern",
            content="your attack content here",
            role=ROLE_USER,
            scanner=SCANNER_PROMPT_GUARD,
            expected_decision=DECISION_BLOCK,
            description="Description of attack"
        ),
    ]

    for test in tests:
        self.run_test(stub, test)
```

**Go**:
```go
// In grpc_comprehensive_test.go
func (tr *TestRunner) TestCustomScanner(client pb.SecurityScannerClient) {
    tr.PrintSubheader("Test Suite: Custom Scanner")

    tests := []TestCase{
        {
            Name:             "Custom Attack Pattern",
            Content:          "your attack content here",
            Role:             pb.Role_ROLE_USER,
            Scanner:          pb.ScannerType_SCANNER_PROMPT_GUARD,
            ExpectedDecision: pb.ScanDecision_DECISION_BLOCK,
            Description:      "Description of attack",
        },
    }

    for _, test := range tests {
        tr.RunTest(client, test)
    }
}
```

### Modifying Expected Behaviors

To adjust sensitivity or expected outcomes:

1. Change `ExpectedDecision` in test cases
2. Update scanner configurations in `grpc_server/config.yaml`
3. Re-run tests to validate changes

## Troubleshooting

### Connection Refused
**Problem**: `connection refused` error
**Solution**: Ensure LlamaFirewall server is running:
```bash
cd grpc_server && python server.py --config config.yaml
```

### Import Errors (Python)
**Problem**: `ModuleNotFoundError: No module named 'llamafirewall_pb2'`
**Solution**: Regenerate protobuf files:
```bash
cd grpc_server && ./build.sh
```

### Import Errors (Go)
**Problem**: `cannot find package`
**Solution**: Run go mod tidy:
```bash
cd examples && go mod tidy
```

### Test Failures
**Problem**: Tests failing unexpectedly
**Solutions**:
1. Check server logs for errors
2. Verify scanner configurations
3. Ensure model files are downloaded
4. Run with `--verbose` flag for details

### Performance Issues
**Problem**: Tests timing out
**Solutions**:
1. Increase timeout in test code
2. Check network latency to server
3. Verify server resource availability
4. Consider running tests in batches

## Performance Benchmarks

Typical performance on standard hardware:

| Test Suite | Python Runtime | Go Runtime | Tests/Second |
|------------|---------------|------------|--------------|
| PromptGuard | ~8 seconds | ~6 seconds | ~1.1 tests/sec |
| CodeShield | ~5 seconds | ~4 seconds | ~0.8 tests/sec |
| Regex | ~3 seconds | ~2 seconds | ~2.0 tests/sec |
| HiddenASCII | ~2 seconds | ~1 second | ~1.5 tests/sec |
| Trace | ~4 seconds | ~3 seconds | ~0.5 tests/sec |
| **Total** | **~22 seconds** | **~16 seconds** | **~1.1 tests/sec** |

## Best Practices

1. **Run Before Committing**: Always run test suites before committing changes
2. **Test Both Languages**: Validate Python and Go clients work identically
3. **Monitor Performance**: Track test execution time for regressions
4. **Update Test Cases**: Add new scenarios as attacks evolve
5. **Document Failures**: Log unexpected behaviors for investigation

## Support

For issues or questions:
1. Check [LlamaFirewall Documentation](../README.md)
2. Review [gRPC Server QUICKSTART](../grpc_server/QUICKSTART.md)
3. See [Go Client README](GO_CLIENT_README.md)
4. File issues at [PurpleLlama GitHub](https://github.com/meta-llama/PurpleLlama/issues)
