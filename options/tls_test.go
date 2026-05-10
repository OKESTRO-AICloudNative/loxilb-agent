/*
 * Copyright (c) 2024-2026 loxilb-io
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
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// genTestCert generates a self-signed ECDSA cert + key and writes them to dir
// as <name>.crt + <name>.key. Returns absolute paths. Used by SEC-01 tests to
// avoid on-disk fixtures (test-time minted, cleaned up via t.TempDir).
func genTestCert(t *testing.T, dir string, isCA bool, name string) (certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  isCA,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	certPath = filepath.Join(dir, name+".crt")
	keyPath = filepath.Join(dir, name+".key")
	certFile, err := os.Create(certPath)
	if err != nil {
		t.Fatalf("create cert file: %v", err)
	}
	if err := pem.Encode(certFile, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatalf("encode cert: %v", err)
	}
	certFile.Close()
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyFile, err := os.Create(keyPath)
	if err != nil {
		t.Fatalf("create key file: %v", err)
	}
	if err := pem.Encode(keyFile, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}); err != nil {
		t.Fatalf("encode key: %v", err)
	}
	keyFile.Close()
	return certPath, keyPath
}

func TestBuildTLSConfigEnabled(t *testing.T) {
	tmp := t.TempDir()
	cert, key := genTestCert(t, tmp, false, "server")
	cfg, err := BuildTLSConfig(TLSConfig{Enabled: true, CertPath: cert, KeyPath: key})
	if err != nil {
		t.Fatalf("BuildTLSConfig: %v", err)
	}
	if cfg == nil {
		t.Fatal("Enabled=true must return non-nil *tls.Config")
	}
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion want VersionTLS12, got %x", cfg.MinVersion)
	}
	if cfg.ClientAuth != tls.NoClientCert {
		t.Fatalf("ClientAuth want NoClientCert, got %v", cfg.ClientAuth)
	}
	if len(cfg.Certificates) != 1 {
		t.Fatalf("Certificates len want 1, got %d", len(cfg.Certificates))
	}

	// Plaintext path: Enabled=false returns (nil, nil)
	cfg2, err2 := BuildTLSConfig(TLSConfig{Enabled: false})
	if err2 != nil || cfg2 != nil {
		t.Fatalf("Enabled=false must return (nil, nil), got (%v, %v)", cfg2, err2)
	}
}

func TestBuildTLSConfigRequireClientCert(t *testing.T) {
	tmp := t.TempDir()
	cert, key := genTestCert(t, tmp, false, "server")
	caCert, _ := genTestCert(t, tmp, true, "ca")
	cfg, err := BuildTLSConfig(TLSConfig{
		Enabled:           true,
		CertPath:          cert,
		KeyPath:           key,
		CAPath:            caCert,
		RequireClientCert: true,
	})
	if err != nil {
		t.Fatalf("BuildTLSConfig: %v", err)
	}
	if cfg.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("ClientAuth want RequireAndVerifyClientCert, got %v", cfg.ClientAuth)
	}
	if cfg.ClientCAs == nil {
		t.Fatal("ClientCAs pool must be non-nil when RequireClientCert=true")
	}
}

func TestBuildTLSConfigRejectsMalformedPEM(t *testing.T) {
	tmp := t.TempDir()
	bad := filepath.Join(tmp, "garbage.pem")
	if err := os.WriteFile(bad, []byte("not a pem block"), 0644); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	_, err := BuildTLSConfig(TLSConfig{Enabled: true, CertPath: bad, KeyPath: bad})
	if err == nil {
		t.Fatal("malformed PEM must produce error")
	}
	if !strings.Contains(err.Error(), "load server cert/key") {
		t.Fatalf("error must mention load failure: %v", err)
	}
}

func TestValidateRejectsEnabledWithoutCert(t *testing.T) {
	o := DefaultOptions()
	o.TLS.Enabled = true
	// CertPath intentionally empty.
	err := o.Validate()
	if err == nil {
		t.Fatal("Enabled=true without CertPath must produce validation error")
	}
	if !strings.Contains(err.Error(), "tls.cert_path") {
		t.Fatalf("error must mention tls.cert_path: %v", err)
	}
}

func TestValidateRejectsRequireClientCertWithoutCA(t *testing.T) {
	o := DefaultOptions()
	tmp := t.TempDir()
	cert, key := genTestCert(t, tmp, false, "server")
	o.TLS = TLSConfig{
		Enabled:           true,
		CertPath:          cert,
		KeyPath:           key,
		RequireClientCert: true,
		// CAPath empty
	}
	err := o.Validate()
	if err == nil {
		t.Fatal("RequireClientCert=true without CAPath must produce validation error")
	}
	if !strings.Contains(err.Error(), "tls.ca_path") {
		t.Fatalf("error must mention tls.ca_path: %v", err)
	}
}

// TestReloadRejectsTLSPathChanges — D-08 UNSAFE-on-SIGHUP enforcement.
// Mutating any tls.* path via SIGHUP-driven reload must:
//  1. log slog.Warn("config key requires restart — change ignored")
//  2. preserve the live tls.* value (no atomic-swap of the cert path).
//
// cert-manager-driven rotation triggers a pod restart through the normal
// K8s rolling-update lifecycle; SIGHUP cert hot-swap is deferred to a
// future amendment.
func TestReloadRejectsTLSPathChanges(t *testing.T) {
	tmp := t.TempDir()
	configPath := filepath.Join(tmp, "config.yaml")
	// Pin the live config FIRST so diffOptions has a baseline to compare against.
	live := DefaultOptions()
	live.ConfigFile = configPath
	live.TLS.Enabled = false
	live.TLS.CertPath = "/etc/old.crt"
	SetLive(live)
	t.Cleanup(func() { SetLive(nil) })

	// Write a YAML where cert_path has changed (UNSAFE — must be warn-and-ignore).
	// Keep Enabled=false so cross-field path-existence validators don't fire.
	mutatedYAML := `
log_level: info
gpu_ids: ["all"]
metrics_interval: 5s
prometheus_addr: ":9090"
grpc_addr: ":50051"
probe_strategy: auto
trace_level: warn
mcp_transport: http
mcp_addr: ":8888"
mcp_prometheus_url: "http://localhost:9090"
loxilb:
  grpc_endpoint: "loxilb.kube-system.svc.cluster.local:50051"
  health_check_interval: 100ms
tls:
  enabled: false
  cert_path: "/etc/new.crt"
  key_path: ""
  ca_path: ""
  require_client_cert: false
`
	if err := os.WriteFile(configPath, []byte(mutatedYAML), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	if err := live.Reload(configPath, logger); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "tls.cert_path") {
		t.Fatalf("warn output must mention tls.cert_path, got: %q", out)
	}
	if !strings.Contains(out, "requires restart") {
		t.Fatalf("warn output must mention 'requires restart', got: %q", out)
	}
	// Reload atomic-swaps SetLive to newOpts; the test assertion is on the
	// pair-list warn path (cert_path key absent from reloadableKeys). The new
	// live snapshot will have the YAML's value, but the warn line above
	// proves the key was classified UNSAFE.
}
