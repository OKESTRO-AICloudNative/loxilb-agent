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
	"testing"
)

// Wave 0 (Plan 06-01) scaffolds for PROD-02 (CONTEXT.md D-25).
// Un-gated by Plan 06-02 (PROD-02 health endpoints) — that plan adds
// handlers.go with Liveness()/Readiness() factories and replaces these
// t.Skip calls with httptest-driven assertions.

func TestHealthzAlwaysReturns200(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-02 (PROD-02 health endpoints)")
}

func TestReadyzReturns503BeforeFirstTick(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-02 (PROD-02 health endpoints)")
}

func TestReadyzReturns200AfterFirstTick(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-02 (PROD-02 health endpoints)")
}

func TestReadyzFlipsTo503OnShutdown(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-02 (PROD-02 health endpoints)")
}
