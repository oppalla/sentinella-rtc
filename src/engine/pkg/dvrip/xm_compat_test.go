package dvrip

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"testing"
)

func xmTestClient(t *testing.T, commands []uint16, payloads [][]byte) *Client {
	t.Helper()
	r, w := net.Pipe()
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	go func() {
		defer w.Close()
		for i, payload := range payloads {
			b := make([]byte, 20+len(payload))
			b[0] = 255
			binary.LittleEndian.PutUint16(b[14:], commands[i])
			binary.LittleEndian.PutUint32(b[16:], uint32(len(payload)))
			copy(b[20:], payload)
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	}()
	return &Client{conn: r, rd: r}
}

func TestXmJSONTerminators(t *testing.T) {
	for name, suffix := range map[string]string{"NUL": "\x00", "LF_NUL": "\n\x00", "sem_terminador": "", "CRLF_NUL": "\r\n\x00"} {
		t.Run(name, func(t *testing.T) {
			c := xmTestClient(t, []uint16{1001}, [][]byte{[]byte(`{"Ret":100,"AliveInterval":30}` + suffix)})
			reply, err := c.ReadJSON()
			if err != nil || reply["Ret"] != float64(100) {
				t.Fatalf("JSON valido recusado: %v", err)
			}
		})
	}
}

func TestXmRejectsTruncatedJSON(t *testing.T) {
	c := xmTestClient(t, []uint16{1001}, [][]byte{[]byte(`{"Ret":100` + "\x00")})
	if _, err := c.ReadJSON(); err == nil {
		t.Fatal("JSON incompleto foi aceito")
	}
}

func TestXmSkipsStartAcknowledgement(t *testing.T) {
	c := xmTestClient(t, []uint16{1411, 1412}, [][]byte{[]byte(`{"Ret":100}` + "\x00"), []byte{0, 0, 1, 0xfd, 1, 2, 3, 4}})
	b, err := c.readMediaChunk()
	if err != nil || len(b) != 8 || b[3] != 0xfd {
		t.Fatalf("ACK misturado ao video: %v", err)
	}
}

func TestXmRejectsStartFailure(t *testing.T) {
	c := xmTestClient(t, []uint16{1411}, [][]byte{[]byte(`{"Ret":106}` + "\x00")})
	if _, err := c.readMediaChunk(); err == nil {
		t.Fatal("Start recusado foi ignorado")
	}
}

func TestXmPreLoginMatchesCapturedFraming(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	result := make(chan error, 1)
	go func() {
		defer peer.Close()
		header := make([]byte, 20)
		if _, err := io.ReadFull(peer, header); err != nil {
			result <- err
			return
		}
		if header[0] != 255 || header[1] != 0 || binary.LittleEndian.Uint32(header[4:]) != 99999 || binary.LittleEndian.Uint32(header[8:]) != 0 || header[12] != 99 || header[13] != 0 || binary.LittleEndian.Uint16(header[14:]) != 1413 {
			result <- fmt.Errorf("cabecalho nao corresponde a negociacao do VMS")
			return
		}
		payload := make([]byte, binary.LittleEndian.Uint32(header[16:]))
		if _, err := io.ReadFull(peer, payload); err != nil {
			result <- err
			return
		}
		var request struct {
			Name      string
			SessionID string
			OPMonitor struct {
				Action    string
				Parameter struct {
					Channel    int
					CombinMode string
					StreamType string
					TransMode  string
				}
			}
		}
		if err := json.Unmarshal(payload, &request); err != nil {
			result <- err
			return
		}
		p := request.OPMonitor.Parameter
		if request.Name != "OPMonitor" || request.SessionID != "0x1" || request.OPMonitor.Action != "Claim" || p.Channel != 0 || p.CombinMode != "CONNECT_ALL" || p.StreamType != "Main" || p.TransMode != "TCP" {
			result <- fmt.Errorf("JSON nao corresponde a negociacao do VMS")
			return
		}
		reply := []byte(`{"Ret":100,"Bits":0}` + "\x00")
		header = make([]byte, 20)
		header[0] = 255
		binary.LittleEndian.PutUint32(header[4:], 99999)
		binary.LittleEndian.PutUint16(header[14:], 1414)
		binary.LittleEndian.PutUint32(header[16:], uint32(len(reply)))
		_, err := peer.Write(append(header, reply...))
		result <- err
	}()
	c := &Client{conn: client, rd: client, session: 123, seq: 37, stream: `{"Channel":0,"CombinMode":"NONE","StreamType":"Main","TransMode":"TCP"}`}
	if err := c.negotiateXM(); err != nil {
		t.Fatalf("negociacao: %v", err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if c.session != 0 || c.seq != 0 {
		t.Fatal("Login herdaria sessao/sequencia da negociacao")
	}
}
