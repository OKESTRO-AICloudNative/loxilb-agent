//go:build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package gpumon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// assertJSONSchemaSubset walks a parsed-JSON `golden` tree and asserts that
// `live` carries the same SHAPE: every key present in `golden` must exist in
// `live`, and scalar leaves must share the same reflect.Kind. The walker is
// VALUE-BLIND by contract (Phase 1 D-03; CONTEXT.md D-04) — only field-name
// presence and reflect.Kind match are verified. Extra keys in `live` (not
// present in `golden`) are TOLERATED (additive-tolerant), which lets the gRPC
// server evolve forward without breaking the contract.
//
// Recursion rules (RESEARCH.md §Pattern 3):
//   - map vs non-map at the same path -> error.
//   - For each key K in golden map: K MUST exist in live map; recurse on
//     golden[K], live[K]. Additive keys in `live` are not constraints.
//   - slice vs non-slice at the same path -> error.
//   - Both slices: if golden is empty (or live is empty), accept; else recurse
//     on golden[0] vs live[0] (representative shape).
//   - nil golden: accept (no constraint).
//   - Otherwise (scalar): compare reflect.TypeOf(golden).Kind() to
//     reflect.TypeOf(live).Kind(); mismatch returns a path-prefixed error.
//     NEVER compare values (Pitfall 4 protection).
//
// `path` is the JSON-pointer-style accumulator ($, $.devices, $.devices[0].name).
// Returned errors include the path prefix so contract drift is debuggable.
func assertJSONSchemaSubset(path string, golden, live interface{}) error {
	switch g := golden.(type) {
	case map[string]interface{}:
		l, ok := live.(map[string]interface{})
		if !ok {
			return fmt.Errorf("%s: kind mismatch (golden=map live=%T)", path, live)
		}
		for k, gv := range g {
			lv, exists := l[k]
			if !exists {
				return fmt.Errorf("%s.%s: missing in live response", path, k)
			}
			if err := assertJSONSchemaSubset(path+"."+k, gv, lv); err != nil {
				return err
			}
		}
		return nil
	case []interface{}:
		l, ok := live.([]interface{})
		if !ok {
			return fmt.Errorf("%s: kind mismatch (golden=slice live=%T)", path, live)
		}
		if len(g) == 0 || len(l) == 0 {
			return nil
		}
		return assertJSONSchemaSubset(path+"[0]", g[0], l[0])
	case nil:
		return nil
	default:
		if reflect.TypeOf(golden).Kind() != reflect.TypeOf(live).Kind() {
			return fmt.Errorf("%s: type mismatch (golden=%T live=%T)", path, golden, live)
		}
		return nil
	}
}

// =====================================================================
// Walker unit tests (Task 1) — pin the walker's correctness contract
// BEFORE the replay tests apply it to real fixtures.
// =====================================================================

// TestAssertJSONSchemaSubset_Mismatch — golden=float64, live=string at the
// same scalar path; the walker MUST return a path-prefixed error.
func TestAssertJSONSchemaSubset_Mismatch(t *testing.T) {
	var golden interface{} = float64(0)
	var live interface{} = "oops"
	err := assertJSONSchemaSubset("$", golden, live)
	require.Error(t, err, "scalar Kind mismatch must fail")
	require.Contains(t, err.Error(), "$", "error must carry the path prefix")
}

// TestAssertJSONSchemaSubset_Additive — golden map has key "a"; live map has
// keys "a" AND "b". The walker is additive-tolerant: extra keys in `live`
// (not in `golden`) MUST NOT cause failure. This is the forward-compat lever
// that lets pkg/gpumon/grpc.go evolve without breaking loxilb.
func TestAssertJSONSchemaSubset_Additive(t *testing.T) {
	golden := map[string]interface{}{
		"a": float64(1),
	}
	live := map[string]interface{}{
		"a": float64(2),
		"b": "extra-field-allowed",
	}
	require.NoError(t, assertJSONSchemaSubset("$", golden, live),
		"extra keys in live (not in golden) must be tolerated")
}

// TestAssertJSONSchemaSubset_MissingKey — golden map has key "a"; live map
// has key "b" but NOT "a". The walker MUST fail with a path-prefixed error
// pointing at the missing key. This pins the Phase 8 D-12 invariant: no PR
// may remove a field from the gRPC response without an explicit contract update.
func TestAssertJSONSchemaSubset_MissingKey(t *testing.T) {
	golden := map[string]interface{}{
		"a": float64(1),
	}
	live := map[string]interface{}{
		"b": float64(2),
	}
	err := assertJSONSchemaSubset("$", golden, live)
	require.Error(t, err, "missing golden key must fail")
	require.Contains(t, err.Error(), "a", "error must name the missing key")
}

// TestAssertJSONSchemaSubset_Tolerance — golden=float64(0.0), live=float64(999.0).
// Walker MUST return nil because Kinds match (reflect.Float64 == reflect.Float64);
// values are NEVER compared (RESEARCH.md Pitfall 4). If a future "improvement"
// makes the walker value-compare, this test fails immediately.
func TestAssertJSONSchemaSubset_Tolerance(t *testing.T) {
	var golden interface{} = float64(0.0)
	var live interface{} = float64(999.0)
	require.NoError(t, assertJSONSchemaSubset("$", golden, live),
		"matching Kinds with differing values must pass (value-blind contract)")
}

// =====================================================================
// Replay tests (Task 2) — assert the in-process gRPC server's response
// shape against the captured golden JSON via the schema walker. These
// tests pin Phase 8 D-12: pkg/gpumon/grpc.go response shapes are the
// load-bearing contract with loxilb.
// =====================================================================

// TestGoldenReplay_GetEndpointHealth — call GetEndpointHealth on the
// in-process gRPC server with a zero-value GPUMonitor (same SUT as the
// capture-side TestGoldenFixtures), marshal the response to JSON,
// unmarshal alongside the on-disk fixture, and walk the schemas.
func TestGoldenReplay_GetEndpointHealth(t *testing.T) {
	s := newGRPCServerForTesting(t)
	resp, err := s.GetEndpointHealth(context.Background(), &GPUHealthRequest{})
	require.NoError(t, err, "GetEndpointHealth must not error under zero input")

	liveJSON, err := json.Marshal(resp)
	require.NoError(t, err)
	var live interface{}
	require.NoError(t, json.Unmarshal(liveJSON, &live))

	goldenBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "grpc_GetEndpointHealth.json"))
	require.NoError(t, err, "golden fixture must be readable from repo root")
	var golden interface{}
	require.NoError(t, json.Unmarshal(goldenBytes, &golden))

	require.NoError(t, assertJSONSchemaSubset("$", golden, live),
		"GetEndpointHealth response shape must match the golden contract")
}

// TestGoldenReplay_QueryCapacity — same structure as GetEndpointHealth,
// applied to QueryCapacity. The fixture has three keys (two numeric + one
// slice), so this exercises both the scalar Kind path and the slice path
// of the walker on real production data.
func TestGoldenReplay_QueryCapacity(t *testing.T) {
	s := newGRPCServerForTesting(t)
	resp, err := s.QueryCapacity(context.Background(), &CapacityRequest{})
	require.NoError(t, err, "QueryCapacity must not error under zero input")

	liveJSON, err := json.Marshal(resp)
	require.NoError(t, err)
	var live interface{}
	require.NoError(t, json.Unmarshal(liveJSON, &live))

	goldenBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "grpc_QueryCapacity.json"))
	require.NoError(t, err, "golden fixture must be readable from repo root")
	var golden interface{}
	require.NoError(t, json.Unmarshal(goldenBytes, &golden))

	require.NoError(t, assertJSONSchemaSubset("$", golden, live),
		"QueryCapacity response shape must match the golden contract")
}
