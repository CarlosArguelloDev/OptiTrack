package main

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureSelfSignedCert(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "certs", "optitrack.crt")
	keyPath := filepath.Join(dir, "certs", "optitrack.key")

	if err := ensureSelfSignedCert(certPath, keyPath); err != nil {
		t.Fatalf("ensureSelfSignedCert failed: %v", err)
	}

	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatalf("LoadX509KeyPair failed: %v", err)
	}
	if len(pair.Certificate) == 0 {
		t.Fatalf("expected non-empty certificate chain")
	}

	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatalf("ParseCertificate failed: %v", err)
	}

	hasLocalhost := false
	for _, dns := range leaf.DNSNames {
		if dns == "localhost" {
			hasLocalhost = true
			break
		}
	}
	if !hasLocalhost {
		t.Fatalf("expected DNSNames to include localhost, got %v", leaf.DNSNames)
	}

	hasLoopback := false
	wantIP := net.ParseIP("127.0.0.1")
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(wantIP) {
			hasLoopback = true
			break
		}
	}
	if !hasLoopback {
		t.Fatalf("expected IPAddresses to include 127.0.0.1, got %v", leaf.IPAddresses)
	}

	// Verify second call does not overwrite existing files
	origCert, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureSelfSignedCert(certPath, keyPath); err != nil {
		t.Fatalf("second ensureSelfSignedCert failed: %v", err)
	}
	afterCert, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(origCert) != string(afterCert) {
		t.Fatalf("expected existing certificate not to be overwritten")
	}
}
