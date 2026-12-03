package dvrip

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// negotiateXM reproduz a negociacao pre-login capturada no VMS (.91 e .94).
// O valor 99999 e um marcador de negociacao, nao uma sessao autenticada.
func (c *Client) negotiateXM() error {
	stream := bytes.ReplaceAll([]byte(c.stream), []byte(`"NONE"`), []byte(`"CONNECT_ALL"`))
	payload := []byte(fmt.Sprintf(`{"Name":"OPMonitor","SessionID":"0x1","OPMonitor":{"Action":"Claim","Parameter":%s}}`, stream))
	packet := make([]byte, 20+len(payload))
	packet[0] = 255
	binary.LittleEndian.PutUint32(packet[4:], 99999)
	packet[12] = 99
	binary.LittleEndian.PutUint16(packet[14:], OPMonitorClaim)
	binary.LittleEndian.PutUint32(packet[16:], uint32(len(payload)))
	copy(packet[20:], payload)
	if err := c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	n, err := c.conn.Write(packet)
	if err == nil && n != len(packet) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return fmt.Errorf("dvrip negociacao XM: %w", err)
	}
	if _, err = c.ReadJSON(); err != nil {
		return fmt.Errorf("dvrip negociacao XM: %w", err)
	}
	if c.lastCommand != OPMonitorClaim+1 {
		return fmt.Errorf("dvrip negociacao XM: comando inesperado %d", c.lastCommand)
	}
	// O VMS reinicia sessao e sequencia para o pedido de Login que vem a seguir.
	c.session = 0
	c.seq = 0
	return nil
}
