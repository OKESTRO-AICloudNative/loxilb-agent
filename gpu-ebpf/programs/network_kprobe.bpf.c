/*
 * network_kprobe.bpf.c: Network Probe - TCP kprobes
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Tier 1 Common Probe - Network Layer
 * Monitors TCP send/receive operations using kprobes for latency tracking
 * and error detection without requiring application modifications.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include <bpf/bpf_endian.h>

#include "common_probe_events.h"
#include "common_probe_maps.h"
#include "tier1_network.bpf.h"

char LICENSE[] SEC("license") = "GPL";

/* ============================================================
 * Timestamp Tracking for RTT Calculation
 * ============================================================ */

// Store both timestamp and sock pointer for latency calculation
struct tcp_send_ctx {
	__u64 start_ts;
	__u64 sock_ptr;
};

// Track operation context per thread
// Key: thread ID (PID+TID), Value: context (timestamp + sock)
struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 10240);
	__type(key, __u64);                // thread ID (PID+TID)
	__type(value, struct tcp_send_ctx); // context
} tcp_send_contexts SEC(".maps");

/* ============================================================
 * TCP Send Probe (kprobe:tcp_sendmsg)
 * ============================================================ */

SEC("kprobe/tcp_sendmsg")
int BPF_KPROBE(tier1_tcp_sendmsg, struct sock *sk, struct msghdr *msg, size_t size)
{
	__u64 start_ts = bpf_ktime_get_ns();
	__u32 pid = bpf_get_current_pid_tgid() >> 32;

	// Check PID filter
	if (!tier1_should_trace_pid(pid))
		return 0;

	// Store context for latency calculation on completion
	__u64 tid = bpf_get_current_pid_tgid(); // Full 64-bit: upper 32 bits = PID, lower 32 bits = TID
	struct tcp_send_ctx send_ctx = {
		.start_ts = start_ts,
		.sock_ptr = (__u64)sk,
	};
	bpf_map_update_elem(&tcp_send_contexts, &tid, &send_ctx, BPF_ANY);

	// Get socket addresses and ports
	__u32 saddr = 0, daddr = 0;
	__u16 sport = 0, dport = 0;

	// Read IPv4 addresses from sock structure
	BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);

	// Read ports
	BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);
	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	dport = bpf_ntohs(dport_be);

	// Skip loopback traffic if needed
	if (net_is_loopback(saddr, daddr))
		return 0;

	// Check if connection should be traced
	if (!net_should_trace_conn(sport, dport))
		return 0;

	// Create event on stack (tier1_submit_event uses bpf_ringbuf_output)
	struct net_tcp_event evt = {0};

	// Initialize event
	net_init_tcp_event(&evt, TIER1_NET_TCP_SENDMSG, sk);
	evt.bytes = size;
	evt.latency_ns = 0;  // Will be calculated on completion

	// Submit event (will copy to ring buffer)
	int ret = tier1_submit_event(&evt, sizeof(evt));
	if (ret != 0) {
		return 0;
	}

	// Update connection tracking
	net_record_send(sk, size);

	// Record probe execution time
	struct tier1_stats *stats = tier1_get_stats();
	if (stats) {
		__u64 end_ts = bpf_ktime_get_ns();
		tier1_record_probe_call(stats, start_ts, end_ts);
	}

	return 0;
}

/* ============================================================
 * TCP Send Completion Probe (kretprobe:tcp_sendmsg)
 * Calculate actual RTT/latency for send operations
 * ============================================================ */

SEC("kretprobe/tcp_sendmsg")
int BPF_KRETPROBE(tier1_tcp_sendmsg_ret, int ret_val)
{
	__u64 end_ts = bpf_ktime_get_ns();
	
	// Get thread ID to lookup context
	__u64 tid = bpf_get_current_pid_tgid();
	
	// Lookup context (timestamp + sock pointer)
	struct tcp_send_ctx *ctx_ptr = bpf_map_lookup_elem(&tcp_send_contexts, &tid);
	if (!ctx_ptr)
		return 0;
	
	__u64 start_ts = ctx_ptr->start_ts;
	__u64 sock_ptr = ctx_ptr->sock_ptr;
	struct sock *sk = (struct sock *)sock_ptr;
	
	// Calculate latency
	__u64 latency_ns = end_ts - start_ts;
	
	// Remove context entry
	bpf_map_delete_elem(&tcp_send_contexts, &tid);
	
	// Only emit RTT event if operation succeeded and latency is measurable
	if (ret_val > 0 && latency_ns > 0 && latency_ns < 10000000000ULL) { // < 10 seconds sanity check
		// Get socket info
		__u32 saddr = 0, daddr = 0;
		__u16 sport = 0, dport = 0;
		
		BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
		BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);
		BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);
		
		__u16 dport_be;
		BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
		dport = bpf_ntohs(dport_be);
		
		// Create RTT event with measured latency
		struct net_tcp_event evt = {0};
		net_init_tcp_event(&evt, TIER1_NET_TCP_SENDMSG, sk);
		evt.bytes = ret_val;
		evt.latency_ns = latency_ns;
		evt.saddr = saddr;
		evt.daddr = daddr;
		evt.sport = sport;
		evt.dport = dport;
		
		// Submit event with actual latency
		tier1_submit_event(&evt, sizeof(evt));
	}
	
	return 0;
}

/* ============================================================
 * TCP Receive Probe (kprobe:tcp_recvmsg)
 * ============================================================ */

SEC("kprobe/tcp_recvmsg")
int BPF_KPROBE(tier1_tcp_recvmsg, struct sock *sk, struct msghdr *msg,
               size_t len, int flags, int *addr_len)
{
	__u64 start_ts = bpf_ktime_get_ns();
	__u32 pid = bpf_get_current_pid_tgid() >> 32;

	// Check PID filter
	if (!tier1_should_trace_pid(pid))
		return 0;

	// Get socket addresses and ports
	__u32 saddr = 0, daddr = 0;
	__u16 sport = 0, dport = 0;

	BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);
	BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);

	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	dport = bpf_ntohs(dport_be);

	// Skip loopback traffic
	if (net_is_loopback(saddr, daddr))
		return 0;

	// Check if connection should be traced
	if (!net_should_trace_conn(sport, dport))
		return 0;

	// Create event on stack
	struct net_tcp_event evt = {0};

	// Initialize event
	net_init_tcp_event(&evt, TIER1_NET_TCP_RECVMSG, sk);
	evt.bytes = len;
	evt.latency_ns = 0;

	// Submit event
	tier1_submit_event(&evt, sizeof(evt));

	// Update connection tracking
	net_record_recv(sk, len);

	// Record probe execution time
	struct tier1_stats *stats = tier1_get_stats();
	if (stats) {
		__u64 end_ts = bpf_ktime_get_ns();
		tier1_record_probe_call(stats, start_ts, end_ts);
	}

	return 0;
}

/* ============================================================
 * TCP Retransmit Probe (kprobe:tcp_retransmit_skb)
 * ============================================================ */

SEC("kprobe/tcp_retransmit_skb")
int BPF_KPROBE(tier1_tcp_retransmit, struct sock *sk, struct sk_buff *skb, int segs)
{
	__u64 start_ts = bpf_ktime_get_ns();
	__u32 pid = bpf_get_current_pid_tgid() >> 32;

	// Get socket addresses and ports
	__u32 saddr = 0, daddr = 0;
	__u16 sport = 0, dport = 0;

	BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);
	BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);

	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	dport = bpf_ntohs(dport_be);

	// Create and submit retransmit event
	struct net_retrans_event evt = {0};

	// Initialize header
	TIER1_INIT_HEADER(&evt.hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_RETRANSMIT);
	evt.hdr.event_flags |= NET_FLAG_ERROR;

	// Fill network info
	evt.saddr = saddr;
	evt.daddr = daddr;
	evt.sport = sport;
	evt.dport = dport;

	// Get TCP sequence number and retransmit info
	struct tcp_sock *tp = (struct tcp_sock *)sk;
	__u32 seq = 0;
	BPF_CORE_READ_INTO(&seq, tp, snd_nxt);
	evt.seq = seq;

	// Get total retransmit count
	__u32 total_retrans = 0;
	BPF_CORE_READ_INTO(&total_retrans, tp, total_retrans);
	evt.retrans_count = segs;

	// RTO (retransmit timeout) - field may not be available on all kernels
	// Leave rto_us as 0 if not available
	evt.rto_us = 0;

	// Submit event
	tier1_submit_event(&evt, sizeof(evt));

	// Record error
	net_record_error(sk, total_retrans);

	// Record probe execution time
	struct tier1_stats *stats = tier1_get_stats();
	if (stats) {
		__u64 end_ts = bpf_ktime_get_ns();
		tier1_record_probe_call(stats, start_ts, end_ts);
	}

	return 0;
}

/* ============================================================
 * TCP State Change Probe (kprobe:tcp_set_state)
 * ============================================================ */

SEC("kprobe/tcp_set_state")
int BPF_KPROBE(tier1_tcp_set_state, struct sock *sk, int state)
{
	__u64 start_ts = bpf_ktime_get_ns();

	// Get old state
	__u8 old_state = 0;
	BPF_CORE_READ_INTO(&old_state, sk, __sk_common.skc_state);

	// Only track certain state transitions
	// Established → anything (connection issues)
	// Anything → Close (connection cleanup)
	if (old_state != TCP_ESTABLISHED && state != TCP_CLOSE)
		return 0;

	// Get socket info
	__u32 saddr = 0, daddr = 0;
	__u16 sport = 0, dport = 0;

	BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);
	BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);

	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	dport = bpf_ntohs(dport_be);

	// Create and submit state change event
	struct net_state_event evt = {0};

	// Initialize header
	TIER1_INIT_HEADER(&evt.hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_STATE_CHANGE);

	// Fill network info
	evt.saddr = saddr;
	evt.daddr = daddr;
	evt.sport = sport;
	evt.dport = dport;
	evt.old_state = old_state;
	evt.new_state = state;

	// Submit event
	tier1_submit_event(&evt, sizeof(evt));

	// Clean up connection tracking on close
	if (state == TCP_CLOSE) {
		net_track_conn_close(sk);
	} else if (old_state == TCP_SYN_SENT && state == TCP_ESTABLISHED) {
		// Track new connection
		net_track_new_conn(sk);
	}

	// Record probe execution time
	struct tier1_stats *stats = tier1_get_stats();
	if (stats) {
		__u64 end_ts = bpf_ktime_get_ns();
		tier1_record_probe_call(stats, start_ts, end_ts);
	}

	return 0;
}

/* ============================================================
 * Connection Lifecycle Probes (tcp_v4_connect, tcp_close)
 * Track connection establishment and termination
 * ============================================================ */

SEC("kprobe/tcp_v4_connect")
int BPF_KPROBE(tier1_tcp_v4_connect, struct sock *sk)
{
	// Connection attempt - track in connection map
	__u64 sock_key = (__u64)sk;
	__u64 ts = bpf_ktime_get_ns();
	
	// Create connection info entry
	struct tier1_conn_info conn_info = {0};
	
	// Extract connection 4-tuple
	BPF_CORE_READ_INTO(&conn_info.saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&conn_info.daddr, sk, __sk_common.skc_daddr);
	BPF_CORE_READ_INTO(&conn_info.sport, sk, __sk_common.skc_num);
	
	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	conn_info.dport = bpf_ntohs(dport_be);
	
	conn_info.established_ts = ts;
	
	bpf_map_update_elem(&tier1_conn_tracker, &sock_key, &conn_info, BPF_ANY);
	
	return 0;
}

SEC("kretprobe/tcp_v4_connect")
int BPF_KRETPROBE(tier1_tcp_v4_connect_ret, int ret)
{
	// Only emit event if connection succeeded (ret == 0)
	if (ret != 0)
		return 0;
	
	// Connection established successfully
	struct net_tcp_event evt = {0};
	TIER1_INIT_HEADER(&evt.hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_CONN_ESTABLISHED);
	
	// Submit event
	tier1_submit_event(&evt, sizeof(evt));
	
	return 0;
}

SEC("kprobe/tcp_close")
int BPF_KPROBE(tier1_tcp_close, struct sock *sk)
{
	// Connection closing
	struct net_tcp_event evt = {0};
	net_init_tcp_event(&evt, TIER1_NET_CONN_CLOSED, sk);
	
	// Extract connection details
	__u32 saddr = 0, daddr = 0;
	__u16 sport = 0, dport = 0;
	
	BPF_CORE_READ_INTO(&saddr, sk, __sk_common.skc_rcv_saddr);
	BPF_CORE_READ_INTO(&daddr, sk, __sk_common.skc_daddr);
	BPF_CORE_READ_INTO(&sport, sk, __sk_common.skc_num);
	
	__u16 dport_be;
	BPF_CORE_READ_INTO(&dport_be, sk, __sk_common.skc_dport);
	dport = bpf_ntohs(dport_be);
	
	evt.saddr = saddr;
	evt.daddr = daddr;
	evt.sport = sport;
	evt.dport = dport;
	
	// Submit event
	tier1_submit_event(&evt, sizeof(evt));
	
	// Remove from connection tracker
	__u64 sock_key = (__u64)sk;
	bpf_map_delete_elem(&tier1_conn_tracker, &sock_key);
	
	return 0;
}

/* ============================================================
 * Helper Functions
 * ============================================================ */

// Note: Helper functions are defined in tier1_network.bpf.h
// This includes:
// - net_extract_ipv4_addrs()
// - net_extract_ports()
// - net_init_tcp_event()
// - net_record_send/recv()
// - net_track_conn_close/new()
