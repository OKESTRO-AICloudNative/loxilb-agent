/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 */

package healthz

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// PROD-02 D-01 / D-02 / D-21: stdlib-only assertions exercising the
// Liveness() and Readiness() handler factories. Un-gated by Plan 06-02.

func TestHealthzAlwaysReturns200(t *testing.T) {
	h := Liveness()

	// Case A: both flags false (boot, before any tick).
	{
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("Liveness with flags(false,false): want 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "OK") {
			t.Fatalf("Liveness body must contain 'OK', got %q", rec.Body.String())
		}
	}

	// Case B: simulate post-tick + lame-duck. Liveness must still be 200 so
	// kubelet keeps the pod alive while /readyz=503 drains traffic — they
	// coexist by design. The atomic.Bool flags here only document intent;
	// Liveness ignores them.
	{
		var ready, shut atomic.Bool
		ready.Store(true)
		shut.Store(true)
		// Touch the flags so the compiler keeps them — sync/atomic.Bool has
		// noCopy so we can't use `_ = ready`. A Load() is the cheap way.
		_ = ready.Load()
		_ = shut.Load()
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("Liveness with flags(true,true): want 200, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "OK") {
			t.Fatalf("Liveness body must contain 'OK', got %q", rec.Body.String())
		}
	}
}

func TestReadyzReturns503BeforeFirstTick(t *testing.T) {
	var ready, shut atomic.Bool
	h := Readiness(&ready, &shut)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 before first tick, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not ready") {
		t.Fatalf("body %q must contain 'not ready'", rec.Body.String())
	}
}

func TestReadyzReturns200AfterFirstTick(t *testing.T) {
	var ready, shut atomic.Bool
	ready.Store(true) // simulates collectAndProcess defer flip
	h := Readiness(&ready, &shut)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200 after first tick, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ready") {
		t.Fatalf("body %q must contain 'ready'", rec.Body.String())
	}
	// Sanity: it must NOT contain the negative-form prefix.
	if strings.Contains(rec.Body.String(), "not ready") {
		t.Fatalf("body %q must NOT contain 'not ready'", rec.Body.String())
	}
}

func TestReadyzFlipsTo503OnShutdown(t *testing.T) {
	var ready, shut atomic.Bool
	ready.Store(true) // post-first-tick steady state
	shut.Store(true)  // SIGTERM has fired, lame-duck precedence applies
	h := Readiness(&ready, &shut)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 once shuttingDown flips, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not ready") {
		t.Fatalf("body %q must contain 'not ready'", rec.Body.String())
	}
}
