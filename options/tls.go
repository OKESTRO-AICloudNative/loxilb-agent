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

package options

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
)

// BuildTLSConfig is the SINGLE TLS-config-load site (Phase 6 SEC-01 D-22). It
// translates Options.TLS into *tls.Config; nil return signals plaintext
// mode (D-19 backward compat). Validates cert/key actually load — catches
// malformed PEM that the Phase 5 D-09 file-existence validators miss.
//
// Defense layers (in order):
//  1. Enabled=false short-circuit (plaintext mode signal — return (nil, nil)).
//  2. Cross-field re-check (defense in depth even if Validate ran).
//  3. tls.LoadX509KeyPair — catches malformed PEM at config-load time.
//  4. ClientAuth tier (D-09 + D-Discretion): NoClientCert by default;
//     RequireAndVerifyClientCert when RequireClientCert=true. Skip the
//     VerifyClientCertIfGiven middle tier — keep on/off semantic clean.
//  5. CA pool from PEM via x509.NewCertPool().AppendCertsFromPEM — catches
//     bundles with no valid PEM blocks.
//
// MinVersion = tls.VersionTLS12 (D-Discretion) — broad client compat;
// Go default cipher suites prefer TLS 1.3 when client supports it.
func BuildTLSConfig(t TLSConfig) (*tls.Config, error) {
	if !t.Enabled {
		return nil, nil
	}
	if t.CertPath == "" || t.KeyPath == "" {
		return nil, fmt.Errorf("tls.enabled=true requires tls.cert_path AND tls.key_path")
	}
	serverCert, err := tls.LoadX509KeyPair(t.CertPath, t.KeyPath)
	if err != nil {
		return nil, fmt.Errorf("load server cert/key: %w", err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.NoClientCert,
	}
	if t.RequireClientCert {
		if t.CAPath == "" {
			return nil, fmt.Errorf("tls.require_client_cert=true requires tls.ca_path")
		}
		caBytes, err := os.ReadFile(t.CAPath)
		if err != nil {
			return nil, fmt.Errorf("read CA bundle: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caBytes) {
			return nil, fmt.Errorf("parse CA bundle: no valid PEM blocks in %s", t.CAPath)
		}
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pool
	}
	return cfg, nil
}
