package main

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type observedControl struct {
	Command uint16
	Body    []byte
	At      time.Time
}

func simulatedControl(t *testing.T, h *harness, refuse bool) <-chan observedControl {
	return simulatedControlAckGate(t, h, refuse, nil)
}
func simulatedControlAckGate(t *testing.T, h *harness, refuse bool, stopAckGate <-chan struct{}) <-chan observedControl {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	events := make(chan observedControl, 128)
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
					b := make([]byte, size)
					if _, e := io.ReadFull(conn, b); e != nil {
						return
					}
					cmd := binary.LittleEndian.Uint16(head[14:])
					events <- observedControl{cmd, b, time.Now()}
					if cmd == 1432 {
						continue
					}
					if cmd == 1430 && len(b) == 328 {
						continue
					}
					ret := 100
					if refuse && cmd == 1400 {
						ret = 107
					}
					if cmd == 1434 && strings.Contains(string(b), `"Action":"Stop"`) && stopAckGate != nil {
						<-stopAckGate
					}
					reply, _ := json.Marshal(map[string]any{"Ret": ret, "SessionID": "0x0000007B"})
					reply = append(reply, '\n', 0)
					out := make([]byte, 20)
					out[0] = 255
					binary.LittleEndian.PutUint32(out[4:], 123)
					binary.LittleEndian.PutUint16(out[14:], cmd+1)
					binary.LittleEndian.PutUint32(out[16:], uint32(len(reply)))
					conn.Write(append(out, reply...))
				}
			}()
		}
	}()
	return events
}
func controlSocket(t *testing.T, h *harness, mode, origin string) (*websocket.Conn, int) {
	t.Helper()
	u, _ := url.Parse(h.server.URL)
	headers := http.Header{"Origin": {origin}}
	for _, c := range h.client.Jar.Cookies(u) {
		headers.Add("Cookie", c.String())
	}
	dial := websocket.Dialer{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, HandshakeTimeout: 2 * time.Second, Proxy: nil}
	ws, r, e := dial.Dial(strings.Replace(h.server.URL, "https:", "wss:", 1)+"/api/control?camera=CAM01&mode="+mode, headers)
	if e != nil {
		if r != nil {
			r.Body.Close()
			return nil, r.StatusCode
		}
		return nil, 0
	}
	return ws, 101
}
func waitControl(t *testing.T, ch <-chan observedControl, command uint16, match string) observedControl {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	count, audio := 0, 0
	var first, last time.Time
	for {
		select {
		case e := <-ch:
			count++
			if first.IsZero() {
				first = e.At
			}
			last = e.At
			if e.Command == 1432 {
				audio++
			}
			if e.Command == command && (match == "" || strings.Contains(string(e.Body), match)) {
				if command == 1434 && strings.Contains(match, "Stop") {
					t.Logf("Stop observed; packets=%d audio=%d observedSpan=%s", count, audio, last.Sub(first))
				}
				return e
			}
		case <-timer.C:
			t.Fatalf("control packet not received: %d %s; packets=%d audio=%d observedSpan=%s", command, match, count, audio, last.Sub(first))
		}
	}
}
func helloControl(t *testing.T, ws *websocket.Conn, csrf, mode string) {
	t.Helper()
	ws.WriteJSON(controlMessage{Type: "hello", CSRF: csrf, VoiceMode: mode})
	ws.SetReadDeadline(time.Now().Add(4 * time.Second))
	var r map[string]any
	if ws.ReadJSON(&r) != nil || r["type"] != "ready" {
		t.Fatal("control did not become ready")
	}
}
func TestControlAuthOriginCSRFAndBusy(t *testing.T) {
	h := newHarness(t, nil)
	events := simulatedControl(t, h, false)
	if ws, status := controlSocket(t, h, "ptz", h.server.URL); ws != nil || status != 401 {
		t.Fatal("anonymous control accepted")
	}
	csrf := h.login(t)
	if ws, status := controlSocket(t, h, "ptz", "https://invalid.example"); ws != nil || status != 403 {
		t.Fatal("foreign origin accepted")
	}
	ws, status := controlSocket(t, h, "ptz", h.server.URL)
	if status != 101 {
		t.Fatal(status)
	}
	ws.WriteJSON(controlMessage{Type: "hello", CSRF: "wrong"})
	ws.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, e := ws.ReadMessage(); e == nil {
		t.Fatal("wrong CSRF accepted")
	}
	ws.Close()
	select {
	case <-events:
		t.Fatal("camera contacted before CSRF")
	default:
	}
	time.Sleep(30 * time.Millisecond)
	ws, status = controlSocket(t, h, "ptz", h.server.URL)
	if status != 101 {
		t.Fatal(status)
	}
	defer ws.Close()
	helloControl(t, ws, csrf, "")
	if second, status := controlSocket(t, h, "talk", h.server.URL); second != nil || status != 409 {
		t.Fatal("simultaneous control accepted")
	}
}
func TestPTZStopsOnReleaseDisconnectHeartbeatAndLogout(t *testing.T) {
	for _, end := range []string{"release", "disconnect", "heartbeat", "logout"} {
		t.Run(end, func(t *testing.T) {
			h := newHarness(t, nil)
			events := simulatedControl(t, h, false)
			csrf := h.login(t)
			ws, _ := controlSocket(t, h, "ptz", h.server.URL)
			defer ws.Close()
			helloControl(t, ws, csrf, "")
			ws.WriteJSON(controlMessage{Type: "move", Direction: "left"})
			waitControl(t, events, 1400, "DirectionRight")
			switch end {
			case "release":
				ws.WriteJSON(controlMessage{Type: "stop"})
			case "disconnect":
				ws.Close()
			case "logout":
				status, _, _ := h.request(t, "POST", "/api/logout", "", h.server.URL, csrf)
				if status != 200 {
					t.Fatal(status)
				}
			}
			e := waitControl(t, events, 1400, `"Preset":-1`)
			var v map[string]any
			if json.Unmarshal(trimControlJSON(e.Body), &v) != nil {
				t.Fatal("invalid stop")
			}
		})
	}
}
func TestPTZInvalidDirectionAndRemoteRefusal(t *testing.T) {
	for _, dir := range []string{"reboot", "left"} {
		t.Run(dir, func(t *testing.T) {
			h := newHarness(t, nil)
			events := simulatedControl(t, h, true)
			csrf := h.login(t)
			ws, _ := controlSocket(t, h, "ptz", h.server.URL)
			defer ws.Close()
			helloControl(t, ws, csrf, "")
			ws.WriteJSON(controlMessage{Type: "move", Direction: dir})
			ws.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, b, e := ws.ReadMessage()
			if dir == "reboot" {
				if e == nil {
					t.Fatal("invalid command accepted")
				}
				select {
				case msg := <-events:
					if msg.Command != 1000 {
						t.Fatal("invalid command reached camera")
					}
				default:
				}
			} else {
				if e != nil || !strings.Contains(string(b), "Ret=107") {
					t.Fatal("refusal not reported safely")
				}
				waitControl(t, events, 1400, `"Preset":-1`)
			}
		})
	}
}
func TestTalkFramingBothModesAndStops(t *testing.T) {
	for _, mode := range []string{"standard", "xm"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t, nil)
			events := simulatedControl(t, h, false)
			csrf := h.login(t)
			ws, _ := controlSocket(t, h, "talk", h.server.URL)
			defer ws.Close()
			helloControl(t, ws, csrf, mode)
			waitControl(t, events, 1434, `"Action":"Claim"`)
			waitControl(t, events, 1430, `"Action":"Start"`)
			ws.WriteMessage(websocket.BinaryMessage, make([]byte, 320))
			cmd := uint16(1432)
			if mode == "xm" {
				cmd = 1430
			}
			e := waitControl(t, events, cmd, "")
			if len(e.Body) != 328 || binary.LittleEndian.Uint16(e.Body[6:]) != 320 || e.Body[4] != 14 || e.Body[5] != 2 {
				t.Fatal("invalid PCMA packet")
			}
			ws.Close()
			waitControl(t, events, 1434, `"Action":"Stop"`)
		})
	}
}
func TestTalkRejectsMalformedAndExcessAudio(t *testing.T) {
	for _, size := range []int{319, 320} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			h := newHarness(t, nil)
			events := simulatedControl(t, h, false)
			csrf := h.login(t)
			ws, _ := controlSocket(t, h, "talk", h.server.URL)
			defer ws.Close()
			helloControl(t, ws, csrf, "")
			began := time.Now()
			sent := 0
			ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
			// 20 packets need not exceed 25/s + a 10-packet burst allowance
			// when ARM scheduling spreads their processing over >400ms.
			for i := 0; i < 100; i++ {
				if ws.WriteMessage(websocket.BinaryMessage, make([]byte, size)) != nil {
					break
				}
				sent++
			}
			t.Logf("synthetic burst: size=%d sent=%d writeElapsed=%s", size, sent, time.Since(began))
			// Observe the server decision before checking the camera's Stop.
			// This distinguishes a delayed decision from a missing wire command.
			ws.SetReadDeadline(time.Now().Add(8 * time.Second))
			if _, _, e := ws.ReadMessage(); e == nil {
				t.Fatal("rejected audio did not close control")
			} else if n, ok := e.(net.Error); ok && n.Timeout() {
				t.Fatal("server did not reject synthetic audio before deadline")
			}
			waitControl(t, events, 1434, `"Action":"Stop"`)
		})
	}
}

func TestTalkStopKeepsConnectionUntilCameraAcknowledges(t *testing.T) {
	h := newHarness(t, nil)
	gate := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(gate)
		}
	}()
	events := simulatedControlAckGate(t, h, false, gate)
	csrf := h.login(t)
	ws, status := controlSocket(t, h, "talk", h.server.URL)
	if status != 101 {
		t.Fatal(status)
	}
	defer ws.Close()
	helloControl(t, ws, csrf, "")
	ws.WriteJSON(controlMessage{Type: "stop"})
	waitControl(t, events, 1434, `"Action":"Stop"`)
	// A withheld camera ACK must keep the gateway's control socket alive.
	// A timer expiry here is intentional; a TCP/WebSocket close is a failure.
	ws.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
	_, _, e := ws.ReadMessage()
	if n, ok := e.(net.Error); !ok || !n.Timeout() {
		t.Fatal("gateway closed control before camera Stop acknowledgement")
	}
	close(gate)
	released = true
	end := time.Now().Add(2 * time.Second)
	for time.Now().Before(end) {
		h.app.controlMu.Lock()
		busy := h.app.controllers["CAM01"]
		h.app.controlMu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("control reservation survived acknowledged Stop")
}

// Protocol regression based on XM's start/stop fields, not just Ret=100:
// v0.5 incorrectly sent Preset=-1 for both start and stop.
func TestPTZWireStartAndStopHaveDistinctMotorFlags(t *testing.T) {
	for _, direction := range []string{"up", "down", "left", "right"} {
		t.Run(direction, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			d := &dvrControl{conn: client, session: 123}
			for _, phase := range []string{direction, "stop"} {
				done := make(chan error, 1)
				go func() { done <- d.ptz(phase, false) }()
				head := make([]byte, 20)
				server.SetReadDeadline(time.Now().Add(time.Second))
				if _, err := io.ReadFull(server, head); err != nil {
					t.Fatal(err)
				}
				if binary.LittleEndian.Uint16(head[14:]) != 1400 {
					t.Fatal("not a PTZ command")
				}
				body := make([]byte, binary.LittleEndian.Uint32(head[16:]))
				if _, err := io.ReadFull(server, body); err != nil {
					t.Fatal(err)
				}
				var v struct {
					Name         string
					OPPTZControl struct {
						Command   string
						Parameter struct {
							Preset, Channel, Step int
							Pattern               string
						}
					}
				}
				if json.Unmarshal(trimControlJSON(body), &v) != nil {
					t.Fatal("invalid PTZ JSON")
				}
				want := map[string]string{"up": "DirectionUp", "down": "DirectionDown", "left": "DirectionRight", "right": "DirectionLeft"}[direction]
				preset := 65535
				if phase == "stop" {
					preset = -1
				}
				p := v.OPPTZControl.Parameter
				if v.Name != "OPPTZControl" || v.OPPTZControl.Command != want || p.Preset != preset || p.Pattern != "SetBegin" || p.Channel != 0 || p.Step != 3 {
					t.Fatalf("wrong motor fields in %s: direction=%s preset=%d pattern=%s", phase, v.OPPTZControl.Command, p.Preset, p.Pattern)
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
