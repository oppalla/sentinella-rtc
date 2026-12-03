package main

// DVRIP control is independent of the media engine and never rewrites camera
// configuration. Protocol references and compatibility limits are in the guide.
import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

type controlError struct {
	Stage string
	Ret   int
	Cause error
}

func (e *controlError) Error() string { return "DVRIP control: " + e.Stage }
func (e *controlError) Unwrap() error { return e.Cause }

type dvrControl struct {
	conn                        net.Conn
	session, seq, headerSession uint32
	lastPTZ                     string
	responseBody                []byte
}

func sofiaControlHash(s string) string {
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	b := md5.Sum([]byte(s))
	out := make([]byte, 8)
	for i := range out {
		out[i] = chars[(uint16(b[i*2])+uint16(b[i*2+1]))%62]
	}
	return string(out)
}
func dialControl(c camera) (*dvrControl, error) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), 3*time.Second)
	if err != nil {
		return nil, &controlError{Stage: "conexao", Cause: err}
	}
	d := &dvrControl{conn: conn}
	ok := false
	defer func() {
		if !ok {
			conn.Close()
		}
	}()
	// This is the same pre-login claim as the existing XM media adapter. It
	// negotiates the session only; OPMonitor Start is never sent here.
	if c.Prelogin {
		d.session = 99999
		raw := []byte(`{"Name":"OPMonitor","SessionID":"0x1","OPMonitor":{"Action":"Claim","Parameter":{"Channel":0,"CombinMode":"CONNECT_ALL","StreamType":"Main","TransMode":"TCP"}}}`)
		if err = d.write(1413, raw, 99); err != nil {
			return nil, err
		}
		if err = d.response(1414); err != nil {
			return nil, err
		}
		d.session = 0
		d.seq = 0
	}
	login := map[string]any{"EncryptType": "MD5", "LoginType": "DVRIP-Web", "UserName": c.User, "PassWord": sofiaControlHash(c.Password)}
	if c.Prelogin {
		login["CommunicateKey"] = ""
	}
	if err = d.request(1000, login); err != nil {
		return nil, err
	}
	ok = true
	return d, nil
}
func (d *dvrControl) write(cmd uint16, body []byte, marker byte) error {
	h := make([]byte, 20)
	h[0] = 255
	h[12] = marker
	binary.LittleEndian.PutUint32(h[4:], d.session)
	binary.LittleEndian.PutUint32(h[8:], d.seq)
	d.seq++
	binary.LittleEndian.PutUint16(h[14:], cmd)
	binary.LittleEndian.PutUint32(h[16:], uint32(len(body)))
	d.conn.SetWriteDeadline(time.Now().Add(time.Second))
	packet := append(h, body...)
	for len(packet) > 0 {
		n, err := d.conn.Write(packet)
		if err != nil {
			return &controlError{Stage: "envio", Cause: err}
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		packet = packet[n:]
	}
	return nil
}
func (d *dvrControl) jsonWrite(cmd uint16, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return d.write(cmd, append(b, '\n', 0), 0)
}
func (d *dvrControl) packet() (uint16, []byte, error) {
	h := make([]byte, 20)
	if _, e := io.ReadFull(d.conn, h); e != nil {
		return 0, nil, e
	}
	size := binary.LittleEndian.Uint32(h[16:])
	if h[0] != 255 || size > 1024*1024 {
		return 0, nil, errors.New("invalid control packet")
	}
	b := make([]byte, size)
	if _, e := io.ReadFull(d.conn, b); e != nil {
		return 0, nil, e
	}
	d.headerSession = binary.LittleEndian.Uint32(h[4:])
	return binary.LittleEndian.Uint16(h[14:]), b, nil
}
func (d *dvrControl) response(expected uint16) error {
	d.conn.SetReadDeadline(time.Now().Add(time.Second))
	for i := 0; i < 16; i++ {
		cmd, b, err := d.packet()
		if err != nil {
			return &controlError{Stage: "resposta", Cause: err}
		}
		if cmd == 1504 {
			continue
		}
		if cmd != expected {
			return &controlError{Stage: "protocolo"}
		}
		var r struct {
			Ret       int
			SessionID string
		}
		if json.Unmarshal(trimControlJSON(b), &r) != nil {
			return &controlError{Stage: "json"}
		}
		if r.Ret != 100 && r.Ret != 515 {
			return &controlError{Stage: "recusado", Ret: r.Ret}
		}
		d.responseBody = append(d.responseBody[:0], trimControlJSON(b)...)
		if d.headerSession != 0 {
			d.session = d.headerSession
		}
		if s, e := strconv.ParseUint(r.SessionID, 0, 32); e == nil && s != 0 {
			d.session = uint32(s)
		}
		return nil
	}
	return &controlError{Stage: "limite"}
}
func trimControlJSON(b []byte) []byte { return bytes.TrimRight(b, "\x00\n\r\t ") }
func (d *dvrControl) request(cmd uint16, v any) error {
	if err := d.jsonWrite(cmd, v); err != nil {
		return err
	}
	return d.response(cmd + 1)
}
func (d *dvrControl) command(name string, body any) map[string]any {
	return map[string]any{"Name": name, "SessionID": fmt.Sprintf("0x%08X", d.session), name: body}
}

// User calibration: all five cameras report horizontal movement reversed.
// Only map the UI direction; lastPTZ stores the wire command for matching Stop.
var ptzDirections = map[string]string{"up": "DirectionUp", "down": "DirectionDown", "left": "DirectionRight", "right": "DirectionLeft", "stop": "Stop"}

func (d *dvrControl) ptz(direction string, wait bool) error {
	cmd, ok := ptzDirections[direction]
	if !ok {
		return errors.New("invalid direction")
	}
	// XM directional control uses Preset=65535 to start and the same direction
	// with Preset=-1 to stop. A successful ACK with -1 does not imply movement.
	preset := 65535
	if direction == "stop" {
		preset = -1
		cmd = d.lastPTZ
		if cmd == "" {
			cmd = "DirectionUp"
		}
	} else {
		d.lastPTZ = cmd
	}
	body := d.command("OPPTZControl", map[string]any{"Command": cmd, "Parameter": map[string]any{"Channel": 0, "Step": 3, "Preset": preset, "Tour": 0, "Pattern": "SetBegin", "MenuOpts": "Enter", "AUX": map[string]any{"Number": 0, "Status": "On"}, "POINT": map[string]int{"top": 0, "bottom": 0, "left": 0, "right": 0}}})
	if wait {
		return d.request(1400, body)
	}
	return d.jsonWrite(1400, body)
}
func (d *dvrControl) talk(action string) error {
	v := d.command("OPTalk", map[string]any{"Action": action, "AudioFormat": map[string]any{"EncodeType": "G711_ALAW", "SampleRate": 8, "SampleBit": 8, "BitRate": 128}})
	if action == "Claim" {
		return d.request(1434, v)
	}
	if action == "Start" {
		return d.jsonWrite(1430, v)
	}
	return d.jsonWrite(1434, v)
}
func (d *dvrControl) audio(frame []byte, cmd uint16) error {
	if len(frame) != 320 {
		return errors.New("invalid audio frame")
	}
	b := make([]byte, 328)
	copy(b, []byte{0, 0, 1, 0xfa, 14, 2, 64, 1})
	copy(b[8:], frame)
	return d.write(cmd, b, 0)
}
