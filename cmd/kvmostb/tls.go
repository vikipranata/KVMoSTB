package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	tlsStateDir = "/var/lib/kvmostb/tls"
	tlsHostname = "kvmostb.local"
)

// secureCookies marks the session cookie Secure once the server runs HTTPS.
var secureCookies bool

// tlsConfig returns nil when TLS_ENABLED is off. With both TLS_CERT_PATH and
// TLS_KEY_PATH set it loads that pair; otherwise it uses a self-signed pair in
// stateDir, created on first use.
func tlsConfig(getenv func(string) string, stateDir string) (*tls.Config, string, error) {
	switch getenv("TLS_ENABLED") {
	case "true", "1", "yes":
	default:
		return nil, "", nil
	}

	certPath, keyPath := getenv("TLS_CERT_PATH"), getenv("TLS_KEY_PATH")
	source := "custom " + certPath
	switch {
	case certPath != "" && keyPath != "":
	case certPath != "" || keyPath != "":
		return nil, "", errors.New("set both TLS_CERT_PATH and TLS_KEY_PATH, or neither for a self-signed certificate")
	default:
		certPath, keyPath = filepath.Join(stateDir, "cert.pem"), filepath.Join(stateDir, "key.pem")
		source = "self-signed " + certPath
		if _, err := os.Stat(certPath); errors.Is(err, os.ErrNotExist) {
			if err := writeSelfSigned(certPath, keyPath); err != nil {
				return nil, "", fmt.Errorf("create self-signed certificate in %s: %w", stateDir, err)
			}
		}
	}

	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, "", fmt.Errorf("load %s and %s: %w", certPath, keyPath, err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, source, nil
}

func writeSelfSigned(certPath, keyPath string) error {
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: tlsHostname},
		DNSNames:              []string{tlsHostname},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}
