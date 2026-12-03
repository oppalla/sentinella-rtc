package dvrip

import (
	"bytes"
	"net"
	"strings"
	"testing"
	"time"
)

// 1504 is an asynchronous AlarmInfo push, not an OPMonitor reply. The
// recorder does not consume events, so their body must never enter media.
func TestXmAlarmNotificationDoesNotInterruptMedia(t *testing.T) {
	key := xmTestKeyframe()
	for name, event := range map[string][]byte{
		"json":   []byte(`{"Name":"AlarmInfo","AlarmInfo":{"Status":"Start"}}` + "\n\x00"),
		"opaque": {0x91, 0x8a, 0xff, 0x00, 0x27},
	} {
		for _, assemble := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "_flat", true: "_assembled"}[assemble], func(t *testing.T) {
				c := xmTestClient(t, []uint16{1412, 1504, 1007, 1412}, [][]byte{key[:18], event, []byte(`{"Ret":100}`), key[18:]})
				c.mediaAssemble = assemble
				tag, p, err := c.ReadPacket()
				if err != nil || tag != 0xfc || !bytes.Equal(p, key) || c.lastCommand != 1412 {
					t.Fatalf("notification interrupted or changed split keyframe: %v", err)
				}
			})
		}
	}
}

func TestXmAlarmDoesNotHideUnknownOrRejectedControl(t *testing.T) {
	for _, command := range []uint16{2000, 1411, 1007} {
		c := xmTestClient(t, []uint16{1504, command, 1412}, [][]byte{[]byte(`{"Name":"AlarmInfo"}`), []byte(`{"Ret":106}`), xmTestKeyframe()})
		if _, err := c.readMediaChunk(); err == nil {
			t.Fatalf("command %d was incorrectly accepted", command)
		}
	}
}

func TestXmAlarmTrafficDoesNotExtendProbeBudget(t *testing.T) {
	p := xmProbeFixture(t, func(peer net.Conn) {
		if xmProbeWrite(peer, 1412, 0, xmTestKeyframe()) != nil {
			return
		}
		for {
			time.Sleep(10 * time.Millisecond)
			if xmProbeWrite(peer, 1504, 0, []byte(`{"Name":"AlarmInfo"}`)) != nil {
				return
			}
		}
	})
	began := time.Now()
	err := p.probeXMTimeWithin(200 * time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "video=true audio=false") {
		t.Fatalf("missing audio not diagnosed: %v", err)
	}
	if time.Since(began) > 2*time.Second {
		t.Fatal("alarm pushes extended absolute probe deadline")
	}
}
