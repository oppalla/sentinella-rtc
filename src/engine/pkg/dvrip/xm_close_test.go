package dvrip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func xmAssertStartClosesFailedSession(t *testing.T, wire []byte, monotonic bool) {
	t.Helper()
	conn, peer := net.Pipe()
	c := &Client{conn: conn, rd: bytes.NewReader(wire), mediaAssemble: true, xmMonotonic: monotonic, xmKeepAlive: true}
	t.Cleanup(func() { _ = c.Close(); _ = peer.Close() })
	c.xmSession.interval = time.Hour
	c.startXMKeepAlive()
	producer := &Producer{client: c, xmTimeline: &xmTimeline{}}
	if err := producer.Start(); err == nil || !strings.Contains(err.Error(), "cabecalho de quadro invalido") {
		t.Fatalf("falha de enquadramento nao reproduzida: %v", err)
	}
	_ = peer.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("Start retornou, mas a conexao antiga permaneceu aberta: %v", err)
	}
	select {
	case <-c.xmSession.done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("KeepAlive permaneceu ativo depois da falha do produtor")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("fechamento posterior deixou de ser idempotente: %v", err)
	}
}

func TestXmProducerStartClosesMalformedSession(t *testing.T) {
	payload := append(xmTestKeyframe(), bytes.Repeat([]byte{0x42}, 32)...)
	wire := make([]byte, 20)
	wire[0] = 255
	binary.LittleEndian.PutUint16(wire[14:], 1412)
	binary.LittleEndian.PutUint32(wire[16:], uint32(len(payload)))
	wire = append(wire, payload...)
	t.Run("monotonico", func(t *testing.T) { xmAssertStartClosesFailedSession(t, wire, true) })
	t.Run("legado", func(t *testing.T) { xmAssertStartClosesFailedSession(t, wire, false) })
}

func TestXmCapturedStartClosesMalformedSession(t *testing.T) {
	input := os.Getenv("NVR_ACTIVE_ERROR_INPUT")
	if input == "" {
		t.Skip("sem fixture privado de falha durante streaming")
	}
	wire, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	// Recusar autenticacao capturada: somente mensagens de midia completas.
	for offset := 0; offset < len(wire); {
		if len(wire)-offset < 20 || wire[offset] != 255 || binary.LittleEndian.Uint16(wire[offset+14:]) != 1412 {
			t.Fatal("fixture contem algo diferente de midia DVRIP")
		}
		size := uint64(binary.LittleEndian.Uint32(wire[offset+16:]))
		if size > uint64(len(wire)-offset-20) {
			t.Fatal("mensagem DVRIP truncada no fixture")
		}
		offset += 20 + int(size)
	}
	xmAssertStartClosesFailedSession(t, wire, true)
}
