package transportmanager

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"net/netip"
)

// NexusSigner is implemented by the Android layer on top of the hardware-backed
// Android Keystore. The private key never crosses into Go: Go only receives the
// public key and asks Keystore to sign TLS and CSR digests.
type NexusSigner interface {
	// PublicKeyDER returns the PKIX (SubjectPublicKeyInfo) encoding of an
	// ECDSA P-256 public key.
	PublicKeyDER() ([]byte, error)
	// Sign signs an already-hashed digest and returns an ASN.1 DER ECDSA signature.
	Sign(digest []byte) ([]byte, error)
}

type signerAdapter struct {
	signer NexusSigner
	pub    *ecdsa.PublicKey
}

func newSignerAdapter(s NexusSigner) (*signerAdapter, error) {
	if s == nil {
		return nil, errors.New("NEXUS signer is required")
	}
	der, err := s.PublicKeyDER()
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("NEXUS signer public key is not valid PKIX")
	}
	pub, ok := parsed.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, errors.New("NEXUS signer key must be ECDSA P-256")
	}
	return &signerAdapter{signer: s, pub: pub}, nil
}

func (a *signerAdapter) Public() crypto.PublicKey { return a.pub }

func (a *signerAdapter) Sign(_ io.Reader, digest []byte, _ crypto.SignerOpts) ([]byte, error) {
	return a.signer.Sign(digest)
}

// NexusCreateCSR builds a PEM certificate signing request for the device key.
func NexusCreateCSR(signer NexusSigner, commonName string) ([]byte, error) {
	adapter, err := newSignerAdapter(signer)
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:            pkix.Name{CommonName: commonName},
		SignatureAlgorithm: x509.ECDSAWithSHA256,
	}, adapter)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}), nil
}

// nexusCredential pairs an issued certificate with the Keystore-backed signer.
// It also returns the tunnel address embedded in the certificate.
func nexusCredential(signer NexusSigner, certPEM []byte) (tls.Certificate, netip.Prefix, error) {
	adapter, err := newSignerAdapter(signer)
	if err != nil {
		return tls.Certificate{}, netip.Prefix{}, err
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return tls.Certificate{}, netip.Prefix{}, errors.New("invalid NEXUS device certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return tls.Certificate{}, netip.Prefix{}, err
	}
	certPub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !certPub.Equal(adapter.pub) {
		return tls.Certificate{}, netip.Prefix{}, errors.New("NEXUS certificate does not match the device key")
	}
	if len(leaf.IPAddresses) != 1 {
		return tls.Certificate{}, netip.Prefix{}, errors.New("NEXUS certificate must carry exactly one tunnel address")
	}
	addr, ok := netip.AddrFromSlice(leaf.IPAddresses[0])
	if !ok {
		return tls.Certificate{}, netip.Prefix{}, errors.New("invalid tunnel address in certificate")
	}
	addr = addr.Unmap()
	return tls.Certificate{Certificate: [][]byte{block.Bytes}, PrivateKey: adapter, Leaf: leaf},
		netip.PrefixFrom(addr, addr.BitLen()), nil
}
