/*
 * network_sockops.bpf.c: Network Probe - sockops for RTT/state tracking
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Tier 1 Common Probe - Network Layer (sockops)
 * Uses BPF_PROG_TYPE_SOCK_OPS to track RTT, connection states, and
 * TCP metrics without kprobes overhead. Provides low-overhead monitoring.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_core_read.h>
#include <bpf/bpf_endian.h>

#include "common_probe_events.h"
#include "common_probe_maps.h"
#include "tier1_network.bpf.h"

char LICENSE[] SEC("license") = "GPL";

/* ============================================================
 * Forward Declarations
 * ============================================================ */

static __always_inline void handle_connection_established(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport);

static __always_inline void handle_state_change(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport);

static __always_inline void handle_rtt_update(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport);

static __always_inline void handle_retransmit(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport);

/* ============================================================
 * Handler: Connection Established
 * ============================================================ */

static __always_inline void handle_connection_established(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport)
{
	// Create connection key
	__u64 conn_key = ((__u64)saddr << 32) | daddr;
	conn_key ^= ((__u64)sport << 16) | dport;

	// Track new connection
	struct tier1_conn_info info = {0};
	info.saddr = saddr;
	info.daddr = daddr;
	info.sport = sport;
	info.dport = dport;
	info.established_ts = bpf_ktime_get_ns();

	bpf_map_update_elem(&tier1_conn_tracker, &conn_key, &info, BPF_NOEXIST);

	// Emit connection established event
	struct net_conn_event *evt;
	evt = bpf_ringbuf_reserve(&common_probe_events, sizeof(*evt), 0);
	if (!evt) {
		tier1_record_error();
		return;
	}

	TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_CONN_ESTABLISHED);
	evt->saddr = saddr;
	evt->daddr = daddr;
	evt->sport = sport;
	evt->dport = dport;
	evt->pid = bpf_get_current_pid_tgid() >> 32;

	// Get initial TCP state
	evt->state = skops->state;

	tier1_submit_event(evt, sizeof(*evt));
}

/* ============================================================
 * Handler: State Change
 * ============================================================ */

static __always_inline void handle_state_change(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport)
{
	__u8 new_state = skops->state;

	// Create and emit state change event
	struct net_state_event *evt;
	evt = bpf_ringbuf_reserve(&common_probe_events, sizeof(*evt), 0);
	if (!evt) {
		tier1_record_error();
		return;
	}

	TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_STATE_CHANGE);
	evt->saddr = saddr;
	evt->daddr = daddr;
	evt->sport = sport;
	evt->dport = dport;
	evt->old_state = 0;  // Not easily available in sockops
	evt->new_state = new_state;

	tier1_submit_event(evt, sizeof(*evt));

	// Clean up connection tracking on close
	if (new_state == TCP_CLOSE || new_state == TCP_CLOSE_WAIT) {
		__u64 conn_key = ((__u64)saddr << 32) | daddr;
		conn_key ^= ((__u64)sport << 16) | dport;
		bpf_map_delete_elem(&tier1_conn_tracker, &conn_key);
	}
}

/* ============================================================
 * Handler: RTT Update
 * ============================================================ */

static __always_inline void handle_rtt_update(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport)
{
	// Get RTT value (in microseconds)
	__u32 rtt_us = skops->srtt_us >> 3;  // srtt is in 8x units

	// Filter out noise (RTT < 10us is likely measurement error)
	if (rtt_us < NET_MIN_RTT_US)
		return;

	// Sample to reduce overhead
	__u64 conn_key = ((__u64)saddr << 32) | daddr;
	conn_key ^= ((__u64)sport << 16) | dport;

	if (!net_should_sample(conn_key))
		return;

	// Create and emit RTT event
	struct net_rtt_event *evt;
	evt = bpf_ringbuf_reserve(&common_probe_events, sizeof(*evt), 0);
	if (!evt) {
		tier1_record_error();
		return;
	}

	TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_RTT_UPDATE);
	evt->saddr = saddr;
	evt->daddr = daddr;
	evt->sport = sport;
	evt->dport = dport;
	evt->rtt_us = rtt_us;
	evt->rtt_var_us = skops->rtt_min;  // Min RTT for this connection

	// Get additional TCP metrics
	evt->cwnd = skops->snd_cwnd;
	evt->ssthresh = skops->snd_ssthresh;

	tier1_submit_event(evt, sizeof(*evt));

	// Update connection tracking with latest RTT
	struct tier1_conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &conn_key);
	if (info) {
		// Update average RTT (simple exponential moving average)
		if (info->avg_rtt_us == 0) {
			info->avg_rtt_us = rtt_us;
		} else {
			// EMA: new_avg = 0.9 * old_avg + 0.1 * new_value
			info->avg_rtt_us = (info->avg_rtt_us * 9 + rtt_us) / 10;
		}
		
		// Update min/max
		if (info->min_rtt_us == 0 || rtt_us < info->min_rtt_us)
			info->min_rtt_us = rtt_us;
		if (rtt_us > info->max_rtt_us)
			info->max_rtt_us = rtt_us;
	}
}

/* ============================================================
 * Handler: Retransmission
 * ============================================================ */

static __always_inline void handle_retransmit(
	struct bpf_sock_ops *skops,
	__u32 saddr, __u32 daddr,
	__u16 sport, __u16 dport)
{
	// Create and emit retransmit event
	struct net_retrans_event *evt;
	evt = bpf_ringbuf_reserve(&common_probe_events, sizeof(*evt), 0);
	if (!evt) {
		tier1_record_error();
		return;
	}

	TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_RETRANSMIT);
	evt->hdr.event_flags |= NET_FLAG_ERROR;

	evt->saddr = saddr;
	evt->daddr = daddr;
	evt->sport = sport;
	evt->dport = dport;

	// Get retransmit count from socket options
	evt->retrans_count = 1;  // sockops doesn't provide segment count
	evt->seq = 0;  // Not easily available
	evt->rto_us = 0;  // Not directly available

	tier1_submit_event(evt, sizeof(*evt));

	// Update connection tracking
	__u64 conn_key = ((__u64)saddr << 32) | daddr;
	conn_key ^= ((__u64)sport << 16) | dport;

	struct tier1_conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &conn_key);
	if (info) {
		__sync_fetch_and_add(&info->retrans_count, 1);
	}

	tier1_record_error();
}

/* ============================================================
 * sockops Program - Main Entry Point
 * ============================================================ */

SEC("sockops")
int tier1_sockops_handler(struct bpf_sock_ops *skops)
{
	__u32 op = skops->op;
	__u64 start_ts = bpf_ktime_get_ns();

	// Extract connection info
	__u32 saddr = skops->local_ip4;
	__u32 daddr = skops->remote_ip4;
	__u16 sport = skops->local_port;
	__u16 dport = bpf_ntohl(skops->remote_port) >> 16;

	// Filter loopback and unwanted connections
	if (net_is_loopback(saddr, daddr))
		return 0;

	if (!net_should_trace_conn(sport, dport))
		return 0;

	switch (op) {
	case BPF_SOCK_OPS_PASSIVE_ESTABLISHED_CB:
	case BPF_SOCK_OPS_ACTIVE_ESTABLISHED_CB:
		// Connection established
		handle_connection_established(skops, saddr, daddr, sport, dport);
		break;

	case BPF_SOCK_OPS_STATE_CB:
		// State change (e.g., ESTABLISHED -> FIN_WAIT)
		handle_state_change(skops, saddr, daddr, sport, dport);
		break;

	case BPF_SOCK_OPS_RTT_CB:
		// RTT measurement available
		handle_rtt_update(skops, saddr, daddr, sport, dport);
		break;

	case BPF_SOCK_OPS_RETRANS_CB:
		// Retransmission detected
		handle_retransmit(skops, saddr, daddr, sport, dport);
		break;

	default:
		// Ignore other operations
		return 0;
	}

	// Record probe execution time
	struct tier1_stats *stats = tier1_get_stats();
	if (stats) {
		__u64 end_ts = bpf_ktime_get_ns();
		tier1_record_probe_call(stats, start_ts, end_ts);
	}

	return 0;
}
