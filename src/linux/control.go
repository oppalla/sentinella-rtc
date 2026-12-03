package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type controlMessage struct {
	Type      string `json:"type"`
	CSRF      string `json:"csrf"`
	Direction string `json:"direction"`
	VoiceMode string `json:"voiceMode"`
}
type controlFrame struct {
	kind int
	data []byte
	err  error
}

func (a *application) reserveControl(id string) bool {
	a.controlMu.Lock()
	defer a.controlMu.Unlock()
	if a.controllers[id] {
		return false
	}
	a.controllers[id] = true
	return true
}
func (a *application) releaseControl(id string) {
	a.controlMu.Lock()
	delete(a.controllers, id)
	a.controlMu.Unlock()
}
func controlProblem(ws *websocket.Conn, c camera, err error) {
	// Never expose payloads, raw addresses, credentials or user-controlled strings.
	stage, ret := "protocolo", 0
	var ce *controlError
	if errors.As(err, &ce) {
		stage, ret = ce.Stage, ce.Ret
	}
	detail := ""
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		detail = " (tempo limite)"
	}
	text := fmt.Sprintf("Controle DVRIP indisponivel: %s%s; Ret=%d. Verifique o servico SENTINELLA e TCP %d.", stage, detail, ret, c.Port)
	ws.SetWriteDeadline(time.Now().Add(time.Second))
	_ = ws.WriteJSON(map[string]any{"type": "error", "message": text})
}
func (a *application) control(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	c, ok := a.privateCameras[q.Get("camera")]
	mode := q.Get("mode")
	if !ok || len(q) != 2 || len(q["camera"]) != 1 || len(q["mode"]) != 1 || (mode != "ptz" && mode != "talk") {
		problem(w, 400, "Controle invalido.")
		return
	}
	if !a.reserveControl(c.ID) {
		problem(w, 409, "Esta camera ja esta sendo controlada. Aguarde.")
		return
	}
	defer a.releaseControl(c.ID)
	u := websocket.Upgrader{CheckOrigin: sameOrigin}
	ws, err := u.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	if !a.auth.attach(key, ws) {
		return
	}
	defer a.auth.detach(key, ws)
	ws.SetReadLimit(2048)
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var hello controlMessage
	if ws.ReadJSON(&hello) != nil || hello.Type != "hello" || subtle.ConstantTimeCompare([]byte(hello.CSRF), []byte(s.csrf)) != 1 {
		return
	}
	audioCommand := uint16(1432)
	if hello.VoiceMode == "xm" {
		audioCommand = 1430
	} else if hello.VoiceMode != "" && hello.VoiceMode != "standard" {
		return
	}
	d, err := dialControl(c)
	if err != nil {
		controlProblem(ws, c, err)
		return
	}
	defer d.conn.Close()
	done := make(chan struct{})
	defer close(done)
	stopAck := make(chan struct{}, 1)
	readerDone := make(chan struct{})
	readerStarted := false
	// Closing a page/revoking the session interrupts reads. PTZ always receives a
	// best-effort Stop on every exit, including timeouts and protocol failures.
	moving, talking := false, false
	defer func() {
		if moving {
			_ = d.ptz("stop", false)
		}
		if talking {
			// Keep the duplex reader alive until Stop is acknowledged. Closing
			// TCP with an unread Start ACK can generate RST on Linux and discard
			// the newly written Stop before the camera application reads it.
			for len(stopAck) > 0 {
				<-stopAck
			}
			if d.talk("Stop") == nil && readerStarted {
				timer := time.NewTimer(time.Second)
				select {
				case <-stopAck:
				case <-readerDone:
				case <-timer.C:
				}
				timer.Stop()
			}
		}
	}()
	if mode == "talk" {
		if err = d.talk("Claim"); err != nil {
			controlProblem(ws, c, err)
			return
		}
		talking = true
		if err = d.talk("Start"); err != nil {
			controlProblem(ws, c, err)
			return
		}
	}
	incoming := make(chan controlFrame, 4)
	go func() {
		for {
			ws.SetReadDeadline(time.Now().Add(3 * time.Second))
			k, b, e := ws.ReadMessage()
			select {
			case incoming <- controlFrame{k, b, e}:
			case <-done:
				return
			}
			if e != nil {
				return
			}
		}
	}()
	// Duplex talk can return audio and ACKs. Drain bounded packets, reject remote
	// errors, and avoid blocking the device's receive window.
	failed := make(chan error, 1)
	if mode == "talk" {
		readerStarted = true
		go func() {
			defer close(readerDone)
			for {
				d.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				cmd, b, e := d.packet()
				if e != nil {
					var n net.Error
					if errors.As(e, &n) && n.Timeout() {
						select {
						case <-done:
							return
						default:
							continue
						}
					}
					select {
					case failed <- e:
					case <-done:
					}
					return
				}
				if cmd == 1431 || cmd == 1435 {
					var r struct{ Ret int }
					if json.Unmarshal(trimControlJSON(b), &r) == nil && r.Ret != 100 && r.Ret != 515 {
						select {
						case failed <- &controlError{Stage: "voz", Ret: r.Ret}:
						case <-done:
						}
						return
					}
					if cmd == 1435 && (r.Ret == 100 || r.Ret == 515) {
						select {
						case stopAck <- struct{}{}:
						default:
						}
					}
				}
			}
		}()
	}
	ws.SetWriteDeadline(time.Now().Add(time.Second))
	if ws.WriteJSON(map[string]string{"type": "ready"}) != nil {
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	began := time.Now()
	last := began
	lastAudio := began
	alive := began
	var audioFrames int
	for {
		select {
		case err := <-failed:
			controlProblem(ws, c, err)
			return
		case now := <-ticker.C:
			if now.Sub(began) > 60*time.Second || now.Sub(last) > 800*time.Millisecond || (moving && now.Sub(began) > 15*time.Second) || (talking && now.Sub(lastAudio) > 3*time.Second) {
				return
			}
			if talking && now.Sub(alive) > 5*time.Second {
				if d.jsonWrite(1006, map[string]any{"Name": "KeepAlive", "SessionID": fmt.Sprintf("0x%08X", d.session)}) != nil {
					return
				}
				alive = now
			}
		case f := <-incoming:
			if f.err != nil {
				return
			}
			now := time.Now()
			if f.kind == websocket.BinaryMessage {
				if mode != "talk" || len(f.data) != 320 {
					return
				}
				audioFrames++
				if float64(audioFrames) > now.Sub(began).Seconds()*25+10 {
					return
				}
				last = now
				lastAudio = now
				if err = d.audio(f.data, audioCommand); err != nil {
					controlProblem(ws, c, err)
					return
				}
				continue
			}
			var m controlMessage
			if f.kind != websocket.TextMessage || json.Unmarshal(f.data, &m) != nil {
				return
			}
			switch m.Type {
			case "halt":
				if mode != "ptz" {
					return
				}
				if err = d.ptz("stop", true); err != nil {
					controlProblem(ws, c, err)
				}
				return
			case "beat":
				last = now
			case "stop":
				return
			case "move":
				if mode != "ptz" || moving || m.Direction == "stop" || ptzDirections[m.Direction] == "" {
					return
				}
				moving = true
				if err = d.ptz(m.Direction, true); err != nil {
					controlProblem(ws, c, err)
					return
				}
				last = time.Now()
			default:
				return
			}
		}
	}
}
