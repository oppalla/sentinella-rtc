package dvrip

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type xmSessionState struct {
	writeMu   sync.Mutex
	closeOnce sync.Once
	interval  time.Duration
	stop      chan struct{}
	done      chan struct{}
}

func (c *Client) xmReadTimeout() time.Duration {
	if c.xmMonotonic {
		return 15 * time.Second
	}
	return 5 * time.Second
}

func (c *Client) xmReadDeadline() time.Time {
	// During initialization, all headers/payloads/control replies share one
	// absolute budget. KeepAlive or partial frames must not extend it.
	if !c.xmProbeDeadline.IsZero() {
		return c.xmProbeDeadline
	}
	return time.Now().Add(c.xmReadTimeout())
}

func (c *Client) sendXMKeepAlive() error {
	c.xmSession.writeMu.Lock()
	session := c.session
	c.xmSession.writeMu.Unlock()
	payload, err := json.Marshal(map[string]string{"Name": "KeepAlive", "SessionID": fmt.Sprintf("0x%08X", session)})
	if err != nil {
		return err
	}
	payload = append(payload, '\n', 0)
	_, err = c.WriteCmd(1006, payload)
	return err
}
func (c *Client) startXMKeepAlive() {
	if !c.xmKeepAlive || c.xmSession.stop != nil {
		return
	}
	interval := c.xmSession.interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	c.xmSession.stop = make(chan struct{})
	c.xmSession.done = make(chan struct{})
	go func() {
		defer close(c.xmSession.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-c.xmSession.stop:
				return
			case <-ticker.C:
				if err := c.sendXMKeepAlive(); err != nil {
					_ = c.conn.Close()
					return
				}
			}
		}
	}()
}
func (c *Client) closeXMSession() (err error) {
	c.xmSession.closeOnce.Do(func() {
		if c.xmSession.stop != nil {
			close(c.xmSession.stop)
		}
		if c.conn != nil {
			err = c.conn.Close()
		}
		if c.xmSession.done != nil {
			<-c.xmSession.done
		}
	})
	return
}
