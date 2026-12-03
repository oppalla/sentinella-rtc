package dvrip

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"time"
)

const (
	Login          = 1000
	OPMonitorClaim = 1413
	OPMonitorStart = 1410
	OPTalkClaim    = 1434
	OPTalkStart    = 1430
	OPTalkData     = 1432
)

type Client struct {
	conn             net.Conn
	session          uint32
	seq              uint32
	stream           string
	xmCaptureCompat  bool
	lastCommand      uint16
	lastMediaMarker  byte
	xmAlarmCount     uint64
	mediaAligned     bool
	mediaRecover     bool
	mediaAssemble    bool
	assemblerBuffers [2][]byte
	assemblerAligned [2]bool
	assemblerQueue   []xmAssembledPacket
	assemblerDrops   int
	xmMonotonic      bool
	xmRequireAudio   bool
	xmProbeDeadline  time.Time
	xmKeepAlive      bool
	xmSession        xmSessionState
	xmTimeSource     func() time.Duration
	lastChunkTime    time.Duration
	lastPacketTime   time.Duration

	rd  io.Reader
	buf []byte
}

func (c *Client) Dial(rawURL string) (err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}

	if u.Port() == "" {
		// add default TCP port
		u.Host += ":34567"
	}

	c.conn, err = net.DialTimeout("tcp", u.Host, time.Second*3)
	if err != nil {
		return
	}

	if query := u.Query(); query.Get("backchannel") != "1" {
		channel := query.Get("channel")
		if channel == "" {
			channel = "0"
		}

		subtype := query.Get("subtype")
		switch subtype {
		case "", "0":
			subtype = "Main"
		case "1":
			subtype = "Extra1"
		}

		c.stream = fmt.Sprintf(
			`{"Channel":%s,"CombinMode":"NONE","StreamType":"%s","TransMode":"TCP"}`,
			channel, subtype,
		)
	}

	c.rd = bufio.NewReader(c.conn)
	c.xmCaptureCompat = u.Query().Get("xm") == "1"
	c.mediaRecover = u.Query().Get("xm_recover") == "1"
	c.xmMonotonic = u.Query().Get("xm_clock") == "mono"
	c.xmRequireAudio = u.Query().Get("xm_audio") == "required"
	c.xmKeepAlive = u.Query().Get("xm_keepalive") == "1"
	c.mediaAssemble = u.Query().Get("xm_assemble") == "1" || c.xmMonotonic
	if c.xmCaptureCompat {
		if err = c.negotiateXM(); err != nil {
			return
		}
	}

	if u.User != nil {
		pass, _ := u.User.Password()
		return c.Login(u.User.Username(), pass)
	} else {
		return c.Login("admin", "admin")
	}
}

func (c *Client) Close() error { return c.closeXMSession() }

func (c *Client) Login(user, pass string) (err error) {
	request := map[string]string{"EncryptType": "MD5", "LoginType": "DVRIP-Web", "PassWord": SofiaHash(pass), "UserName": user}
	if c.xmCaptureCompat {
		request["CommunicateKey"] = ""
	}
	data, err := json.Marshal(request)
	if err != nil {
		return
	}
	data = append(data, '\n', 0)
	if _, err = c.WriteCmd(Login, data); err != nil {
		return
	}
	reply, err := c.ReadJSON()
	if err != nil {
		err = fmt.Errorf("dvrip login: %w", err)
	}
	if err == nil {
		if seconds, ok := reply["AliveInterval"].(float64); ok && seconds > 0 && seconds <= 300 {
			c.xmSession.interval = time.Duration(seconds * float64(time.Second) / 2)
			if c.xmSession.interval < time.Second {
				c.xmSession.interval = time.Second
			}
		}
	}
	return
}

func (c *Client) Play() error {
	format := `{"Name":"OPMonitor","SessionID":"0x%08X","OPMonitor":{"Action":"%s","Parameter":%s}}` + "\x0A\x00"

	data := fmt.Sprintf(format, c.session, "Claim", c.stream)
	if _, err := c.WriteCmd(OPMonitorClaim, []byte(data)); err != nil {
		return err
	}
	if _, err := c.ReadJSON(); err != nil {
		return fmt.Errorf("dvrip monitor Claim: %w", err)
	}

	data = fmt.Sprintf(format, c.session, "Start", c.stream)
	_, err := c.WriteCmd(OPMonitorStart, []byte(data))
	if err == nil {
		c.startXMKeepAlive()
	}
	return err
}

func (c *Client) Talk() error {
	format := `{"Name":"OPTalk","SessionID":"0x%08X","OPTalk":{"Action":"%s","AudioFormat":{"EncodeType":"G711_ALAW"}}}` + "\x0A\x00"

	data := fmt.Sprintf(format, c.session, "Claim")
	if _, err := c.WriteCmd(OPTalkClaim, []byte(data)); err != nil {
		return err
	}
	if _, err := c.ReadJSON(); err != nil {
		return err
	}

	data = fmt.Sprintf(format, c.session, "Start")
	_, err := c.WriteCmd(OPTalkStart, []byte(data))
	return err
}

func (c *Client) WriteCmd(cmd uint16, payload []byte) (n int, err error) {
	c.xmSession.writeMu.Lock()
	defer c.xmSession.writeMu.Unlock()
	b := make([]byte, 20, 128)
	b[0] = 255
	binary.LittleEndian.PutUint32(b[4:], c.session)
	binary.LittleEndian.PutUint32(b[8:], c.seq)
	binary.LittleEndian.PutUint16(b[14:], cmd)
	binary.LittleEndian.PutUint32(b[16:], uint32(len(payload)))
	b = append(b, payload...)

	c.seq++

	if err = c.conn.SetWriteDeadline(time.Now().Add(time.Second * 5)); err != nil {
		return 0, err
	}

	return c.conn.Write(b)
}

func (c *Client) ReadChunk() (b []byte, err error) {
	if err = c.conn.SetReadDeadline(c.xmReadDeadline()); err != nil {
		return
	}

	b = make([]byte, 20)
	if _, err = io.ReadFull(c.rd, b); err != nil {
		return
	}

	if b[0] != 255 {
		return nil, errors.New("read error")
	}

	c.lastCommand = binary.LittleEndian.Uint16(b[14:])
	c.lastMediaMarker = b[3]
	c.xmSession.writeMu.Lock()
	if nextSession := binary.LittleEndian.Uint32(b[4:]); nextSession != 0 {
		c.session = nextSession
	}
	c.xmSession.writeMu.Unlock()
	size := binary.LittleEndian.Uint32(b[16:])
	if size > 16*1024*1024 {
		return nil, errors.New("dvrip: payload excede 16 MiB")
	}

	b = make([]byte, size)
	if _, err = io.ReadFull(c.rd, b); err != nil {
		return
	}
	if c.xmMonotonic {
		c.lastChunkTime = c.xmNow()
	}

	return
}

func (c *Client) ReadPacket() (pType byte, payload []byte, err error) {
	if c.mediaAssemble {
		return c.readAssembledPacket()
	}
	var b []byte

	// many cameras may split packet to multiple chunks
	// some rare cameras may put multiple packets to single chunk
	for len(c.buf) < 16 {
		if b, err = c.readMediaChunk(); err != nil {
			return 0, nil, err
		}
		c.buf = append(c.buf, b...)
	}

	if !c.mediaAligned && !xmFrameStart(c.buf) {
		if err = c.seekInitialKeyframe(); err != nil {
			return 0, nil, err
		}
	}
	c.mediaAligned = true
	if c.mediaRecover && !xmFrameStart(c.buf) {
		if err = c.recoverMediaBoundary(); err != nil {
			return 0, nil, err
		}
	}
	if !bytes.HasPrefix(c.buf, []byte{0, 0, 1}) {
		return 0, nil, errors.New("dvrip: perdeu alinhamento de midia apos o inicio")
	}

	var size int

	switch pType = c.buf[3]; pType {
	case 0xFC, 0xFE:
		size = int(binary.LittleEndian.Uint32(c.buf[12:])) + 16
	case 0xFD: // PFrame
		size = int(binary.LittleEndian.Uint32(c.buf[4:])) + 8
	case 0xFA, 0xF9:
		size = int(binary.LittleEndian.Uint16(c.buf[6:])) + 8
	default:
		return 0, nil, fmt.Errorf("dvrip: unknown packet type: %X", pType)
	}

	if size > 16*1024*1024 {
		return 0, nil, errors.New("dvrip: quadro excede 16 MiB")
	}
	for len(c.buf) < size {
		if b, err = c.readMediaChunk(); err != nil {
			return 0, nil, err
		}
		c.buf = append(c.buf, b...)
	}

	payload = c.buf[:size]
	c.buf = c.buf[size:]

	return
}

// A confirmacao de Start nao e um quadro de video; nao mistura JSON com o stream.
func (c *Client) readMediaChunk() ([]byte, error) {
	for {
		b, err := c.ReadChunk()
		if err != nil {
			return nil, err
		}
		if c.lastCommand == 1412 {
			return b, nil
		}
		// AlarmInfo is asynchronous control traffic. Consume its framed body
		// without decoding events or appending bytes to a partial media frame.
		// The existing size bound and absolute probe deadline still apply.
		if c.lastCommand == 1504 {
			c.xmAlarmCount++
			if c.xmAlarmCount == 1 || c.xmAlarmCount%100 == 0 {
				println(fmt.Sprintf("[DVRIP] remote=%s notificacao de alarme (cmd=1504); total=%d; conexao preservada", c.conn.RemoteAddr(), c.xmAlarmCount))
			}
			continue
		}
		if c.lastCommand != OPMonitorStart+1 && c.lastCommand != 1007 {
			return nil, fmt.Errorf("dvrip: mensagem inesperada durante midia (%d)", c.lastCommand)
		}
		var reply Response
		if err = json.Unmarshal(bytes.TrimRight(b, "\x00\r\n\t "), &reply); err != nil {
			return nil, err
		}
		if reply["Ret"] != float64(100) && reply["Ret"] != float64(515) {
			return nil, fmt.Errorf("dvrip: controle recusado (cmd=%d Ret=%v)", c.lastCommand, reply["Ret"])
		}
	}
}

type Response map[string]any

func (c *Client) ReadJSON() (res Response, err error) {
	b, err := c.ReadChunk()
	if err != nil {
		return
	}

	res = Response{}
	if err = json.Unmarshal(bytes.TrimRight(b, "\x00\r\n\t "), &res); err != nil {
		return
	}

	if v, ok := res["Ret"].(float64); !ok || (v != 100 && v != 515) {
		err = fmt.Errorf("dvrip: resposta inesperada (cmd=%d Ret=%v)", c.lastCommand, res["Ret"])
	}
	return
}

func SofiaHash(password string) string {
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	sofia := make([]byte, 0, 8)
	hash := md5.Sum([]byte(password))
	for i := 0; i < md5.Size; i += 2 {
		j := uint16(hash[i]) + uint16(hash[i+1])
		sofia = append(sofia, chars[j%62])
	}

	return string(sofia)
}
