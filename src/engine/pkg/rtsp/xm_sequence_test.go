package rtsp

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/pion/rtp"
)

func TestXmOutgoingAudioSequenceSurvivesProducerReplacement(t *testing.T) {
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	c := &Conn{conn: conn, state: StatePlay, playOK: true, Transport: "tcp"}
	codec := &core.Codec{Name: core.CodecPCMA, ClockRate: 8000, PayloadType: 8}
	send := c.packetWriter(codec, 2, 97)
	received := make(chan []rtp.Packet, 1)
	go func() {
		var packets []rtp.Packet
		_ = peer.SetReadDeadline(time.Now().Add(time.Second))
		for i := 0; i < 2; i++ {
			h := make([]byte, 4)
			if _, err := io.ReadFull(peer, h); err != nil {
				break
			}
			b := make([]byte, binary.BigEndian.Uint16(h[2:]))
			if _, err := io.ReadFull(peer, b); err != nil {
				break
			}
			var p rtp.Packet
			if p.Unmarshal(b) != nil {
				break
			}
			packets = append(packets, p)
		}
		received <- packets
	}()
	payload := []byte{1, 2, 3, 4}
	for i, seq := range []uint16{900, 1} {
		send(&rtp.Packet{Header: rtp.Header{Version: 2, Marker: true, SequenceNumber: seq, Timestamp: 1000 + uint32(i*320)}, Payload: payload})
	}
	packets := <-received
	if len(packets) != 2 {
		t.Fatal("missing outgoing RTP packets")
	}
	if packets[1].SequenceNumber-packets[0].SequenceNumber != 1 {
		t.Fatal("outgoing sequence followed source reset")
	}
	if packets[1].Timestamp-packets[0].Timestamp != 320 || !bytes.Equal(packets[0].Payload, payload) || !bytes.Equal(packets[1].Payload, payload) {
		t.Fatal("timestamps or payload changed")
	}
}

func TestXmSenderWaitsForPlayInsteadOfDroppingProbeFrame(t *testing.T) {
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	c := NewServer(conn)
	c.mode = core.ModePassiveConsumer
	c.state = StateSetup
	c.Transport = "tcp"
	send := c.packetWriter(&core.Codec{Name: core.CodecPCMA, ClockRate: 8000, PayloadType: 8}, 0, 97)
	done := make(chan struct{})
	go func() {
		send(&rtp.Packet{Header: rtp.Header{Version: 2, Marker: true, Timestamp: 100}, Payload: []byte{1, 2, 3}})
		close(done)
	}()
	_ = peer.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	b := make([]byte, 19)
	if _, err := peer.Read(b); err == nil {
		t.Fatal("media sent before PLAY")
	}
	c.playOK = true
	c.xmPlayOnce.Do(func() { close(c.xmPlayReady) })
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := io.ReadFull(peer, b); err != nil {
		t.Fatal("probe packet lost after PLAY:", err)
	}
	if !bytes.Equal(b[16:], []byte{1, 2, 3}) {
		t.Fatal("probe payload changed")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sender remained blocked")
	}
}
