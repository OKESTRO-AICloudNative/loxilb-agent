/*
 * tier1_thermal.bpf.h: Thermal/Power Probe Helpers and Definitions
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Helper functions for thermal and power management tracepoint monitoring.
 * Provides utilities for CPU frequency tracking, thermal throttling detection,
 * and power limit monitoring.
 */

#ifndef TIER1_THERMAL_BPF_H
#define TIER1_THERMAL_BPF_H

#include "common_probe_events.h"
#include "common_probe_maps.h"

#ifdef __BPF__

/* ============================================================
 * Thermal Constants and Thresholds
 * ============================================================ */

/* Temperature thresholds (millidegrees Celsius) */
#define THERMAL_TEMP_NORMAL_MC      70000   /* 70°C */
#define THERMAL_TEMP_WARNING_MC     80000   /* 80°C */
#define THERMAL_TEMP_CRITICAL_MC    90000   /* 90°C */
#define THERMAL_TEMP_EMERGENCY_MC   95000   /* 95°C */

/* Frequency throttle detection threshold (percentage) */
#define THERMAL_FREQ_THROTTLE_THRESHOLD_PCT 20  /* 20% frequency drop */

/* Cooling device types (from Linux kernel) */
#define THERMAL_CDEV_TYPE_FAN       0
#define THERMAL_CDEV_TYPE_PROCESSOR 1
#define THERMAL_CDEV_TYPE_GPU       2

/* Trip point types (from Linux kernel thermal_zone_device.h) */
#ifndef THERMAL_TRIP_ACTIVE
#define THERMAL_TRIP_ACTIVE     0
#define THERMAL_TRIP_PASSIVE    1
#define THERMAL_TRIP_HOT        2
#define THERMAL_TRIP_CRITICAL   3
#endif

/* ============================================================
 * CPU Frequency Helpers
 * ============================================================ */

/* Get previous CPU frequency from map */
static __always_inline __u32 thermal_get_prev_freq(__u32 cpu_id)
{
    __u32 *prev_freq = bpf_map_lookup_elem(&tier1_prev_freq_map, &cpu_id);
    return prev_freq ? *prev_freq : 0;
}

/* Update previous CPU frequency in map */
static __always_inline void thermal_set_prev_freq(__u32 cpu_id, __u32 freq_khz)
{
    bpf_map_update_elem(&tier1_prev_freq_map, &cpu_id, &freq_khz, BPF_ANY);
}

/* Calculate frequency change percentage */
static __always_inline __s32 thermal_calc_freq_change_pct(__u32 old_freq, __u32 new_freq)
{
    if (old_freq == 0) {
        return 0;
    }
    
    /* Calculate percentage change: ((new - old) / old) * 100 */
    __s64 diff = (__s64)new_freq - (__s64)old_freq;
    return (__s32)((diff * 100) / old_freq);
}

/* Check if frequency change indicates throttling */
static __always_inline bool thermal_is_throttling(__u32 old_freq, __u32 new_freq)
{
    if (old_freq == 0 || new_freq >= old_freq) {
        return false;
    }
    
    /* Check if frequency dropped by more than threshold */
    __s32 change_pct = thermal_calc_freq_change_pct(old_freq, new_freq);
    return change_pct < -THERMAL_FREQ_THROTTLE_THRESHOLD_PCT;
}

/* Initialize CPU frequency event */
static __always_inline void thermal_init_cpu_freq_event(struct thermal_cpu_freq_event *evt,
                                                          __u32 cpu_id,
                                                          __u32 old_freq,
                                                          __u32 new_freq)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_THERMAL_PROBE, TIER1_THERMAL_CPU_FREQ);
    
    /* Fill frequency event fields */
    evt->cpu_id = cpu_id;
    evt->old_freq_khz = old_freq;
    evt->new_freq_khz = new_freq;
    evt->throttled = thermal_is_throttling(old_freq, new_freq) ? 1 : 0;
    evt->reserved[0] = 0;
    evt->reserved[1] = 0;
    evt->reserved[2] = 0;
    
    /* Set throttle flag in header if throttling detected */
    if (evt->throttled) {
        evt->hdr.event_flags |= THERMAL_FLAG_THROTTLED;
    }
}

/* ============================================================
 * Thermal Zone Helpers
 * ============================================================ */

/* Initialize thermal zone trip event */
static __always_inline void thermal_init_zone_trip_event(struct thermal_zone_trip_event *evt,
                                                           __u32 zone_id,
                                                           __u32 trip_temp,
                                                           __u32 current_temp,
                                                           __u8 trip_type,
                                                           const char *zone_name)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_THERMAL_PROBE, TIER1_THERMAL_ZONE_TRIP);
    
    /* Fill thermal zone fields */
    evt->zone_id = zone_id;
    evt->trip_temp = trip_temp;
    evt->current_temp = current_temp;
    evt->trip_type = trip_type;
    evt->reserved[0] = 0;
    evt->reserved[1] = 0;
    evt->reserved[2] = 0;
    
    /* Copy zone name */
    if (zone_name) {
        bpf_probe_read_kernel_str(evt->zone_name, sizeof(evt->zone_name), zone_name);
    } else {
        __builtin_memset(evt->zone_name, 0, sizeof(evt->zone_name));
    }
    
    /* Set critical flag if trip is critical */
    if (trip_type == THERMAL_TRIP_CRITICAL || trip_type == THERMAL_TRIP_HOT) {
        evt->hdr.event_flags |= THERMAL_FLAG_CRITICAL;
    }
}

/* Check if temperature is in warning range */
static __always_inline bool thermal_is_temp_warning(__u32 temp_mc)
{
    return temp_mc >= THERMAL_TEMP_WARNING_MC && temp_mc < THERMAL_TEMP_CRITICAL_MC;
}

/* Check if temperature is critical */
static __always_inline bool thermal_is_temp_critical(__u32 temp_mc)
{
    return temp_mc >= THERMAL_TEMP_CRITICAL_MC;
}

/* Check if temperature is emergency */
static __always_inline bool thermal_is_temp_emergency(__u32 temp_mc)
{
    return temp_mc >= THERMAL_TEMP_EMERGENCY_MC;
}

/* Convert millidegrees Celsius to Celsius */
static __always_inline __u32 thermal_mc_to_c(__u32 temp_mc)
{
    return temp_mc / 1000;
}

/* Convert Celsius to millidegrees Celsius */
static __always_inline __u32 thermal_c_to_mc(__u32 temp_c)
{
    return temp_c * 1000;
}

/* ============================================================
 * Cooling Device Helpers
 * ============================================================ */

/* Initialize cooling device event */
static __always_inline void thermal_init_cdev_event(struct thermal_cdev_event *evt,
                                                      __u32 cdev_id,
                                                      __u32 old_state,
                                                      __u32 new_state)
{
    /* Initialize common header */
    TIER1_INIT_HEADER(&evt->hdr, AI_FRAMEWORK_THERMAL_PROBE, TIER1_THERMAL_CDEV_UPDATE);
    
    /* Fill cooling device fields */
    evt->cdev_id = cdev_id;
    evt->old_state = old_state;
    evt->new_state = new_state;
    evt->reserved = 0;
}

/* Check if cooling device is increasing cooling */
static __always_inline bool thermal_is_cooling_increasing(__u32 old_state, __u32 new_state)
{
    return new_state > old_state;
}

/* Check if cooling device is decreasing cooling */
static __always_inline bool thermal_is_cooling_decreasing(__u32 old_state, __u32 new_state)
{
    return new_state < old_state;
}

/* ============================================================
 * CPU Information Helpers
 * ============================================================ */

/* Get current CPU ID */
static __always_inline __u32 thermal_get_current_cpu(void)
{
    return bpf_get_smp_processor_id();
}

/* Get CPU count (maximum CPU ID + 1) */
#define THERMAL_MAX_CPUS 256

/* ============================================================
 * Filtering Helpers
 * ============================================================ */

/* Check if CPU should be traced for thermal events */
static __always_inline bool thermal_should_trace_cpu(__u32 cpu_id)
{
    /* Trace all CPUs by default */
    /* Could add CPU-specific filtering if needed */
    return cpu_id < THERMAL_MAX_CPUS;
}

/* Check if frequency change should be reported */
static __always_inline bool thermal_should_report_freq_change(__u32 old_freq, __u32 new_freq)
{
    /* Skip initial frequency setting (old_freq == 0) */
    if (old_freq == 0) {
        return false;
    }
    
    /* Only report significant changes (> 5% difference) */
    if (old_freq == new_freq) {
        return false;
    }
    
    __s32 change_pct = thermal_calc_freq_change_pct(old_freq, new_freq);
    return (change_pct > 5) || (change_pct < -5);
}

/* Check if thermal zone trip should be reported */
static __always_inline bool thermal_should_report_zone_trip(__u8 trip_type, __u32 temp_mc)
{
    /* Always report critical and hot trips */
    if (trip_type == THERMAL_TRIP_CRITICAL || trip_type == THERMAL_TRIP_HOT) {
        return true;
    }
    
    /* Report passive trips if temperature is high */
    if (trip_type == THERMAL_TRIP_PASSIVE && temp_mc >= THERMAL_TEMP_WARNING_MC) {
        return true;
    }
    
    /* Report active trips if temperature is above normal */
    if (trip_type == THERMAL_TRIP_ACTIVE && temp_mc >= THERMAL_TEMP_NORMAL_MC) {
        return true;
    }
    
    return false;
}

/* ============================================================
 * Statistics Helpers
 * ============================================================ */

/* Record thermal event in statistics */
static __always_inline void thermal_record_event(__u8 event_type)
{
    struct tier1_stats *stats = tier1_get_stats();
    if (stats) {
        __sync_fetch_and_add(&stats->events_total, 1);
    }
}

/* Record throttle event */
static __always_inline void thermal_record_throttle(__u32 cpu_id, __u32 new_freq)
{
    thermal_record_event(TIER1_THERMAL_CPU_FREQ);
}

/* Record critical temperature event */
static __always_inline void thermal_record_critical_temp(__u32 zone_id, __u32 temp_mc)
{
    thermal_record_event(TIER1_THERMAL_ZONE_TRIP);
}

/* ============================================================
 * Thermal Severity Assessment
 * ============================================================ */

/* Get thermal severity level */
typedef enum {
    THERMAL_SEVERITY_NORMAL = 0,
    THERMAL_SEVERITY_WARNING = 1,
    THERMAL_SEVERITY_CRITICAL = 2,
    THERMAL_SEVERITY_EMERGENCY = 3,
} thermal_severity_t;

static __always_inline thermal_severity_t thermal_get_severity(__u32 temp_mc)
{
    if (temp_mc >= THERMAL_TEMP_EMERGENCY_MC) {
        return THERMAL_SEVERITY_EMERGENCY;
    } else if (temp_mc >= THERMAL_TEMP_CRITICAL_MC) {
        return THERMAL_SEVERITY_CRITICAL;
    } else if (temp_mc >= THERMAL_TEMP_WARNING_MC) {
        return THERMAL_SEVERITY_WARNING;
    } else {
        return THERMAL_SEVERITY_NORMAL;
    }
}

/* Get trip type severity */
static __always_inline thermal_severity_t thermal_get_trip_severity(__u8 trip_type)
{
    switch (trip_type) {
        case THERMAL_TRIP_CRITICAL:
            return THERMAL_SEVERITY_EMERGENCY;
        case THERMAL_TRIP_HOT:
            return THERMAL_SEVERITY_CRITICAL;
        case THERMAL_TRIP_PASSIVE:
            return THERMAL_SEVERITY_WARNING;
        case THERMAL_TRIP_ACTIVE:
            return THERMAL_SEVERITY_NORMAL;
        default:
            return THERMAL_SEVERITY_NORMAL;
    }
}

/* ============================================================
 * Frequency Management Helpers
 * ============================================================ */

/* Convert frequency to MHz */
static __always_inline __u32 thermal_khz_to_mhz(__u32 freq_khz)
{
    return freq_khz / 1000;
}

/* Convert MHz to kHz */
static __always_inline __u32 thermal_mhz_to_khz(__u32 freq_mhz)
{
    return freq_mhz * 1000;
}

/* Calculate frequency as percentage of maximum */
static __always_inline __u32 thermal_freq_to_pct(__u32 freq_khz, __u32 max_freq_khz)
{
    if (max_freq_khz == 0) {
        return 0;
    }
    return (freq_khz * 100) / max_freq_khz;
}

/* ============================================================
 * Sampling Configuration
 * ============================================================ */

/* Sample rate for frequency changes (reduce noise from frequent changes) */
#define THERMAL_FREQ_SAMPLE_RATE 10

/* Check if frequency change should be sampled */
static __always_inline bool thermal_should_sample_freq_change(__u32 cpu_id)
{
    /* Sample based on CPU ID to maintain consistency */
    return (cpu_id % THERMAL_FREQ_SAMPLE_RATE) == 0;
}

/* Always sample thermal zone trips (important events) */
static __always_inline bool thermal_should_sample_zone_trip(__u32 zone_id)
{
    return true;
}

/* ============================================================
 * Event Correlation
 * ============================================================ */

/* Generate correlation ID for thermal event */
static __always_inline __u32 thermal_generate_correlation_id(__u32 cpu_or_zone_id, __u64 timestamp_ns)
{
    /* Simple hash combining ID and timestamp */
    return (__u32)((cpu_or_zone_id * 31) + (timestamp_ns & 0xFFFFFFFF));
}

#endif /* __BPF__ */

/* ============================================================
 * Constants for Userspace
 * ============================================================ */

/* Temperature thresholds for alerting (Celsius) */
#define THERMAL_ALERT_TEMP_WARNING_C   80
#define THERMAL_ALERT_TEMP_CRITICAL_C  90
#define THERMAL_ALERT_TEMP_EMERGENCY_C 95

/* Frequency change threshold for alerting (percentage) */
#define THERMAL_ALERT_FREQ_DROP_PCT 20

/* Expected thermal events per second (varies by system) */
#define THERMAL_EXPECTED_EVENTS_PER_SEC 100

/* Trip point type names for userspace */
#ifndef __BPF__
static inline const char *thermal_trip_type_to_string(__u8 trip_type)
{
    switch (trip_type) {
        case THERMAL_TRIP_ACTIVE:   return "ACTIVE";
        case THERMAL_TRIP_PASSIVE:  return "PASSIVE";
        case THERMAL_TRIP_HOT:      return "HOT";
        case THERMAL_TRIP_CRITICAL: return "CRITICAL";
        default:                    return "UNKNOWN";
    }
}

static inline const char *thermal_severity_to_string(int severity)
{
    switch (severity) {
        case 0: return "NORMAL";
        case 1: return "WARNING";
        case 2: return "CRITICAL";
        case 3: return "EMERGENCY";
        default: return "UNKNOWN";
    }
}
#endif

#endif /* TIER1_THERMAL_BPF_H */
