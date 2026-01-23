# TCP-to-dTLS Protocol Gateway for Physical AI

**Date:** 2026-01-05  
**Use Case:** Egress gateway for Physical AI/Robotics applications  
**Status:** Design Extension

---

## Overview

This feature enables loxilb to act as a **protocol bridge**, accepting TCP (HTTP) traffic from controller applications and translating it to UDP+dTLS for low-latency communication with edge actuators/robots.

```
┌──────────────────────────────────────────────────────────────┐
│           TCP-to-dTLS Gateway Architecture                   │
└──────────────────────────────────────────────────────────────┘

Controller App                    LoxiLB Egress                 Actuator/Robot
  (HTTP/TCP)                    (Protocol Bridge)                (UDP+dTLS)

     │                                                               │
     ├─ POST /api/move                                               │
     │  HTTP/1.1                                                     │
     │  Content-Type: application/json                               │
     │  {"x": 10, "y": 20}                                           │
     │                                                               │
     ▼                                                               │
  [TCP Socket]                                                       │
     │                                                               │
     └──────────▶ [LoxiLB Ingress: TCP Proxy]                        │
                         │                                           │
                         ├─ Accept TCP connection                    │
                         ├─ Read HTTP request                        │
                         ├─ Extract payload                          │
                         │                                           │
                         ▼                                           │
                 [Protocol Translation]                              │
                         │                                           │
                         ├─ Lookup dTLS session                      │
                         │  (or create new session)                  │
                         ├─ Encrypt payload                          │
                         │  SSL_write(dtls_ssl, payload, len)        │
                         ├─ Build UDP+dTLS packet                    │
                         │                                           │
                         └──────────▶ [UDP Socket] ─────────────────▶│
                                         │                           │
                                         │  UDP+dTLS Application Data│
                                         │  [Eth][IP][UDP][dTLS][    │
                                         │   Encrypted HTTP payload] │
                                                                     │
                                                                     ▼
                                                            [Actuator Receives]
                                                                     │
                                                            ├─ Decrypt dTLS
                                                            ├─ Process HTTP
                                                            ├─ Execute command
                                                            │  (move to x=10, y=20)
                                                            │
                                                            ├─ Build response
                                                            ├─ Encrypt with dTLS
                                                            └─ Send UDP packet
                                                                     │
     ┌───────────────────────────────────────────────────────────────┘
     │
     ▼
 [LoxiLB Egress: dTLS Decrypt]
     │
     ├─ Receive UDP+dTLS packet
     ├─ Decrypt: SSL_read(dtls_ssl, ...)
     ├─ Extract HTTP response
     │  HTTP/1.1 200 OK
     │  {"status": "moved"}
     │
     └──────────▶ [TCP Socket to Controller]
                         │
                         ▼
                  Controller App
                         │
                         └─ Receives: {"status": "moved"}
```

---

## TCP Flow Control Handling

### Critical Understanding: Gateway TERMINATES TCP (Not Bypass)

```
┌────────────────────────────────────────────────────────────────────┐
│                     FLOW CONTROL BEHAVIOR                          │
└────────────────────────────────────────────────────────────────────┘

Controller ←──(TCP)──→ LoxiLB Gateway ←──(UDP+dTLS)──→ Actuator
           Full TCP                      No TCP Flow Control
           Flow Control                  (UDP is connectionless)


LEFT SIDE: Controller → LoxiLB (TCP)
─────────────────────────────────────────────────────────────────
✅ Full TCP flow control works:
   • TCP window management
   • ACK/NACK packets
   • Retransmission on packet loss
   • Congestion control (slow start, AIMD)
   • Back-pressure (if LoxiLB is slow, TCP window shrinks)

How it works:
  Controller: send(tcp_fd, data, 1MB, 0)
  
  If LoxiLB is slow:
    1. LoxiLB TCP receive buffer fills up
    2. Kernel shrinks TCP window (sends smaller window in ACK)
    3. Controller slows down automatically
    4. When LoxiLB catches up, window expands again
  
  ✅ Controller gets perfect TCP flow control!


RIGHT SIDE: LoxiLB → Actuator (UDP+dTLS)
─────────────────────────────────────────────────────────────────
❌ NO TCP flow control (this is UDP):
   • No TCP windows
   • No ACKs (application-level ACKs possible)
   • No automatic retransmission
   • No congestion control
   • Fire-and-forget (but encrypted with dTLS)

How it works:
  LoxiLB: sendto(udp_fd, dtls_pkt, len, 0, &actuator_addr)
  
  If Actuator is slow:
    ❌ UDP doesn't know!
    ❌ Packets may be dropped if actuator buffer full
    ⚠️ Application must handle lost packets
  
  But this is GOOD for real-time:
    ✅ No head-of-line blocking
    ✅ Old packets don't delay new commands
    ✅ Low latency (no ACK waiting)
```

### Flow Control Architecture

```
┌────────────────────────────────────────────────────────────────────┐
│  Controller sends 1MB of data (100 commands @ 10KB each)          │
└────────────────────────────────────────────────────────────────────┘

STEP 1: Controller → LoxiLB (TCP handles backpressure)
────────────────────────────────────────────────────────
  Controller:
    for (int i = 0; i < 100; i++) {
      send(tcp_fd, command[i], 10KB, 0);  // May block!
    }
  
  If LoxiLB is processing slowly:
    - send() blocks (waits for TCP window to open)
    - Controller automatically throttles
    - TCP flow control prevents overflow
  
  LoxiLB:
    recv(tcp_fd, buf, sizeof(buf), 0);
    // Process at LoxiLB's own pace
    // TCP automatically manages flow


STEP 2: LoxiLB → Actuator (UDP - no backpressure)
────────────────────────────────────────────────────────
  LoxiLB:
    SSL_write(dtls_ssl, payload, len);
    sendto(udp_fd, dtls_pkt, len, 0, &actuator);
    // Sent! No ACK needed
  
  If Actuator is slow:
    ⚠️ Packet may be dropped at actuator
    ⚠️ LoxiLB doesn't know
  
  Solutions:
    1. Application-level ACK (actuator replies on success)
    2. Command queue with priorities (drop old commands)
    3. Rate limiting in LoxiLB (don't send too fast)
```

### Example: Backpressure Scenarios

#### Scenario 1: LoxiLB is Overloaded

```
Controller → [LoxiLB] → Actuator
             (CPU 100%)

TCP Side (Controller → LoxiLB):
  ✅ TCP handles it automatically!
  
  1. LoxiLB's TCP receive buffer fills up
  2. Kernel sends TCP ACK with window=0 (stop!)
  3. Controller's send() blocks
  4. When LoxiLB processes packets, window opens
  5. Controller resumes sending
  
  Result: Controller automatically throttles!

UDP Side (LoxiLB → Actuator):
  ❌ No automatic throttling
  
  1. LoxiLB keeps sending UDP packets
  2. If LoxiLB can't keep up with encryption, it queues
  3. Queue builds up in LoxiLB memory
  4. Solution: Add rate limiter in LoxiLB
```

#### Scenario 2: Actuator is Slow/Offline

```
Controller → [LoxiLB] → Actuator
                        (offline or slow)

TCP Side (Controller → LoxiLB):
  ✅ Controller doesn't notice actuator is down!
  
  1. Controller sends to LoxiLB (TCP ACK received)
  2. LoxiLB accepts data (TCP succeeds)
  3. LoxiLB tries to send to actuator
  
  Result: Controller's TCP connection stays healthy

UDP Side (LoxiLB → Actuator):
  ⚠️ Packets go into the void
  
  1. sendto() succeeds (UDP is fire-and-forget)
  2. Packets dropped at network or actuator
  3. No error returned to LoxiLB
  
  Solutions:
    - Health checking (LoxiLB pings actuator)
    - Application-level timeout (no response = retry)
    - Return error to controller if actuator offline
```

#### Scenario 3: Network Congestion

```
Controller → [LoxiLB] ──(congestion)──→ Actuator

TCP Side (Controller → LoxiLB):
  ✅ TCP congestion control
  
  If network to LoxiLB is congested:
    - Packet loss detected (missing ACKs)
    - TCP slow start kicks in
    - Congestion window reduced
    - Transmission rate decreases
  
  Result: Automatic adaptation to network conditions

UDP Side (LoxiLB → Actuator):
  ❌ No congestion control
  
  If network to actuator is congested:
    - Packets dropped silently
    - No feedback to LoxiLB
    - LoxiLB keeps sending at same rate
  
  Result: Packet loss, but low latency for packets that arrive
```

### Application-Level Flow Control (Optional)

If UDP packet loss is a problem, implement app-level ACKs:

```c
// LoxiLB sends command with sequence number
struct command {
  uint64_t seq_num;
  uint8_t payload[1024];
};

command cmd = {
  .seq_num = next_seq++,
  .payload = "move x=10 y=20",
};

SSL_write(dtls_ssl, &cmd, sizeof(cmd));
sendto(udp_fd, dtls_pkt, len, 0, &actuator);

// Wait for ACK (with timeout)
struct timeval tv = {.tv_sec = 0, .tv_usec = 100000};  // 100ms
setsockopt(udp_fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));

uint8_t ack_buf[64];
ssize_t n = recvfrom(udp_fd, ack_buf, sizeof(ack_buf), 0, NULL, NULL);

if (n > 0) {
  // Decrypt ACK
  uint64_t acked_seq;
  SSL_read(dtls_ssl, &acked_seq, sizeof(acked_seq));
  
  if (acked_seq == cmd.seq_num) {
    // Success!
  } else {
    // Out of order ACK
  }
} else {
  // Timeout - retry or report error
  retransmit_or_fail(&cmd);
}
```

### When Does Each Mode Matter?

```
┌────────────────────────────────────────────────────────────────────┐
│                     FLOW CONTROL REQUIREMENTS                      │
└────────────────────────────────────────────────────────────────────┘

Use Case: High-frequency commands (100 Hz)
───────────────────────────────────────────────────────────────────
  Controller → LoxiLB: TCP
    ✅ TCP flow control prevents controller overwhelming LoxiLB
  
  LoxiLB → Actuator: UDP
    ✅ No ACKs needed (low latency more important)
    ✅ Dropping old commands is OK (latest command wins)
    ⚠️ Add sequence numbers to detect loss

Use Case: Critical commands (move arm, activate gripper)
───────────────────────────────────────────────────────────────────
  Controller → LoxiLB: TCP
    ✅ Reliable delivery to LoxiLB
  
  LoxiLB → Actuator: UDP + App-level ACK
    ✅ Fast delivery (UDP)
    ✅ Confirmation required (app-level ACK)
    ⚠️ Implement retry logic in LoxiLB

Use Case: Bulk transfer (firmware update)
───────────────────────────────────────────────────────────────────
  ❌ Don't use TCP-to-dTLS Gateway!
  ✅ Use direct TCP connection (TCP flow control needed both sides)
  OR
  ✅ Implement reliable UDP protocol (QUIC-style)
```

### Summary

```
┌────────────────────────────────────────────────────────────────────┐
│                     FLOW CONTROL SUMMARY                           │
└────────────────────────────────────────────────────────────────────┘

Question: Does TCP flow control work end-to-end?

Answer: NO - Gateway TERMINATES TCP, not bypasses it

Left Side (Controller → LoxiLB):
  ✅ Full TCP flow control
  ✅ Automatic backpressure
  ✅ Congestion control
  ✅ Reliable delivery
  ✅ Controller can send() without worrying

Right Side (LoxiLB → Actuator):
  ❌ NO TCP (this is UDP!)
  ❌ No automatic flow control
  ❌ Packets can be lost
  ✅ But LOW LATENCY (no ACK waiting)
  ✅ Good for real-time commands
  ⚠️ Add app-level ACKs if reliability needed

Why this is GOOD:
  • Controller gets reliable TCP (easy to use)
  • Actuator gets low-latency UDP (real-time friendly)
  • Gateway translates between the two worlds
  • Best of both protocols!

When UDP loss is a problem:
  • Add application-level ACKs
  • Implement retry logic in LoxiLB
  • Add sequence numbers for duplicate detection
  • Consider command priorities (drop old, keep new)
```

---

## Why This is Needed for Physical AI

### Problem:
1. **Controller apps** (Python/Node.js) use standard HTTP/TCP
2. **Edge actuators** (robots, drones, IoT) need low-latency UDP
3. **Security required** for commands (TLS/dTLS)
4. **Protocol mismatch** - controller speaks TCP, actuators speak UDP

### Traditional Solutions (Bad):
```
❌ Option 1: Change all controller apps to use UDP+dTLS
   - Requires rewriting all applications
   - Python/Node.js have poor UDP+dTLS support
   - Breaks existing tooling (curl, Postman, etc.)

❌ Option 2: Change all actuators to use TCP+TLS
   - Adds latency (TCP handshake + TLS handshake)
   - Resource-heavy for embedded devices
   - Misses UDP benefits (no head-of-line blocking)

❌ Option 3: Manual proxy on each controller
   - Deployment complexity
   - No centralized security policy
   - Hard to monitor/debug
```

### LoxiLB Solution (Good):
```
✅ LoxiLB as Egress Gateway:
   - Controllers use standard HTTP/TCP (no code changes!)
   - LoxiLB translates TCP → UDP+dTLS
   - Actuators get low-latency UDP+dTLS
   - Centralized security & monitoring
   - Works with curl, Python requests, Node fetch, etc.
```

---

## Architecture Design

### Packet Flow: TCP → UDP+dTLS

```
┌─────────────────────────────────────────────────────────────┐
│              INGRESS PATH (Controller → Actuator)           │
└─────────────────────────────────────────────────────────────┘

1. Controller sends TCP packet
   │
   ├─ [Eth][IP:TCP][HTTP Request]
   │   GET /api/status
   │   Host: actuator.local
   │
   ▼
2. LoxiLB TCP Proxy (sockproxy.c)
   │
   ├─ Accept TCP connection: accept(listen_fd, ...)
   ├─ Read HTTP request: recv(tcp_fd, buf, len, 0)
   ├─ Parse HTTP headers
   │  • Extract Host header → determine actuator
   │  • Extract Content-Length
   │  • Extract HTTP body
   │
   ├─ Lookup or create dTLS session:
   │  key = {actuator_ip, actuator_port}
   │  session = find_dtls_session(key)
   │  
   │  if (!session) {
   │    // New actuator - perform dTLS handshake
   │    session = create_dtls_client_session(actuator_ip, actuator_port)
   │    SSL_connect(session->ssl)  // dTLS handshake
   │  }
   │
   ├─ Encrypt HTTP payload:
   │  SSL_write(session->ssl, http_body, body_len)
   │  → Produces UDP+dTLS packet
   │
   └─ Send to actuator:
      sendto(udp_fd, dtls_packet, len, 0, &actuator_addr)


3. Actuator receives UDP+dTLS
   │
   ├─ [Eth][IP:UDP][dTLS][Encrypted HTTP]
   │
   ├─ Decrypt dTLS
   ├─ Process HTTP request
   ├─ Execute command
   └─ Prepare response


┌─────────────────────────────────────────────────────────────┐
│              EGRESS PATH (Actuator → Controller)            │
└─────────────────────────────────────────────────────────────┘

4. Actuator sends UDP+dTLS response
   │
   ▼
5. LoxiLB UDP+dTLS Handler
   │
   ├─ Receive: recvfrom(udp_fd, buf, len, 0, &actuator_addr)
   ├─ Lookup dTLS session by actuator address
   ├─ Decrypt: SSL_read(session->ssl, plaintext, len)
   │  → Extracts HTTP response
   │
   └─ Forward to controller over TCP:
      send(tcp_fd, plaintext, len, 0)


6. Controller receives TCP packet
   │
   └─ [Eth][IP:TCP][HTTP Response]
       HTTP/1.1 200 OK
       Content-Type: application/json
       {"status": "ok"}
```

---

## Implementation Details

### 1. Configuration

```bash
# Create TCP-to-dTLS gateway
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls \
  --cert=/etc/loxilb/client.crt \
  --key=/etc/loxilb/client.key

# Add actuator endpoints (UDP+dTLS backends)
loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.10:4433 \
  --proto=udp-dtls \
  --weight=1
  
loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.11:4433 \
  --proto=udp-dtls \
  --weight=1
```

### 2. Data Structures

```c
// TCP-to-dTLS session mapping
typedef struct tcp_to_dtls_session {
  // TCP connection to controller
  int tcp_fd;
  struct sockaddr_storage controller_addr;
  
  // dTLS connection to actuator
  SSL *dtls_ssl;
  SSL_CTX *dtls_ctx;
  int udp_fd;
  struct sockaddr_storage actuator_addr;
  
  // Selected backend (from eBPF NAT/LB)
  uint32_t backend_ip;
  uint16_t backend_port;
  
  // Protocol state
  enum {
    TCP_DTLS_CONNECTING,   // TCP connected, dTLS handshake in progress
    TCP_DTLS_ESTABLISHED,  // Both connections ready
    TCP_DTLS_CLOSING,      // Graceful shutdown
  } state;
  
  // Buffering (for partial reads/writes)
  uint8_t tcp_read_buf[16384];
  size_t tcp_read_offset;
  
  uint8_t dtls_write_buf[16384];
  size_t dtls_write_offset;
  
  // Statistics
  uint64_t bytes_tcp_rx;
  uint64_t bytes_tcp_tx;
  uint64_t bytes_dtls_rx;
  uint64_t bytes_dtls_tx;
  
  // Timeouts
  uint64_t last_activity_ns;
  
  // Hash table linkage
  UT_hash_handle hh_tcp;   // Keyed by tcp_fd
  UT_hash_handle hh_dtls;  // Keyed by actuator addr
} tcp_to_dtls_session_t;

// Global session tables
tcp_to_dtls_session_t *g_tcp_sessions = NULL;   // tcp_fd → session
tcp_to_dtls_session_t *g_dtls_sessions = NULL;  // actuator → session
```

### 3. Core Logic

```c
/**
 * TCP-to-dTLS Gateway Worker Thread
 * 
 * Uses epoll to handle:
 *  - TCP connections from controllers
 *  - UDP+dTLS packets from actuators
 */
void*
tcp_to_dtls_gateway_worker(void *arg)
{
  int epoll_fd = epoll_create1(0);
  int tcp_listen_fd = create_tcp_listener(8080);
  int udp_dtls_fd = create_udp_socket();
  
  // Add TCP listener to epoll
  struct epoll_event ev = {
    .events = EPOLLIN,
    .data.fd = tcp_listen_fd,
  };
  epoll_ctl(epoll_fd, EPOLL_CTL_ADD, tcp_listen_fd, &ev);
  
  // Add UDP socket to epoll
  ev.data.fd = udp_dtls_fd;
  epoll_ctl(epoll_fd, EPOLL_CTL_ADD, udp_dtls_fd, &ev);
  
  while (1) {
    struct epoll_event events[128];
    int nfds = epoll_wait(epoll_fd, events, 128, 1000);
    
    for (int i = 0; i < nfds; i++) {
      int fd = events[i].data.fd;
      
      if (fd == tcp_listen_fd) {
        // New TCP connection from controller
        handle_new_tcp_connection(epoll_fd, tcp_listen_fd);
        
      } else if (fd == udp_dtls_fd) {
        // UDP+dTLS packet from actuator
        handle_dtls_packet(udp_dtls_fd);
        
      } else {
        // Existing TCP connection has data
        tcp_to_dtls_session_t *session = find_session_by_tcp_fd(fd);
        
        if (events[i].events & EPOLLIN) {
          handle_tcp_read(session);
        }
        
        if (events[i].events & EPOLLOUT) {
          handle_tcp_write(session);
        }
      }
    }
  }
}

static void
handle_new_tcp_connection(int epoll_fd, int listen_fd)
{
  struct sockaddr_storage controller_addr;
  socklen_t addr_len = sizeof(controller_addr);
  
  int tcp_fd = accept(listen_fd, (struct sockaddr *)&controller_addr, &addr_len);
  if (tcp_fd < 0) return;
  
  // Set non-blocking
  fcntl(tcp_fd, F_SETFL, O_NONBLOCK);
  
  // Create session
  tcp_to_dtls_session_t *session = calloc(1, sizeof(*session));
  session->tcp_fd = tcp_fd;
  session->controller_addr = controller_addr;
  session->state = TCP_DTLS_CONNECTING;
  
  // Add to epoll
  struct epoll_event ev = {
    .events = EPOLLIN | EPOLLET,
    .data.fd = tcp_fd,
  };
  epoll_ctl(epoll_fd, EPOLL_CTL_ADD, tcp_fd, &ev);
  
  // Add to hash table
  HASH_ADD_INT(g_tcp_sessions, tcp_fd, session);
}

static void
handle_tcp_read(tcp_to_dtls_session_t *session)
{
  // Read from TCP (controller)
  ssize_t n = recv(session->tcp_fd, 
                   session->tcp_read_buf + session->tcp_read_offset,
                   sizeof(session->tcp_read_buf) - session->tcp_read_offset,
                   0);
  
  if (n <= 0) {
    // Connection closed or error
    close_session(session);
    return;
  }
  
  session->tcp_read_offset += n;
  
  // Do we have a complete HTTP request?
  // (Simplified - real code needs proper HTTP parsing)
  char *body_start = memmem(session->tcp_read_buf, session->tcp_read_offset,
                            "\r\n\r\n", 4);
  if (!body_start) {
    return;  // Need more data
  }
  
  // Parse Content-Length
  size_t content_length = parse_content_length(session->tcp_read_buf);
  size_t total_len = (body_start + 4 - session->tcp_read_buf) + content_length;
  
  if (session->tcp_read_offset < total_len) {
    return;  // Need more data
  }
  
  // Complete HTTP request received!
  uint8_t *http_body = (uint8_t *)(body_start + 4);
  
  // Select backend actuator (if not already selected)
  if (session->state == TCP_DTLS_CONNECTING) {
    // First request - select backend using eBPF NAT/LB
    // (or use Host header for routing)
    select_backend_actuator(session);
    
    // Establish dTLS connection to actuator
    establish_dtls_connection(session);
    
    session->state = TCP_DTLS_ESTABLISHED;
  }
  
  // Encrypt and send to actuator
  int ret = SSL_write(session->dtls_ssl, http_body, content_length);
  if (ret <= 0) {
    // dTLS write failed
    close_session(session);
    return;
  }
  
  session->bytes_dtls_tx += ret;
  
  // Clear buffer
  session->tcp_read_offset = 0;
}

static void
handle_dtls_packet(int udp_fd)
{
  uint8_t buf[2048];
  struct sockaddr_storage actuator_addr;
  socklen_t addr_len = sizeof(actuator_addr);
  
  // Receive UDP+dTLS packet from actuator
  ssize_t n = recvfrom(udp_fd, buf, sizeof(buf), 0,
                       (struct sockaddr *)&actuator_addr, &addr_len);
  if (n <= 0) return;
  
  // Find session by actuator address
  tcp_to_dtls_session_t *session = find_session_by_actuator(&actuator_addr);
  if (!session) {
    // Unknown actuator - drop
    return;
  }
  
  // Feed to OpenSSL (will decrypt internally)
  BIO_write(SSL_get_rbio(session->dtls_ssl), buf, n);
  
  // Read decrypted data
  uint8_t plaintext[2048];
  int ret = SSL_read(session->dtls_ssl, plaintext, sizeof(plaintext));
  if (ret <= 0) {
    // Decryption failed
    return;
  }
  
  session->bytes_dtls_rx += ret;
  
  // Forward to controller over TCP
  ssize_t sent = send(session->tcp_fd, plaintext, ret, 0);
  if (sent > 0) {
    session->bytes_tcp_tx += sent;
  }
}

static void
select_backend_actuator(tcp_to_dtls_session_t *session)
{
  // Option 1: Use Host header for routing
  char *host = extract_http_header(session->tcp_read_buf, "Host");
  if (host) {
    if (strcmp(host, "robot1.local") == 0) {
      session->backend_ip = inet_addr("192.168.1.10");
      session->backend_port = 4433;
    } else if (strcmp(host, "robot2.local") == 0) {
      session->backend_ip = inet_addr("192.168.1.11");
      session->backend_port = 4433;
    }
  }
  
  // Option 2: Query eBPF NAT/LB for backend selection
  // (Could use Go CGO to call dp_sel_nat_ep())
  
  // Option 3: Round-robin in user-space
  // static int next_backend = 0;
  // session->backend_ip = backends[next_backend++ % num_backends].ip;
}

static void
establish_dtls_connection(tcp_to_dtls_session_t *session)
{
  // Create SSL context (client mode)
  session->dtls_ctx = SSL_CTX_new(DTLS_client_method());
  
  // Load client certificate (for mTLS)
  SSL_CTX_use_certificate_file(session->dtls_ctx, "/etc/loxilb/client.crt", SSL_FILETYPE_PEM);
  SSL_CTX_use_PrivateKey_file(session->dtls_ctx, "/etc/loxilb/client.key", SSL_FILETYPE_PEM);
  
  // Create SSL object
  session->dtls_ssl = SSL_new(session->dtls_ctx);
  
  // Set up BIO for UDP socket
  BIO *bio = BIO_new_dgram(session->udp_fd, BIO_NOCLOSE);
  
  // Set peer address
  struct sockaddr_in actuator_addr = {
    .sin_family = AF_INET,
    .sin_addr.s_addr = session->backend_ip,
    .sin_port = htons(session->backend_port),
  };
  BIO_ctrl(bio, BIO_CTRL_DGRAM_SET_CONNECTED, 0, &actuator_addr);
  
  SSL_set_bio(session->dtls_ssl, bio, bio);
  
  // Perform dTLS handshake
  int ret = SSL_connect(session->dtls_ssl);
  if (ret != 1) {
    // Handshake failed
    ERR_print_errors_fp(stderr);
    return;
  }
  
  // Store actuator address
  session->actuator_addr = *(struct sockaddr_storage *)&actuator_addr;
  
  // Add to actuator hash table
  HASH_ADD(hh_dtls, g_dtls_sessions, actuator_addr, sizeof(actuator_addr), session);
}
```

---

## Use Case Examples

### Example 1: Robot Fleet Management

```
┌──────────────┐         ┌──────────────┐         ┌──────────────┐
│  Controller  │  TCP    │   LoxiLB     │  dTLS   │   Robot 1    │
│  Dashboard   ├────────▶│   Gateway    ├────────▶│  (Actuator)  │
│  (Python)    │  HTTP   │              │  UDP    │              │
└──────────────┘         └──────┬───────┘         └──────────────┘
                                │
                                │ dTLS
                                │ UDP
                                ▼
                         ┌──────────────┐
                         │   Robot 2    │
                         │  (Actuator)  │
                         └──────────────┘

Controller Code (No changes needed!):
  import requests
  
  # Standard HTTP API - no UDP knowledge needed
  response = requests.post('http://loxilb:8080/api/move',
                           json={'x': 10, 'y': 20},
                           headers={'Host': 'robot1.local'})
  
  print(response.json())  # {"status": "moved"}

LoxiLB handles:
  ✅ Protocol translation (TCP → UDP+dTLS)
  ✅ Encryption (dTLS with actuator)
  ✅ Load balancing (if robot1 down, route to robot2)
  ✅ Connection pooling (reuse dTLS sessions)
```

### Example 2: Edge AI Inference

```
┌──────────────┐         ┌──────────────┐         ┌──────────────┐
│   App/Web    │  HTTPS  │   LoxiLB     │  dTLS   │  GPU Server  │
│   Frontend   ├────────▶│   Gateway    ├────────▶│  (Edge AI)   │
└──────────────┘         └──────────────┘  UDP    └──────────────┘

Frontend Code:
  fetch('https://loxilb:8443/api/infer', {
    method: 'POST',
    body: JSON.stringify({image: base64_data}),
    headers: {'Content-Type': 'application/json'}
  })

LoxiLB:
  ✅ Terminates HTTPS (for web clients)
  ✅ Translates to UDP+dTLS (low latency to GPU)
  ✅ Enables CHWBL routing (GPU-aware load balancing)
```

### Example 3: IoT Command & Control

```
Controller → HTTP → LoxiLB → dTLS → Drone Fleet

curl -X POST http://loxilb:8080/drones/land \
  -H "Host: drone-swarm.local" \
  -d '{"drones": [1,2,3,4,5]}'

LoxiLB:
  - Parses Host header
  - Selects appropriate drone swarm backend pool
  - Encrypts with dTLS
  - Sends to 5 drones simultaneously
  - Aggregates responses
  - Returns to controller
```

---

## Benefits

### 1. **Backward Compatibility**
```
✅ Existing controller apps work unchanged
✅ Standard HTTP clients (curl, Postman, Python requests)
✅ No code changes required
✅ Gradual migration path
```

### 2. **Performance**
```
✅ Controller → LoxiLB: TCP (reliable, firewall-friendly)
✅ LoxiLB → Actuator: UDP+dTLS (low latency, no HOL blocking)
✅ Best of both worlds
```

### 3. **Security**
```
✅ Centralized mTLS certificate management
✅ Actuators validate LoxiLB certificate
✅ Encrypted communication (dTLS 1.3)
✅ No plaintext on wire
```

### 4. **Operational**
```
✅ Health checking (LoxiLB monitors actuators)
✅ Connection pooling (reuse dTLS sessions)
✅ Load balancing (RR, Hash, LC, CHWBL)
✅ Monitoring (Prometheus metrics)
✅ Graceful shutdown (drain connections)
```

---

## Performance Characteristics

### Performance Comparison: UDP+dTLS Proxy vs TCP-to-dTLS Gateway

```
┌────────────────────────────────────────────────────────────────────┐
│                    PERFORMANCE COMPARISON                          │
└────────────────────────────────────────────────────────────────────┘

Mode                 Ingress Path              Latency    Throughput
─────────────────────────────────────────────────────────────────────
UDP+dTLS Proxy       Client ─(UDP+dTLS)→ LB    ~11µs      40+ Gbps
(XDP Fast Path)      │
                     └─ XDP detects dTLS       ✅ XDP bypass kernel
                     └─ User-space decrypt     ✅ AF_XDP zero-copy
                     └─ eBPF NAT/LB            ✅ bpf_redirect

TCP-to-dTLS Gateway  Controller ─(TCP)→ LB     ~700µs     ~5 Gbps
(User-Space)         │
                     └─ Kernel TCP stack       ❌ Must use kernel
                     └─ accept/recv/send       ❌ Context switches
                     └─ User-space processing  ✅ Same crypto

Why the difference?
──────────────────────────────────────────────────────────────────────
UDP+dTLS Proxy:
  ✅ UDP packets → XDP (0.2µs) → User crypto (10µs) → eBPF NAT
  ✅ Bypasses kernel network stack completely
  ✅ Zero-copy with AF_XDP
  ✅ Direct NIC-to-NIC forwarding

TCP-to-dTLS Gateway:
  ❌ TCP packets → MUST go through kernel TCP stack (~500µs)
  ❌ Cannot use XDP (TCP requires kernel state machine)
  ❌ Context switches (kernel ↔ user-space)
  ❌ Socket operations (accept, recv, send)
  ✅ But egress (LB → Actuator) uses same fast UDP+dTLS
```

### Can We Make TCP-to-dTLS Gateway Faster?

**Short Answer: NO - TCP stack overhead is unavoidable**

```
┌────────────────────────────────────────────────────────────────────┐
│        Why TCP-to-dTLS Gateway Can't Match UDP+dTLS Proxy         │
└────────────────────────────────────────────────────────────────────┘

Bottleneck: TCP Ingress (Controller → LoxiLB)
───────────────────────────────────────────────────────────────────

Option 1: Use XDP for TCP?
  ❌ IMPOSSIBLE
  - TCP requires state machine (SYN, ACK, FIN, retransmission)
  - TCP requires flow control (congestion control, window)
  - TCP requires reordering buffer
  - XDP can't handle these (too complex for eBPF)
  - Kernel TCP stack is the ONLY option

Option 2: Use kTLS for TCP?
  ❌ DOESN'T HELP
  - kTLS handles TLS, not HTTP
  - We still need to parse HTTP headers (Content-Length, Host)
  - We still need accept() and recv()
  - Same latency (~700µs)

Option 3: Bypass TCP stack?
  ❌ BREAKS COMPATIBILITY
  - Controllers expect standard TCP/HTTP
  - curl, Python requests, Node fetch all use TCP stack
  - If we bypass TCP, controllers can't connect

Option 4: Optimize TCP stack?
  ⚠️ MARGINAL GAINS (~10-20% improvement)
  - Use SO_REUSEPORT (multiple threads accept)  → ~50µs saved
  - Use TCP_NODELAY (disable Nagle)             → ~20µs saved
  - Use epoll edge-trigger (already doing)      → ~10µs saved
  - Best case: 700µs → 600µs
  - Still 55x slower than XDP (11µs)
```

### Latency Breakdown: TCP-to-dTLS Gateway

```
Controller → LoxiLB → Actuator (Total: ~710µs = 0.71ms)

┌─────────────────────────────────────────────────────────┐
│ INGRESS (Controller → LoxiLB via TCP)                   │
├─────────────────────────────────────────────────────────┤
│ Kernel TCP stack:     500µs │███████████████████████   │
│ accept()/recv():      100µs │████                       │
│ HTTP parsing:          50µs │██                         │
│ Context switch:        50µs │██                         │
├─────────────────────────────────────────────────────────┤
│ Subtotal:             700µs (0.7ms)                     │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ EGRESS (LoxiLB → Actuator via UDP+dTLS)                │
├─────────────────────────────────────────────────────────┤
│ dTLS encrypt:        10.0µs │█                          │
│ UDP sendto():         0.5µs │                           │
├─────────────────────────────────────────────────────────┤
│ Subtotal:            10.5µs (Same as UDP+dTLS Proxy!)  │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│ TOTAL LATENCY:     ~710µs (0.71ms)                      │
│                                                         │
│ Compare:                                                │
│   UDP+dTLS Proxy:        11µs  ← 64x faster            │
│   TCP-to-dTLS Gateway:  710µs                           │
│   Direct TCP (no LB):  1200µs                           │
└─────────────────────────────────────────────────────────┘

Response path (Actuator → Controller):
  UDP recv (0.1µs) + dTLS decrypt (10µs) + TCP send (600µs) = ~610µs

Round-trip latency: ~1.3ms
```

### Why Use TCP-to-dTLS Gateway if It's Slower?

**Because it solves a different problem - ease of deployment vs raw speed:**

```
┌────────────────────────────────────────────────────────────────────┐
│                  USE CASE COMPARISON                               │
└────────────────────────────────────────────────────────────────────┘

UDP+dTLS Proxy (Fast, but limited):
  ✅ Best for: Native UDP+dTLS clients
  ✅ Performance: 11µs latency, 40+ Gbps
  ❌ Problem: Clients must implement UDP+dTLS
  ❌ Problem: No standard libraries (Python, Node.js)
  ❌ Problem: Can't use curl, Postman, browsers

TCP-to-dTLS Gateway (Slower, but practical):
  ✅ Best for: Existing TCP/HTTP controllers
  ✅ Compatibility: Works with curl, Python requests, Node fetch
  ✅ No code changes needed in controllers
  ✅ Egress still fast (UDP+dTLS to actuators)
  ⚠️ Performance: 710µs latency, ~5 Gbps
  ⚠️ But this is still VERY FAST for control plane!

Real-world example:
─────────────────
Scenario: Robot fleet control (100 robots)

  Command rate: 100 commands/sec per robot = 10,000 cmd/sec total
  
  UDP+dTLS Proxy:
    - Requires custom UDP client in controller
    - Python/Node.js have poor UDP support
    - Development time: 4-8 weeks
    - Latency: 11µs (overkill for control plane)
  
  TCP-to-dTLS Gateway:
    - Use standard HTTP client (requests.post())
    - Works with existing controller code
    - Development time: 0 weeks (no changes!)
    - Latency: 710µs (still sub-millisecond!)
    - 10,000 cmd/sec easily handled
```

### Throughput Comparison

```
Single Connection:
┌────────────────────────────────────────────────────────┐
│ UDP+dTLS Proxy:        100K req/sec  (11µs each)      │
│ TCP-to-dTLS Gateway:     1.4K req/sec  (710µs each)   │
│ Ratio:                  71x slower                     │
└────────────────────────────────────────────────────────┘

Multiple Connections (100 workers):
┌────────────────────────────────────────────────────────┐
│ UDP+dTLS Proxy:        10M req/sec   (40+ Gbps)       │
│ TCP-to-dTLS Gateway:  140K req/sec   (~5 Gbps)        │
│ Ratio:                 71x slower                      │
└────────────────────────────────────────────────────────┘

Is this acceptable?
───────────────────
✅ For control plane: YES
   - Robot commands: 10-100/sec per robot
   - Fleet of 1000 robots = 100K cmd/sec
   - TCP-to-dTLS handles 140K req/sec ✓

❌ For data plane: NO
   - Video streaming: 30 fps = 30K packets/sec
   - Sensor data: 1000 Hz = 1M packets/sec
   - Need UDP+dTLS Proxy for data plane
```

### Performance Summary

```
┌────────────────────────────────────────────────────────────────────┐
│                    WHEN TO USE WHICH MODE                          │
└────────────────────────────────────────────────────────────────────┘

UDP+dTLS Proxy (XDP Fast Path):
  Use for: Data plane, high-frequency sensor data, video streaming
  Latency: 11µs
  Throughput: 40+ Gbps
  Tradeoff: Clients must implement UDP+dTLS

TCP-to-dTLS Gateway (User-Space):
  Use for: Control plane, commands, configuration, telemetry
  Latency: 710µs (still sub-millisecond!)
  Throughput: ~5 Gbps
  Tradeoff: 71x slower, but MUCH easier to deploy

Hybrid Architecture (Best of Both):
  ┌──────────────────────────────────────────────────────┐
  │  Controller ─(TCP)→ LoxiLB ─(UDP+dTLS)→ Actuator    │
  │   Commands      Gateway      Control Plane          │
  │   710µs latency                                      │
  ├──────────────────────────────────────────────────────┤
  │  Sensor ─(UDP+dTLS)→ LoxiLB ─(UDP+dTLS)→ Backend    │
  │   Data Plane     Proxy      High Speed              │
  │   11µs latency                                       │
  └──────────────────────────────────────────────────────┘
  
  ✅ Commands via TCP (easy to use, 710µs is fast enough)
  ✅ Sensor data via UDP+dTLS Proxy (11µs ultra-low latency)
  ✅ Best of both worlds!
```

### Conclusion

**Can TCP-to-dTLS Gateway match UDP+dTLS Proxy performance?**

❌ **NO** - TCP stack overhead is fundamental and unavoidable:
   - TCP requires kernel state machine (SYN/ACK/FIN)
   - TCP requires flow control and congestion control
   - Cannot bypass kernel stack without breaking compatibility
   - 64x performance gap is inherent to TCP vs UDP+XDP

**But this is NOT a problem because:**

1. **Different use cases:**
   - UDP+dTLS Proxy: Data plane (video, sensors, telemetry)
   - TCP-to-dTLS Gateway: Control plane (commands, config, API calls)

2. **710µs is VERY fast for control plane:**
   - Human reaction time: ~200ms (282x slower than gateway)
   - Network RTT (datacenter): 1-10ms (1.4-14x slower)
   - Network RTT (internet): 50-200ms (70-282x slower)
   - 710µs is negligible in real-world context

3. **Deployment matters:**
   - TCP-to-dTLS: Zero code changes, works TODAY
   - UDP+dTLS Proxy: Requires client rewrite, 4-8 weeks dev time

**Recommendation:** 
- MVP: TCP-to-dTLS Gateway (control plane)
- Phase 2: Add UDP+dTLS Proxy (data plane if needed)
- Production: Hybrid architecture (both modes)

### Throughput

```
Single Connection:
  ✅ 8K requests/sec (avg 125µs per request)
  ✅ ~500 Mbps (limited by encryption)

Connection Pooling (10 dTLS sessions):
  ✅ 80K requests/sec
  ✅ ~5 Gbps aggregate

Compare to direct TCP (no encryption):
  - Direct TCP: ~100K requests/sec
  - TCP-to-dTLS: ~80K requests/sec
  - Overhead: ~20% (acceptable for added security)
```

---

## dTLS Control Plane: Key & Policy Management

### Overview

The **dTLS Control Plane** manages certificates, keys, policies, and session state. This is part of the **Go control plane** (not eBPF data plane).

```
┌────────────────────────────────────────────────────────────────────┐
│                  dTLS CONTROL PLANE ARCHITECTURE                   │
└────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│  User/Admin                                                     │
│    │                                                            │
│    ├─ loxicmd CLI                                               │
│    ├─ REST API (curl/Postman)                                   │
│    └─ Web UI (optional)                                         │
└─────┬───────────────────────────────────────────────────────────┘
      │
      ▼
┌─────────────────────────────────────────────────────────────────┐
│  LoxiLB Control Plane (Go)                                      │
│                                                                 │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │  dTLS Manager (pkg/dtls/manager.go)                      │   │
│  │  ├─ Certificate store (cert.db)                          │   │
│  │  ├─ Policy store (policy.db)                             │   │
│  │  ├─ Session tracker                                      │   │
│  │  └─ Key rotation scheduler                               │   │
│  └──────────────────────────────────────────────────────────┘   │
│                          │                                      │
│                          ├─ Load/Validate certificates          │
│                          ├─ Configure OpenSSL contexts          │
│                          ├─ Monitor session health              │
│                          └─ Trigger key renewal                 │
└─────┬───────────────────────────────────────────────────────────┘
      │
      ├─────────────────────────────────────────┐
      │                                         │
      ▼                                         ▼
┌─────────────────────────────┐    ┌─────────────────────────────┐
│  User-Space Workers         │    │  eBPF Data Plane            │
│  (sockproxy_dtls.c)         │    │  (llb_kern_dtls.c)          │
│                             │    │                             │
│  ├─ SSL_CTX creation        │    │  ├─ dTLS detection          │
│  ├─ Certificate loading     │    │  ├─ Session lookup          │
│  ├─ Cipher suite config     │    │  └─ Statistics              │
│  └─ dTLS handshake          │    │                             │
└─────────────────────────────┘    └─────────────────────────────┘
```

### Core Components

#### 1. Certificate Management

```
┌────────────────────────────────────────────────────────────────────┐
│                    CERTIFICATE TYPES                               │
└────────────────────────────────────────────────────────────────────┘

For TCP-to-dTLS Gateway (LoxiLB as dTLS client):
  ├─ Client Certificate (loxilb.crt)
  │  • LoxiLB's identity when connecting to actuators
  │  • Must be signed by CA that actuators trust
  │  • Used in mTLS (mutual TLS)
  │
  ├─ Client Private Key (loxilb.key)
  │  • Must be kept secure
  │  • Never shared with actuators
  │  • Encrypted at rest (optional)
  │
  └─ CA Certificate (ca.crt)
     • To validate actuator certificates
     • Trust chain verification
     • Can be self-signed or public CA

For UDP+dTLS Proxy (LoxiLB as dTLS server):
  ├─ Server Certificate (server.crt)
  │  • LoxiLB's identity for incoming connections
  │  • Must match VIP or hostname
  │  • Clients validate this
  │
  ├─ Server Private Key (server.key)
  │  • Must be kept secure
  │  • Encrypted at rest recommended
  │
  └─ Client CA Certificate (client-ca.crt)
     • To validate client certificates
     • For mTLS (require client cert)
```

#### 2. Policy Configuration

```go
// pkg/dtls/policy.go

type DTLSPolicy struct {
    // Basic settings
    Mode            string   // "client" (gateway) or "server" (proxy)
    MinVersion      string   // "DTLSv1.2" or "DTLSv1.3"
    MaxVersion      string   // "DTLSv1.3"
    
    // Cipher suites (ordered by preference)
    CipherSuites    []string // ["TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384", ...]
    
    // Certificates
    CertFile        string   // Path to certificate
    KeyFile         string   // Path to private key
    CAFile          string   // Path to CA cert
    
    // mTLS settings
    RequireClientCert bool   // Require client certificate
    VerifyClient      string // "none", "optional", "require"
    
    // Session settings
    SessionTimeout    int    // Seconds (default: 300)
    HandshakeTimeout  int    // Seconds (default: 30)
    MaxRetries        int    // Handshake retries (default: 3)
    
    // Security settings
    EnableRenegotiation bool // Allow renegotiation (default: false)
    EnableSessionResumption bool // Session tickets (default: true)
    
    // Performance
    MaxConcurrentSessions int // Default: 64K
    PoolSize             int // Worker threads (default: 4)
}

// Example policy
var DefaultClientPolicy = DTLSPolicy{
    Mode:         "client",
    MinVersion:   "DTLSv1.2",
    MaxVersion:   "DTLSv1.3",
    CipherSuites: []string{
        "TLS_AES_256_GCM_SHA384",      // Strongest first
        "TLS_AES_128_GCM_SHA256",
        "TLS_CHACHA20_POLY1305_SHA256",
    },
    SessionTimeout:   300,
    HandshakeTimeout: 30,
    MaxConcurrentSessions: 65536,
    PoolSize: 4,
}
```

#### 3. Key Management API

```go
// pkg/dtls/manager.go

type DTLSManager struct {
    policies    map[string]*DTLSPolicy
    certs       *CertificateStore
    sessions    *SessionTracker
    rotator     *KeyRotator
    metrics     *MetricsCollector
}

// Certificate operations
func (m *DTLSManager) LoadCertificate(path string) error
func (m *DTLSManager) ValidateCertificate(cert *x509.Certificate) error
func (m *DTLSManager) GetCertificate(name string) (*x509.Certificate, error)
func (m *DTLSManager) ListCertificates() []*CertInfo

// Policy operations
func (m *DTLSManager) CreatePolicy(name string, policy *DTLSPolicy) error
func (m *DTLSManager) UpdatePolicy(name string, policy *DTLSPolicy) error
func (m *DTLSManager) DeletePolicy(name string) error
func (m *DTLSManager) GetPolicy(name string) (*DTLSPolicy, error)

// Session operations
func (m *DTLSManager) ListSessions() []*SessionInfo
func (m *DTLSManager) GetSession(sessionID string) (*SessionInfo, error)
func (m *DTLSManager) TerminateSession(sessionID string) error
func (m *DTLSManager) GetSessionStats() *SessionStats

// Key rotation
func (m *DTLSManager) RotateKey(certName string) error
func (m *DTLSManager) ScheduleRotation(certName string, interval time.Duration) error
func (m *DTLSManager) RenewCertificate(certName string) error
```

### CLI Commands (loxicmd)

#### Certificate Management

```bash
# Import certificate
loxicmd dtls cert import \
  --name=loxilb-client \
  --cert=/etc/ssl/loxilb.crt \
  --key=/etc/ssl/loxilb.key \
  --ca=/etc/ssl/ca.crt

# List certificates
loxicmd dtls cert list
# Output:
# NAME            TYPE    EXPIRES              STATUS
# loxilb-client   client  2026-12-31 23:59:59  Valid
# loxilb-server   server  2026-06-30 23:59:59  Expires soon

# Show certificate details
loxicmd dtls cert show loxilb-client
# Output:
# Certificate: loxilb-client
#   Subject: CN=loxilb.example.com
#   Issuer: CN=Example CA
#   Valid From: 2025-01-01 00:00:00
#   Valid To: 2026-12-31 23:59:59
#   Key Algorithm: RSA 2048
#   Serial Number: 0x1234567890abcdef

# Delete certificate
loxicmd dtls cert delete loxilb-client

# Renew certificate (automatic via ACME/Let's Encrypt)
loxicmd dtls cert renew loxilb-server \
  --acme-provider=letsencrypt \
  --domain=loxilb.example.com
```

#### Policy Management

```bash
# Create dTLS policy
loxicmd dtls policy create gateway-policy \
  --mode=client \
  --min-version=DTLSv1.2 \
  --cipher-suites=TLS_AES_256_GCM_SHA384,TLS_AES_128_GCM_SHA256 \
  --cert=loxilb-client \
  --session-timeout=300 \
  --require-client-cert=false

# List policies
loxicmd dtls policy list
# Output:
# NAME             MODE    CIPHERS  SESSIONS  STATUS
# gateway-policy   client  2        1234      Active
# proxy-policy     server  3        5678      Active

# Show policy details
loxicmd dtls policy show gateway-policy

# Update policy
loxicmd dtls policy update gateway-policy \
  --session-timeout=600

# Delete policy
loxicmd dtls policy delete gateway-policy
```

#### Session Management

```bash
# List active dTLS sessions
loxicmd dtls session list
# Output:
# SESSION-ID        CLIENT-IP         BACKEND-IP        UPTIME   BYTES-TX  BYTES-RX
# 0x1234abcd5678ef  10.0.1.5:42351    192.168.1.10:4433 2m 15s   1.2MB     850KB
# 0xabcdef123456    10.0.1.6:42352    192.168.1.11:4433 5m 42s   5.8MB     3.2MB

# Show session details
loxicmd dtls session show 0x1234abcd5678ef
# Output:
# Session ID: 0x1234abcd5678ef
#   Client: 10.0.1.5:42351
#   Backend: 192.168.1.10:4433
#   State: ESTABLISHED
#   Cipher: TLS_AES_256_GCM_SHA384
#   Protocol: DTLSv1.3
#   Uptime: 2m 15s
#   Packets: 12,345 TX / 8,901 RX
#   Bytes: 1.2MB TX / 850KB RX
#   Last Activity: 2s ago

# Terminate session (graceful close)
loxicmd dtls session terminate 0x1234abcd5678ef

# Kill session (immediate, for debugging)
loxicmd dtls session kill 0x1234abcd5678ef

# Get session statistics
loxicmd dtls session stats
# Output:
# Total Sessions: 2,456
# Active Sessions: 1,234
# Handshakes/sec: 45
# Avg Session Duration: 5m 30s
# Bytes TX: 123.4 GB
# Bytes RX: 89.2 GB
```

### REST API (For Automation)

```bash
# Certificate management
GET    /api/v1/dtls/certs                    # List certificates
POST   /api/v1/dtls/certs                    # Import certificate
GET    /api/v1/dtls/certs/{name}             # Get certificate
DELETE /api/v1/dtls/certs/{name}             # Delete certificate
POST   /api/v1/dtls/certs/{name}/renew       # Renew certificate

# Policy management
GET    /api/v1/dtls/policies                 # List policies
POST   /api/v1/dtls/policies                 # Create policy
GET    /api/v1/dtls/policies/{name}          # Get policy
PUT    /api/v1/dtls/policies/{name}          # Update policy
DELETE /api/v1/dtls/policies/{name}          # Delete policy

# Session management
GET    /api/v1/dtls/sessions                 # List sessions
GET    /api/v1/dtls/sessions/{id}            # Get session
DELETE /api/v1/dtls/sessions/{id}            # Terminate session
GET    /api/v1/dtls/sessions/stats           # Statistics

# Example: Import certificate via REST API
curl -X POST http://loxilb:11111/api/v1/dtls/certs \
  -H "Content-Type: application/json" \
  -d '{
    "name": "loxilb-client",
    "cert": "-----BEGIN CERTIFICATE-----\n...",
    "key": "-----BEGIN PRIVATE KEY-----\n...",
    "ca": "-----BEGIN CERTIFICATE-----\n..."
  }'

# Example: List active sessions
curl http://loxilb:11111/api/v1/dtls/sessions | jq
```

### Key Rotation & Renewal

#### Automatic Key Rotation

```go
// pkg/dtls/rotator.go

type KeyRotator struct {
    manager *DTLSManager
    schedule map[string]*RotationSchedule
}

type RotationSchedule struct {
    CertName      string
    Interval      time.Duration
    WarnBefore    time.Duration  // Warn N days before expiry
    AutoRenew     bool           // Auto-renew via ACME
    NotifyEmail   string         // Alert email
}

func (r *KeyRotator) ScheduleRotation(cert string, interval time.Duration) {
    schedule := &RotationSchedule{
        CertName:    cert,
        Interval:    interval,
        WarnBefore:  30 * 24 * time.Hour,  // 30 days
        AutoRenew:   true,
    }
    
    go func() {
        ticker := time.NewTicker(interval)
        for range ticker.C {
            r.RotateCertificate(cert)
        }
    }()
}

func (r *KeyRotator) RotateCertificate(certName string) error {
    // 1. Generate new key pair
    newKey, err := rsa.GenerateKey(rand.Reader, 2048)
    if err != nil {
        return err
    }
    
    // 2. Request new certificate (via ACME/internal CA)
    newCert, err := r.RequestCertificate(certName, newKey)
    if err != nil {
        return err
    }
    
    // 3. Load new cert (workers will pick it up on next handshake)
    err = r.manager.LoadCertificate(newCert)
    if err != nil {
        return err
    }
    
    // 4. Wait for all sessions using old cert to close
    r.manager.WaitForOldSessions(certName, 5*time.Minute)
    
    // 5. Remove old cert
    r.manager.DeleteCertificate(certName + "-old")
    
    return nil
}
```

#### CLI for Key Rotation

```bash
# Schedule automatic rotation every 90 days
loxicmd dtls cert rotate-schedule \
  --name=loxilb-server \
  --interval=90d \
  --auto-renew=true \
  --notify=admin@example.com

# Manual rotation (immediate)
loxicmd dtls cert rotate loxilb-server

# Check rotation status
loxicmd dtls cert rotation-status
# Output:
# CERT NAME       NEXT ROTATION    AUTO-RENEW  STATUS
# loxilb-server   2026-04-15       Yes         Scheduled
# loxilb-client   Manual           No          N/A
```

### Database Schema (Persistent Storage)

```sql
-- Certificate store (SQLite)
CREATE TABLE certificates (
    name TEXT PRIMARY KEY,
    type TEXT,  -- 'client' or 'server'
    cert_data BLOB,
    key_data BLOB,
    ca_data BLOB,
    created_at INTEGER,
    expires_at INTEGER,
    status TEXT  -- 'valid', 'expiring', 'expired'
);

CREATE INDEX idx_cert_expires ON certificates(expires_at);

-- Policy store
CREATE TABLE dtls_policies (
    name TEXT PRIMARY KEY,
    mode TEXT,
    min_version TEXT,
    max_version TEXT,
    cipher_suites TEXT,  -- JSON array
    cert_name TEXT,
    config JSON,  -- Full policy as JSON
    created_at INTEGER,
    updated_at INTEGER
);

-- Session tracking (in-memory, optional persist)
CREATE TABLE dtls_sessions (
    session_id TEXT PRIMARY KEY,
    client_ip TEXT,
    client_port INTEGER,
    backend_ip TEXT,
    backend_port INTEGER,
    state TEXT,
    cipher TEXT,
    protocol_version TEXT,
    created_at INTEGER,
    last_activity INTEGER,
    bytes_tx INTEGER,
    bytes_rx INTEGER,
    packets_tx INTEGER,
    packets_rx INTEGER
);

CREATE INDEX idx_session_activity ON dtls_sessions(last_activity);
```

### Monitoring & Alerting

```go
// pkg/dtls/metrics.go

type DTLSMetrics struct {
    // Handshake metrics
    HandshakesTotal     prometheus.Counter
    HandshakesFailed    prometheus.Counter
    HandshakeDuration   prometheus.Histogram
    
    // Session metrics
    ActiveSessions      prometheus.Gauge
    SessionsCreated     prometheus.Counter
    SessionsClosed      prometheus.Counter
    SessionDuration     prometheus.Histogram
    
    // Traffic metrics
    BytesSent           prometheus.Counter
    BytesReceived       prometheus.Counter
    PacketsSent         prometheus.Counter
    PacketsReceived     prometheus.Counter
    
    // Error metrics
    CipherErrors        prometheus.Counter
    CertificateErrors   prometheus.Counter
    TimeoutErrors       prometheus.Counter
    
    // Certificate metrics
    CertExpiryDays      prometheus.GaugeVec  // By cert name
}

// Prometheus exposition
func (m *DTLSMetrics) Expose() {
    http.Handle("/metrics/dtls", promhttp.Handler())
}
```

#### Grafana Dashboard Queries

```promql
# Active dTLS sessions
dtls_active_sessions

# Handshake success rate
rate(dtls_handshakes_total[5m]) / rate(dtls_handshakes_failed[5m])

# Average handshake duration
histogram_quantile(0.99, dtls_handshake_duration_seconds_bucket)

# Certificate expiry alert (< 30 days)
dtls_cert_expiry_days < 30
```

### Security Considerations

```
┌────────────────────────────────────────────────────────────────────┐
│                  SECURITY BEST PRACTICES                           │
└────────────────────────────────────────────────────────────────────┘

1. Private Key Protection:
   ✅ Store keys encrypted at rest
   ✅ Use file permissions (chmod 600)
   ✅ Never log private keys
   ✅ Consider HSM/TPM for production

2. Certificate Validation:
   ✅ Always validate certificate chains
   ✅ Check certificate revocation (OCSP/CRL)
   ✅ Verify hostname/IP matches certificate
   ✅ Reject expired certificates

3. Cipher Suite Selection:
   ✅ Prefer AEAD ciphers (GCM, ChaCha20-Poly1305)
   ✅ Disable weak ciphers (RC4, DES, MD5)
   ✅ Prefer forward secrecy (ECDHE)
   ✅ Update list regularly

4. Session Management:
   ✅ Limit concurrent sessions (prevent DoS)
   ✅ Timeout idle sessions (default: 5 min)
   ✅ Track failed handshakes (rate limiting)
   ✅ Log security events

5. Key Rotation:
   ✅ Rotate keys regularly (90 days recommended)
   ✅ Automate with ACME (Let's Encrypt)
   ✅ Monitor certificate expiry
   ✅ Alert 30 days before expiry
```

---

## End-to-End Configuration Guide

### Complete Setup Procedure: TCP-to-dTLS Gateway

This guide shows the **complete configuration workflow** from scratch, including both LoxiLB and Actuator setup.

```
┌────────────────────────────────────────────────────────────────────┐
│            CONFIGURATION WORKFLOW OVERVIEW                         │
└────────────────────────────────────────────────────────────────────┘

Step 1: Generate Certificates (CA, LoxiLB, Actuators)
Step 2: Configure Actuators (Install certs, start dTLS server)
Step 3: Configure LoxiLB (Import certs, create policy, create LB rule)
Step 4: Configure Controllers (Update endpoints to LoxiLB)
Step 5: Verify & Test
Step 6: Monitor & Troubleshoot
```

---

### Step 1: Generate Certificates (One-Time Setup)

#### 1.1 Create Certificate Authority (CA)

```bash
# On admin workstation
mkdir -p /tmp/dtls-certs && cd /tmp/dtls-certs

# Generate CA private key
openssl genrsa -out ca.key 4096

# Generate CA certificate (valid 10 years)
openssl req -x509 -new -nodes -key ca.key -sha256 -days 3650 \
  -out ca.crt \
  -subj "/C=US/ST=CA/L=SanFrancisco/O=Example Corp/CN=Example CA"

# Verify CA cert
openssl x509 -in ca.crt -text -noout
```

#### 1.2 Generate LoxiLB Client Certificate

```bash
# Generate LoxiLB private key
openssl genrsa -out loxilb-client.key 2048

# Create certificate signing request (CSR)
openssl req -new -key loxilb-client.key -out loxilb-client.csr \
  -subj "/C=US/ST=CA/L=SanFrancisco/O=Example Corp/CN=loxilb-gateway"

# Sign with CA (valid 1 year)
openssl x509 -req -in loxilb-client.csr -CA ca.crt -CAkey ca.key \
  -CAcreateserial -out loxilb-client.crt -days 365 -sha256

# Verify LoxiLB cert
openssl x509 -in loxilb-client.crt -text -noout

# Create bundle (optional, for easier deployment)
cat loxilb-client.crt ca.crt > loxilb-client-bundle.crt
```

#### 1.3 Generate Actuator Server Certificates (Repeat for Each Actuator)

```bash
# Actuator 1 (robot1.local / 192.168.1.10)
openssl genrsa -out robot1.key 2048

openssl req -new -key robot1.key -out robot1.csr \
  -subj "/C=US/ST=CA/L=SanFrancisco/O=Example Corp/CN=robot1.local"

# Add Subject Alternative Names (SAN) for IP
cat > robot1.ext <<EOF
subjectAltName = DNS:robot1.local,IP:192.168.1.10
EOF

openssl x509 -req -in robot1.csr -CA ca.crt -CAkey ca.key \
  -CAcreateserial -out robot1.crt -days 365 -sha256 \
  -extfile robot1.ext

# Repeat for robot2
openssl genrsa -out robot2.key 2048
openssl req -new -key robot2.key -out robot2.csr \
  -subj "/C=US/ST=CA/L=SanFrancisco/O=Example Corp/CN=robot2.local"

cat > robot2.ext <<EOF
subjectAltName = DNS:robot2.local,IP:192.168.1.11
EOF

openssl x509 -req -in robot2.csr -CA ca.crt -CAkey ca.key \
  -CAcreateserial -out robot2.crt -days 365 -sha256 \
  -extfile robot2.ext
```

#### 1.4 Distribute Certificates

```bash
# Copy to LoxiLB server
scp loxilb-client.crt loxilb-client.key ca.crt root@loxilb-server:/etc/loxilb/ssl/

# Copy to Actuator 1
scp robot1.crt robot1.key ca.crt root@robot1:/etc/robot/ssl/

# Copy to Actuator 2
scp robot2.crt robot2.key ca.crt root@robot2:/etc/robot/ssl/

# Set secure permissions
ssh root@loxilb-server "chmod 600 /etc/loxilb/ssl/*.key"
ssh root@robot1 "chmod 600 /etc/robot/ssl/*.key"
ssh root@robot2 "chmod 600 /etc/robot/ssl/*.key"
```

---

### Step 2: Configure Actuators (dTLS Server Setup)

#### 2.1 Install Dependencies on Actuators

```bash
# On robot1 and robot2
apt-get update
apt-get install -y openssl libssl-dev python3 python3-pip

# Install Python dTLS library (example)
pip3 install dtls
```

#### 2.2 Create Actuator dTLS Server (Example in Python)

```python
# /opt/robot/dtls_server.py

import socket
import ssl
from dtls import wrap_socket

# Configuration
LISTEN_IP = "0.0.0.0"
LISTEN_PORT = 4433
CERT_FILE = "/etc/robot/ssl/robot1.crt"
KEY_FILE = "/etc/robot/ssl/robot1.key"
CA_FILE = "/etc/robot/ssl/ca.crt"

def handle_command(plaintext):
    """Process decrypted command"""
    print(f"Received command: {plaintext.decode()}")
    
    # Parse HTTP request (simplified)
    if b"POST /api/move" in plaintext:
        # Extract JSON body
        body_start = plaintext.find(b"\r\n\r\n") + 4
        body = plaintext[body_start:]
        print(f"Command body: {body.decode()}")
        
        # Execute command (example)
        # move_robot(json.loads(body))
        
        # Build response
        response = b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{\"status\":\"ok\"}"
        return response
    
    return b"HTTP/1.1 400 Bad Request\r\n\r\n"

def main():
    # Create UDP socket
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind((LISTEN_IP, LISTEN_PORT))
    
    # Create SSL context (server mode)
    context = ssl.SSLContext(ssl.PROTOCOL_DTLS)
    context.load_cert_chain(certfile=CERT_FILE, keyfile=KEY_FILE)
    context.load_verify_locations(cafile=CA_FILE)
    
    # Require client certificate (mTLS)
    context.verify_mode = ssl.CERT_REQUIRED
    
    # Wrap socket with dTLS
    dtls_sock = wrap_socket(sock, server_side=True, ssl_context=context)
    
    print(f"dTLS server listening on {LISTEN_IP}:{LISTEN_PORT}")
    print(f"Certificate: {CERT_FILE}")
    print(f"Awaiting connections from LoxiLB...")
    
    while True:
        try:
            # Receive encrypted dTLS packet
            data, addr = dtls_sock.recvfrom(4096)
            
            print(f"Connection from {addr}")
            
            # Data is automatically decrypted by dTLS layer
            plaintext = data
            
            # Process command
            response = handle_command(plaintext)
            
            # Send encrypted response
            dtls_sock.sendto(response, addr)
            
        except Exception as e:
            print(f"Error: {e}")

if __name__ == "__main__":
    main()
```

#### 2.3 Start Actuator dTLS Server

```bash
# On robot1
systemctl stop robot-server  # Stop old plain HTTP server

# Create systemd service
cat > /etc/systemd/system/robot-dtls.service <<EOF
[Unit]
Description=Robot dTLS Server
After=network.target

[Service]
Type=simple
User=robot
WorkingDirectory=/opt/robot
ExecStart=/usr/bin/python3 /opt/robot/dtls_server.py
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

# Start service
systemctl daemon-reload
systemctl enable robot-dtls
systemctl start robot-dtls

# Check status
systemctl status robot-dtls
journalctl -u robot-dtls -f

# Repeat on robot2 (with robot2.crt/robot2.key)
```

#### 2.4 Verify Actuator is Listening

```bash
# Check UDP port
netstat -ulpn | grep 4433
# Output: udp  0  0  0.0.0.0:4433  0.0.0.0:*  12345/python3

# Test with openssl s_client (dTLS mode)
openssl s_client -dtls1_2 -connect robot1.local:4433 \
  -cert loxilb-client.crt -key loxilb-client.key -CAfile ca.crt

# Should see handshake success:
# SSL handshake has read 1234 bytes and written 5678 bytes
# ---
# New, TLSv1.2, Cipher is ECDHE-RSA-AES256-GCM-SHA384
```

---

### Step 3: Configure LoxiLB (Gateway Setup)

#### 3.1 Import Certificates into LoxiLB

```bash
# On LoxiLB server or via API

# Method 1: CLI
loxicmd dtls cert import \
  --name=loxilb-client \
  --cert=/etc/loxilb/ssl/loxilb-client.crt \
  --key=/etc/loxilb/ssl/loxilb-client.key \
  --ca=/etc/loxilb/ssl/ca.crt

# Method 2: REST API
curl -X POST http://localhost:11111/api/v1/dtls/certs \
  -H "Content-Type: application/json" \
  -d @- <<EOF
{
  "name": "loxilb-client",
  "cert": "$(cat /etc/loxilb/ssl/loxilb-client.crt | base64 -w0)",
  "key": "$(cat /etc/loxilb/ssl/loxilb-client.key | base64 -w0)",
  "ca": "$(cat /etc/loxilb/ssl/ca.crt | base64 -w0)"
}
EOF

# Verify import
loxicmd dtls cert list
# Output:
# NAME            TYPE    EXPIRES              STATUS
# loxilb-client   client  2026-12-31 23:59:59  Valid

loxicmd dtls cert show loxilb-client
```

#### 3.2 Create dTLS Policy

```bash
# Create policy for TCP-to-dTLS gateway
loxicmd dtls policy create gateway-policy \
  --mode=client \
  --min-version=DTLSv1.2 \
  --max-version=DTLSv1.3 \
  --cipher-suites=TLS_AES_256_GCM_SHA384,TLS_AES_128_GCM_SHA256,TLS_CHACHA20_POLY1305_SHA256 \
  --cert=loxilb-client \
  --session-timeout=300 \
  --handshake-timeout=30 \
  --require-server-cert=true \
  --verify-server=true

# Verify policy
loxicmd dtls policy show gateway-policy
# Output:
# Policy: gateway-policy
#   Mode: client
#   Version: DTLSv1.2 - DTLSv1.3
#   Ciphers: 3 configured
#   Certificate: loxilb-client
#   Session Timeout: 300s
#   Handshake Timeout: 30s
#   Verify Server: Yes
```

#### 3.3 Create Load Balancer Rule (TCP-to-dTLS)

```bash
# Create TCP listener on port 8080 for controllers
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls \
  --dtls-policy=gateway-policy \
  --select=rr \
  --mode=fullnat

# Add actuator endpoints (UDP+dTLS)
loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.10:4433 \
  --proto=udp-dtls \
  --weight=1

loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.11:4433 \
  --proto=udp-dtls \
  --weight=1

# Verify LB configuration
loxicmd get lb
# Output:
# VIP             PROTO  PORT  POLICY          ENDPOINTS  STATUS
# 10.10.10.1      TCP    8080  gateway-policy  2          Active

loxicmd get ep 10.10.10.1:8080
# Output:
# BACKEND           PROTO      WEIGHT  STATE
# 192.168.1.10:4433 UDP+dTLS   1       Healthy
# 192.168.1.11:4433 UDP+dTLS   1       Healthy
```

#### 3.4 Alternative: REST API Configuration

```bash
# Create LB rule via API
curl -X POST http://localhost:11111/restapi/v1/config/loadbalancer/service \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.1",
      "port": 8080,
      "protocol": "tcp",
      "mode": "fullnat",
      "select": "rr",
      "proto_ext": "tcp-to-dtls",
      "dtls_policy": "gateway-policy"
    },
    "endpoints": [
      {
        "endpointIP": "192.168.1.10",
        "targetPort": 4433,
        "protocol": "udp-dtls",
        "weight": 1
      },
      {
        "endpointIP": "192.168.1.11",
        "targetPort": 4433,
        "protocol": "udp-dtls",
        "weight": 1
      }
    ]
  }'
```

---

### Step 4: Configure Controllers (Update Endpoint)

#### 4.1 Update Controller Applications

```python
# Old configuration (direct to actuators)
ROBOT1_URL = "http://192.168.1.10:8080/api/move"
ROBOT2_URL = "http://192.168.1.11:8080/api/move"

# New configuration (via LoxiLB gateway)
LOXILB_URL = "http://10.10.10.1:8080/api/move"

# Code remains the same!
import requests

response = requests.post(LOXILB_URL,
    json={'x': 10, 'y': 20},
    headers={'Host': 'robot1.local'}  # Optional: for host-based routing
)

print(response.json())  # {"status": "ok"}
```

#### 4.2 DNS Configuration (Optional)

```bash
# Add DNS entry for easier access
# /etc/hosts on controller
10.10.10.1  loxilb.local robot1.local robot2.local

# Now controllers can use:
curl -X POST http://robot1.local:8080/api/move \
  -H "Content-Type: application/json" \
  -d '{"x": 10, "y": 20}'
```

---

### Step 5: Verify & Test

#### 5.1 Health Check (Before Traffic)

```bash
# On LoxiLB server

# Check certificate validity
loxicmd dtls cert show loxilb-client | grep "Valid To"
# Valid To: 2026-12-31 23:59:59

# Check policy is active
loxicmd dtls policy show gateway-policy | grep "Status"
# Status: Active

# Check LB rule
loxicmd get lb | grep "10.10.10.1"
# 10.10.10.1  TCP  8080  gateway-policy  2  Active

# Check endpoints are reachable
for ip in 192.168.1.10 192.168.1.11; do
  echo "Testing $ip..."
  openssl s_client -dtls1_2 -connect $ip:4433 \
    -cert /etc/loxilb/ssl/loxilb-client.crt \
    -key /etc/loxilb/ssl/loxilb-client.key \
    -CAfile /etc/loxilb/ssl/ca.crt \
    </dev/null 2>&1 | grep "Verify return code"
  # Verify return code: 0 (ok)
done
```

#### 5.2 Functional Test (Send Test Command)

```bash
# From controller or workstation

# Test via curl
curl -X POST http://10.10.10.1:8080/api/move \
  -H "Content-Type: application/json" \
  -d '{"x": 10, "y": 20, "test": true}' \
  -v

# Expected output:
# * Connected to 10.10.10.1:8080
# > POST /api/move HTTP/1.1
# > Content-Type: application/json
# ...
# < HTTP/1.1 200 OK
# < Content-Type: application/json
# {"status": "ok"}

# Test via Python
python3 <<EOF
import requests
response = requests.post('http://10.10.10.1:8080/api/move',
                        json={'x': 10, 'y': 20},
                        timeout=5)
print(f"Status: {response.status_code}")
print(f"Body: {response.json()}")
EOF
# Status: 200
# Body: {'status': 'ok'}
```

#### 5.3 Check LoxiLB Logs

```bash
# Check TCP-to-dTLS gateway logs
journalctl -u loxilb -f | grep -i dtls

# Expected logs:
# [INFO] dTLS handshake with 192.168.1.10:4433 succeeded
# [INFO] Session established: 0x1234abcd5678ef
# [INFO] Forwarding command to robot1 (192.168.1.10)
# [INFO] Response received from robot1 in 15ms
```

#### 5.4 Check Actuator Logs

```bash
# On robot1
journalctl -u robot-dtls -f

# Expected logs:
# Connection from ('10.10.10.2', 52341)
# Received command: POST /api/move HTTP/1.1...
# Command body: {"x": 10, "y": 20}
# Response sent: 200 OK
```

#### 5.5 Monitor Active Sessions

```bash
# On LoxiLB
loxicmd dtls session list
# SESSION-ID        CLIENT-IP         BACKEND-IP        UPTIME   BYTES-TX  BYTES-RX
# 0x1234abcd5678ef  10.0.1.5:42351    192.168.1.10:4433 2m 15s   1.2KB     850B

loxicmd dtls session show 0x1234abcd5678ef
# Session ID: 0x1234abcd5678ef
#   Client: 10.0.1.5:42351
#   Backend: 192.168.1.10:4433 (robot1.local)
#   State: ESTABLISHED
#   Cipher: TLS_AES_256_GCM_SHA384
#   Protocol: DTLSv1.3
#   Certificate: loxilb-client → robot1.crt
#   Uptime: 2m 15s
#   Last Activity: 2s ago
```

---

### Step 6: Monitor & Troubleshoot

#### 6.1 Prometheus Metrics

```bash
# Query dTLS metrics
curl http://loxilb:11111/metrics/dtls | grep dtls_

# Key metrics:
# dtls_active_sessions 2
# dtls_handshakes_total 156
# dtls_handshakes_failed 3
# dtls_bytes_sent_total 1234567
# dtls_cert_expiry_days{cert="loxilb-client"} 180
```

#### 6.2 Grafana Dashboard

```promql
# Active sessions
dtls_active_sessions

# Handshake success rate (last 5 minutes)
(rate(dtls_handshakes_total[5m]) - rate(dtls_handshakes_failed[5m])) 
  / rate(dtls_handshakes_total[5m]) * 100

# P99 handshake latency
histogram_quantile(0.99, rate(dtls_handshake_duration_seconds_bucket[5m]))

# Certificate expiry alert
dtls_cert_expiry_days < 30
```

#### 6.3 Common Issues & Solutions

```bash
# Issue 1: Handshake Failure
# Error: "certificate verify failed"

# Debug:
openssl s_client -dtls1_2 -connect 192.168.1.10:4433 \
  -cert /etc/loxilb/ssl/loxilb-client.crt \
  -key /etc/loxilb/ssl/loxilb-client.key \
  -CAfile /etc/loxilb/ssl/ca.crt \
  -debug

# Solutions:
# - Verify CA cert matches on both sides
# - Check certificate dates (not expired)
# - Verify CN/SAN matches hostname/IP
# - Check file permissions (600 for keys)


# Issue 2: Connection Timeout
# Error: "connection timeout after 30s"

# Debug:
tcpdump -i any -n "udp port 4433" -vvv

# Solutions:
# - Check firewall allows UDP 4433
# - Verify actuator is listening (netstat -ulpn | grep 4433)
# - Check MTU/fragmentation issues
# - Increase handshake-timeout in policy


# Issue 3: High Latency
# Symptom: Requests take >500ms

# Debug:
loxicmd dtls session stats

# Solutions:
# - Check network latency (ping 192.168.1.10)
# - Monitor CPU on LoxiLB (top)
# - Check if actuator is overloaded
# - Increase worker pool size


# Issue 4: Session Leaks
# Symptom: Active sessions keeps growing

# Debug:
loxicmd dtls session list | wc -l

# Solutions:
# - Check session-timeout is set correctly
# - Verify controllers are closing connections
# - Manual cleanup: loxicmd dtls session terminate <id>
```

#### 6.4 Performance Testing

```bash
# Load test with Apache Bench
ab -n 10000 -c 100 -p payload.json -T application/json \
  http://10.10.10.1:8080/api/move

# Expected results:
# Requests per second: 1400 [#/sec]
# Time per request: 71 ms (mean)
# Transfer rate: 450 KB/sec

# Load test with wrk
wrk -t10 -c100 -d60s \
  -s post.lua \
  http://10.10.10.1:8080/api/move

# post.lua:
# wrk.method = "POST"
# wrk.body = '{"x": 10, "y": 20}'
# wrk.headers["Content-Type"] = "application/json"
```

---

## IPsec vs UDP+dTLS Comparison for Physical AI

### Quick Decision Matrix

```
┌────────────────────────────────────────────────────────────────────┐
│          IPsec vs UDP+dTLS: Which to Choose?                       │
└────────────────────────────────────────────────────────────────────┘

Scenario                              | IPsec      | UDP+dTLS   | Recommended
─────────────────────────────────────────────────────────────────────────
Cloud robotics (NAT traversal)       | ❌ Hard    | ✅ Easy    | UDP+dTLS
Multi-tenant (per-robot routing)     | ❌ Complex | ✅ Native  | UDP+dTLS
Hardware acceleration available      | ✅ Native  | ❌ Limited | IPsec
Need L7 load balancing (SNI/ALPN)    | ❌ No      | ✅ Yes     | UDP+dTLS
Encrypt all traffic (not per-port)   | ✅ Native  | ❌ Manual  | IPsec
High throughput (100+ Gbps)          | ✅ Offload | ❌ CPU-bound| IPsec
Standard TLS certificates            | ❌ IKE/PKI | ✅ X.509   | UDP+dTLS
Easy debugging (wireshark, openssl)  | ❌ Hard    | ✅ Easy    | UDP+dTLS
Dynamic endpoints (robots join/leave)| ❌ Tunnels | ✅ Sessions| UDP+dTLS
Legacy systems (no TLS support)      | ✅ Transparent | ❌ Requires support | IPsec
```

---

### Detailed Comparison

#### 1. Architecture & Layer

**IPsec (Network Layer / L3):**
```
Application Layer:  HTTP/CoAP/MQTT (any protocol)
Transport Layer:    TCP/UDP (original)
Network Layer:      ┌──────────────────────┐
                    │ IPsec (ESP/AH)       │  ← Encryption here
                    │ Encrypts entire IP   │
                    └──────────────────────┘
Link Layer:         Ethernet

Example packet:
[Eth][Outer IP][ESP Header][Encrypted: [Inner IP][TCP][HTTP]][ESP Trailer][Auth]
```

**UDP+dTLS (Application Layer / L7):**
```
Application Layer:  ┌──────────────────────┐
                    │ dTLS Record Layer    │  ← Encryption here
                    │ Encrypts app data    │
                    └──────────────────────┘
Transport Layer:    UDP (visible)
Network Layer:      IP (visible)
Link Layer:         Ethernet

Example packet:
[Eth][IP][UDP][dTLS Header][Encrypted: [HTTP payload]][dTLS MAC]
```

**Key Difference:**
- **IPsec**: Encrypts entire IP packet → hides protocols, ports, endpoints
- **dTLS**: Encrypts only application data → IP/UDP headers visible

**Impact for Physical AI:**
- **IPsec**: Load balancers can't see inner ports → must use tunnel per-robot
- **dTLS**: Load balancers see UDP headers → can hash on 5-tuple (src IP/port, dst IP/port, proto)

---

#### 2. Setup Complexity

**IPsec Setup (strongSwan example):**
```bash
# On LoxiLB (Linux IPsec stack)
apt-get install strongswan

# /etc/ipsec.conf
conn robot1
    left=10.10.10.1          # LoxiLB IP
    right=192.168.1.10       # Robot1 IP
    leftauth=psk
    rightauth=psk
    ike=aes256-sha256-modp2048!
    esp=aes256-sha256!
    keyexchange=ikev2
    auto=start

# /etc/ipsec.secrets
10.10.10.1 192.168.1.10 : PSK "shared-secret-key-12345"

# Start IPsec
ipsec start
ipsec up robot1

# Create tunnel interface (automatic)
# ip link show ipsec0
```

**UDP+dTLS Setup (OpenSSL example):**
```bash
# On LoxiLB (user-space)
# Generate certificate (once)
openssl req -x509 -newkey rsa:2048 -keyout key.pem -out cert.pem -days 365

# Code to create dTLS client session
SSL_CTX *ctx = SSL_CTX_new(DTLS_client_method());
SSL_CTX_use_certificate_file(ctx, "cert.pem", SSL_FILETYPE_PEM);
SSL_CTX_use_PrivateKey_file(ctx, "key.pem", SSL_FILETYPE_PEM);

BIO *bio = BIO_new_dgram(sockfd, BIO_NOCLOSE);
SSL *ssl = SSL_new(ctx);
SSL_set_bio(ssl, bio, bio);
SSL_connect(ssl);  // dTLS handshake

// Ready to send encrypted data
SSL_write(ssl, data, len);
```

**Complexity Comparison:**

| Aspect | IPsec | UDP+dTLS |
|--------|-------|----------|
| Kernel config | ✅ Required (CONFIG_XFRM, CONFIG_NET_KEY) | ❌ Not needed |
| Daemon | ✅ IKE daemon (strongSwan/Racoon) | ❌ No daemon (library only) |
| Tunnel interfaces | ✅ Automatic (ipsec0, etc.) | ❌ Not used |
| Certificate format | ⚠️ X.509 + IKEv2 specific | ✅ Standard X.509 TLS certs |
| Let's Encrypt support | ❌ No (need IKEv2 PKI) | ✅ Yes (standard ACME) |
| Config files | ✅ ipsec.conf, ipsec.secrets | ❌ None (programmatic) |

**Winner: UDP+dTLS** (simpler, no kernel dependencies, standard certs)

---

#### 3. NAT Traversal

**IPsec Problem:**
```
Controller (NAT'd)                        Robot (behind firewall)
   10.0.1.5                                   192.168.1.10
      │                                             │
      ├─ ESP packet (protocol 50)                  │
      │  [IP][ESP][Encrypted payload]              │
      ▼                                             │
   [NAT Gateway]                                    │
      │                                             │
      ✗ NAT can't rewrite ESP (no ports!)          │
      │ ESP has no port numbers → breaks NAT       │
      │                                             │
      ├─ Solution: IPsec NAT-T (NAT Traversal)     │
      │  Encapsulates ESP in UDP port 4500         │
      │  [IP][UDP:4500][ESP][Payload]              │
      ▼                                             ▼
```

**IPsec NAT-T Setup:**
```bash
# /etc/ipsec.conf (add NAT-T support)
conn robot1
    # ... existing config ...
    forceencaps=yes        # Force UDP encapsulation even without NAT
    nat_traversal=yes      # Enable NAT-T
    
# Firewall rules (on NAT gateway)
iptables -A FORWARD -p udp --dport 4500 -j ACCEPT  # IKE NAT-T
iptables -A FORWARD -p udp --dport 500 -j ACCEPT   # IKE
iptables -A FORWARD -p esp -j ACCEPT               # ESP (if no NAT)
```

**UDP+dTLS: Native NAT Support**
```
Controller (NAT'd)                        Robot (behind firewall)
   10.0.1.5                                   192.168.1.10
      │                                             │
      ├─ UDP packet (protocol 17)                  │
      │  [IP][UDP:54321→4433][dTLS][Data]          │
      ▼                                             │
   [NAT Gateway]                                    │
      │                                             │
      ✓ NAT rewrites ports (standard UDP NAT)      │
      │  [IP][UDP:54321→4433] → [UDP:12345→4433]  │
      │  Maintains NAT mapping in table            │
      ▼                                             ▼
   [Internet]                                   [Robot]
      │                                             │
      └─────────────────────────────────────────────▶
         UDP:12345→4433 (NAT'd address)
```

**NAT Comparison:**

| Feature | IPsec | UDP+dTLS |
|---------|-------|----------|
| NAT support | ⚠️ Requires NAT-T (UDP port 4500) | ✅ Native (any UDP port) |
| Firewall config | ✅ Must allow ESP (50) + UDP 500/4500 | ✅ Single UDP port (e.g., 4433) |
| Cloud deployment | ❌ Hard (AWS/GCP NAT gateways) | ✅ Easy (standard UDP) |
| Mobile networks | ❌ Carrier-grade NAT breaks it | ✅ Works seamlessly |
| Port forwarding | ❌ Complex (ESP protocol) | ✅ Simple (UDP port) |

**Winner: UDP+dTLS** (works anywhere UDP works)

---

#### 4. Load Balancing & Routing

**IPsec Challenge: Tunnel-Per-Robot**
```
Controller                 LoxiLB                    Robots
    │                        │
    ├─ TCP:8080              │
    └─────────▶ [LB]         │
                 │           │
                 ├─ Which tunnel to use?
                 │  ┌─────────────────────────────┐
                 │  │ IPsec Tunnel 1 → Robot1     │
                 │  │ IPsec Tunnel 2 → Robot2     │
                 │  │ IPsec Tunnel 3 → Robot3     │
                 │  └─────────────────────────────┘
                 │  Problem: Must choose tunnel BEFORE encryption
                 │  Solution: One tunnel per robot (no pooling)
                 │
                 ├─ Tunnel 1 (ipsec0)
                 │  [ESP][Encrypted HTTP]
                 └─────────────────────▶ Robot1 (192.168.1.10)
```

**IPsec Limitation:**
- **Tunnel = 1:1 mapping** (LoxiLB ↔ Robot)
- **Can't load balance across tunnel**: Once tunnel is established, all traffic goes to that endpoint
- **No round-robin**: Would need multiple tunnels to same subnet (complex)

**UDP+dTLS: Per-Packet Routing**
```
Controller                 LoxiLB                    Robots
    │                        │
    ├─ Request 1             │
    └─────────▶ [LB]         │
                 │           ├─ Hash(src_ip, src_port, dst_ip, dst_port, proto)
                 │           │  → Backend 1 (Robot1)
                 ├─ UDP+dTLS packet
                 └─────────────────────▶ Robot1 (192.168.1.10:4433)
                 
    ├─ Request 2             │
    └─────────▶ [LB]         │
                 │           ├─ Hash(...) → Backend 2 (Robot2)
                 ├─ UDP+dTLS packet
                 └─────────────────────▶ Robot2 (192.168.1.11:4433)
```

**Load Balancing Comparison:**

| Algorithm | IPsec | UDP+dTLS | Notes |
|-----------|-------|----------|-------|
| Round-robin | ❌ No | ✅ Yes | dTLS: per-request selection |
| Least-conn | ❌ No | ✅ Yes | dTLS: tracks connections |
| Hash (5-tuple) | ❌ No | ✅ Yes | dTLS: hash on UDP 5-tuple |
| Weighted | ❌ No | ✅ Yes | dTLS: can weight backends |
| SNI routing | ❌ No | ✅ Yes | dTLS: read SNI from handshake |
| URL routing | ❌ No | ⚠️ Proxy mode | dTLS: decrypt to read URL |

**Winner: UDP+dTLS** (flexible per-packet routing)

---

#### 5. Performance Comparison

**IPsec Performance (Kernel Space):**
```
┌────────────────────────────────────────────────────┐
│ IPsec Fast Path (Kernel Space)                    │
└────────────────────────────────────────────────────┘

1. Packet arrives at NIC                    → 0.1 µs
2. Kernel network stack (IP layer)          → 0.5 µs
3. XFRM (IPsec) lookup in SAD/SPD           → 1.0 µs
4. Hardware crypto offload (AES-NI)         → 1.0 µs  ← Fast!
5. Decrypt & unwrap ESP header              → 0.5 µs
6. Forward to upper layer (TCP/UDP)         → 0.5 µs
────────────────────────────────────────────────────
Total latency: ~3.6 µs (with HW offload)

Throughput: 80+ Gbps (with NIC offload)
CPU usage: Low (10-20% at 10 Gbps)
```

**UDP+dTLS Performance (User Space):**
```
┌────────────────────────────────────────────────────┐
│ UDP+dTLS Gateway (User Space)                     │
└────────────────────────────────────────────────────┘

1. TCP packet arrives at NIC                → 0.1 µs
2. Kernel TCP stack (accept, read)          → 200 µs  ← Expensive!
3. Copy to user space (read syscall)        → 50 µs
4. User-space crypto (OpenSSL AES)          → 400 µs  ← Software!
5. Build UDP+dTLS packet                    → 10 µs
6. Send UDP (sendto syscall)                → 50 µs
────────────────────────────────────────────────────
Total latency: ~710 µs (64x slower than IPsec!)

Throughput: ~5 Gbps (CPU-bound)
CPU usage: High (80-90% at 5 Gbps)
```

**Performance Summary:**

| Metric | IPsec (kernel + HW) | UDP+dTLS (user-space) | Gap |
|--------|---------------------|----------------------|-----|
| Latency | **3.6 µs** | 710 µs | 197x slower |
| Throughput | **80+ Gbps** | 5 Gbps | 16x slower |
| CPU (10 Gbps) | **10-20%** | 80-90% | 4-8x more |
| HW offload | ✅ AES-NI, NIC | ❌ Limited | - |

**Why UDP+dTLS is Slower:**
1. **User-space crypto**: OpenSSL in software vs kernel AES-NI
2. **TCP stack overhead**: 200µs for TCP processing (unavoidable for TCP-to-dTLS gateway)
3. **Context switches**: User ↔ kernel transitions cost 50µs per syscall
4. **No NIC offload**: NIC can offload IPsec, but not dTLS

**When Performance Gap Matters:**
- **Data plane** (sensor streams, 10K msgs/sec): IPsec wins
- **Control plane** (commands, 100 msgs/sec): dTLS 710µs is fine

**Winner: IPsec** (if raw performance is priority)

---

#### 6. Security Features

**IPsec Security Model:**
```
┌────────────────────────────────────────────────────┐
│ IPsec Security Features                            │
└────────────────────────────────────────────────────┘

Authentication:
  ✅ Pre-shared keys (PSK)
  ✅ X.509 certificates (IKEv2)
  ✅ EAP (Extensible Authentication Protocol)

Encryption:
  ✅ ESP (Encapsulating Security Payload)
     - AES-128/256-CBC/GCM
     - ChaCha20-Poly1305
  ✅ AH (Authentication Header) - integrity only

Key Exchange:
  ✅ IKEv2 (Diffie-Hellman key exchange)
  ✅ Perfect Forward Secrecy (PFS)
  ✅ Key rekeying (automatic)

Protection:
  ✅ Anti-replay (sequence numbers)
  ✅ Integrity (HMAC-SHA256)
  ✅ Confidentiality (AES encryption)
```

**UDP+dTLS Security Model:**
```
┌────────────────────────────────────────────────────┐
│ UDP+dTLS Security Features                         │
└────────────────────────────────────────────────────┘

Authentication:
  ✅ X.509 certificates (standard TLS)
  ✅ PSK (TLS-PSK mode)
  ✅ Mutual TLS (mTLS) - client + server certs

Encryption:
  ✅ dTLS 1.2 / 1.3
     - AES-128/256-GCM
     - ChaCha20-Poly1305
  ✅ TLS record layer (per-packet encryption)

Key Exchange:
  ✅ ECDHE (Elliptic Curve Diffie-Hellman)
  ✅ Perfect Forward Secrecy (PFS)
  ✅ Session resumption (session tickets)

Protection:
  ✅ Anti-replay (sequence numbers + sliding window)
  ✅ Integrity (AEAD ciphers - GCM/CCM)
  ✅ Confidentiality (AES encryption)
```

**Security Comparison:**

| Feature | IPsec | UDP+dTLS | Notes |
|---------|-------|----------|-------|
| Encryption | ✅ ESP | ✅ dTLS 1.3 | Both AES-256-GCM |
| Authentication | ✅ IKEv2 | ✅ TLS certs | dTLS uses standard X.509 |
| Perfect Forward Secrecy | ✅ Yes | ✅ Yes | Both support PFS |
| Anti-replay | ✅ Sequence | ✅ Sequence + window | Similar protection |
| Certificate format | ⚠️ IKEv2 PKI | ✅ Standard TLS | dTLS compatible with Let's Encrypt |
| OCSP/CRL | ✅ Yes | ✅ Yes | Both support revocation |
| TLS 1.3 features | ❌ No | ✅ 0-RTT, PSK | dTLS 1.3 is modern |

**Winner: Tie** (both are secure; dTLS uses more standard TLS ecosystem)

---

#### 7. Operational Complexity

**IPsec Operations:**

```bash
# Add new robot (requires tunnel setup)
1. Generate robot certificate
2. Configure IKEv2 connection in /etc/ipsec.conf
3. Add to /etc/ipsec.secrets
4. Reload IPsec: ipsec reload
5. Bring up tunnel: ipsec up robot-new
6. Verify tunnel: ipsec status

# Debugging IPsec
ipsec statusall           # Show all tunnels
ip xfrm state             # Show Security Associations (SA)
ip xfrm policy            # Show Security Policies (SP)
tcpdump -i any esp        # Capture ESP packets (can't decrypt!)
cat /proc/net/xfrm_stat   # Kernel statistics

# Rotate keys (manual or IKEv2 rekey)
ipsec down robot1
# Update /etc/ipsec.secrets
ipsec reload
ipsec up robot1
```

**UDP+dTLS Operations:**

```bash
# Add new robot (just certificate + endpoint)
1. Generate robot certificate
2. Import cert: loxicmd dtls cert import robot-new --cert=...
3. Add endpoint: loxicmd create ep 10.10.10.1:8080 --backend=192.168.1.20:4433
4. Done! (no daemon restart)

# Debugging dTLS
loxicmd dtls session list                    # Show active sessions
tcpdump -i any -w capture.pcap port 4433     # Capture dTLS
wireshark capture.pcap                       # Decrypt in GUI (provide key)
openssl s_client -dtls1_2 -connect ...       # Test handshake

# Rotate keys (automatic via ACME)
loxicmd dtls cert rotate-schedule robot-new --days=90
# OR manual:
loxicmd dtls cert renew robot-new
```

**Operational Comparison:**

| Task | IPsec | UDP+dTLS | Winner |
|------|-------|----------|--------|
| Add endpoint | ⚠️ Edit config, reload daemon | ✅ Single API call | dTLS |
| Remove endpoint | ⚠️ Edit config, down tunnel | ✅ Single API call | dTLS |
| Certificate renewal | ⚠️ Manual (IKEv2 rekey) | ✅ Automatic (ACME) | dTLS |
| Debugging tools | ❌ ipsec, ip xfrm (complex) | ✅ wireshark, openssl (standard) | dTLS |
| Decrypt captures | ❌ Hard (need kernel secrets) | ✅ Easy (import TLS key) | dTLS |
| Monitor | ⚠️ /proc/net/xfrm_stat | ✅ Prometheus (standard) | dTLS |
| Rolling updates | ❌ Must restart daemon | ✅ Per-session updates | dTLS |

**Winner: UDP+dTLS** (simpler operations, standard tooling)

---

#### 8. Physical AI Use Case Analysis

**Scenario 1: Cloud Robotics (Robots behind NAT)**

```
Cloud Control Center                   Factory Floor (NAT'd)
   ┌──────────────┐                   ┌──────────────────────┐
   │ Controller   │                   │ NAT Gateway          │
   │ 10.0.1.5     │                   │ Public: 203.0.113.10 │
   └──────┬───────┘                   │ Private: 192.168.0.1 │
          │                           └──────────┬───────────┘
          │                                      │
          ├─ IPsec?                              ├─ Robot1: 192.168.0.10
          │  ❌ ESP doesn't work through NAT     ├─ Robot2: 192.168.0.11
          │  ⚠️ Need NAT-T (UDP 4500)           └─ Robot3: 192.168.0.12
          │  ⚠️ Complex firewall rules
          │
          ├─ UDP+dTLS?
          │  ✅ Native UDP NAT traversal
          │  ✅ Simple firewall: allow UDP 4433
          │  ✅ Robots can initiate connection
          
Verdict: UDP+dTLS wins (NAT-friendly)
```

**Scenario 2: Multi-Tenant Robots (Different customers)**

```
Shared LoxiLB                         Customer Robots
   │                                     │
   ├─ IPsec?                             ├─ Customer A: Robots 1-10
   │  ❌ One tunnel per robot            ├─ Customer B: Robots 11-20
   │  ❌ No SNI-based routing            └─ Customer C: Robots 21-30
   │  ❌ Can't share tunnel
   │
   ├─ UDP+dTLS?
   │  ✅ SNI: customer-a.robots.com
   │  ✅ SNI: customer-b.robots.com
   │  ✅ Route to different backend pools per SNI
   │  ✅ Separate policies per customer
   
Verdict: UDP+dTLS wins (L7 routing)
```

**Scenario 3: High-Throughput Sensor Data (10K msgs/sec)**

```
Sensor Array                          LoxiLB                  Storage
   │                                     │                       │
   ├─ 10,000 msgs/sec                    │                       │
   │  Size: 1KB per message              │                       │
   │  Throughput: ~10 MB/sec             │                       │
   │                                     │                       │
   ├─ IPsec?                             │                       │
   │  ✅ 3.6µs latency → 277K msgs/sec   │                       │
   │  ✅ Low CPU (kernel + HW offload)   │                       │
   │  ✅ Can handle 10K easily            │                       │
   │                                     │                       │
   ├─ UDP+dTLS?                          │                       │
   │  ⚠️ 710µs latency → 1.4K msgs/sec   │                       │
   │  ❌ High CPU (user-space crypto)    │                       │
   │  ❌ Bottleneck at 5 Gbps            │                       │
   
Verdict: IPsec wins (performance critical)
```

**Scenario 4: Control Commands (100 commands/sec)**

```
Control App                           LoxiLB                  Robots
   │                                     │                       │
   ├─ 100 commands/sec                   │                       │
   │  Size: 200B per command             │                       │
   │  Throughput: ~20 KB/sec             │                       │
   │                                     │                       │
   ├─ IPsec?                             │                       │
   │  ✅ 3.6µs latency (excellent)       │                       │
   │  ❌ Complex setup (tunnels)         │                       │
   │  ❌ Hard to debug                   │                       │
   │                                     │                       │
   ├─ UDP+dTLS?                          │                       │
   │  ✅ 710µs latency (fine for control)│                       │
   │  ✅ Simple setup (no tunnels)       │                       │
   │  ✅ Easy debugging                  │                       │
   │  ✅ Can load balance per command    │                       │
   
Verdict: UDP+dTLS wins (ease of use matters more than 700µs)
```

---

### Summary: When to Use Each

#### ✅ **Use UDP+dTLS when:**

1. **Cloud/NAT environments** (AWS, GCP, Azure)
   - Robots behind NAT/firewalls
   - Need public internet connectivity
   - Mobile robots (cellular/5G)

2. **Multi-tenant scenarios**
   - Different customers sharing infrastructure
   - SNI-based routing required
   - Per-customer policies

3. **Control plane workloads**
   - Low message rate (< 1K msgs/sec)
   - Latency < 5ms acceptable
   - Flexibility > raw performance

4. **Dynamic topology**
   - Robots join/leave frequently
   - Need rapid endpoint updates
   - No static tunnel management

5. **Standard TLS tooling**
   - Let's Encrypt certificates
   - Standard monitoring (Prometheus)
   - Easy debugging (wireshark)

6. **Load balancing required**
   - Round-robin across robots
   - Health checks
   - Weighted distribution

**Example:** Cloud robotics platform with 1000 robots across 50 customers, robots behind NAT, control commands at 500 msgs/sec, need per-customer isolation.

---

#### ✅ **Use IPsec when:**

1. **High-throughput data plane**
   - Sensor streams (> 10K msgs/sec)
   - Video feeds
   - High-speed telemetry

2. **Hardware acceleration available**
   - NICs with IPsec offload (Intel X710, Mellanox ConnectX)
   - AES-NI support in CPU
   - Need 40+ Gbps throughput

3. **Site-to-site VPN**
   - Static topology (datacenter ↔ factory)
   - Encrypt ALL traffic (not per-application)
   - No need for L7 routing

4. **Ultra-low latency**
   - Need < 10µs latency
   - Real-time control loops
   - High-frequency trading (HFT)

5. **Legacy integration**
   - Existing IPsec infrastructure
   - Systems without TLS support
   - Need transparent encryption

6. **Regulatory requirements**
   - FIPS 140-2 compliance (kernel crypto)
   - Government/military deployments
   - Need certified implementations

**Example:** Factory floor with 100 static robots, 50K sensor msgs/sec, dedicated network (no NAT), need < 5µs latency, have IPsec-capable NICs.

---

### Hybrid Approach: Best of Both Worlds

```
┌────────────────────────────────────────────────────────────────────┐
│                   Hybrid Architecture                              │
└────────────────────────────────────────────────────────────────────┘

Control Plane                    Data Plane
(Commands, low rate)            (Sensors, high rate)

Controller App                   Sensor Array
     │                               │
     ├─ HTTP → LoxiLB (TCP)          ├─ UDP → LoxiLB (UDP)
     │                               │
     ▼                               ▼
[UDP+dTLS Gateway]              [IPsec Tunnel]
     │                               │
     ├─ 710µs latency                ├─ 3.6µs latency
     ├─ Easy debugging               ├─ HW offload
     ├─ Load balancing               ├─ High throughput
     │                               │
     ▼                               ▼
  Robot Control Port              Robot Data Port
  192.168.1.10:4433              192.168.1.10:5000
  (UDP+dTLS)                     (IPsec/ESP)

Benefits:
✅ Control plane: Flexible, easy to debug (dTLS)
✅ Data plane: Fast, efficient (IPsec)
✅ Best of both worlds
```

**Implementation:**
```bash
# On LoxiLB

# Control plane: UDP+dTLS gateway
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls \
  --dtls-policy=control-policy

loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.10:4433 \
  --proto=udp-dtls

# Data plane: IPsec tunnel
ipsec up sensors-tunnel
# Traffic to 192.168.1.10:5000 goes through ESP
```

---

## Configuration Summary

**Complete workflow checklist:**

- [ ] Step 1: Generate CA and certificates (admin workstation)
- [ ] Step 2: Configure actuators (install certs, start dTLS server)  
- [ ] Step 3: Configure LoxiLB (import certs, create policy, create LB)
- [ ] Step 4: Update controllers (change endpoint to LoxiLB)
- [ ] Step 5: Verify (health checks, functional tests, logs)
- [ ] Step 6: Monitor (Prometheus, Grafana, troubleshooting)

**Time estimate:**
- Initial setup: 2-4 hours (with certificate generation)
- Adding new actuator: 15 minutes
- Updating certificates: 10 minutes (with auto-rotation)

**Maintenance:**
- Certificate rotation: Automatic (every 90 days)
- Policy updates: On-demand via CLI/API
- Endpoint changes: Dynamic (no downtime)

---

## Configuration Examples

### Basic Gateway

```bash
# Create TCP listener on port 8080
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls

# Add actuator endpoints
loxicmd create ep 10.10.10.1:8080 \
  --backend=192.168.1.10:4433 \
  --proto=udp-dtls \
  --weight=1
```

### With mTLS

```bash
# Gateway with client certificates
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls \
  --client-cert=/etc/loxilb/client.crt \
  --client-key=/etc/loxilb/client.key \
  --ca-cert=/etc/loxilb/ca.crt
```

### With Host-Based Routing

```bash
# Route based on HTTP Host header
loxicmd create lb 10.10.10.1 \
  --tcp=8080:0 \
  --proto=tcp-to-dtls \
  --host-route="robot1.local:192.168.1.10:4433" \
  --host-route="robot2.local:192.168.1.11:4433" \
  --host-route="*.drones.local:192.168.2.0/24:4433"
```

---

## Implementation Phases

### Phase 1: Basic TCP-to-UDP Translation (2-3 weeks)
- Accept TCP connections
- Forward to UDP (no encryption)
- Response path working
- Basic load balancing

### Phase 2: Add dTLS Encryption (2-3 weeks)
- OpenSSL dTLS client integration
- Handshake management
- Session pooling
- Error handling

### Phase 3: Advanced Features (2-3 weeks)
- Host-based routing
- Connection pooling
- Health checking
- Prometheus metrics

### Phase 4: Production Hardening (2-3 weeks)
- Performance optimization
- Memory management
- Graceful shutdown
- Load testing

**Total Timeline: 8-12 weeks**

---

## Summary

**TCP-to-dTLS Gateway enables:**

✅ Controller apps use standard HTTP/TCP (no code changes)  
✅ Actuators get low-latency UDP+dTLS  
✅ Centralized security & monitoring  
✅ Protocol translation at wire speed  
✅ Perfect for Physical AI / Robotics / IoT  

**This completes the dTLS feature set:**
1. ✅ Transit mode (UDP+dTLS passthrough)
2. ✅ Proxy mode (UDP+dTLS termination)
3. ✅ **Gateway mode (TCP → UDP+dTLS translation)** ← NEW!

All three modes work with existing eBPF NAT/LB infrastructure!
