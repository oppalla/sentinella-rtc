package dvrip

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

func xmTestKeyframe() []byte {
	b := make([]byte, 22)
	copy(b, []byte{0, 0, 1, 0xfc, 0x52, 10, 32, 68})
	binary.LittleEndian.PutUint32(b[12:], 6)
	copy(b[16:], []byte{0, 0, 0, 1, 0x65, 0x88})
	return b
}

func TestXmInitialTailAndSplitKeyframe(t *testing.T) {
	key := xmTestKeyframe()
	chunks := [][]byte{bytes.Repeat([]byte{0x99}, 25), append([]byte{0x88, 0x77}, key[:2]...), key[2:18], key[18:]}
	c := xmTestClient(t, []uint16{1412, 1412, 1412, 1412}, chunks)
	tag, packet, err := c.ReadPacket()
	if err != nil || tag != 0xfc || !bytes.Equal(packet, key) {
		t.Fatalf("keyframe inicial nao preservado: %v", err)
	}
}

func TestXmInitialFalseHeaderSkipped(t *testing.T) {
	bad := xmTestKeyframe()
	copy(bad[16:], []byte{9, 9, 9, 9, 9, 9})
	key := xmTestKeyframe()
	payload := append(bytes.Repeat([]byte{0x99}, 16), bad...)
	payload = append(payload, key...)
	c := xmTestClient(t, []uint16{1412}, [][]byte{payload})
	_, packet, err := c.ReadPacket()
	if err != nil || !bytes.Equal(packet, key) {
		t.Fatalf("cabecalho sem Annex-B aceito: %v", err)
	}
}

func TestXmMidstreamCorruptionStillFails(t *testing.T) {
	payload := append(xmTestKeyframe(), bytes.Repeat([]byte{0x99}, 20)...)
	c := xmTestClient(t, []uint16{1412}, [][]byte{payload})
	if _, _, err := c.ReadPacket(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ReadPacket(); err == nil {
		t.Fatal("corrupcao intermediaria foi ignorada")
	}
}

func TestXmInitialNoKeyframeFails(t *testing.T) {
	c := xmTestClient(t, []uint16{1412}, [][]byte{bytes.Repeat([]byte{0x99}, 64)})
	if _, _, err := c.ReadPacket(); err == nil {
		t.Fatal("dados sem keyframe foram aceitos")
	}
}

func TestXmProbeReplayRealigns(t *testing.T) {
	key := xmTestKeyframe()
	payload := append(bytes.Repeat([]byte{0x99}, 20), key...)
	header := make([]byte, 20)
	header[0] = 255
	binary.LittleEndian.PutUint16(header[14:], 1412)
	binary.LittleEndian.PutUint32(header[16:], uint32(len(payload)))
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	// Manter o transporte aberto durante o replay, sem corrida com Close do peer.
	rd := core.NewReadBuffer(bytes.NewReader(append(header, payload...)))
	rd.BufferSize = 1024
	c := &Client{conn: client, rd: rd}
	if _, _, err := c.ReadPacket(); err != nil {
		t.Fatal(err)
	}
	c.buf = nil
	c.mediaAligned = false
	rd.Reset()
	_, packet, err := c.ReadPacket()
	if err != nil || !bytes.Equal(packet, key) {
		t.Fatalf("replay do probe nao realinhou: %v", err)
	}
}

func TestXmInitialAlignedAudioPreserved(t *testing.T) {
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	c := xmTestClient(t, []uint16{1412}, [][]byte{audio})
	tag, packet, err := c.ReadPacket()
	if err != nil || tag != 0xfa || !bytes.Equal(packet, audio) {
		t.Fatalf("audio alinhado foi descartado: %v", err)
	}
}

func TestXmFrameSizeBound(t *testing.T) {
	b := xmTestKeyframe()
	binary.LittleEndian.PutUint32(b[12:], 32*1024*1024)
	c := xmTestClient(t, []uint16{1412}, [][]byte{b})
	_, _, err := c.ReadPacket()
	if err == nil || err == io.EOF {
		t.Fatalf("tamanho impossivel nao rejeitado: %v", err)
	}
}
