package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// startGeminiServer serves body for every request on a local TLS listener.
func startGeminiServer(t *testing.T, body string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				bufio.NewReader(c).ReadString('\n')
				fmt.Fprintf(c, "20 text/plain\r\n%s", body)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func buildGemget(t *testing.T) string {
	t.Helper()
	bin := t.TempDir() + "/gemget"
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return bin
}

func TestMaxSizeAppliesToStdout(t *testing.T) {
	addr := startGeminiServer(t, strings.Repeat("x", 100))
	bin := buildGemget(t)

	cmd := exec.Command(bin, "-i", "-o", "-", "-m", "10", "gemini://"+addr+"/big.txt")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatalf("expected non-zero exit when stdout response exceeds --max-size; stdout=%d bytes, stderr=%q", stdout.Len(), stderr.String())
	}
	if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() == 0 {
		t.Fatalf("unexpected error: %v", err)
	}
	if stdout.Len() > 10 {
		t.Errorf("stdout has %d bytes, want at most the 10 byte limit", stdout.Len())
	}
	if !strings.Contains(stderr.String(), "larger than max size limit") {
		t.Errorf("stderr = %q, want an info about the max size limit", stderr.String())
	}
}

func TestMaxSizeStdoutWithinLimit(t *testing.T) {
	body := strings.Repeat("y", 8)
	addr := startGeminiServer(t, body)
	bin := buildGemget(t)

	cmd := exec.Command(bin, "-i", "-o", "-", "-m", "10", "gemini://"+addr+"/small.txt")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("expected success for a response within the limit: %v, stderr=%q", err, stderr.String())
	}
	if stdout.String() != body {
		t.Errorf("stdout = %q, want %q", stdout.String(), body)
	}
	_ = os.Stderr
}
