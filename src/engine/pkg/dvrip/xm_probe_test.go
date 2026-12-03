package dvrip

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func xmProbeFixture(t *testing.T, send func(net.Conn)) *Producer {
	t.Helper()
	conn, peer := net.Pipe()
	t.Cleanup(func() { conn.Close(); peer.Close() })
	c := &Client{conn: conn, rd: conn, stream: `{"Channel":0}`, mediaAssemble: true, xmMonotonic: true, xmRequireAudio: true}
	go func() {
		defer peer.Close()
		for _, command := range []uint16{1413, 1410} {
			h := make([]byte, 20)
			if _, err := io.ReadFull(peer, h); err != nil {
				return
			}
			if binary.LittleEndian.Uint16(h[14:]) != command {
				t.Error("unexpected probe command")
				return
			}
			b := make([]byte, binary.LittleEndian.Uint32(h[16:]))
			if _, err := io.ReadFull(peer, b); err != nil {
				return
			}
			if command == 1413 {
				if err := xmProbeWrite(peer, 1414, 0, []byte(`{"Ret":100}`)); err != nil {
					return
				}
			}
		}
		send(peer)
	}()
	return &Producer{client: c}
}

func xmProbeWrite(conn net.Conn, command uint16, marker byte, payload []byte) error {
	h := make([]byte, 20)
	h[0] = 255
	h[3] = marker
	binary.LittleEndian.PutUint16(h[14:], command)
	binary.LittleEndian.PutUint32(h[16:], uint32(len(payload)))
	_, err := conn.Write(append(h, payload...))
	return err
}

func TestXmProbeAcceptsSplitKeyframeAndRequiredAudioWithinBudget(t *testing.T) {
	key := xmTestKeyframe()
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	p := xmProbeFixture(t, func(peer net.Conn) {
		if xmProbeWrite(peer, 1412, 0, key[:10]) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
		if xmProbeWrite(peer, 1412, 128, audio) != nil {
			return
		}
		_ = xmProbeWrite(peer, 1412, 0, key[10:])
	})
	if err := p.probeXMTimeWithin(time.Second); err != nil {
		t.Fatal(err)
	}
	if p.video == nil || p.audio == nil || len(p.xmFrames) != 2 {
		t.Fatal("required media missing")
	}
	if !bytes.Equal(p.xmFrames[0].data, audio) || !bytes.Equal(p.xmFrames[1].data, key) {
		t.Fatal("probe changed or lost payload")
	}
	if !p.client.xmProbeDeadline.IsZero() {
		t.Fatal("initial deadline leaked into active capture")
	}
	remaining := time.Until(p.client.xmReadDeadline())
	if remaining < 14*time.Second || remaining > 16*time.Second {
		t.Fatal("active read timeout changed")
	}
}

func TestXmProbeHasAbsoluteLimitEvenWithControlTraffic(t *testing.T) {
	p := xmProbeFixture(t, func(peer net.Conn) {
		if xmProbeWrite(peer, 1412, 0, xmTestKeyframe()) != nil {
			return
		}
		for {
			time.Sleep(10 * time.Millisecond)
			if xmProbeWrite(peer, 1007, 0, []byte(`{"Ret":100}`)) != nil {
				return
			}
		}
	})
	began := time.Now()
	err := p.probeXMTimeWithin(200 * time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "video=true audio=false") {
		t.Fatalf("missing audio not diagnosed: %v", err)
	}
	if time.Since(began) > 2*time.Second {
		t.Fatal("control traffic extended probe deadline")
	}
	if !p.client.xmProbeDeadline.IsZero() {
		t.Fatal("failed probe kept initial deadline")
	}
}
