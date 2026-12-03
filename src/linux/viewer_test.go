package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testCameras() []camera {
	out := []camera{}
	for _, id := range []string{"CAM01", "CAM02", "CAM03", "CAM04", "CAM05"} {
		out = append(out, camera{ID: id, Name: id, Host: "127.0.0.1", Port: 9, User: "fixture", Password: randomToken(), Prelogin: id == "CAM04" || id == "CAM05"})
	}
	return out
}
func testVault(t *testing.T) (*vault, string) {
	t.Helper()
	password := randomToken()
	v, err := createVault(setupInput{password, testCameras()})
	if err != nil {
		t.Fatal("fixture setup failed")
	}
	return v, password
}

type harness struct {
	app      *application
	server   *httptest.Server
	client   *http.Client
	password string
	calls    atomic.Int32
	upstream *httptest.Server
}

func newHarness(t *testing.T, handler func(*websocket.Conn, *http.Request)) *harness {
	t.Helper()
	v, password := testVault(t)
	h := &harness{password: password}
	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.calls.Add(1)
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if handler != nil {
			handler(conn, r)
			return
		}
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				return
			}
		}
	}))
	h.app = newApplication(v, h.upstream.URL)
	h.server = httptest.NewTLSServer(h.app)
	copyClient := *h.server.Client()
	h.client = &copyClient
	h.client.Jar, _ = cookiejar.New(nil)
	t.Cleanup(func() { h.app.auth.close(); h.client.CloseIdleConnections(); h.server.Close(); h.upstream.Close() })
	return h
}
func (h *harness) request(t *testing.T, method, route, body, origin, csrf string) (int, []byte, *http.Response) {
	t.Helper()
	r, err := http.NewRequest(method, h.server.URL+route, strings.NewReader(body))
	if err != nil {
		t.Fatal("request construction failed")
	}
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	reply, err := h.client.Do(r)
	if err != nil {
		t.Fatal("test HTTPS connection failed")
	}
	defer reply.Body.Close()
	data, _ := io.ReadAll(reply.Body)
	return reply.StatusCode, data, reply
}
func (h *harness) login(t *testing.T) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"password": h.password})
	code, data, reply := h.request(t, "POST", "/api/login", string(body), h.server.URL, "")
	if code != 200 {
		t.Fatal("login refused")
	}
	var result struct {
		CSRF string `json:"csrf"`
	}
	if json.Unmarshal(data, &result) != nil || result.CSRF == "" {
		t.Fatal("session token missing")
	}
	if bytes.Contains(data, []byte(h.password)) {
		t.Fatal("credential echoed")
	}
	cookies := reply.Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
		t.Fatal("unsafe cookie attributes")
	}
	return result.CSRF
}
func (h *harness) ws(t *testing.T, query string) (*websocket.Conn, int) {
	t.Helper()
	headers := http.Header{"Origin": []string{h.server.URL}}
	r, _ := http.NewRequest("GET", h.server.URL, nil)
	for _, c := range h.client.Jar.Cookies(r.URL) {
		r.AddCookie(c)
	}
	headers.Set("Cookie", r.Header.Get("Cookie"))
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, HandshakeTimeout: 3 * time.Second}
	ws, reply, err := dialer.Dial(strings.Replace(h.server.URL, "https://", "wss://", 1)+"/api/ws?"+query, headers)
	if err != nil {
		if reply != nil {
			return nil, reply.StatusCode
		}
		t.Fatal("websocket test connection failed")
	}
	return ws, 101
}

func TestProtectedEndpointsRejectAnonymous(t *testing.T) {
	h := newHarness(t, nil)
	for _, route := range []string{"/api/cameras", "/api/session", "/api/ws?src=CAM01"} {
		code, _, _ := h.request(t, "GET", route, "", h.server.URL, "")
		if code != 401 {
			t.Fatal("protected route accepted anonymous client")
		}
	}
	if h.calls.Load() != 0 {
		t.Fatal("anonymous client reached video backend")
	}
}
func TestLoginOriginAndRateLimit(t *testing.T) {
	h := newHarness(t, nil)
	body, _ := json.Marshal(map[string]string{"password": h.password})
	code, _, _ := h.request(t, "POST", "/api/login", string(body), "https://example.invalid", "")
	if code != 403 {
		t.Fatal("foreign origin accepted")
	}
	code, _, _ = h.request(t, "POST", "/api/login", `{"password":"invalid-fixture-value"}`, h.server.URL, "")
	if code != 401 {
		t.Fatal("invalid password accepted")
	}
	code, _, _ = h.request(t, "POST", "/api/login", string(body), h.server.URL, "")
	if code != 429 {
		t.Fatal("rate limit did not apply")
	}
}
func TestSessionReturnsOnlyPublicMetadata(t *testing.T) {
	h := newHarness(t, nil)
	h.login(t)
	code, body, _ := h.request(t, "GET", "/api/cameras", "", "", "")
	if code != 200 {
		t.Fatal("camera list unavailable")
	}
	for _, c := range h.app.cameras {
		if !bytes.Contains(body, []byte(c.Name)) {
			t.Fatal("camera alias missing")
		}
	}
	for _, word := range []string{"dvrip://", "rtsp://", "password", "host", "fixture", "Authorization"} {
		if bytes.Contains(body, []byte(word)) {
			t.Fatal("private metadata in public response")
		}
	}
}
func TestUnknownControlRoutesStayUnavailable(t *testing.T) {
	h := newHarness(t, nil)
	h.login(t)
	for _, route := range []string{"/api/streams", "/api/config", "/api/restart", "/api/exit", "/api/log", "/../vault.dpapi", "/web/../vault.dpapi"} {
		code, _, _ := h.request(t, "GET", route, "", "", "")
		if code != 404 {
			t.Fatalf("unexpected control route status: %d", code)
		}
	}
}
func TestPasswordInputLimits(t *testing.T) {
	h := newHarness(t, nil)
	for _, body := range []string{`{"password":"x","extra":1}`, `{"password":"x"}{}`, `{"password":"` + strings.Repeat("x", 5000) + `"}`} {
		code, _, _ := h.request(t, "POST", "/api/login", body, h.server.URL, "")
		if code != 400 {
			t.Fatal("invalid login payload accepted")
		}
	}
}
func TestOnlyKnownAliasesReachBackend(t *testing.T) {
	h := newHarness(t, nil)
	h.login(t)
	for _, query := range []string{"src=rtsp%3A%2F%2Fexample.invalid%2Fsecret", "src=CAM01&name=OTHER", "src=CAM01&src=CAM02", "src=UNKNOWN"} {
		ws, code := h.ws(t, query)
		if ws != nil {
			ws.Close()
		}
		if code != 400 {
			t.Fatal("unapproved source selector accepted")
		}
	}
	if h.calls.Load() != 0 {
		t.Fatal("bad selector reached video backend")
	}
}
func TestWebSocketForwardsFramesAndCredentialsStayPrivate(t *testing.T) {
	auth := randomToken()
	h := newHarness(t, func(c *websocket.Conn, r *http.Request) {
		if r.URL.Query().Get("src") != "CAM01_SUB" || r.Header.Get("Authorization") != auth {
			return
		}
		_, _, err := c.ReadMessage()
		if err != nil {
			return
		}
		_ = c.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3, 4})
		for {
			if _, _, err = c.ReadMessage(); err != nil {
				return
			}
		}
	})
	h.app.upstreamAuthorization = auth
	h.login(t)
	ws, code := h.ws(t, "src=CAM01_SUB")
	if code != 101 {
		t.Fatal("known source refused")
	}
	defer ws.Close()
	_ = ws.WriteJSON(map[string]string{"type": "mse", "value": "avc1"})
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	kind, payload, err := ws.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(payload, []byte{1, 2, 3, 4}) {
		t.Fatal("media payload changed")
	}
}
func TestUpstreamErrorDoesNotLeakCredential(t *testing.T) {
	secret := randomToken()
	h := newHarness(t, func(c *websocket.Conn, _ *http.Request) {
		_ = c.WriteJSON(map[string]string{"type": "error", "value": "dvrip://fixture:" + secret + "@example.invalid/"})
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	})
	h.login(t)
	ws, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("known source refused")
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, payload, err := ws.ReadMessage()
	if err != nil {
		t.Fatal("no sanitized error")
	}
	if bytes.Contains(payload, []byte(secret)) || bytes.Contains(payload, []byte("dvrip://")) {
		t.Fatal("upstream secret leaked")
	}
}
func TestLogoutClosesExistingMediaAndRequiresCSRF(t *testing.T) {
	h := newHarness(t, nil)
	csrf := h.login(t)
	ws, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("media connection refused")
	}
	defer ws.Close()
	code, _, _ = h.request(t, "POST", "/api/logout", "", h.server.URL, "invalid")
	if code != 403 {
		t.Fatal("logout accepted invalid CSRF")
	}
	code, _, _ = h.request(t, "POST", "/api/logout", "", h.server.URL, csrf)
	if code != 200 {
		t.Fatal("logout failed")
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("media survived logout")
	}
	code, _, _ = h.request(t, "GET", "/api/cameras", "", "", "")
	if code != 401 {
		t.Fatal("session survived logout")
	}
}
func TestExpiryClosesExistingMedia(t *testing.T) {
	h := newHarness(t, nil)
	h.login(t)
	ws, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("media refused")
	}
	defer ws.Close()
	h.app.auth.now = func() time.Time { return time.Now().Add(9 * time.Hour) }
	h.app.auth.sweep()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("expired media still active")
	}
}
func TestUnsupportedWebSocketCommandRejected(t *testing.T) {
	h := newHarness(t, nil)
	h.login(t)
	ws, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("media refused")
	}
	defer ws.Close()
	_ = ws.WriteJSON(map[string]string{"type": "unapproved-command", "value": "fixture"})
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("unapproved websocket command accepted")
	}
}
func TestHTTPRefusedAndTLSHeadersPresent(t *testing.T) {
	v, _ := testVault(t)
	app := newApplication(v, "http://127.0.0.1:9")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/", nil))
	if rec.Code != 403 {
		t.Fatal("HTTP accepted")
	}
	h := newHarness(t, nil)
	code, _, reply := h.request(t, "GET", "/", "", "", "")
	if code != 200 || reply.Header.Get("Content-Security-Policy") == "" || reply.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("TLS page or headers invalid")
	}
}
func TestPasswordHashAndSourceEscaping(t *testing.T) {
	v, p := testVault(t)
	if !v.Login.verify(p) || v.Login.verify(p+"x") {
		t.Fatal("password verification failed")
	}
	if _, err := newPassword("short"); err == nil {
		t.Fatal("short setup password accepted")
	}
	c := testCameras()[0]
	c.User = "fixture#:@"
	c.Password = "fixture#:@&?"
	raw := sourceURI(c, true)
	if !strings.Contains(raw, "subtype=1") || strings.Contains(raw, "fixture#:@") {
		t.Fatal("source not escaped")
	}
}
func TestVaultRoundtripTamperAndNoOverwrite(t *testing.T) {
	v, _ := testVault(t)
	dir := t.TempDir()
	if err := storeVault(dir, v); err != nil {
		t.Fatal("vault write failed")
	}
	raw, err := os.ReadFile(vaultPath(dir))
	if err != nil {
		t.Fatal("vault unreadable")
	}
	if bytes.Contains(raw, []byte(v.Cameras[0].Password)) || bytes.Contains(raw, []byte("PRIVATE KEY")) {
		t.Fatal("vault plaintext detected")
	}
	got, err := loadVault(dir)
	if err != nil || got.Cameras[0].Password != v.Cameras[0].Password {
		t.Fatal("vault decrypt failed")
	}
	if err = storeVault(dir, v); err == nil {
		t.Fatal("existing vault overwritten")
	}
	raw[len(raw)/2] ^= 1
	_ = os.WriteFile(vaultPath(dir), raw, 0600)
	if _, err = loadVault(dir); err == nil {
		t.Fatal("tampered vault accepted")
	}
}
func TestSetupInputRejectsExtraAndInvalidCamera(t *testing.T) {
	if _, err := readSetup(strings.NewReader(`{} {}`)); err == nil {
		t.Fatal("extra input accepted")
	}
	cams := testCameras()
	cams[0].ID = "bad/source"
	if validateCameras(cams) == nil {
		t.Fatal("invalid alias accepted")
	}
	cams = testCameras()
	cams[0].Host = "example.invalid"
	if validateCameras(cams) == nil {
		t.Fatal("invalid address accepted")
	}
	cams = testCameras()
	cams[1].ID = cams[0].ID
	if validateCameras(cams) == nil {
		t.Fatal("duplicate source accepted")
	}
}
func TestVaultNeverContainsBootstrapFiles(t *testing.T) {
	v, _ := testVault(t)
	dir := t.TempDir()
	if err := storeVault(dir, v); err != nil {
		t.Fatal("vault write failed")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != filepath.Base(vaultPath(dir)) {
		t.Fatal("unexpected private files left after setup")
	}
}
func TestLogoutDoesNotCloseOtherSession(t *testing.T) {
	h := newHarness(t, func(conn *websocket.Conn, _ *http.Request) {
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.WriteMessage(websocket.BinaryMessage, []byte{1})
		}
	})
	csrf := h.login(t)
	firstClient := h.client
	first, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("first session media refused")
	}
	defer first.Close()
	h.client = h.server.Client()
	h.client.Jar, _ = cookiejar.New(nil)
	h.login(t)
	secondClient := h.client
	second, code := h.ws(t, "src=CAM01")
	if code != 101 {
		t.Fatal("second session media refused")
	}
	defer second.Close()
	h.client = firstClient
	code, _, _ = h.request(t, "POST", "/api/logout", "", h.server.URL, csrf)
	if code != 200 {
		t.Fatal("first logout failed")
	}
	_ = first.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := first.ReadMessage(); err == nil {
		t.Fatal("first media survived logout")
	}
	_ = second.WriteJSON(map[string]string{"type": "mse", "value": "fixture"})
	_ = second.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := second.ReadMessage(); err != nil {
		t.Fatal("another session was interrupted")
	}
	h.client = secondClient
}

// Default directory compatibility is tested without opening a real vault.
func TestDefaultDataDirectoryReusesLegacyVault(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows legacy path only")
	}
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	got, err := defaultDataDir()
	if err != nil || got != filepath.Join(base, "Go2rtcViewer", "0.6") {
		t.Fatal("new default directory differs")
	}
	legacy := filepath.Join(base, "Go2rtcViewer", "0.2")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	file := vaultPath(legacy)
	marker := []byte("synthetic directory selection fixture")
	if err := os.WriteFile(file, marker, 0600); err != nil {
		t.Fatal(err)
	}
	got, err = defaultDataDir()
	if err != nil || got != legacy {
		t.Fatal("legacy encrypted vault path was not selected")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(marker, after) {
		t.Fatal("legacy file changed")
	}
}
