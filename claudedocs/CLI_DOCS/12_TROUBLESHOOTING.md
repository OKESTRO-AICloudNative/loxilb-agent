# Troubleshooting Guide

**Purpose:** Diagnose and resolve common LoxiLB issues

---

## Table of Contents

1. [Load Balancer Issues](#load-balancer-issues)
2. [Connectivity Problems](#connectivity-problems)
3. [Performance Issues](#performance-issues)
4. [High Availability Issues](#high-availability-issues)
5. [Configuration Problems](#configuration-problems)
6. [Authentication Issues](#authentication-issues)
7. [Monitoring and Debugging](#monitoring-and-debugging)
8. [Error Messages](#common-error-messages)
9. [Debug Commands](#debug-commands)
10. [Log Analysis](#log-analysis)

---

## Load Balancer Issues

### Traffic Not Being Load Balanced

#### Symptoms
- Clients cannot reach service IP
- All traffic goes to one backend
- Connections fail

#### Diagnosis

```bash
# Step 1: Verify load balancer exists
loxicmd get lb

# Step 2: Check specific load balancer
loxicmd get lb 192.168.100.10 --tcp=80

# Step 3: Verify endpoints
loxicmd get lb -o wide | grep 192.168.100.10

# Step 4: Check connection tracking
loxicmd get conntrack | grep 192.168.100.10

# Step 5: Test endpoint connectivity
for ip in 10.0.0.1 10.0.0.2; do
  echo "Testing $ip..."
  nc -zv $ip 8080
done
```

#### Solutions

##### Problem: Load Balancer Not Created

```bash
# Create load balancer
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=roundrobin
```

##### Problem: Wrong Port Mapping

```bash
# Delete incorrect LB
loxicmd delete lb 192.168.100.10 --tcp=80

# Recreate with correct ports
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1
```

##### Problem: Endpoints Not Reachable

```bash
# Test connectivity
ping 10.0.0.1
telnet 10.0.0.1 8080

# Check firewall
loxicmd get firewall

# Add firewall rule if needed
loxicmd create firewall allow-backend \
  --sourceIP=0.0.0.0/0 \
  --destinationIP=10.0.0.0/24 \
  --protocol=tcp \
  --dport=8080
```

##### Problem: Incorrect Selection Algorithm

```bash
# For session persistence, use hash
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=hash
```

---

### Endpoints Marked as Down

#### Symptoms
- Health checks failing
- Backends showing as inactive
- Intermittent connection failures

#### Diagnosis

```bash
# Check endpoint status
loxicmd get endpoint

# Check load balancer details
loxicmd get lb -o wide

# Review connection stats
loxicmd get port

# Check backend service
curl http://10.0.0.1:8080/health
```

#### Solutions

##### Problem: Health Check Misconfiguration

```bash
# Verify health check endpoint exists
curl http://10.0.0.1:8080/health

# If using different path
loxicmd create endpoint \
  --endpointIP=10.0.0.1 \
  --protocol=http \
  --port=8080 \
  --httpPath=/healthz \
  --interval=15
```

##### Problem: Health Check Too Aggressive

```bash
# Increase timeout and interval
loxicmd set param healthcheck.interval 30
loxicmd set param healthcheck.timeout 10
```

##### Problem: Backend Service Issue

```bash
# SSH to backend and check service
ssh 10.0.0.1
systemctl status app-service
journalctl -u app-service -n 50

# Restart service if needed
systemctl restart app-service
```

---

### Uneven Load Distribution

#### Symptoms
- One backend receiving most traffic
- Connection counts imbalanced
- CPU/memory usage skewed

#### Diagnosis

```bash
# Check connection distribution
loxicmd get conntrack | grep -E "10.0.0.1|10.0.0.2" | wc -l

# Check per-endpoint stats
loxicmd get port -o wide

# Review selection algorithm
loxicmd get lb -o json | jq '.[] | {serviceIP, select}'
```

#### Solutions

##### Problem: Wrong Selection Algorithm

```bash
# Use roundrobin for even distribution
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=roundrobin
```

##### Problem: Unequal Weights

```bash
# Adjust weights
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:2,10.0.0.2:1 \
  --select=rr
```

##### Problem: Long-Lived Connections

```bash
# Reduce connection timeout
loxicmd set param tcp.timeout 300

# Or use hash with source IP for better distribution
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=hash
```

---

## Connectivity Problems

### Cannot Reach Service IP

#### Diagnosis

```bash
# Test from LoxiLB host
ping 192.168.100.10
curl http://192.168.100.10

# Test from client
ping 192.168.100.10
curl http://192.168.100.10

# Check routing
ip route get 192.168.100.10

# Check ARP
arp -n | grep 192.168.100.10

# Check firewall
iptables -L -n -v | grep 192.168.100.10
```

#### Solutions

##### Problem: No Route to Service IP

```bash
# Add route on client
sudo ip route add 192.168.100.0/24 via 192.168.1.10

# Or add route on gateway
loxicmd create route 192.168.100.0/24 --gateway=192.168.1.10
```

##### Problem: Firewall Blocking

```bash
# Check LoxiLB firewall
loxicmd get firewall

# Add allow rule
loxicmd create firewall allow-service \
  --sourceIP=0.0.0.0/0 \
  --destinationIP=192.168.100.10 \
  --protocol=tcp \
  --dport=80 \
  --preference=100
```

##### Problem: BGP Not Advertising

```bash
# Check BGP status
loxicmd get bgpneighbor

# Verify BGP enabled on LB
loxicmd get lb -o wide | grep bgp

# Enable BGP if needed
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --bgp
```

---

### Intermittent Connection Failures

#### Diagnosis

```bash
# Monitor connections in real-time
watch -n 1 'loxicmd get conntrack | wc -l'

# Check connection timeout settings
loxicmd get param | grep timeout

# Monitor packet drops
loxicmd get port -o wide | grep -i drop

# Check system resources
loxicmd get status -o wide
```

#### Solutions

##### Problem: Connection Table Full

```bash
# Check current vs max
CURRENT=$(loxicmd get conntrack | wc -l)
MAX=$(loxicmd get param conntrack.maxsize | awk 'NR==2 {print $2}')
echo "Usage: $CURRENT / $MAX"

# Increase if needed
loxicmd set param conntrack.maxsize 5000000
```

##### Problem: Aggressive Timeouts

```bash
# Increase timeouts
loxicmd set param tcp.timeout 1800
loxicmd set param udp.timeout 300
loxicmd set param conntrack.timeout 1800
```

##### Problem: Network Issues

```bash
# Check interface errors
loxicmd get netlink -o wide | grep -E "TX-ERR|RX-ERR"

# Check system logs
journalctl -u loxilb -n 100 | grep -i error

# Test network path
mtr 10.0.0.1
```

---

## Performance Issues

### High Latency

#### Diagnosis

```bash
# Measure latency
time curl http://192.168.100.10

# Check response times
for i in {1..10}; do
  time curl -s http://192.168.100.10 > /dev/null
done

# Monitor system load
loxicmd get status -o wide

# Check interface stats
loxicmd get port -o wide
```

#### Solutions

##### Problem: CPU Overload

```bash
# Check CPU usage
loxicmd get status -o wide | grep -i cpu

# Reduce load by adding endpoints
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1,10.0.0.4:1
```

##### Problem: Inefficient Selection Algorithm

```bash
# Use faster algorithm
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --select=hash  # Faster than weighted algorithms
```

##### Problem: Backend Latency

```bash
# Test backend directly
time curl http://10.0.0.1:8080
time curl http://10.0.0.2:8080

# If backends slow, optimize or scale out
```

---

### Low Throughput

#### Diagnosis

```bash
# Test throughput
iperf3 -c 192.168.100.10 -t 30

# Check interface bandwidth
loxicmd get port -o wide

# Check connection count
loxicmd get conntrack | wc -l

# Monitor system metrics
loxicmd get status -o wide
```

#### Solutions

##### Problem: MTU Mismatch

```bash
# Check MTU
loxicmd get netlink | grep MTU

# Set consistent MTU
sudo ip link set eth0 mtu 9000
```

##### Problem: Connection Limits

```bash
# Increase limits
loxicmd set param conntrack.maxsize 5000000

# Check system limits
ulimit -n
sudo sysctl net.ipv4.ip_local_port_range
```

##### Problem: Insufficient Backends

```bash
# Add more backends
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1,10.0.0.3:1,10.0.0.4:1
```

---

### Packet Drops

#### Diagnosis

```bash
# Check interface drops
loxicmd get port -o wide | grep -i drop

# Check netlink stats
loxicmd get netlink -o wide

# System drops
netstat -s | grep -i drop

# Check queues
tc -s qdisc show
```

#### Solutions

##### Problem: Buffer Overflow

```bash
# Increase ring buffer size
sudo ethtool -G eth0 rx 4096 tx 4096

# Increase kernel buffers
sudo sysctl -w net.core.rmem_max=134217728
sudo sysctl -w net.core.wmem_max=134217728
```

##### Problem: Rate Limiting

```bash
# Check QoS policies
loxicmd get qospolicy

# Adjust or remove restrictive policies
loxicmd delete qospolicy strict-limit
```

---

## High Availability Issues

### BGP Session Not Establishing

#### Diagnosis

```bash
# Check BGP neighbors
loxicmd get bgpneighbor

# Check BFD sessions
loxicmd get bfd

# Test TCP connectivity
telnet 192.168.1.1 179
```

#### Solutions

##### Problem: TCP Port Blocked

```bash
# Test port
nc -zv 192.168.1.1 179

# Check firewall
sudo iptables -L -n | grep 179

# Allow BGP
sudo iptables -A INPUT -p tcp --dport 179 -j ACCEPT
sudo iptables -A OUTPUT -p tcp --dport 179 -j ACCEPT
```

##### Problem: Incorrect ASN

```bash
# Verify ASN configuration
loxicmd get bgpneighbor -o json

# Fix if needed
loxicmd delete bgpneighbor 192.168.1.1
loxicmd create bgpneighbor 192.168.1.1 --remoteAs=65001
```

##### Problem: Router ID Conflict

```bash
# Check router ID
loxicmd get bgpneighbor -o json

# Use unique router ID
loxicmd create bgp global --routerId=1.1.1.1 --localAs=65000
```

---

### BFD Session Flapping

#### Diagnosis

```bash
# Monitor BFD state
watch -n 1 'loxicmd get bfd'

# Check network stability
ping -c 100 -i 0.1 192.168.1.1

# Check system load
loxicmd get status -o wide
```

#### Solutions

##### Problem: Interval Too Aggressive

```bash
# Increase interval
loxicmd set bfd 192.168.1.1 --interval=200 --multiplier=5
```

##### Problem: Network Congestion

```bash
# Prioritize BFD traffic with QoS
loxicmd create qospolicy \
  --name=bfd-priority \
  --cir=1M \
  --pir=2M \
  --cbs=64000 \
  --pbs=128000 \
  --match='{"protocol":"udp","dst_port":"3784"}'
```

---

### Routes Not Being Advertised

#### Diagnosis

```bash
# Check BGP neighbor state
loxicmd get bgpneighbor

# Verify LB has BGP enabled
loxicmd get lb -o wide | grep bgp

# Check BGP policies
loxicmd get bgp policy definitions
loxicmd get bgp policy apply
```

#### Solutions

##### Problem: BGP Not Enabled on LB

```bash
# Enable BGP
loxicmd delete lb 192.168.100.10 --tcp=80
loxicmd create lb 192.168.100.10 \
  --tcp=80:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --bgp
```

##### Problem: Policy Blocking

```bash
# Check export policy
loxicmd get bgp policy apply | grep export

# Create allow policy
loxicmd create bgp policy definedsets prefix allowed-services \
  --prefixes=192.168.100.0/24

loxicmd create bgp policy definitions allow-all \
  --statement=permit \
  --action=accept \
  --prefix-set=allowed-services

loxicmd create bgp policy apply \
  --neighbor=192.168.1.1 \
  --policy=allow-all \
  --type=export
```

---

## Configuration Problems

### Configuration Not Persisting

#### Diagnosis

```bash
# Check if config saved
ls -la /etc/loxilb/config.yaml

# Check permissions
ls -ld /etc/loxilb

# Test save
loxicmd save
echo $?
```

#### Solutions

##### Problem: Permission Denied

```bash
# Fix permissions
sudo chown -R loxilb:loxilb /etc/loxilb
sudo chmod 755 /etc/loxilb
sudo chmod 644 /etc/loxilb/config.yaml
```

##### Problem: Directory Doesn't Exist

```bash
# Create directory
sudo mkdir -p /etc/loxilb
sudo chown loxilb:loxilb /etc/loxilb
```

##### Problem: Auto-apply Not Working

```bash
# Check systemd service
systemctl status loxilb-config.service

# Enable if needed
sudo systemctl enable loxilb-config.service
sudo systemctl start loxilb-config.service
```

---

### YAML Syntax Errors

#### Diagnosis

```bash
# Validate YAML
python3 -c "import yaml; yaml.safe_load(open('/etc/loxilb/config.yaml'))"

# Dry run
loxicmd apply --dry-run
```

#### Solutions

```bash
# Fix common issues:
# - Incorrect indentation (use 2 spaces)
# - Missing colons
# - Unquoted special characters
# - Trailing whitespace

# Example of valid YAML:
loadbalancers:
  - serviceIP: 192.168.100.10
    protocol: tcp
    servicePort: 80
```

---

## Authentication Issues

### Login Failed

#### Diagnosis

```bash
# Test credentials
loxicmd set login --username=admin --password=YourPassword

# Check API connectivity
curl -v http://192.168.1.10:8080/status

# Check logs
journalctl -u loxilb -n 50 | grep auth
```

#### Solutions

##### Problem: Incorrect Credentials

```bash
# Reset password (if you have admin access)
curl -X PUT "http://192.168.1.10:8080/api/users/admin/password" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"newPassword": "NewPass123!"}'
```

##### Problem: Token Expired

```bash
# Re-authenticate
loxicmd set login --username=admin --password=YourPassword
```

---

### API Access Denied

#### Diagnosis

```bash
# Check token
cat ~/.loxilb/token

# Test token
TOKEN=$(cat ~/.loxilb/token)
curl -H "Authorization: Bearer $TOKEN" http://192.168.1.10:8080/status
```

#### Solutions

```bash
# Re-authenticate
loxicmd set login --username=admin --password=YourPassword

# Verify permissions
curl -H "Authorization: Bearer $(cat ~/.loxilb/token)" \
  http://192.168.1.10:8080/api/users/current
```

---

## Monitoring and Debugging

### Enable Debug Logging

```bash
# Enable debug mode
loxicmd set param loglevel debug

# Reproduce issue

# Check logs
journalctl -u loxilb -n 500 | grep -i error

# Restore normal logging
loxicmd set param loglevel info
```

---

### Packet Capture

```bash
# Capture on LoxiLB
sudo tcpdump -i eth0 -n host 192.168.100.10 -w /tmp/lb-traffic.pcap

# Capture on client side
sudo tcpdump -i eth0 -n host 192.168.100.10 -w /tmp/client-traffic.pcap

# Analyze with Wireshark or tshark
tshark -r /tmp/lb-traffic.pcap -T fields -e ip.src -e ip.dst -e tcp.port
```

---

### Connection Tracking

```bash
# Monitor real-time connections
watch -n 1 'loxicmd get conntrack | head -20'

# Find specific connections
loxicmd get conntrack | grep 192.168.100.10

# Count connections per endpoint
loxicmd get conntrack | grep -oE '10\.0\.0\.[0-9]+' | sort | uniq -c
```

---

### Performance Profiling

```bash
# Monitor system metrics
watch -n 1 'loxicmd get status -o wide'

# Monitor interface stats
watch -n 1 'loxicmd get port -o wide'

# Check Prometheus metrics
curl http://localhost:8080/metrics | grep loxilb_
```

---

## Common Error Messages

### "Connection refused"

**Meaning:** Cannot connect to API server

**Solutions:**
```bash
# Check LoxiLB is running
systemctl status loxilb

# Start if needed
sudo systemctl start loxilb

# Check API port
netstat -tlnp | grep 8080
```

---

### "Endpoint already exists"

**Meaning:** Duplicate endpoint in load balancer

**Solutions:**
```bash
# Delete existing LB
loxicmd delete lb 192.168.100.10 --tcp=80

# Recreate
loxicmd create lb 192.168.100.10 --tcp=80:8080 --endpoints=10.0.0.1:1
```

---

### "Invalid CIDR format"

**Meaning:** IP address or prefix format incorrect

**Solutions:**
```bash
# Correct format examples:
# - Single IP: 192.168.1.10/32 or 192.168.1.10
# - Network: 192.168.1.0/24
# - All: 0.0.0.0/0

# Wrong: 192.168.1/24, 192.168.1.0/8
```

---

### "Token expired or invalid"

**Meaning:** Authentication token no longer valid

**Solutions:**
```bash
# Re-authenticate
loxicmd set login --username=admin --password=YourPassword
```

---

## Debug Commands

### Comprehensive Health Check Script

```bash
#!/bin/bash
# loxilb_health_check.sh

echo "=== LoxiLB Health Check ==="
echo

echo "1. System Status"
loxicmd get status -o wide
echo

echo "2. Load Balancers"
loxicmd get lb | grep -E "SERVICE-IP|[0-9]"
echo

echo "3. Connection Count"
CONN_COUNT=$(loxicmd get conntrack | wc -l)
MAX_CONN=$(loxicmd get param conntrack.maxsize | awk 'NR==2 {print $2}')
USAGE=$((CONN_COUNT * 100 / MAX_CONN))
echo "Connections: $CONN_COUNT / $MAX_CONN ($USAGE%)"
echo

echo "4. Interface Errors"
loxicmd get netlink -o wide | awk 'NR==1 || $10>0 || $11>0'
echo

echo "5. BGP Status"
loxicmd get bgpneighbor
echo

echo "6. BFD Status"
loxicmd get bfd
echo

echo "7. Recent Errors"
journalctl -u loxilb -n 10 --no-pager | grep -i error
```

---

## Log Analysis

### Analyze LoxiLB Logs

```bash
# Recent errors
journalctl -u loxilb -p err -n 50

# Authentication failures
journalctl -u loxilb | grep -i "auth fail"

# Connection issues
journalctl -u loxilb | grep -i "connection"

# BGP events
journalctl -u loxilb | grep -i "bgp"

# Follow logs real-time
journalctl -u loxilb -f
```

---

## Getting Help

### Collect Debug Information

```bash
#!/bin/bash
# collect_debug_info.sh

OUTPUT_DIR="/tmp/loxilb-debug-$(date +%Y%m%d-%H%M%S)"
mkdir -p $OUTPUT_DIR

echo "Collecting debug information..."

# System info
loxicmd get status -o json > $OUTPUT_DIR/status.json
loxicmd get param > $OUTPUT_DIR/params.txt

# Configuration
loxicmd get lb -o json > $OUTPUT_DIR/loadbalancers.json
loxicmd get firewall -o json > $OUTPUT_DIR/firewall.json
loxicmd get route -o json > $OUTPUT_DIR/routes.json

# Network
loxicmd get netlink -o json > $OUTPUT_DIR/netlink.json
loxicmd get conntrack > $OUTPUT_DIR/conntrack.txt
loxicmd get port -o json > $OUTPUT_DIR/ports.json

# HA
loxicmd get bgpneighbor -o json > $OUTPUT_DIR/bgp.json 2>/dev/null
loxicmd get bfd -o json > $OUTPUT_DIR/bfd.json 2>/dev/null

# Logs
journalctl -u loxilb -n 500 > $OUTPUT_DIR/loxilb.log

# System
uname -a > $OUTPUT_DIR/system-info.txt
ip addr > $OUTPUT_DIR/ip-addr.txt
ip route > $OUTPUT_DIR/ip-route.txt

echo "Debug information collected in: $OUTPUT_DIR"
tar czf $OUTPUT_DIR.tar.gz $OUTPUT_DIR
echo "Archive created: $OUTPUT_DIR.tar.gz"
```

---

## Related Documentation

- [Load Balancer Commands](./02_LOADBALANCER_COMMANDS.md)
- [Security Commands](./03_SECURITY_COMMANDS.md)
- [HA Commands](./07_HA_COMMANDS.md)
- [System Commands](./09_SYSTEM_COMMANDS.md)

---

**[← Back: Auth Commands](./11_AUTH_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)**
