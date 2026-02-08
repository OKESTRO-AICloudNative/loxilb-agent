/*
 * tier1_network.bpf.h: Network Probe Helpers and Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Helper functions and definitions for network-level kprobes and sockops.
 * Provides utilities for TCP/UDP monitoring, RTT tracking, and connection management.
 */

#ifndef TIER1_NETWORK_BPF_H
#define TIER1_NETWORK_BPF_H

#include "common_probe_events.h"
#include "common_probe_maps.h"

#ifdef __BPF__

/* Socket address family constants (from linux/socket.h) */
#define AF_INET     2   /* IPv4 */
#define AF_INET6    10  /* IPv6 */

/* Connection info structure for tracking map */
/* Note: Also defined in common_probe_maps.h - use include guard to avoid redefinition */
#ifndef _TIER1_CONN_INFO_DEFINED
#define _TIER1_CONN_INFO_DEFINED
struct tier1_conn_info {
    __u32 saddr;
    __u32 daddr;
    __u16 sport;
    __u16 dport;
    __u64 bytes_sent;
    __u64 bytes_recv;
    __u32 packets_sent;
    __u32 packets_recv;
    __u64 established_ts;
    __u32 last_rtt_us;
    __u32 avg_rtt_us;     /* Exponential moving average */
    __u32 min_rtt_us;     /* Minimum RTT observed */
    __u32 max_rtt_us;     /* Maximum RTT observed */
    __u32 retrans_count;
};
#endif /* _TIER1_CONN_INFO_DEFINED */

/* ============================================================
 * Network Helper Functions
 * ============================================================ */

/* Extract IPv4 addresses from sock structure */
static __always_inline void net_extract_ipv4_addrs(struct sock *sk,
                                                     __u32 *saddr,
                                                     __u32 *daddr)
{
    /* Safely read source and destination addresses */
    BPF_CORE_READ_INTO(saddr, sk, __sk_common.skc_rcv_saddr);
    BPF_CORE_READ_INTO(daddr, sk, __sk_common.skc_daddr);
}

/* Extract port numbers from sock structure */
static __always_inline void net_extract_ports(struct sock *sk,
                                                __u16 *sport,
                                                __u16 *dport)
{
    __u16 s, d;
    BPF_CORE_READ_INTO(&s, sk, __sk_common.skc_num);
    BPF_CORE_READ_INTO(&d, sk, __sk_common.skc_dport);
    
    *sport = s;
    *dport = __bpf_ntohs(d);  /* Convert from network byte order */
}

/* Get TCP state */
static __always_inline __u8 net_get_tcp_state(struct sock *sk)
{
    __u8 state;
    BPF_CORE_READ_INTO(&state, sk, __sk_common.skc_state);
    return state;
}

/* Create network event with common fields */
static __always_inline void net_init_tcp_event(struct net_tcp_event *evt,
                                                 __u8 event_type,
                                                 struct sock *sk)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, event_type);
    
    /* Extract network info */
    net_extract_ipv4_addrs(sk, &evt->saddr, &evt->daddr);
    net_extract_ports(sk, &evt->sport, &evt->dport);
    
    /* Initialize other fields */
    evt->bytes = 0;
    evt->seq = 0;
    evt->ack = 0;
    evt->flags = 0;
    evt->latency_ns = 0;
}

/* Create RTT event */
static __always_inline void net_init_rtt_event(struct net_rtt_event *evt,
                                                 struct sock *sk,
                                                 __u32 rtt_us)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_NETWORK_PROBE, TIER1_NET_TCP_RTT_UPDATE);
    
    /* Extract network info */
    net_extract_ipv4_addrs(sk, &evt->saddr, &evt->daddr);
    net_extract_ports(sk, &evt->sport, &evt->dport);
    
    /* RTT info */
    evt->rtt_us = rtt_us;
    evt->bytes_sent = 0;
}

/* Calculate connection key for tracking map */
static __always_inline __u64 net_conn_key(struct sock *sk)
{
    return (__u64)sk;
}

/* Check if connection should be traced (based on port filtering, etc.) */
static __always_inline bool net_should_trace_conn(__u16 sport, __u16 dport)
{
    /* Trace all connections by default
     * Can add port filtering here if needed:
     * - Skip ephemeral ports if needed
     * - Focus on specific service ports (8080, 80, 443, etc.)
     */
    
    /* Example: Skip high ephemeral ports to reduce noise */
    /* if (sport > 32768 && dport > 32768) return false; */
    
    return true;
}

/* Extract TCP sequence and ack numbers */
static __always_inline void net_extract_tcp_seq_ack(struct sock *sk,
                                                      __u32 *seq,
                                                      __u32 *ack)
{
    struct tcp_sock *tp = (struct tcp_sock *)sk;
    
    BPF_CORE_READ_INTO(seq, tp, snd_nxt);
    BPF_CORE_READ_INTO(ack, tp, rcv_nxt);
}

/* Get TCP congestion window */
static __always_inline __u32 net_get_tcp_cwnd(struct sock *sk)
{
    struct tcp_sock *tp = (struct tcp_sock *)sk;
    __u32 cwnd;
    
    BPF_CORE_READ_INTO(&cwnd, tp, snd_cwnd);
    return cwnd;
}

/* Get TCP retransmit count */
static __always_inline __u32 net_get_tcp_retrans(struct sock *sk)
{
    struct tcp_sock *tp = (struct tcp_sock *)sk;
    __u32 retrans;
    
    BPF_CORE_READ_INTO(&retrans, tp, total_retrans);
    return retrans;
}

/* Get TCP RTT from socket */
static __always_inline __u32 net_get_tcp_srtt(struct sock *sk)
{
    struct tcp_sock *tp = (struct tcp_sock *)sk;
    __u32 srtt;
    
    /* srtt is in microseconds, shifted by 3 (8x) */
    BPF_CORE_READ_INTO(&srtt, tp, srtt_us);
    return srtt >> 3;  /* Convert back to microseconds */
}

/* Check if TCP connection has errors */
static __always_inline bool net_tcp_has_errors(struct sock *sk)
{
    struct tcp_sock *tp = (struct tcp_sock *)sk;
    __u32 retrans;
    
    BPF_CORE_READ_INTO(&retrans, tp, total_retrans);
    return retrans > 0;
}

/* ============================================================
 * Network Statistics Helpers
 * ============================================================ */

/* Record network send event */
static __always_inline void net_record_send(struct sock *sk, __u64 bytes)
{
    __u64 sock_key = net_conn_key(sk);
    struct tier1_conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &sock_key);
    if (info) {
        __sync_fetch_and_add(&info->bytes_sent, bytes);
        __sync_fetch_and_add(&info->packets_sent, 1);
    }
}

/* Record network receive event */
static __always_inline void net_record_recv(struct sock *sk, __u64 bytes)
{
    __u64 sock_key = net_conn_key(sk);
    struct tier1_conn_info *info = bpf_map_lookup_elem(&tier1_conn_tracker, &sock_key);
    if (info) {
        __sync_fetch_and_add(&info->bytes_recv, bytes);
        __sync_fetch_and_add(&info->packets_recv, 1);
    }
}

/* ============================================================
 * Protocol-Specific Helpers
 * ============================================================ */

/* Check if socket is TCP */
static __always_inline bool net_is_tcp(struct sock *sk)
{
    __u16 family;
    BPF_CORE_READ_INTO(&family, sk, __sk_common.skc_family);
    return family == AF_INET || family == AF_INET6;
}

/* Check if socket is UDP */
static __always_inline bool net_is_udp(struct sock *sk)
{
    /* UDP detection - check protocol field if available */
    /* This is a simplified check */
    return !net_is_tcp(sk);
}

/* Check if this is loopback traffic (skip if desired) */
static __always_inline bool net_is_loopback(__u32 saddr, __u32 daddr)
{
    /* Check if either address is 127.0.0.1 (0x7F000001 in network byte order) */
    __u32 loopback = 0x0100007F;  /* 127.0.0.1 in host byte order */
    return (saddr == loopback) || (daddr == loopback);
}

/* ============================================================
 * Sockops Helper Functions (for BPF_PROG_TYPE_SOCK_OPS)
 * ============================================================ */

/* Extract addresses from bpf_sock_ops */
static __always_inline void sockops_extract_addrs(struct bpf_sock_ops *skops,
                                                    __u32 *local_ip,
                                                    __u32 *remote_ip,
                                                    __u16 *local_port,
                                                    __u16 *remote_port)
{
    *local_ip = skops->local_ip4;
    *remote_ip = skops->remote_ip4;
    *local_port = skops->local_port;
    *remote_port = __bpf_ntohs(skops->remote_port);
}

/* Get RTT from sockops */
static __always_inline __u32 sockops_get_rtt_us(struct bpf_sock_ops *skops)
{
    return skops->srtt_us >> 3;  /* Convert from 8x microseconds */
}

/* Set sockops callback flags */
static __always_inline void sockops_set_cb_flags(struct bpf_sock_ops *skops, __u32 flags)
{
    bpf_sock_ops_cb_flags_set(skops, flags);
}

/* ============================================================
 * Connection Lifecycle Tracking
 * ============================================================ */

/* Track new connection */
static __always_inline void net_track_new_conn(struct sock *sk)
{
    __u64 sock_key = net_conn_key(sk);
    
    struct tier1_conn_info info = {0};
    info.established_ts = bpf_ktime_get_ns();
    
    /* Extract addresses and ports */
    net_extract_ipv4_addrs(sk, &info.saddr, &info.daddr);
    net_extract_ports(sk, &info.sport, &info.dport);
    
    bpf_map_update_elem(&tier1_conn_tracker, &sock_key, &info, BPF_ANY);
}

/* Clean up closed connection */
static __always_inline void net_track_conn_close(struct sock *sk)
{
    __u64 sock_key = net_conn_key(sk);
    bpf_map_delete_elem(&tier1_conn_tracker, &sock_key);
}

/* ============================================================
 * Error Handling
 * ============================================================ */

/* Record network error */
static __always_inline void net_record_error(struct sock *sk, __u32 error_code)
{
    /* Increment error counter in stats map */
    __u32 cpu = bpf_get_smp_processor_id();
    struct tier1_stats *stats = bpf_map_lookup_elem(&tier1_stats_map, &cpu);
    if (stats) {
        __sync_fetch_and_add(&stats->errors, 1);
    }
}

/* ============================================================
 * Rate Limiting (optional, for high-frequency events)
 * ============================================================ */

/* Simple per-connection sampling (sample 1 in N events) */
#define NET_SAMPLE_RATE 100

static __always_inline bool net_should_sample(__u64 sock_key)
{
    /* Simple hash-based sampling */
    return (sock_key % NET_SAMPLE_RATE) == 0;
}

#endif /* __BPF__ */

/* ============================================================
 * Constants for Userspace
 * ============================================================ */

/* Minimum RTT to report (filter out noise) */
#define NET_MIN_RTT_US 10

/* Connection idle timeout (seconds) */
#define NET_CONN_IDLE_TIMEOUT 300

/* Maximum connections to track */
#define NET_MAX_TRACKED_CONNS 10240

#endif /* TIER1_NETWORK_BPF_H */
