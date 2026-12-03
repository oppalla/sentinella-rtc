package dvrip

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"io"
	"net"
	"os"
	"testing"
)

func xmAssemblerFixture(t *testing.T, markers []byte, payloads [][]byte) *Client {
	t.Helper()
	var wire bytes.Buffer
	for i, p := range payloads {
		h := make([]byte, 20)
		h[0] = 255
		h[1] = 1
		h[3] = markers[i]
		binary.LittleEndian.PutUint16(h[14:], 1412)
		binary.LittleEndian.PutUint32(h[16:], uint32(len(p)))
		wire.Write(h)
		wire.Write(p)
	}
	conn, peer := net.Pipe()
	t.Cleanup(func() { conn.Close(); peer.Close() })
	return &Client{conn: conn, rd: bytes.NewReader(wire.Bytes()), mediaAssemble: true}
}

func TestXmAssemblerInterleavedAudioAndSplitVideo(t *testing.T) {
	key := xmTestKeyframe()
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	c := xmAssemblerFixture(t, []byte{0, 128, 0}, [][]byte{key[:10], audio, key[10:]})
	tag, p, err := c.ReadPacket()
	if err != nil || tag != 0xfa || !bytes.Equal(p, audio) {
		t.Fatalf("audio nao preservado: %v", err)
	}
	tag, p, err = c.ReadPacket()
	if err != nil || tag != 0xfc || !bytes.Equal(p, key) {
		t.Fatalf("video nao preservado: %v", err)
	}
}

func TestXmAssemblerTruncatedFrameDoesNotConsumeNext(t *testing.T) {
	truncated := make([]byte, 16)
	copy(truncated, []byte{0, 0, 1, 0xfd})
	binary.LittleEndian.PutUint32(truncated[4:], 100)
	key := xmTestKeyframe()
	c := xmAssemblerFixture(t, []byte{0, 0}, [][]byte{truncated, key})
	tag, p, err := c.ReadPacket()
	if err != nil || tag != 0xfc || !bytes.Equal(p, key) || c.assemblerDrops != 1 {
		t.Fatalf("quadro seguinte nao preservado: %v, descartes=%d", err, c.assemblerDrops)
	}
}

func TestXmAssemblerAudioBatch(t *testing.T) {
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	c := xmAssemblerFixture(t, []byte{128}, [][]byte{bytes.Repeat(audio, 25)})
	for i := 0; i < 25; i++ {
		tag, p, err := c.ReadPacket()
		if err != nil || tag != 0xfa || !bytes.Equal(p, audio) {
			t.Fatalf("audio %d: %v", i, err)
		}
	}
}

func TestXmAssemblerInvalidSizeRejected(t *testing.T) {
	for _, size := range []uint32{0, 32 * 1024 * 1024, 0xfffffff8} {
		key := xmTestKeyframe()
		binary.LittleEndian.PutUint32(key[12:], size)
		c := xmAssemblerFixture(t, []byte{0}, [][]byte{key})
		if _, _, err := c.ReadPacket(); err == nil {
			t.Fatalf("tamanho impossivel aceito: %d", size)
		}
	}
}

func TestXmAssemblerProbeReplayResetsPendingState(t *testing.T) {
	key := xmTestKeyframe()
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	c := xmAssemblerFixture(t, []byte{0, 128, 0}, [][]byte{key[:10], audio, key[10:]})
	rd := core.NewReadBuffer(c.rd)
	rd.BufferSize = 1024
	c.rd = rd
	if tag, _, err := c.ReadPacket(); err != nil || tag != 0xfa {
		t.Fatalf("probe: %v", err)
	}
	c.resetMediaAssembler()
	rd.Reset()
	if tag, _, err := c.ReadPacket(); err != nil || tag != 0xfa {
		t.Fatalf("replay audio: %v", err)
	}
	tag, p, err := c.ReadPacket()
	if err != nil || tag != 0xfc || !bytes.Equal(p, key) {
		t.Fatalf("replay video: %v", err)
	}
}

func TestXmCapturedAssemblerReplay(t *testing.T) {
	input := os.Getenv("NVR_FRAME_INPUT")
	if input == "" {
		t.Skip("sem fixture local de remontagem")
	}
	wire, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	c := &Client{conn: conn, rd: bytes.NewReader(wire), mediaAssemble: true}
	hash := sha256.New()
	video, audio, keyframes := 0, 0, 0
	for {
		tag, p, readErr := c.ReadPacket()
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
				t.Fatal(readErr)
			}
			break
		}
		switch tag {
		case 0xfc, 0xfe:
			video++
			keyframes++
			hash.Write(p[16:])
		case 0xfd:
			video++
			hash.Write(p[8:])
		case 0xfa:
			audio += len(p) - 8
		}
	}
	expected := os.Getenv("NVR_FRAME_HASH")
	if expected == "" || hex.EncodeToString(hash.Sum(nil)) != expected {
		t.Fatal("quadros completos diferem da referencia independente")
	}
	if c.assemblerDrops != 1 || video != 128 || keyframes != 6 || audio != 116480 {
		t.Fatalf("contagens inesperadas: descartes=%d video=%d I=%d audio=%d", c.assemblerDrops, video, keyframes, audio)
	}
	t.Logf("Captura real: 128 blocos completos identicos a referencia, 6 keyframes, 116480 bytes de audio, 1 quadro incompleto descartado")
}
