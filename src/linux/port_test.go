package main

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnvelopeAuthenticatesEveryByte(t *testing.T) {
	key := bytes.Repeat([]byte{31}, 32)
	clear := []byte("synthetic secret fixture only")
	one, e := sealEnvelope(clear, key)
	if e != nil {
		t.Fatal(e)
	}
	two, e := sealEnvelope(clear, key)
	if e != nil || bytes.Equal(one, two) {
		t.Fatal("nonce not fresh")
	}
	got, e := openEnvelope(one, key)
	if e != nil || !bytes.Equal(clear, got) {
		t.Fatal("round trip failed")
	}
	if bytes.Contains(one, clear) {
		t.Fatal("plaintext present")
	}
	for i := range one {
		bad := bytes.Clone(one)
		bad[i] ^= 1
		if _, e := openEnvelope(bad, key); e == nil {
			t.Fatalf("tamper accepted at %d", i)
		}
	}
	for n := 0; n < len(one); n++ {
		if _, e := openEnvelope(one[:n], key); e == nil {
			t.Fatal("truncated envelope accepted")
		}
	}
	if _, e := openEnvelope(one, bytes.Repeat([]byte{32}, 32)); e == nil {
		t.Fatal("wrong key accepted")
	}
	if _, e := sealEnvelope(clear, key[:31]); e == nil {
		t.Fatal("short key accepted")
	}
	if _, e := sealEnvelope(make([]byte, maxVaultBytes+1), key); e == nil {
		t.Fatal("oversized secret accepted")
	}
}

func TestNVRMainRoutingLeavesSecondaryAndControlsPrivate(t *testing.T) {
	c := testCameras()[0]
	direct := sourceURI(c, false)
	c.MainFromNVR = true
	if got := sourceURI(c, false); got != "rtsp://127.0.0.1:8554/CAM01#transport=tcp#backchannel=0" {
		t.Fatal("main did not use fixed NVR alias")
	}
	if sourceURI(c, true) == sourceURI(c, false) || !strings.HasPrefix(sourceURI(c, true), "dvrip://") {
		t.Fatal("secondary routing changed")
	}
	c.MainFromNVR = false
	if sourceURI(c, false) != direct {
		t.Fatal("direct mode changed")
	}
}

func TestLANFilterRequiresEntirePrivateSubnet(t *testing.T) {
	for _, s := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.50.0/24", "10.1.2.3/32", "192.168.50.0/24,10.2.0.0/16"} {
		if _, e := parseLANs(s); e != nil {
			t.Fatalf("valid subnet refused %s", s)
		}
	}
	for _, s := range []string{"172.16.0.0/8", "192.168.0.0/8", "10.0.0.0/7", "0.0.0.0/0", "127.0.0.1/8", "fd00::/8", "8.8.8.8/32", "garbage"} {
		if _, e := parseLANs(s); e == nil {
			t.Fatalf("unsafe subnet accepted %s", s)
		}
	}
	v, _ := testVault(t)
	a := newApplication(v, "")
	defer a.auth.close()
	a.allowedNetworks, _ = parseLANs("192.168.50.0/24")
	for _, s := range []string{"192.168.50.7:123", "127.0.0.1:2"} {
		if !a.allowedClient(s) {
			t.Fatal("allowed client refused")
		}
	}
	for _, s := range []string{"192.168.8.7:123", "10.1.2.3:2", "garbage"} {
		if a.allowedClient(s) {
			t.Fatal("outside client allowed")
		}
	}
	r := httptest.NewRequest("GET", "https://viewer/", nil)
	r.RemoteAddr = "192.168.8.7:1"
	r.Header.Set("X-Forwarded-For", "192.168.50.7")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("forwarded IP bypass")
	}
}

func TestLoginArgonWorkIsBounded(t *testing.T) {
	v, _ := testVault(t)
	a := newAuth(v.Login)
	defer a.close()
	a.verifying <- struct{}{}
	defer func() { <-a.verifying }()
	r := httptest.NewRequest("POST", "https://viewer/api/login", strings.NewReader(`{"password":"synthetic-password"}`))
	r.Header.Set("Origin", "https://viewer")
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	a.login(w, r)
	if w.Code != 429 {
		t.Fatal("parallel password work was not refused")
	}
}
