// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newCert makes a new self-signed certificate for 127.0.0.1. Each server in
// the tests gets its own certificate, so one server does not trust another.
func newCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func certPEM(t *testing.T, s *httptest.Server) []byte {
	t.Helper()
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
}

func server(t *testing.T, status int) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__admin/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("ok"))
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{newCert(t)}}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

func addr(s *httptest.Server) string {
	return strings.TrimPrefix(s.URL, "https://")
}

func runDir(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestHealthy(t *testing.T) {
	s := server(t, http.StatusOK)
	if err := check(runDir(t, map[string][]byte{"ca.pem": certPEM(t, s)}), addr(s), false); err != nil {
		t.Fatalf("check: %v", err)
	}
}

// With the TLS front end, ca.pem holds the front end CA first and the
// emulator certificate second.
func TestHealthyFrontEndBundle(t *testing.T) {
	s := server(t, http.StatusOK)
	other := server(t, http.StatusOK)
	bundle := append(certPEM(t, other), certPEM(t, s)...)
	dir := runDir(t, map[string][]byte{"ca.pem": bundle, "tls-ca.pem": certPEM(t, other)})
	if err := check(dir, addr(s), true); err != nil {
		t.Fatalf("check: %v", err)
	}
}

// ca.pem can hold only the emulator leaf certificate, without the CA that
// signed it. The check must trust the leaf directly.
func TestHealthyLeafOnly(t *testing.T) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, leafTmpl, caTmpl, key.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.StartTLS()
	t.Cleanup(s.Close)
	leaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := check(runDir(t, map[string][]byte{"ca.pem": leaf}), addr(s), false); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestUnhealthy(t *testing.T) {
	s := server(t, http.StatusOK)
	bad := server(t, http.StatusServiceUnavailable)
	other := server(t, http.StatusOK)
	cases := []struct {
		name     string
		files    map[string][]byte
		addr     string
		frontEnd bool
		want     string
	}{
		{"no ca.pem", nil, addr(s), false, "not ready"},
		{"empty ca.pem", map[string][]byte{"ca.pem": {}}, addr(s), false, "no certificate"},
		{"wrong certificate", map[string][]byte{"ca.pem": certPEM(t, other)}, addr(s), false, "certificate"},
		{"HTTP 503", map[string][]byte{"ca.pem": certPEM(t, bad)}, addr(bad), false, "HTTP 503"},
		{"front end not ready", map[string][]byte{"ca.pem": certPEM(t, s)}, addr(s), true, "front end is not ready"},
		{"empty tls-ca.pem", map[string][]byte{"ca.pem": certPEM(t, s), "tls-ca.pem": {}}, addr(s), true, "front end is not ready"},
		{"nothing listens", map[string][]byte{"ca.pem": certPEM(t, s)}, "127.0.0.1:1", false, "127.0.0.1:1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := check(runDir(t, c.files), c.addr, c.frontEnd)
			if err == nil {
				t.Fatal("check passed, want an error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not contain %q", err, c.want)
			}
		})
	}
}
