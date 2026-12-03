package dvrip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

func xmFrameStart(b []byte) bool {
	if len(b) < 4 || !bytes.HasPrefix(b, []byte{0, 0, 1}) {
		return false
	}
	switch b[3] {
	case 0xfc, 0xfe, 0xfd, 0xfa, 0xf9:
		return true
	}
	return false
}

// Verificar estrutura, tamanho e conteudo inicial sem ler quadros arbitrarios.
func xmValidatedFrameSize(b []byte) (int, bool) {
	if len(b) < 16 || !xmFrameStart(b) {
		return 0, false
	}
	switch b[3] {
	case 0xfc, 0xfe:
		if len(b) < 20 || ((b[4]&15) != 2 && (b[4]&15) != 3) || (b[5]&31) == 0 {
			return 0, false
		}
		size := int(binary.LittleEndian.Uint32(b[12:]))
		if size < 4 || size > 16*1024*1024-16 || !xmAnnexBStart(b[16:]) {
			return 0, false
		}
		return 16 + size, true
	case 0xfd:
		size := int(binary.LittleEndian.Uint32(b[4:]))
		if size < 4 || size > 16*1024*1024-8 || !xmAnnexBStart(b[8:]) {
			return 0, false
		}
		return 8 + size, true
	case 0xfa:
		size := int(binary.LittleEndian.Uint16(b[6:]))
		if (b[4] != 10 && b[4] != 14) || b[5] < 1 || b[5] > 9 || size == 0 {
			return 0, false
		}
		return 8 + size, true
	}
	return 0, false
}

func xmAnnexBStart(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0, 0, 0, 1}) || bytes.HasPrefix(b, []byte{0, 0, 1})
}

// Ativacao explicita via xm_recover=1. Exigir dois limites consecutivos
// validados; nao incluir bytes desconhecidos no video nem ocultar a ocorrencia.
func (c *Client) recoverMediaBoundary() error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		if len(c.buf) > 2*1024*1024 || time.Now().After(deadline) {
			return errors.New("dvrip: limite de recuperacao de enquadramento excedido")
		}
		for offset := 1; offset+16 <= len(c.buf); offset++ {
			size, ok := xmValidatedFrameSize(c.buf[offset:])
			if !ok || offset+size+16 > len(c.buf) {
				continue
			}
			if _, nextOK := xmValidatedFrameSize(c.buf[offset+size:]); !nextOK {
				continue
			}
			c.buf = c.buf[offset:]
			println(fmt.Sprintf("[DVRIP] recuperacao de midia: %d bytes sem enquadramento descartados", offset))
			return nil
		}
		chunk, err := c.readMediaChunk()
		if err != nil {
			return err
		}
		c.buf = append(c.buf, chunk...)
	}
}

// A conexao pode comecar na continuacao de um quadro. Somente no inicio,
// busca um cabecalho de keyframe e prefixo Annex-B, sem recodificar o video.
func (c *Client) seekInitialKeyframe() error {
	deadline := time.Now().Add(15 * time.Second)
	received := len(c.buf)
	prefix := []byte{0, 0, 1}
	for {
		if time.Now().After(deadline) || received > 16*1024*1024 {
			return errors.New("dvrip: limite de alinhamento inicial excedido")
		}
		for offset := 0; offset+20 <= len(c.buf); offset++ {
			b := c.buf[offset:]
			if !bytes.HasPrefix(b, prefix) || (b[3] != 0xfc && b[3] != 0xfe) {
				continue
			}
			codec, fps := b[4]&15, b[5]&31
			size := binary.LittleEndian.Uint32(b[12:])
			if (codec != 2 && codec != 3) || fps == 0 || size < 4 || size > 16*1024*1024-16 {
				continue
			}
			// Exigir tambem inicio do payload evita reconhecer um cabecalho solto.
			if !bytes.HasPrefix(b[16:], []byte{0, 0, 0, 1}) && !bytes.HasPrefix(b[16:], prefix) {
				continue
			}
			c.buf = b
			return nil
		}
		// Preservar cabecalho/prefixo incompleto que atravesse mensagens DVRIP.
		if len(c.buf) > 19 {
			c.buf = append([]byte(nil), c.buf[len(c.buf)-19:]...)
		}
		chunk, err := c.readMediaChunk()
		if err != nil {
			return err
		}
		received += len(chunk)
		c.buf = append(c.buf, chunk...)
	}
}
