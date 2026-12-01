package client

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// tlsChildURL tells a copy of the test binary to only send a request to this URL (see
// TestTLS_privateCA).
const tlsChildURL = "COOLIFY_TLS_TEST_URL"

// TestTLS_privateCA: a server with a certificate from a private CA is refused, unless the system
// trusts that CA. Go reads the system's CAs once, so the trusted case runs in a copy of the test
// binary. On Linux, SSL_CERT_FILE names the trusted CAs; on macOS the CA would have to go into the
// keychain, so only the refusal is tested there.
func TestTLS_privateCA(t *testing.T) {
	if url := os.Getenv(tlsChildURL); url != "" {
		project, err := newFaultClient(t, url).GetProject(t.Context(), "p1")
		if err != nil || project.UUID != "p1" {
			t.Fatalf("GetProject = %v, %v; want p1", project, err)
		}
		return
	}

	caPEM, cert := privateCA(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"uuid":"p1"}`))
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes
	srv.StartTLS()
	t.Cleanup(srv.Close)

	// The CA is unknown: the certificate is refused, on every system.
	err := within(t, 10*time.Second, func() error {
		_, err := newFaultClient(t, srv.URL).GetProject(t.Context(), "p1")
		return err
	})
	wantError(t, err, "GET /projects/p1", "certificate")
	var verify *tls.CertificateVerificationError
	if !errors.As(err, &verify) {
		t.Errorf("error = %v, want a *tls.CertificateVerificationError", err)
	}

	if runtime.GOOS != "linux" {
		t.Log("the trusted case needs SSL_CERT_FILE, which only Linux reads")
		return
	}
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTLS_privateCA$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+caFile, tlsChildURL+"="+srv.URL)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestTLS_privateCA") {
		t.Errorf("with the CA in SSL_CERT_FILE: %v\n%s", err, out)
	}
}

// privateCA makes a CA and a certificate for 127.0.0.1 and localhost that it signed. It returns
// the CA in PEM and the server's certificate.
func privateCA(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "coolify-terraform-test-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	if ca, err = x509.ParseCertificate(caDER); err != nil {
		t.Fatal(err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	return caPEM, tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: key}
}
