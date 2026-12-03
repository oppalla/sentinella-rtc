package dvrip

import (
	"fmt"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

func TestXmVideoCodecResolutionBits(t *testing.T) {
	for _, codec := range []struct {
		code byte
		name string
		nalu byte
	}{
		{0x02, core.CodecH264, 0x65},
		{0x03, core.CodecH265, 0x26},
	} {
		for high := byte(0); high < 16; high++ {
			mediaCode := high<<4 | codec.code
			t.Run(fmt.Sprintf("%s_0x%02X", codec.name, mediaCode), func(t *testing.T) {
				p := &Producer{}
				// Uma unidade AVCC; este teste verifica selecao, nao decodificacao.
				p.addVideoTrack(mediaCode, []byte{0, 0, 0, 1, codec.nalu})
				if p.video == nil || len(p.Medias) != 1 || len(p.Receivers) != 1 {
					t.Fatalf("cabecalho 0x%02X nao produziu trilha de video", mediaCode)
				}
				if got := p.Medias[0].Codecs[0].Name; got != codec.name {
					t.Fatalf("codec = %s; esperado %s", got, codec.name)
				}
			})
		}
	}
}

func TestXmUnknownVideoCodecStillRejected(t *testing.T) {
	p := &Producer{}
	p.addVideoTrack(0x54, []byte{0, 0, 0, 1, 0x65})
	if p.video != nil || len(p.Medias) != 0 || len(p.Receivers) != 0 {
		t.Fatal("codec desconhecido foi aceito como H264/H265")
	}
}
