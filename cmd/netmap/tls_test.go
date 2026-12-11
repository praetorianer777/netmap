package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/api"
	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/req"
)

// writeTestCertificate writes a self-signed certificate for 127.0.0.1 and
// its key to dir and returns their paths and the pool that trusts it.
func writeTestCertificate(t *testing.T, dir string) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "netmap test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, pool
}

func TestServesOnlyHTTPSWithCertificate(t *testing.T) {
	req.Verifies(t, "NETMAP-R112")
	dataDir := t.TempDir()
	if err := auth.AddUser(dataDir, "alice", []byte("correct horse battery")); err != nil {
		t.Fatal(err)
	}
	certFile, keyFile, pool := writeTestCertificate(t, t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--listen", "0.0.0.0:0", "--data-dir", dataDir, "--tls-cert", certFile, "--tls-key", keyFile}, pw)
		pw.Close()
	}()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		t.Fatalf("reading startup line: %v (run: %v)", err, <-done)
	}
	go io.Copy(io.Discard, pr)
	listened := strings.TrimSpace(strings.TrimPrefix(line, "netmap listening on "))
	if !strings.HasPrefix(listened, "https://") {
		t.Errorf("startup line %q, want an https address", line)
	}
	_, port, err := net.SplitHostPort(strings.TrimPrefix(listened, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort("127.0.0.1", port)

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	for _, path := range []string{"/", "/healthz"} {
		resp, err := client.Get("https://" + addr + path)
		if err != nil {
			t.Fatalf("GET https %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET https %s = %d, want 200", path, resp.StatusCode)
		}
	}

	resp, err := client.Post("https://"+addr+api.Prefix+"/session", "application/json",
		strings.NewReader(`{"name":"alice","password":"correct horse battery"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sign-in over https = %d, want 200", resp.StatusCode)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == api.SessionCookie {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Errorf("session cookie over https = %+v, want it Secure and HttpOnly", session)
	}

	for _, path := range []string{"/", "/healthz", api.Prefix + "/graph"} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 400 || strings.Contains(string(body), "<html") || strings.Contains(string(body), "ok") {
			t.Errorf("GET plain http %s = %d %q, want it refused", path, resp.StatusCode, body)
		}
	}

	client.CloseIdleConnections()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run after cancel: %v", err)
		}
	case <-time.After(shutdownTimeout + 5*time.Second):
		t.Fatal("run did not return after cancel")
	}
}

func TestTLSFlagsGoTogether(t *testing.T) {
	for _, args := range [][]string{{"--tls-cert", "cert.pem"}, {"--tls-key", "key.pem"}} {
		if _, err := parseFlags(args, io.Discard); err == nil {
			t.Errorf("parseFlags(%q) succeeded", args)
		}
	}
	dir := t.TempDir()
	certFile, _, _ := writeTestCertificate(t, dir)
	err := run(context.Background(), []string{"--listen", "127.0.0.1:0", "--data-dir", t.TempDir(), "--tls-cert", certFile, "--tls-key", certFile}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "TLS certificate") {
		t.Errorf("run with a certificate as its own key: %v, want a TLS certificate error", err)
	}
}
