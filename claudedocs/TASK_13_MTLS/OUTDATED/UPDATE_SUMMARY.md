# httpsproxy-mtls Test Update Summary

## What Changed

The `cicd/httpsproxy-mtls` test has been completely transformed from a simple HTTPS termination test to a comprehensive **Mutual TLS (mTLS)** validation suite.

## Previous Behavior

- Simple HTTPS termination (client → loxilb HTTPS, loxilb → backend HTTP)
- No client certificate verification
- Used `--insecure` flag to bypass certificate validation
- Only tested basic HTTPS functionality

## New Behavior

- **Full mTLS implementation** with client certificate verification
- Tests both **required** and **optional** mTLS modes
- Validates **CN pattern matching** with wildcards
- Tests **negative scenarios** (rejected connections)
- Verifies **Prometheus metrics** for mTLS operations

## Files Modified

### 1. config.sh
**Changes:**
- Generate multiple client certificates (valid and invalid)
- Install client CA bundle on loxilb
- Create mTLS load balancer rules via REST API instead of loxicmd
- Two services: required mTLS (port 2020) and optional mTLS (port 2021)

**New Certificates:**
- `client1.internal.corp.com` - Valid client (matches CN pattern)
- `client2.external.com` - Invalid client (wrong CN pattern)
- `client_ca.crt` - CA bundle for client verification

### 2. validation.sh
**Complete rewrite with 6 test cases:**
1. ✅ mTLS Required - Valid Client Certificate
2. ✅ mTLS Required - Invalid Client Certificate (Wrong CN)
3. ✅ mTLS Required - No Client Certificate
4. ✅ mTLS Optional - With Valid Client Certificate
5. ✅ mTLS Optional - Without Client Certificate
6. ✅ Check mTLS Metrics

**Key Features:**
- Uses proper certificate files (`--cert`, `--key`, `--cacert`)
- Validates rejection scenarios (SSL errors expected)
- Queries Prometheus metrics endpoint
- Comprehensive output with test status

### 3. config-trace.sh
**Changes:**
- Updated to match config.sh with mTLS configuration
- Maintains tracing integration
- Uses REST API for load balancer rules

### 4. README.md (NEW)
**Comprehensive documentation:**
- Test topology diagram
- Certificate structure explanation
- Load balancer rule details
- Test case descriptions
- Debug commands
- Expected results

## Test Coverage

### Security Features Tested
- ✅ Client certificate verification (required mode)
- ✅ Client certificate verification (optional mode)
- ✅ CN pattern matching with wildcards (`*.internal.corp.com`)
- ✅ Connection rejection for invalid certificates
- ✅ Connection rejection for missing certificates
- ✅ Backward compatibility (optional mode without cert)
- ✅ Metrics tracking (success/failure counters)

### mTLS Configuration
```json
{
  "mtls_frontend": {
    "client_cert_mode": 2,                    // 1=optional, 2=required
    "client_ca_path": "/opt/loxilb/cert/client_ca.crt",
    "require_client_cn": true,
    "client_cn_pattern": "*.internal.corp.com"
  }
}
```

## Running the Tests

```bash
# Navigate to test directory
cd cicd/httpsproxy-mtls/

# Run full test suite
./config.sh      # Setup (creates certs, configures mTLS)
./validation.sh  # Run 6 test cases
./rmconfig.sh    # Cleanup

# With tracing enabled
./config-trace.sh    # Setup with OTLP tracing
./validation.sh      # Run tests (same validation)
./rmconfig.sh        # Cleanup
```

## Expected Output

```
#########################################
Test 1: mTLS Required - Valid Client Certificate
#########################################
Valid client cert response: server1
Valid client cert response: server2
Valid client cert response: server3
...
Test 1: mTLS with valid client cert [OK]

#########################################
Test 2: mTLS Required - Invalid Client Certificate (Wrong CN)
#########################################
Test 2: mTLS rejected invalid CN pattern [OK]

#########################################
Test 3: mTLS Required - No Client Certificate
#########################################
Test 3: mTLS rejected missing client cert [OK]

#########################################
Test 4: mTLS Optional - With Valid Client Certificate
#########################################
Optional mode with cert response: server1
...
Test 4: mTLS optional with client cert [OK]

#########################################
Test 5: mTLS Optional - Without Client Certificate
#########################################
Optional mode without cert response: server1
...
Test 5: mTLS optional without client cert [OK]

#########################################
Test 6: Check mTLS Metrics
#########################################
mTLS Metrics:
mtls_frontend_verify_success 12
mtls_frontend_verify_failures 2
mtls_hostname_mismatch 1
...
Test 6: mTLS metrics available [OK]

#########################################
SCENARIO-mtls-fullproxy [OK]
#########################################
```

## Metrics Validated

The test verifies these Prometheus metrics exist:
- `mtls_frontend_verify_success` - Successful client cert verifications
- `mtls_frontend_verify_failures` - Failed client cert verifications
- `mtls_hostname_mismatch` - CN pattern mismatches
- `mtls_rate_limited` - Rate-limited authentication attempts

## Integration with CI/CD

This test can be integrated into the existing CI/CD pipeline:

```bash
# In cicd/run_local_cicd.sh or similar
echo "Running mTLS test..."
cd cicd/httpsproxy-mtls/
./config.sh && ./validation.sh
status=$?
./rmconfig.sh
if [ $status -ne 0 ]; then
    echo "mTLS test FAILED"
    exit 1
fi
```

## Debug Tips

```bash
# View loxilb mTLS logs
docker exec llb1 tail -f /var/log/loxilb.log | grep mTLS

# Check certificate installation
docker exec llb1 ls -la /opt/loxilb/cert/

# Test manually
curl -v --cacert minica.pem \
  --cert client1.internal.corp.com/cert.pem \
  --key client1.internal.corp.com/key.pem \
  https://10.10.10.254:2020

# Check metrics
docker exec llb1 curl -s http://localhost:55000/metrics | grep mtls
```

## Build Requirements

**CRITICAL**: loxilb must be built with mTLS support:

```bash
cd loxilb-ebpf
make HAVE_MTLS=1
cd ..
make
```

Without `HAVE_MTLS=1`, the test will fail because mTLS code is not compiled.

## Related Files

- **Implementation**: `loxilb-ebpf/common/sockproxy_mtls.c`
- **API Schema**: `api/swagger.yml` (mtls_frontend object)
- **Documentation**: `claudedocs/TASK_13_MTLS/`
- **Examples**: `api/MTLS_API_EXAMPLES.md`

## Future Enhancements

Potential additions for this test:
- Backend mTLS testing (E2E HTTPS with server verification)
- Rate limiting validation (trigger rate limit with failed attempts)
- Certificate rotation testing
- Performance benchmarking with mTLS enabled
- Integration with Kubernetes secrets (inline cert data)
