package dvrip

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
)

func TestXmOptInRecoveryKeepsAudioFrames(t *testing.T) {
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	payload := append(xmTestKeyframe(), bytes.Repeat([]byte{0xd5}, 16)...)
	payload = append(payload, audio...)
	payload = append(payload, audio...)
	c := xmTestClient(t, []uint16{1412}, [][]byte{payload})
	c.mediaRecover = true
	if _, _, err := c.ReadPacket(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		tag, p, err := c.ReadPacket()
		if err != nil || tag != 0xfa || !bytes.Equal(p, audio) {
			t.Fatalf("audio %d nao preservado: %v", i, err)
		}
	}
}

func TestXmRecoveryRequiresConsecutiveHeaders(t *testing.T) {
	audio := []byte{0, 0, 1, 0xfa, 14, 2, 8, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	payload := append(xmTestKeyframe(), bytes.Repeat([]byte{0x99}, 16)...)
	payload = append(payload, audio...)
	payload = append(payload, bytes.Repeat([]byte{0x99}, 32)...)
	c := xmTestClient(t, []uint16{1412}, [][]byte{payload})
	c.mediaRecover = true
	if _, _, err := c.ReadPacket(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ReadPacket(); err == nil {
		t.Fatal("cabecalho isolado aceito como recuperacao")
	}
}

// Fixture opcional permanece local, sem incorporar imagens pessoais aos fontes.
func TestXmCapturedRecoveryReplay(t *testing.T) {
	input := os.Getenv("NVR_REPLAY_INPUT")
	if input == "" {
		t.Skip("sem fixture local de captura")
	}
	wire, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	run := func(recover bool) (int, int, [32]byte, error) {
		conn, peer := net.Pipe()
		defer conn.Close()
		defer peer.Close()
		c := &Client{conn: conn, rd: bytes.NewReader(wire), mediaRecover: recover}
		hash := sha256.New()
		videos, audio := 0, 0
		for {
			tag, p, readErr := c.ReadPacket()
			if readErr != nil {
				var sum [32]byte
				copy(sum[:], hash.Sum(nil))
				return videos, audio, sum, readErr
			}
			switch tag {
			case 0xfc, 0xfe:
				videos++
				_, _ = hash.Write(p[16:])
			case 0xfd:
				videos++
				_, _ = hash.Write(p[8:])
			case 0xfa:
				audio += len(p) - 8
			}
		}
	}
	strictVideo, strictAudio, strictHash, strictErr := run(false)
	if strictErr == nil || !strings.Contains(strictErr.Error(), "alinhamento") {
		t.Fatalf("falha original nao reproduzida: %v", strictErr)
	}
	recoveredVideo, recoveredAudio, recoveredHash, recoveredErr := run(true)
	if !errors.Is(recoveredErr, io.EOF) && !errors.Is(recoveredErr, io.ErrUnexpectedEOF) {
		t.Fatalf("replay nao recuperou: %v", recoveredErr)
	}
	if recoveredVideo != strictVideo || recoveredHash != strictHash {
		t.Fatal("video reconhecido antes da descontinuidade foi alterado")
	}
	if recoveredAudio <= strictAudio {
		t.Fatal("nao houve continuidade de audio apos descontinuidade")
	}
	t.Logf("Captura real: falha original reproduzida; %d blocos de video identicos; audio de %d para %d bytes; replay ate EOF", recoveredVideo, strictAudio, recoveredAudio)
}
