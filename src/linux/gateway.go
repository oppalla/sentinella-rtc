package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed web/* web/vendor/*
var webFiles embed.FS

type application struct {
	allowedNetworks       []*net.IPNet
	controlMu             sync.Mutex
	controllers           map[string]bool
	presetsMu             sync.Mutex
	presetCache           map[string]presetSnapshot
	privateCameras        map[string]camera
	rootCertificate       []byte
	auth                  *authManager
	aliases               map[string]bool
	cameras               []publicCamera
	upstream              string
	upstreamAuthorization string
	active                atomic.Int32
}
type publicCamera struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Profiles []string `json:"profiles"`
}

func newApplication(v *vault, upstream string) *application {
	a := &application{auth: newAuth(v.Login), aliases: map[string]bool{}, upstream: upstream, controllers: map[string]bool{}, privateCameras: map[string]camera{}, presetCache: map[string]presetSnapshot{}}
	for _, c := range v.Cameras {
		a.privateCameras[c.ID] = c
		a.aliases[c.ID] = true
		a.aliases[c.ID+"_SUB"] = true
		a.cameras = append(a.cameras, publicCamera{c.ID, c.Name, []string{"leve", "principal"}})
	}
	return a
}
func (a *application) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !privateClient(r.RemoteAddr) || !a.allowedClient(r.RemoteAddr) {
		problem(w, 403, "Acesso permitido somente pela rede local.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(self), geolocation=(), picture-in-picture=(self), fullscreen=(self)")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; media-src 'self' blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	if r.TLS == nil {
		problem(w, 403, "Use a conexao HTTPS do viewer.")
		return
	}
	switch r.URL.Path {
	case "/certificado.crt":
		if r.Method != "GET" || len(a.rootCertificate) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="SENTINELLA-RTC-CA.crt"`)
		_, _ = w.Write(a.rootCertificate)
	case "/api/login":
		a.auth.login(w, r)
	case "/api/session":
		a.auth.status(w, r)
	case "/api/logout":
		a.auth.logout(w, r)
	case "/api/cameras":
		if r.Method != "GET" {
			problem(w, 405, "Metodo indisponivel.")
			return
		}
		if _, s := a.auth.require(w, r); s != nil {
			sendJSON(w, 200, map[string]any{"cameras": a.cameras, "version": version})
		}
	case "/api/ws":
		a.stream(w, r)
	case "/api/control":
		a.control(w, r)
	case "/api/presets":
		a.listPresets(w, r)
	case "/api/presets/goto":
		a.gotoPreset(w, r)
	default:
		a.asset(w, r)
	}
}
func (a *application) asset(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	files := map[string]string{"/": "web/index.html", "/app.js": "web/app.js", "/layout.js": "web/layout.js", "/controls.js": "web/controls.js", "/gestures.js": "web/gestures.js", "/favorites.js": "web/favorites.js", "/microphone-worklet.js": "web/microphone-worklet.js", "/style.css": "web/style.css", "/video-rtc.js": "web/vendor/video-rtc.js", "/LICENSE-go2rtc.txt": "web/vendor/LICENSE-go2rtc.txt"}
	file, ok := files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(webFiles, file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(file, ".js"):
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(file, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(file, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	if r.Method != "HEAD" {
		_, _ = w.Write(data)
	}
}
func (a *application) stream(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		problem(w, 405, "Metodo indisponivel.")
		return
	}
	key, s := a.auth.require(w, r)
	if s == nil {
		return
	}
	if !sameOrigin(r) {
		problem(w, 403, "Origem recusada.")
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) != 1 || len(query["src"]) != 1 || !a.aliases[query.Get("src")] {
		problem(w, 400, "Camera invalida.")
		return
	}
	if a.active.Add(1) > 40 {
		a.active.Add(-1)
		problem(w, 503, "Limite de transmissoes atingido.")
		return
	}
	defer a.active.Add(-1)
	// Only the fixed alias is sent upstream: no browser-controlled producer URLs.
	target := strings.Replace(a.upstream, "http://", "ws://", 1) + "/api/ws?src=" + url.QueryEscape(query.Get("src")) + "&viewer_session=1"
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second, Proxy: nil, ReadBufferSize: 4096, WriteBufferSize: 4096}
	headers := http.Header{}
	if a.upstreamAuthorization != "" {
		headers.Set("Authorization", a.upstreamAuthorization)
	}
	upstream, _, err := dialer.Dial(target, headers)
	if err != nil {
		problem(w, 502, "Servidor de video indisponivel.")
		return
	}
	defer upstream.Close()
	upgrader := websocket.Upgrader{ReadBufferSize: 4096, WriteBufferSize: 4096, CheckOrigin: sameOrigin}
	client, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer client.Close()
	if !a.auth.attach(key, client) {
		return
	}
	defer a.auth.detach(key, client)
	client.SetReadLimit(128 * 1024)
	upstream.SetReadLimit(16 * 1024 * 1024)
	done := make(chan struct{}, 2)
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			kind, data, err := client.ReadMessage()
			if err != nil || kind != websocket.TextMessage {
				return
			}
			var msg struct {
				Type  string          `json:"type"`
				Value json.RawMessage `json:"value"`
			}
			if json.Unmarshal(data, &msg) != nil {
				return
			}
			switch msg.Type {
			case "mse", "webrtc/offer", "webrtc/candidate", "viewer/mse-stop":
			default:
				return
			}
			if err = upstream.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return
			}
			if err = upstream.WriteMessage(kind, data); err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			kind, data, err := upstream.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				var msg struct {
					Type  string          `json:"type"`
					Value json.RawMessage `json:"value"`
				}
				if json.Unmarshal(data, &msg) != nil {
					return
				}
				switch msg.Type {
				case "mse", "webrtc/answer", "webrtc/candidate":
				case "error":
					data = []byte(`{"type":"error","value":"Transmissao indisponivel. Tente o outro perfil ou reconecte."}`)
				default:
					continue
				}
			} else if kind != websocket.BinaryMessage {
				continue
			}
			if err = client.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
				return
			}
			if err = client.WriteMessage(kind, data); err != nil {
				return
			}
		}
	}()
	<-done
	_ = upstream.Close()
	_ = client.Close()
	<-done
}

func (a *application) allowedClient(addr string) bool {
	host, _, e := net.SplitHostPort(addr)
	if e != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if len(a.allowedNetworks) == 0 {
		return true
	}
	for _, n := range a.allowedNetworks {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
