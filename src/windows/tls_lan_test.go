package main

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestTLSAuthorityPersistsAndRefreshesAddress(t *testing.T) {
	dir := t.TempDir()
	one, e := prepareTLS(dir, "127.0.0.1")
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(one.Root)
	leaf, e := decodeCert(one.Cert)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1"}); e != nil {
		t.Fatal("local certificate chain invalid")
	}
	if _, e = leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "192.168.50.9"}); e == nil {
		t.Fatal("wrong address accepted")
	}
	two, e := prepareTLS(dir, "192.168.50.9")
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(one.Root, two.Root) || bytes.Equal(one.Cert, two.Cert) {
		t.Fatal("authority changed or leaf not renewed for new LAN address")
	}
	updated, _ := decodeCert(two.Cert)
	if _, e = updated.Verify(x509.VerifyOptions{Roots: roots, DNSName: "192.168.50.9"}); e != nil {
		t.Fatal("new LAN certificate chain invalid")
	}
	three, e := prepareTLS(dir, "192.168.50.9")
	if e != nil || !bytes.Equal(two.Cert, three.Cert) {
		t.Fatal("valid certificate was rewritten")
	}
	encrypted, e := os.ReadFile(filepath.Join(dir, "tls.dpapi"))
	if e != nil || bytes.Contains(encrypted, []byte("PRIVATE KEY")) || bytes.Contains(encrypted, two.RootKey) {
		t.Fatal("TLS secrets unprotected")
	}
	encrypted[len(encrypted)/2] ^= 0x55
	os.WriteFile(filepath.Join(dir, "tls.dpapi"), encrypted, 0600)
	if _, e = prepareTLS(dir, "127.0.0.1"); e == nil {
		t.Fatal("tampered TLS data accepted")
	}
}
func TestPrivateClientFilter(t *testing.T) {
	for _, address := range []string{"127.0.0.1:1", "[::1]:1", "192.168.50.7:1", "10.1.2.3:4", "172.16.2.1:1", "[fd00::1]:1"} {
		if !privateClient(address) {
			t.Fatal("private client refused")
		}
	}
	for _, address := range []string{"8.8.8.8:1", "192.0.2.1:1", "[2001:4860:4860::8888]:1", "garbage"} {
		if privateClient(address) {
			t.Fatal("non-LAN client accepted")
		}
	}
}
func TestPublicCertificateRouteContainsNoKey(t *testing.T) {
	h := newHarness(t, nil)
	bundle, e := newTLSAuthority()
	if e != nil {
		t.Fatal(e)
	}
	h.app.rootCertificate = bundle.Root
	r, e := h.client.Get(h.server.URL + "/certificado.crt")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	var data bytes.Buffer
	data.ReadFrom(r.Body)
	if r.StatusCode != http.StatusOK {
		t.Fatal("public root certificate unavailable")
	}
	block, _ := pem.Decode(data.Bytes())
	if block == nil || block.Type != "CERTIFICATE" || bytes.Contains(data.Bytes(), []byte("PRIVATE KEY")) {
		t.Fatal("certificate export included secrets")
	}
}
