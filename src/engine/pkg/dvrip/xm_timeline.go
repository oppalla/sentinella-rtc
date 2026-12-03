package dvrip

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/h264/annexb"
	"github.com/pion/rtp"
)

// A process-wide monotonic origin survives producer replacement. Different RTP
// clock rates are converted separately; wall-clock/NTP adjustments are ignored.
var xmTimeOrigin = time.Now()

func xmMonotonicNow() time.Duration { return time.Hour + time.Since(xmTimeOrigin) }
func xmTicks(at time.Duration, rate uint32) int64 {
	return int64(at/time.Second)*int64(rate) + int64(at%time.Second)*int64(rate)/int64(time.Second)
}

type xmTimedFrame struct {
	tag  byte
	data []byte
	at   time.Duration
}
type xmTimeline struct {
	videoLast    int64
	audioNext    int64
	audioStarted bool
}

func (t *xmTimeline) video(at time.Duration) uint32 {
	ticks := xmTicks(at, 90000)
	// MKV uses millisecond timebase here. Separate burst frames by at least
	// 90 RTP ticks (1 ms), so strictly increasing RTP does not round to equal
	// muxer timestamps. Longer intervals still follow monotonic reception.
	if ticks < t.videoLast+90 {
		ticks = t.videoLast + 90
	}
	t.videoLast = ticks
	return uint32(ticks)
}
func (t *xmTimeline) audio(atEnd time.Duration, samples int, rate uint32) uint32 {
	start := xmTicks(atEnd, rate) - int64(samples)
	if !t.audioStarted {
		t.audioNext = start
		t.audioStarted = true
	}
	// Keep exact sample spacing through batching/jitter. A large positive gap
	// represents absent audio; preserve that interval rather than speeding up.
	if start > t.audioNext+int64(rate)*2 {
		t.audioNext = start
	}
	stamp := t.audioNext
	t.audioNext += int64(samples)
	return uint32(stamp)
}

func (c *Client) xmNow() time.Duration {
	if c.xmTimeSource != nil {
		return c.xmTimeSource()
	}
	return xmMonotonicNow()
}

func (c *Producer) probeXMTime() error {
	return c.probeXMTimeWithin(30 * time.Second)
}

func (c *Producer) probeXMTimeWithin(timeout time.Duration) error {
	if err := c.client.Play(); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	c.client.xmProbeDeadline = deadline
	defer func() { c.client.xmProbeDeadline = time.Time{}; _ = c.client.conn.SetReadDeadline(time.Time{}) }()
	optionalAudioDeadline := time.Now().Add(5 * time.Second)
	bytes := 0
	for {
		if c.video != nil && (c.audio != nil || (!c.client.xmRequireAudio && time.Now().After(optionalAudioDeadline))) {
			c.xmTimeline = &xmTimeline{}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("dvrip: inicio excedeu %s (video=%t audio=%t)", timeout, c.video != nil, c.audio != nil)
		}
		tag, b, err := c.client.ReadPacket()
		if err != nil {
			return fmt.Errorf("dvrip: probe inicial (video=%t audio=%t): %w", c.video != nil, c.audio != nil, err)
		}
		// The recording must begin with a complete keyframe. Earlier P frames
		// cannot be decoded without pictures predating this connection.
		if tag == 0xfd && c.video == nil {
			continue
		}
		bytes += len(b)
		if bytes > core.ProbeSize {
			return errors.New("dvrip: probe excedeu 5 MiB aguardando video/audio")
		}
		c.xmFrames = append(c.xmFrames, xmTimedFrame{tag: tag, data: b, at: c.client.lastPacketTime})
		switch tag {
		case 0xfc, 0xfe:
			if c.video == nil {
				c.addVideoTrack(b[4], annexb.EncodeToAVCC(b[16:]))
			}
		case 0xfa:
			if c.audio == nil {
				c.addAudioTrack(b[4], b[5])
			}
		}
	}
}

func (c *Producer) startXMTime() error {
	if c.xmTimeline == nil {
		return errors.New("dvrip: relogio nao preparado pelo probe")
	}
	for {
		var f xmTimedFrame
		if len(c.xmFrames) > 0 {
			f = c.xmFrames[0]
			c.xmFrames[0] = xmTimedFrame{}
			c.xmFrames = c.xmFrames[1:]
			if len(c.xmFrames) == 0 {
				c.xmFrames = nil
			}
		} else {
			tag, b, err := c.client.ReadPacket()
			if err != nil {
				return err
			}
			f = xmTimedFrame{tag: tag, data: b, at: c.client.lastPacketTime}
		}
		switch f.tag {
		case 0xfc, 0xfe, 0xfd:
			if c.video == nil {
				continue
			}
			header := 16
			if f.tag == 0xfd {
				header = 8
			}
			if len(f.data) < header {
				return io.ErrUnexpectedEOF
			}
			payload := annexb.EncodeToAVCC(f.data[header:])
			if len(payload) == 0 {
				continue
			}
			c.video.WriteRTP(&rtp.Packet{Header: rtp.Header{Timestamp: c.xmTimeline.video(f.at)}, Payload: payload})
		case 0xfa:
			if c.audio == nil {
				continue
			}
			payload := f.data[8:]
			c.audioSeq++
			c.audio.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, Marker: true, SequenceNumber: c.audioSeq,
				Timestamp: c.xmTimeline.audio(f.at, len(payload), c.audio.Codec.ClockRate)}, Payload: payload})
		}
	}
}
