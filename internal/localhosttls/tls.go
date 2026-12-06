// Package localhosttls issues an ephemeral TLS identity for the loopback lab.
package localhosttls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"time"
)

type Identity struct {
	Server *tls.Config
	CAPEM  []byte
}

func New(now time.Time) (Identity, error) {
	root, rootKey, err := template(now, "HTTP Server Laboratory local CA")
	if err != nil {
		return Identity{}, err
	}
	root.IsCA = true
	root.MaxPathLenZero = true
	root.KeyUsage = x509.KeyUsageCertSign
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey)
	if err != nil {
		return Identity{}, fmt.Errorf("issue lab trust anchor: %w", err)
	}

	leaf, leafKey, err := template(now, "localhost")
	if err != nil {
		return Identity{}, err
	}
	leaf.KeyUsage = x509.KeyUsageDigitalSignature
	leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	leaf.DNSNames = []string{"localhost"}
	leaf.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, rootKey)
	if err != nil {
		return Identity{}, fmt.Errorf("issue loopback server certificate: %w", err)
	}

	return Identity{
		Server: &tls.Config{
			MinVersion:   tls.VersionTLS13,
			NextProtos:   []string{"http/1.1"},
			Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}},
		},
		CAPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}),
	}, nil
}

func template(now time.Time, name string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate local TLS signing key: %w", err)
	}
	// Generate a positive, unpredictable serial while avoiding the zero value.
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("generate local TLS serial: %w", err)
	}
	serial.Add(serial, big.NewInt(1))
	return &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(2 * time.Hour),
		BasicConstraintsValid: true,
	}, key, nil
}
