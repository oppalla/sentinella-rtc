package dvrip

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func TestXmKeepAliveHeaderBodyAndCleanClose(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	c := &Client{conn: conn, rd: bufio.NewReader(conn), session: 0x1234, xmKeepAlive: true}
	c.xmSession.interval = 10 * time.Millisecond
	c.startXMKeepAlive()
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	h := make([]byte, 20)
	if _, err := io.ReadFull(peer, h); err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(h[14:]) != 1006 || binary.LittleEndian.Uint32(h[4:]) != 0x1234 {
		t.Fatal("wrong KeepAlive header")
	}
	b := make([]byte, binary.LittleEndian.Uint32(h[16:]))
	if _, err := io.ReadFull(peer, b); err != nil {
		t.Fatal(err)
	}
	var body map[string]string
	if err := json.Unmarshal(b[:len(b)-2], &body); err != nil {
		t.Fatal(err)
	}
	if body["Name"] != "KeepAlive" || body["SessionID"] != "0x00001234" || len(body) != 2 {
		t.Fatal("wrong KeepAlive body")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.xmSession.done:
	case <-time.After(time.Second):
		t.Fatal("KeepAlive leaked after Close")
	}
	if err := c.Close(); err != nil {
		t.Fatal("Close must be idempotent")
	}
}

func TestXmKeepAliveReplyDoesNotBecomeMedia(t *testing.T) {
	c := xmTestClient(t, []uint16{1007, 1412}, [][]byte{[]byte("{\"Ret\":100}\n\x00"), xmTestKeyframe()})
	tag, _, err := c.ReadPacket()
	if err != nil || tag != 0xfc {
		t.Fatalf("KeepAlive reply corrupted media: %v", err)
	}
	rejected := xmTestClient(t, []uint16{1007}, [][]byte{[]byte("{\"Ret\":103}\n\x00")})
	if _, _, err = rejected.ReadPacket(); err == nil {
		t.Fatal("rejected KeepAlive ignored")
	}
}
