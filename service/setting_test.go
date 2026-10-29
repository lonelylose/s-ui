package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alireza0/s-ui/database"
)

func generateTestKeyPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generating private key: %v", err)
	}

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	if err != nil {
		t.Fatalf("generating serial number: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"s-ui test"},
		},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("creating certificate: %v", err)
	}

	certPath = filepath.Join(dir, "cert.pem")
	certFile, err := os.Create(certPath)
	if err != nil {
		t.Fatalf("creating cert file: %v", err)
	}
	defer certFile.Close()
	if err := pem.Encode(certFile, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes}); err != nil {
		t.Fatalf("encoding cert pem: %v", err)
	}

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshaling private key: %v", err)
	}
	keyPath = filepath.Join(dir, "key.pem")
	keyFile, err := os.Create(keyPath)
	if err != nil {
		t.Fatalf("creating key file: %v", err)
	}
	defer keyFile.Close()
	if err := pem.Encode(keyFile, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes}); err != nil {
		t.Fatalf("encoding key pem: %v", err)
	}

	return certPath, keyPath
}

func TestSaveTLSKeyPairValidation(t *testing.T) {
	if err := database.InitDB(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	db := database.GetDB()
	s := &SettingService{}

	tmpDir := t.TempDir()
	certPath, keyPath := generateTestKeyPair(t, tmpDir)

	// 1. A valid self-signed pair must be accepted.
	validPayload, err := json.Marshal(map[string]string{
		"webCertFile": certPath,
		"webKeyFile":  keyPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(db, validPayload); err != nil {
		t.Fatalf("expected valid keypair to be accepted, got: %v", err)
	}

	storedCert, err := s.GetCertFile()
	if err != nil {
		t.Fatalf("reading cert: %v", err)
	}
	storedKey, err := s.GetKeyFile()
	if err != nil {
		t.Fatalf("reading key: %v", err)
	}
	if storedCert != certPath || storedKey != keyPath {
		t.Fatalf("stored values mismatch: cert=%q key=%q, want cert=%q key=%q", storedCert, storedKey, certPath, keyPath)
	}

	// 2. An unreadable/nonexistent cert path must be rejected and leave the stored value unchanged.
	badCertPath := filepath.Join(tmpDir, "nonexistent-cert.pem")
	invalidPayload, err := json.Marshal(map[string]string{
		"webCertFile": badCertPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(db, invalidPayload); err == nil {
		t.Fatal("expected Save with nonexistent cert to fail, but got nil")
	}

	afterBadCert, err := s.GetCertFile()
	if err != nil {
		t.Fatalf("reading cert after bad save: %v", err)
	}
	afterBadKey, err := s.GetKeyFile()
	if err != nil {
		t.Fatalf("reading key after bad save: %v", err)
	}
	if afterBadCert != storedCert || afterBadKey != storedKey {
		t.Fatalf("stored values changed after rejected save: cert=%q key=%q, want cert=%q key=%q",
			afterBadCert, afterBadKey, storedCert, storedKey)
	}

	// 3. Clearing both values must be accepted.
	clearPayload, err := json.Marshal(map[string]string{
		"webCertFile": "",
		"webKeyFile":  "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(db, clearPayload); err != nil {
		t.Fatalf("expected clearing both values to be accepted, got: %v", err)
	}

	clearedCert, err := s.GetCertFile()
	if err != nil {
		t.Fatalf("reading cleared cert: %v", err)
	}
	clearedKey, err := s.GetKeyFile()
	if err != nil {
		t.Fatalf("reading cleared key: %v", err)
	}
	if clearedCert != "" || clearedKey != "" {
		t.Fatalf("expected cleared cert/key, got cert=%q key=%q", clearedCert, clearedKey)
	}
}
