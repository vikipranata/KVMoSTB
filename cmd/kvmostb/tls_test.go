package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func leaf(t *testing.T, cfg *tls.Config) *x509.Certificate {
	t.Helper()
	if cfg == nil || len(cfg.Certificates) != 1 {
		t.Fatal("want one certificate")
	}
	c, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTLSDisabled(t *testing.T) {
	for _, v := range []string{"", "false", "0"} {
		cfg, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": v}), t.TempDir())
		if cfg != nil || err != nil {
			t.Fatalf("TLS_ENABLED=%q: cfg=%v err=%v", v, cfg, err)
		}
	}
}

func TestTLSSelfSigned(t *testing.T) {
	dir := t.TempDir()
	env := envMap(map[string]string{"TLS_ENABLED": "true"})
	cfg, src, err := tlsConfig(env, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := leaf(t, cfg)
	if len(c.DNSNames) != 1 || c.DNSNames[0] != "kvmostb.local" {
		t.Fatalf("DNSNames = %v", c.DNSNames)
	}
	if years := c.NotAfter.Sub(c.NotBefore).Hours() / 24 / 365; years < 9.9 {
		t.Fatalf("validity %.1f years", years)
	}
	if !strings.HasPrefix(src, "self-signed") || cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("src=%q min=%x", src, cfg.MinVersion)
	}
	if fi, err := os.Stat(filepath.Join(dir, "key.pem")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key.pem: %v %v", fi, err)
	}

	again, _, err := tlsConfig(env, dir)
	if err != nil || leaf(t, again).SerialNumber.Cmp(c.SerialNumber) != 0 {
		t.Fatal("self-signed certificate should be reused, not regenerated")
	}
}

func TestTLSCustomWins(t *testing.T) {
	selfDir, customDir := t.TempDir(), t.TempDir()
	self, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": "1"}), selfDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": "yes"}), customDir); err != nil {
		t.Fatal(err)
	}
	cfg, src, err := tlsConfig(envMap(map[string]string{
		"TLS_ENABLED":   "true",
		"TLS_CERT_PATH": filepath.Join(customDir, "cert.pem"),
		"TLS_KEY_PATH":  filepath.Join(customDir, "key.pem"),
	}), selfDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(src, "custom") || leaf(t, cfg).SerialNumber.Cmp(leaf(t, self).SerialNumber) == 0 {
		t.Fatalf("custom pair not used: %s", src)
	}
}

func TestTLSHalfConfigured(t *testing.T) {
	_, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": "true", "TLS_CERT_PATH": "/x.pem"}), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "TLS_CERT_PATH") || !strings.Contains(err.Error(), "TLS_KEY_PATH") {
		t.Fatalf("err = %v", err)
	}
}

func TestTLSCorruptPairKept(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	os.WriteFile(cert, []byte("garbage"), 0o644)
	os.WriteFile(filepath.Join(dir, "key.pem"), []byte("garbage"), 0o600)
	before, _ := os.Stat(cert)
	time.Sleep(10 * time.Millisecond)

	_, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": "true"}), dir)
	if err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.Stat(cert)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("corrupt certificate was overwritten")
	}
}

func TestDualListenerRedirectsPlainHTTP(t *testing.T) {
	cfg, _, err := tlsConfig(envMap(map[string]string{"TLS_ENABLED": "true"}), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: redirectPlain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "secure")
	}))}
	go srv.Serve(newDualListener(inner, cfg))
	defer srv.Close()
	addr := inner.Addr().String()

	// A client that connects and stays silent must not block anyone else.
	idle, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()

	plain := &http.Client{Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := plain.Get("http://" + addr + "/login?next=%2F")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != "https://"+addr+"/login?next=%2F" {
		t.Fatalf("plain: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	secure := &http.Client{Timeout: 3 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err = secure.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "secure" {
		t.Fatalf("https: %d %q", resp.StatusCode, body)
	}
}
