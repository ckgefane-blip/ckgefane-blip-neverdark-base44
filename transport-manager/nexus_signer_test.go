package transportmanager

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"
)

// softSigner mimics the Android Keystore callback: it exposes the public key and
// signs digests, and nothing else.
type softSigner struct{ key *ecdsa.PrivateKey }

func (s softSigner) PublicKeyDER() ([]byte, error) { return x509.MarshalPKIXPublicKey(&s.key.PublicKey) }
func (s softSigner) Sign(d []byte) ([]byte, error) { return ecdsa.SignASN1(rand.Reader, s.key, d) }

func newSoftSigner(t *testing.T) softSigner {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return softSigner{key: k}
}

func testCA(t *testing.T) (*x509.Certificate, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	ca, _ := x509.ParseCertificate(der)
	return ca, priv
}

func issueFromCSR(t *testing.T, ca *x509.Certificate, caKey ed25519.PrivateKey, csrPEM []byte, ip string) []byte {
	t.Helper()
	blk, _ := pem.Decode(csrPEM)
	csr, err := x509.ParseCertificateRequest(blk.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("CSR invalid: %v", err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "dev"}, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	if ip != "" {
		tmpl.IPAddresses = []net.IP{net.ParseIP(ip)}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, csr.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestNexusKeystoreSignerCSRAndMutualTLS(t *testing.T) {
	signer := newSoftSigner(t)
	ca, caKey := testCA(t)

	csr, err := NexusCreateCSR(signer, "nexus-device")
	if err != nil {
		t.Fatal(err)
	}
	certPEM := issueFromCSR(t, ca, caKey, csr, "198.51.100.9")
	cred, prefix, err := nexusCredential(signer, certPEM)
	if err != nil {
		t.Fatal(err)
	}
	if prefix.String() != "198.51.100.9/32" {
		t.Fatalf("tunnel prefix = %s", prefix)
	}

	// Real TLS 1.3 mutual handshake where the client signs through the callback only.
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	srvPub, srvPriv, _ := ed25519.GenerateKey(rand.Reader)
	srvTmpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "gw"}, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	srvDER, _ := x509.CreateCertificate(rand.Reader, srvTmpl, ca, srvPub, caKey)
	srvCert := tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvPriv}

	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() {
		s := tls.Server(a, &tls.Config{Certificates: []tls.Certificate{srvCert}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS13})
		done <- s.Handshake()
	}()
	c := tls.Client(b, &tls.Config{RootCAs: roots, ServerName: "localhost", Certificates: []tls.Certificate{cred}, MinVersion: tls.VersionTLS13})
	if err := c.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	_ = sha256.Sum256(nil)
}

func TestNexusCredentialRejectsWrongKeyAndMissingAddress(t *testing.T) {
	signer, other := newSoftSigner(t), newSoftSigner(t)
	ca, caKey := testCA(t)
	csr, _ := NexusCreateCSR(signer, "d")
	if _, _, err := nexusCredential(other, issueFromCSR(t, ca, caKey, csr, "198.51.100.9")); err == nil {
		t.Fatal("certificate for a different key must be rejected")
	}
	if _, _, err := nexusCredential(signer, issueFromCSR(t, ca, caKey, csr, "")); err == nil {
		t.Fatal("certificate without a tunnel address must be rejected")
	}
}
