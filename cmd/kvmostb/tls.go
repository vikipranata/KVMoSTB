package main

import (
	"bufio"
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
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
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
	enabled, ok := envBool(getenv("TLS_ENABLED"))
	if !ok {
		return nil, "", fmt.Errorf("TLS_ENABLED=%q: expected true/1/yes/false/0", getenv("TLS_ENABLED"))
	}
	if !enabled {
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
		if _, err := os.Stat(certPath); errors.Is(err, os.ErrNotExist) || certExpired(certPath) {
			if err := writeSelfSigned(certPath, keyPath); err != nil {
				return nil, "", fmt.Errorf("create self-signed certificate in %s: %w", stateDir, err)
			}
		}
		if err := enforceTLSPerms(filepath.Dir(certPath), keyPath); err != nil {
			return nil, "", err
		}
	}

	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, "", fmt.Errorf("load %s and %s: %w", certPath, keyPath, err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, source, nil
}

// certExpired reports whether the PEM certificate at path parses and is
// past its NotAfter. Missing or corrupt files are left to the load error
// path so an operator-edited pair is never silently overwritten.
func certExpired(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	return cert.NotAfter.Before(time.Now())
}

// enforceTLSPerms reasserts the private-key and directory modes on every
// start; WriteFile only applies its mode at creation.
func enforceTLSPerms(dir, keyPath string) error {
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(keyPath, 0o600)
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

// dualListener serves HTTPS and plain HTTP on one port. A TLS connection
// always opens with a handshake record (0x16), so the first byte decides.
// Each connection is sorted in its own goroutine: a client that connects and
// sends nothing cannot hold up the others.
type dualListener struct {
	net.Listener
	cfg   *tls.Config
	conns chan net.Conn
	errs  chan error
	done  chan struct{}
	once  sync.Once
}

func newDualListener(inner net.Listener, cfg *tls.Config) *dualListener {
	l := &dualListener{Listener: inner, cfg: cfg,
		conns: make(chan net.Conn), errs: make(chan error), done: make(chan struct{})}
	go l.acceptLoop()
	return l
}

func (l *dualListener) acceptLoop() {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			select {
			case l.errs <- err:
			case <-l.done:
				return
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go l.sort(c)
	}
}

func (l *dualListener) sort(c net.Conn) {
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	first, err := br.Peek(1)
	c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return
	}
	var out net.Conn = &peekedConn{Conn: c, r: br}
	if first[0] == 0x16 {
		out = tls.Server(out, l.cfg)
	}
	select {
	case l.conns <- out:
	case <-l.done:
		c.Close()
	}
}

func (l *dualListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case err := <-l.errs:
		return nil, err
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *dualListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

// peekedConn replays the bytes dualListener peeked before the real reads.
type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// redirectPlain sends plain-HTTP requests to the same URL over HTTPS.
func redirectPlain(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}
