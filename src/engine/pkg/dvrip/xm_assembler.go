package dvrip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

type xmAssembledPacket struct {
	tag  byte
	data []byte
	at   time.Duration
}

func (c *Client) resetMediaAssembler() {
	c.assemblerBuffers = [2][]byte{}
	c.assemblerAligned = [2]bool{}
	c.assemblerQueue = nil
}

func xmPrivateFrameSize(b []byte) (int, error) {
	if len(b) < 16 || !xmFrameStart(b) {
		return 0, errors.New("dvrip: cabecalho de quadro invalido na remontagem")
	}
	var size uint64
	switch b[3] {
	case 0xfc, 0xfe:
		size = uint64(binary.LittleEndian.Uint32(b[12:])) + 16
		if size < 20 {
			return 0, errors.New("dvrip: quadro de video vazio")
		}
	case 0xfd:
		size = uint64(binary.LittleEndian.Uint32(b[4:])) + 8
		if size < 12 {
			return 0, errors.New("dvrip: quadro de video vazio")
		}
	case 0xfa, 0xf9:
		size = uint64(binary.LittleEndian.Uint16(b[6:])) + 8
	}
	if size < 8 || size > 16*1024*1024 {
		return 0, errors.New("dvrip: tamanho de quadro invalido na remontagem")
	}
	return int(size), nil
}

func (c *Client) readAssembledPacket() (byte, []byte, error) {
	for {
		if len(c.assemblerQueue) > 0 {
			p := c.assemblerQueue[0]
			c.assemblerQueue[0] = xmAssembledPacket{}
			c.assemblerQueue = c.assemblerQueue[1:]
			if len(c.assemblerQueue) == 0 {
				c.assemblerQueue = nil
			}
			c.lastPacketTime = p.at
			return p.tag, p.data, nil
		}
		chunk, err := c.readMediaChunk()
		if err != nil {
			return 0, nil, err
		}
		if c.lastCommand != 1412 {
			return 0, nil, fmt.Errorf("dvrip: mensagem inesperada na remontagem (%d)", c.lastCommand)
		}
		side := 0
		if c.lastMediaMarker&0x80 != 0 {
			side = 1
		}
		b := c.assemblerBuffers[side]
		// Um novo quadro identificado no inicio da mensagem nao e continuacao
		// do anterior. Nao preencher um quadro truncado com o quadro seguinte.
		if len(b) > 0 && xmFrameStart(chunk) {
			if c.assemblerAligned[side] {
				expected, _ := xmPrivateFrameSize(b)
				c.assemblerDrops++
				println(fmt.Sprintf("[DVRIP] remote=%s utc=%s quadro incompleto: recebidos %d de %d bytes; proximo quadro preservado", c.conn.RemoteAddr(), time.Now().UTC().Format(time.RFC3339Nano), len(b), expected))
			}
			b = nil
			c.assemblerAligned[side] = false
		}
		b = append(b, chunk...)
		if len(b) > 16*1024*1024 {
			return 0, nil, errors.New("dvrip: buffer de remontagem excede 16 MiB")
		}
		if !c.assemblerAligned[side] && len(b) >= 16 {
			if !xmFrameStart(b) {
				// Inicio no meio do stream: buscar apenas cabecalho estruturado.
				found := -1
				for i := 1; i+20 <= len(b); i++ {
					if side == 0 && (b[i+3] != 0xfc && b[i+3] != 0xfe) {
						continue
					}
					if side == 1 && b[i+3] != 0xfa {
						continue
					}
					if _, ok := xmValidatedFrameSize(b[i:]); ok {
						found = i
						break
					}
				}
				if found < 0 {
					if len(b) > 19 {
						b = bytes.Clone(b[len(b)-19:])
					}
					c.assemblerBuffers[side] = b
					continue
				}
				b = b[found:]
			}
			c.assemblerAligned[side] = true
		}
		for len(b) >= 16 {
			size, sizeErr := xmPrivateFrameSize(b)
			if sizeErr != nil {
				return 0, nil, sizeErr
			}
			if len(b) < size {
				break
			}
			c.assemblerQueue = append(c.assemblerQueue, xmAssembledPacket{tag: b[3], data: b[:size]})
			b = b[size:]
		}
		c.assemblerBuffers[side] = b
		if c.xmMonotonic {
			// Audio batches contain multiple sample blocks. Backdate their end
			// times within the batch; do not stamp all blocks at one arrival.
			end := c.lastChunkTime
			for i := len(c.assemblerQueue) - 1; i >= 0; i-- {
				p := &c.assemblerQueue[i]
				p.at = end
				if p.tag == 0xfa && len(p.data) >= 8 {
					index := p.data[5]
					if index > 0 && int(index) <= len(sampleRates) {
						end -= time.Duration(len(p.data)-8) * time.Second / time.Duration(sampleRates[index-1])
					}
				}
			}
		}
	}
}
