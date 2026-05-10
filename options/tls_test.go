/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package options

import (
	"testing"
)

// Wave 0 (Plan 06-01) scaffolds for SEC-01 (CONTEXT.md D-25).
// Un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS) — that plan adds
// BuildTLSConfig(t TLSConfig) (*tls.Config, error) and the TLSConfig struct
// {Enabled, CertPath, KeyPath, CAPath, RequireClientCert}, then replaces
// these t.Skip calls with crypto/tls-driven assertions.

func TestBuildTLSConfigEnabled(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}

func TestBuildTLSConfigRequireClientCert(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}

func TestBuildTLSConfigRejectsMalformedPEM(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}

func TestValidateRejectsEnabledWithoutCert(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}

func TestValidateRejectsRequireClientCertWithoutCA(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}

func TestReloadRejectsTLSPathChanges(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-08 (SEC-01 grpc TLS/mTLS)")
}
