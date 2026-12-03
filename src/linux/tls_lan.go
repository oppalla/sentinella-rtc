package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"time"
)

type tlsBundle struct{ Root, RootKey, Cert, Key []byte }

func serial() *big.Int {
	n, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		panic("aleatoriedade indisponivel")
	}
	return n
}
func keyPEM(key *ecdsa.PrivateKey) []byte {
	b, _ := x509.MarshalPKCS8PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})
}
func decodeCert(data []byte) (*x509.Certificate, error) {
	b, _ := pem.Decode(data)
	if b == nil {
		return nil, errors.New("certificado invalido")
	}
	return x509.ParseCertificate(b.Bytes)
}
func newTLSAuthority() (*tlsBundle, error) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return nil, e
	}
	now := time.Now()
	root := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "SENTINELLA RTC - CA local"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0), IsCA: true, BasicConstraintsValid: true, MaxPathLen: 0, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, e := x509.CreateCertificate(rand.Reader, root, root, &key.PublicKey, key)
	if e != nil {
		return nil, e
	}
	return &tlsBundle{Root: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), RootKey: keyPEM(key)}, nil
}
func (b *tlsBundle) issue(host string) error {
	root, e := decodeCert(b.Root)
	if e != nil {
		return e
	}
	block, _ := pem.Decode(b.RootKey)
	if block == nil {
		return errors.New("chave CA invalida")
	}
	raw, e := x509.ParsePKCS8PrivateKey(block.Bytes)
	if e != nil {
		return e
	}
	authority, ok := raw.(*ecdsa.PrivateKey)
	if !ok {
		return errors.New("chave CA invalida")
	}
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	for _, address := range localCandidates(host, 1) {
		h, _, _ := net.SplitHostPort(address)
		if ip := net.ParseIP(h); ip != nil && !ip.IsUnspecified() {
			ips = append(ips, ip)
		}
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "GO2RTC VIEWER servidor local"}, DNSNames: []string{"localhost"}, IPAddresses: ips, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 3, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, root, &key.PublicKey, authority)
	if e != nil {
		return e
	}
	b.Cert = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	b.Key = keyPEM(key)
	return nil
}
func tlsBundleValid(b *tlsBundle, host string) bool {
	root, e := decodeCert(b.Root)
	if e != nil || !root.IsCA || root.CheckSignatureFrom(root) != nil {
		return false
	}
	cert, e := decodeCert(b.Cert)
	if e != nil || time.Until(cert.NotAfter) < 24*time.Hour {
		return false
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	if _, e = cert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); e != nil {
		return false
	}
	for _, address := range localCandidates(host, 1) {
		h, _, _ := net.SplitHostPort(address)
		if cert.VerifyHostname(h) != nil {
			return false
		}
	}
	_, e = tls.X509KeyPair(b.Cert, b.Key)
	return e == nil
}
func prepareTLS(dir, host string) (*tlsBundle, error) {
	const message = "nao foi possivel preparar o certificado local protegido"
	if _, e := os.Lstat(dir); e == nil {
		if securePath(dir, true) != nil {
			return nil, errors.New(message)
		}
	} else if !os.IsNotExist(e) {
		return nil, errors.New(message)
	}
	file := tlsVaultPath(dir)
	var bundle *tlsBundle
	info, e := os.Lstat(file)
	if e == nil {
		if !info.Mode().IsRegular() || info.Size() > 1024*1024 {
			return nil, errors.New(message)
		}
		data, e := readPrivateFile(file, 1024*1024)
		if e != nil {
			return nil, errors.New(message)
		}
		plain, e := unprotectSecret(data)
		if e != nil {
			return nil, errors.New(message)
		}
		defer func() {
			for i := range plain {
				plain[i] = 0
			}
		}()
		bundle = &tlsBundle{}
		if json.Unmarshal(plain, bundle) != nil {
			return nil, errors.New(message)
		}
		if tlsBundleValid(bundle, host) {
			return bundle, nil
		}
	} else if os.IsNotExist(e) {
		bundle, e = newTLSAuthority()
		if e != nil {
			return nil, errors.New(message)
		}
	} else {
		return nil, errors.New(message)
	}
	if e = bundle.issue(host); e != nil {
		return nil, errors.New(message)
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, errors.New(message)
	}
	if e = securePath(dir, true); e != nil {
		return nil, e
	}
	plain, e := json.Marshal(bundle)
	if e != nil {
		return nil, errors.New(message)
	}
	protected, e := protectSecret(plain)
	for i := range plain {
		plain[i] = 0
	}
	if e != nil {
		return nil, errors.New(message)
	}
	tmp, e := os.CreateTemp(dir, ".tls-*")
	if e != nil {
		return nil, errors.New(message)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if e = securePath(name, false); e != nil {
		tmp.Close()
		return nil, e
	}
	_, e = tmp.Write(protected)
	if e == nil {
		e = tmp.Sync()
	}
	closeErr := tmp.Close()
	if e != nil || closeErr != nil {
		return nil, errors.New(message)
	}
	if e = publishTLS(name, file, info != nil); e != nil {
		return nil, errors.New(message)
	}
	return bundle, nil
}
func certFingerprint(root []byte) string {
	cert, e := decodeCert(root)
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%X", sha256.Sum256(cert.Raw))
}

// Restrict the web gateway to loopback/private clients. Never trust X-Forwarded-For.
func privateClient(address string) bool {
	host, _, e := net.SplitHostPort(address)
	if e != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}
