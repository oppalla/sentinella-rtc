package dvrip

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestXmTimelineThirtyMinutesIgnoresNominalFPS(t *testing.T) {
	var clock xmTimeline
	origin := time.Hour
	first := clock.video(origin)
	// Real fixture advertises 12 fps but delivers more pictures. Packet time,
	// not the advertised frame count, must determine elapsed playback time.
	var last uint32
	for i := 1; i <= 22500; i++ {
		last = clock.video(origin + time.Duration(i)*80*time.Millisecond)
	}
	if last-first != 1800*90000 {
		t.Fatalf("30 minute clock drift: %d", last-first)
	}
	var replacement xmTimeline
	next := replacement.video(origin + 1801*time.Second)
	if next-last != 90000 {
		t.Fatal("replacement producer reset the clock")
	}
}

func TestXmTimelineAudioBatchAndJitter(t *testing.T) {
	var clock xmTimeline
	first := clock.audio(time.Hour+40*time.Millisecond, 320, 8000)
	for i := 1; i < 45000; i++ {
		at := time.Hour + time.Duration(i+1)*40*time.Millisecond
		if i%25 == 0 {
			at += 100 * time.Millisecond
		}
		next := clock.audio(at, 320, 8000)
		if next-first != uint32(i*320) {
			t.Fatalf("sample drift at %d", i)
		}
	}
	before := clock.audioNext
	stamp := clock.audio(time.Hour+1810*time.Second, 320, 8000)
	if int64(stamp) <= before {
		t.Fatal("missing audio interval was collapsed")
	}
}

func TestXmTimelineLongUptimeAndRTPWrap(t *testing.T) {
	for _, at := range []time.Duration{time.Hour, 14 * time.Hour, 72 * time.Hour, 365 * 24 * time.Hour} {
		for _, rate := range []uint32{8000, 90000} {
			expected := int64(at/time.Second) * int64(rate)
			if xmTicks(at, rate) != expected {
				t.Fatalf("overflow at %v/%d", at, rate)
			}
		}
	}
	var clock xmTimeline
	a := clock.video(14 * time.Hour)
	b := clock.video(14*time.Hour + time.Second)
	if b-a != 90000 {
		t.Fatal("RTP rollover changed elapsed interval")
	}
}

func TestXmBurstFramesRemainDistinctAtMatroskaMillisecondResolution(t *testing.T) {
	var clock xmTimeline
	previous := clock.video(time.Hour) / 90
	// Real .93 run produced 28 duplicate DTS after rescaling 90 kHz to 1 kHz.
	for i := 1; i < 20; i++ {
		next := clock.video(time.Hour+time.Duration(i)*time.Microsecond) / 90
		if next <= previous {
			t.Fatalf("burst frame %d collapsed at 1 kHz", i)
		}
		previous = next
	}
	stamp := clock.video(time.Hour + 100*time.Millisecond)
	if stamp != uint32(xmTicks(time.Hour+100*time.Millisecond, 90000)) {
		t.Fatal("normal arrival interval was replaced by nominal FPS")
	}
}

func TestXmAssemblerDebatchesAudioTimeWithoutChangingPayload(t *testing.T) {
	audio := make([]byte, 328)
	copy(audio, []byte{0, 0, 1, 0xfa, 14, 2})
	binary.LittleEndian.PutUint16(audio[6:], 320)
	for i := 8; i < len(audio); i++ {
		audio[i] = byte(i)
	}
	c := xmAssemblerFixture(t, []byte{128}, [][]byte{bytes.Repeat(audio, 25)})
	c.xmMonotonic = true
	c.xmTimeSource = func() time.Duration { return time.Hour + time.Second }
	for i := 0; i < 25; i++ {
		tag, p, err := c.ReadPacket()
		if err != nil || tag != 0xfa || !bytes.Equal(p, audio) {
			t.Fatalf("packet %d changed: %v", i, err)
		}
		expected := time.Hour + time.Duration(i+1)*40*time.Millisecond
		if c.lastPacketTime != expected {
			t.Fatalf("packet %d: %v, expected %v", i, c.lastPacketTime, expected)
		}
	}
}
