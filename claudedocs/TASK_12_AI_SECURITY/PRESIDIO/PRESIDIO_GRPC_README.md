# Presidio gRPC Service - Ubuntu 22.04 Testing Guide
**Step-by-Step Instructions for Remote Testbed**

---

## Prerequisites

Your Ubuntu 22.04 testbed needs:
- Python 3.10 or higher
- Git
- Network access (for downloading packages)
- At least 2GB RAM (for spaCy NLP models)

---

## Step 1: Transfer Files to Ubuntu Testbed

### Option A: Using Git (Recommended)

```bash
# On Ubuntu testbed
cd ~
git clone https://github.com/netlox-dev/loxilb-enterprise.git
cd loxilb-enterprise
git checkout ai-debugger

# Navigate to presidio
cd 3rdparty/presidio
```

### Option B: Using SCP (If you've made local changes)

```bash
# From your Mac (in project root)
# Replace USER@UBUNTU_HOST with your testbed credentials
scp -r 3rdparty/presidio USER@UBUNTU_HOST:~/presidio-test/

# Then on Ubuntu:
cd ~/presidio-test/presidio
```

---

## Step 2: Install System Dependencies

```bash
# Update package lists
sudo apt-get update

# Install Python 3.10+ and build tools
sudo apt-get install -y python3 python3-pip python3-venv build-essential

# Verify Python version (should be 3.10+)
python3 --version
```

---

## Step 3: Set Up Python Virtual Environment

```bash
# Navigate to presidio directory
cd ~/loxilb-enterprise/3rdparty/presidio
# Or: cd ~/presidio-test/presidio

# Create virtual environment
python3 -m venv venv-dev

# Activate virtual environment
source venv-dev/bin/activate

# Upgrade pip
pip install --upgrade pip
```

---

## Step 4: Install Presidio Analyzer (Editable Mode)

```bash
# Install presidio-analyzer with all dependencies
cd presidio-analyzer
pip install -e .

# Install gRPC dependencies
pip install grpcio grpcio-tools

# Install spaCy NLP model (400MB download - may take a few minutes)
python -m spacy download en_core_web_lg

# Verify installation
python -c "from presidio_analyzer import AnalyzerEngine; print('✅ Analyzer installed')"
python -c "import grpc; print('✅ gRPC installed, version:', grpc.__version__)"
```

**Expected Output:**
```
✅ Analyzer installed
✅ gRPC installed, version: 1.76.0
```

---

## Step 5: Generate Protobuf Code

```bash
# Make sure you're in presidio-analyzer directory
cd ~/loxilb-enterprise/3rdparty/presidio/presidio-analyzer

# Activate venv if not already active
source ../venv-dev/bin/activate

# Generate Python protobuf code
python -m grpc_tools.protoc \
  -I. \
  --python_out=. \
  --grpc_python_out=. \
  presidio_v2.proto

# Verify generated files
ls -la presidio_pb2*.py
```

**Expected Output:**
```
-rw-r--r-- 1 user user 2305 presidio_pb2.py
-rw-r--r-- 1 user user 5072 presidio_pb2_grpc.py
```

**Generate Protobuf Code for LoxiLB integration:**
```bash
# Make sure you're in presidio-analyzer directory
cd ~/loxilb-enterprise

cp 3rdparty/presidio/presidio-analyzer/presidio.proto ./pkg/loxinet

# Activate venv if not already active
./scripts/generate_presidio_proto.sh

# Generate Python protobuf code
ls -la ./pkg/loxinet/presidio_pb
```


---

## Step 6: Start Presidio gRPC Server

### Terminal 1: Start the gRPC Server

```bash
cd ~/loxilb-enterprise/3rdparty/presidio/presidio-analyzer
source ../venv-dev/bin/activate

# Set environment variables (optional)
export GRPC_PORT=50051
export GRPC_MAX_WORKERS=10

# Start gRPC server
python grpc_server.py
```

**Expected Output:**
```
2026-01-01 12:00:00,000 - presidio-grpc - INFO - Initializing AnalyzerEngine for gRPC
2026-01-01 12:00:01,000 - presidio-analyzer - INFO - Created NLP engine: spacy. Loaded models: ['en']
2026-01-01 12:00:01,500 - presidio-grpc - INFO - ✅ gRPC service ready
2026-01-01 12:00:01,501 - presidio-grpc - INFO - Successfully bound to 127.0.0.1:50051
2026-01-01 12:00:01,502 - presidio-grpc - INFO - ✅ Presidio gRPC server listening on port 50051 (max_workers=10)
2026-01-01 12:00:01,502 - presidio-grpc - INFO -    Ready to handle PII detection requests
```

**✅ If you see "gRPC service ready" - SUCCESS! The server is running.**

---

## Step 7: Test gRPC Service (New Terminal)

### Terminal 2: Run Test Suite

```bash
# Open a new SSH session to your Ubuntu testbed
cd ~/loxilb-enterprise/3rdparty/presidio
source venv-dev/bin/activate

# Run comprehensive gRPC test suite
python test_presidio_grpc.py
```

**Expected Output:**
```
======================================================================
  PRESIDIO gRPC SERVICE - COMPREHENSIVE TEST SUITE
======================================================================
  Server: localhost:50051
  Protocol: gRPC (HTTP/2 + Protobuf)
======================================================================

======================================================================
Test 1: gRPC Connection Test
======================================================================
✅ PASSED - gRPC channel is ready

======================================================================
Test 2: Basic PII Detection (Unary RPC)
======================================================================
  Latency: 12.45ms
  Found 4 entities:
    - PERSON: [8:22] (score: 0.85)
    - EMAIL_ADDRESS: [26:46] (score: 1.00)
    - PERSON: [50:59] (score: 0.85)
    - PHONE_NUMBER: [63:71] (score: 0.75)

✅ PASSED - Basic PII detection works (12.45ms)

======================================================================
Test 3: Credit Card Detection
======================================================================
  Latency: 8.23ms
  Found 2 credit cards:
    - CREDIT_CARD: [18:37] (score: 1.00)
    - CREDIT_CARD: [52:71] (score: 1.00)

✅ PASSED - Credit card detection works (8.23ms)

... [more tests] ...

======================================================================
  TEST SUMMARY
======================================================================
  Total tests: 8
  ✅ Passed: 8
  ❌ Failed: 0
======================================================================

🎉 ALL TESTS PASSED - Presidio gRPC service is ready!
   Ready to integrate with loxilb sockproxy.c
```

---
## Step 8: Start Docker Deployment

### 1. Build and Start Service

```bash
# Build and start in detached mode
docker-compose -f docker-compose-grpc2.yml up --build -d

# Watch logs
docker-compose -f docker-compose-grpc2.yml logs -f

# Wait for "✅ Presidio v2 gRPC server listening on 0.0.0.0:50051"
```

### 2. Verify Service Health

```bash
# Check container status
docker-compose -f docker-compose-grpc2.yml ps

# Check health
docker exec loxilb-presidio-grpc-v2 python /app/healthcheck.py
echo $?  # Should be 0 (success)
```

### 3. Test with Client

```bash
# Copy test client to host
docker cp loxilb-presidio-grpc-v2:/app/presidio-analyzer/test_grpc_v2_client.py .

# Install client dependencies locally
pip install grpcio protobuf

# Copy generated protobuf files
docker cp loxilb-presidio-grpc-v2:/app/presidio-analyzer/presidio_v2_pb2.py .
docker cp loxilb-presidio-grpc-v2:/app/presidio-analyzer/presidio_v2_pb2_grpc.py .

# Run tests
python test_grpc_v2_client.py
```

---
## Troubleshooting

### Issue 1: Port Already in Use

```bash
# Check if port 50051 is in use
sudo netstat -tulpn | grep 50051

# If occupied, kill the process
sudo kill -9 <PID>

# Or use a different port
export GRPC_PORT=50052
python grpc_server.py
```

### Issue 2: Module Import Errors

```bash
# Make sure venv is activated
source ~/loxilb-enterprise/3rdparty/presidio/venv-dev/bin/activate

# Reinstall dependencies
cd ~/loxilb-enterprise/3rdparty/presidio/presidio-analyzer
pip install -e .
pip install grpcio grpcio-tools
```

### Issue 3: spaCy Model Not Found

```bash
# Redownload spaCy model
source ~/loxilb-enterprise/3rdparty/presidio/venv-dev/bin/activate
python -m spacy download en_core_web_lg

# Verify
python -c "import spacy; nlp = spacy.load('en_core_web_lg'); print('✅ Model loaded')"
```

### Issue 4: Connection Refused

```bash
# Check if server is running
ps aux | grep grpc_server.py

# Check server logs
cd ~/loxilb-enterprise/3rdparty/presidio/presidio-analyzer
python grpc_server.py 2>&1 | tee grpc_server.log

# Verify port binding
sudo netstat -tulpn | grep 50051
```

### Issue 5: Firewall Blocking

```bash
# Allow port 50051 (if firewall enabled)
sudo ufw allow 50051/tcp

# Check firewall status
sudo ufw status
```

---

## Quick Test Script (One Command)

Save this as `test_presidio_grpc_quick.sh`:

```bash
#!/bin/bash
set -e

echo "🚀 Quick Presidio gRPC Test"

# Navigate to presidio
cd ~/loxilb-enterprise/3rdparty/presidio
source venv-dev/bin/activate

# Quick Python test
python3 << 'EOF'
import sys
sys.path.insert(0, 'presidio-analyzer')
import grpc
import presidio_pb2, presidio_pb2_grpc

channel = grpc.insecure_channel('localhost:50051')
stub = presidio_pb2_grpc.PIIAnalyzerStub(channel)

request = presidio_pb2.AnalyzeRequest(
    text="My email is john@example.com and SSN is 123-45-6789",
    language="en"
)

response = stub.Analyze(request)

print(f"✅ gRPC Test Successful!")
print(f"   Found {response.entity_count} PII entities:")
for entity in response.entities:
    print(f"   - {entity.entity_type}: score={entity.score:.2f}")

channel.close()
EOF

echo ""
echo "✅ Presidio gRPC is working correctly!"
```

**Run it:**
```bash
chmod +x test_presidio_grpc_quick.sh
./test_presidio_grpc_quick.sh
```

---

## Next Steps: Integration with loxilb

Once all tests pass on Ubuntu, you're ready to:

1. **Build loxilb with gRPC client** (C code in `sockproxy.c`)
2. **Configure gRPC channel** to connect from sockproxy → Presidio
3. **Deploy Presidio gRPC** as a service (systemd or Docker)
4. **Performance tune** for production workloads

See: [PRESIDIO_GRPC_CUSTOM_INTEGRATION.md](./PRESIDIO_GRPC_CUSTOM_INTEGRATION.md) - Phase 4 for C integration details.

---

## Summary Checklist

- [ ] Transfer files to Ubuntu testbed
- [ ] Install Python 3.10+ and dependencies
- [ ] Create venv-dev and install Presidio
- [ ] Install gRPC and generate protobuf code
- [ ] Install spaCy model (en_core_web_lg)
- [ ] Start gRPC server (Terminal 1)
- [ ] Run test suite (Terminal 2)
- [ ] Verify all 8 tests pass
- [ ] Check performance (10-15ms latency target)
- [ ] Test manual gRPC calls (Python REPL)

**Expected Result:** ✅ All tests pass, server runs without binding errors, latency < 15ms

---

## Remote Access (If Testing from Mac)

If you need to test the gRPC server from your Mac:

```bash
# On Ubuntu: Bind to all interfaces (ONLY for testing!)
cd ~/loxilb-enterprise/3rdparty/presidio/presidio-analyzer
source ../venv-dev/bin/activate

# Modify grpc_server.py temporarily to bind to 0.0.0.0
# (Edit line with bind_addresses to include '0.0.0.0:50051')

# Allow port in firewall
sudo ufw allow 50051/tcp

# Start server
python grpc_server.py

# From Mac: Test remote connection
# Replace UBUNTU_IP with your testbed IP
python -c "
import grpc
import sys
sys.path.insert(0, '/path/to/presidio-analyzer')
import presidio_pb2, presidio_pb2_grpc

channel = grpc.insecure_channel('UBUNTU_IP:50051')
stub = presidio_pb2_grpc.PIIAnalyzerStub(channel)
request = presidio_pb2.AnalyzeRequest(text='test@example.com', language='en')
response = stub.Analyze(request)
print(f'✅ Remote test: Found {response.entity_count} entities')
"
```

**⚠️ Security Warning:** Only bind to 0.0.0.0 for testing. In production, use proper TLS/SSL with authentication.

---

## Performance Tuning (Optional)

For production deployment:

```bash
# Increase max workers for higher throughput
export GRPC_MAX_WORKERS=20

# Increase system limits
ulimit -n 65535

# Use production-grade WSGI server for REST API (if needed)
pip install gunicorn
gunicorn -w 4 -b 0.0.0.0:3000 app:create_app
```

---

**Ready to Test!** 🚀

Follow these steps on your Ubuntu 22.04 testbed, and the gRPC binding issue you encountered on macOS should not occur on Linux.
