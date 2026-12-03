package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestParseOnlyExistingCameraPresets(t *testing.T) {
	for _, raw := range []string{`{"Uart.PTZPreset":[[{"Id":1,"PresetName":"Entrada"},{"Id":7,"PresetName":"Pátio"},null,{}]]}`, `{"Uart.PTZPreset.[0]":[{"Id":1,"PresetName":"Entrada"},{"Id":7,"PresetName":"Pátio"}]}`} {
		p, e := parsePresets([]byte(raw))
		if e != nil || len(p) != 2 || p[0].ID != 1 || p[1].ID != 7 || p[1].Name != "Pátio" {
			t.Fatal("real list fields not parsed")
		}
	}
	p, e := parsePresets([]byte(`{"Uart.PTZPreset":[[]]}`))
	if e != nil || len(p) != 0 {
		t.Fatal("invented favorites in empty list")
	}
	for _, raw := range []string{`{}`, `{"Uart.PTZPreset":null}`, `{"Uart.PTZPreset":[[{"Id":65535}]]}`, `{"Uart.PTZPreset":[[{"Id":-1}]]}`} {
		if _, e := parsePresets([]byte(raw)); e == nil {
			t.Fatal("invalid/unknown list accepted")
		}
	}
	p, e = parsePresets([]byte(`{"Uart.PTZPreset":[[{"Id":3,"PresetName":"\n"},{"Id":3,"PresetName":"duplicate"}]]}`))
	if e != nil || len(p) != 1 || p[0].Name != "Posicao 3" {
		t.Fatal("duplicate or unnamed real preset handling failed")
	}
}

type presetDevice struct {
	reads, logins, gotos atomic.Int32
	mu                   sync.Mutex
	ids                  []int
	wrong                atomic.Bool
	gate                 chan struct{}
	entered              chan struct{}
	suffix               bool
	empty                bool
}

func presetFixture(t *testing.T, h *harness) *presetDevice {
	t.Helper()
	d := &presetDevice{}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	c := h.app.privateCameras["CAM01"]
	c.Host = "127.0.0.1"
	c.Port = l.Addr().(*net.TCPAddr).Port
	c.Prelogin = false
	h.app.privateCameras[c.ID] = c
	go func() {
		for {
			conn, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer conn.Close()
				for {
					head := make([]byte, 20)
					if _, e := io.ReadFull(conn, head); e != nil {
						return
					}
					size := binary.LittleEndian.Uint32(head[16:])
					if size > 65536 {
						return
					}
					body := make([]byte, size)
					if _, e := io.ReadFull(conn, body); e != nil {
						return
					}
					cmd := binary.LittleEndian.Uint16(head[14:])
					reply := map[string]any{"Ret": 100, "SessionID": "0x0000007B"}
					var req map[string]json.RawMessage
					json.Unmarshal(trimControlJSON(body), &req)
					switch cmd {
					case 1000:
						d.logins.Add(1)
					case 1042:
						d.reads.Add(1)
						var name string
						json.Unmarshal(req["Name"], &name)
						if name != "Uart.PTZPreset" && name != "Uart.PTZPreset.[0]" {
							d.wrong.Store(true)
						}
						if d.entered != nil {
							select {
							case d.entered <- struct{}{}:
							default:
							}
							<-d.gate
						}
						if d.suffix && name == "Uart.PTZPreset" {
							reply["Ret"] = 607
						} else {
							items := []any{map[string]any{"Id": 1, "PresetName": "Entrada"}, map[string]any{"Id": 7, "PresetName": "<b>Patio</b>"}}
							if d.empty {
								items = []any{}
							}
							if name == "Uart.PTZPreset" {
								reply[name] = []any{items}
							} else {
								reply[name] = items
							}
						}
					case 1400:
						var p struct {
							Command   string
							Parameter struct{ Preset int }
						}
						json.Unmarshal(req["OPPTZControl"], &p)
						if p.Command != "GotoPreset" {
							d.wrong.Store(true)
						}
						d.gotos.Add(1)
						d.mu.Lock()
						d.ids = append(d.ids, p.Parameter.Preset)
						d.mu.Unlock()
					default:
						d.wrong.Store(true)
						reply["Ret"] = 502
					}
					b, _ := json.Marshal(reply)
					b = append(b, '\n', 0)
					out := make([]byte, 20)
					out[0] = 255
					binary.LittleEndian.PutUint32(out[4:], 123)
					binary.LittleEndian.PutUint16(out[14:], cmd+1)
					binary.LittleEndian.PutUint32(out[16:], uint32(len(b)))
					conn.Write(append(out, b...))
				}
			}()
		}
	}()
	return d
}
func TestFavoritesListAuthenticationCacheAndWhitelist(t *testing.T) {
	h := newHarness(t, nil)
	d := presetFixture(t, h)
	status, _, _ := h.request(t, "GET", "/api/presets?camera=CAM01", "", "", "")
	if status != 401 || d.logins.Load() != 0 {
		t.Fatal("anonymous query reached camera")
	}
	h.login(t)
	for _, route := range []string{"/api/presets?camera=NOPE", "/api/presets?camera=CAM01&src=dvrip://evil", "/api/presets?camera=CAM01&refresh=2"} {
		status, _, _ = h.request(t, "GET", route, "", "", "")
		if status != 400 {
			t.Fatal("bad query accepted")
		}
	}
	for i := 0; i < 2; i++ {
		status, b, _ := h.request(t, "GET", "/api/presets?camera=CAM01", "", "", "")
		if status != 200 || !strings.Contains(string(b), `"id":7`) || strings.Contains(string(b), "SessionID") || strings.Contains(string(b), h.app.privateCameras["CAM01"].Password) {
			t.Fatal("list missing or secrets exposed")
		}
	}
	if d.reads.Load() != 1 || d.logins.Load() != 1 || d.gotos.Load() != 0 {
		t.Fatal("cache/read-only behavior failed")
	}
	status, _, _ = h.request(t, "GET", "/api/presets?camera=CAM01&refresh=1", "", "", "")
	if status != 200 || d.reads.Load() != 2 || d.wrong.Load() {
		t.Fatal("explicit refresh did not use allowed query")
	}
}
func TestFavoritesRecallCSRFAndFreshMembership(t *testing.T) {
	h := newHarness(t, nil)
	d := presetFixture(t, h)
	csrf := h.login(t)
	for _, input := range []string{`{"camera":"CAM01","id":65535}`, `{"camera":"CAM01","id":-1}`, `{"camera":"CAM01","id":1,"Command":"SetPreset"}`} {
		status, _, _ := h.request(t, "POST", "/api/presets/goto", input, h.server.URL, csrf)
		if status != 400 || d.logins.Load() != 0 {
			t.Fatal("forged configuration reached camera")
		}
	}
	status, _, _ := h.request(t, "POST", "/api/presets/goto", `{"camera":"CAM01","id":7}`, h.server.URL, "")
	if status != 403 || d.gotos.Load() != 0 {
		t.Fatal("missing CSRF allowed movement")
	}
	status, _, _ = h.request(t, "POST", "/api/presets/goto", `{"camera":"CAM01","id":99}`, h.server.URL, csrf)
	if status != 404 || d.gotos.Load() != 0 {
		t.Fatal("unknown slot moved camera")
	}
	status, _, _ = h.request(t, "POST", "/api/presets/goto", `{"camera":"CAM01","id":7}`, h.server.URL, csrf)
	if status != 200 || d.gotos.Load() != 1 || d.reads.Load() != 2 || d.wrong.Load() {
		t.Fatal("existing preset was not revalidated and recalled")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids[0] != 7 {
		t.Fatal("wrong preset id")
	}
}
func TestFavoritesEmptyAndSuffixQuery(t *testing.T) {
	for _, suffix := range []bool{false, true} {
		h := newHarness(t, nil)
		d := presetFixture(t, h)
		d.suffix = suffix
		d.empty = true
		h.login(t)
		status, b, _ := h.request(t, "GET", "/api/presets?camera=CAM01", "", "", "")
		if status != 200 || !strings.Contains(string(b), `"presets":[]`) || d.gotos.Load() != 0 || d.wrong.Load() {
			t.Fatal("empty list/suffix query failed")
		}
	}
}
func TestFavoritesCannotMoveAfterLogoutDuringRead(t *testing.T) {
	h := newHarness(t, nil)
	d := presetFixture(t, h)
	d.gate = make(chan struct{})
	d.entered = make(chan struct{}, 1)
	csrf := h.login(t)
	done := make(chan int, 1)
	go func() {
		status, _, _ := h.request(t, "POST", "/api/presets/goto", `{"camera":"CAM01","id":1}`, h.server.URL, csrf)
		done <- status
	}()
	<-d.entered
	status, _, _ := h.request(t, "POST", "/api/logout", "", h.server.URL, csrf)
	if status != 200 {
		close(d.gate)
		t.Fatal("logout failed")
	}
	close(d.gate)
	if status = <-done; status != 401 || d.gotos.Load() != 0 {
		t.Fatal("revoked session caused movement")
	}
}
