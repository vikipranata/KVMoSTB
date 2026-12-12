package hid

/*
WebSocket input handler: commands are routed through Controller.Handle and
commands with a reply ID get an ACK.

Bounds: every message is capped at wsReadLimit, idle peers are detected by
ping/pong, and every conn write carries a deadline. A rid command is never
dropped by queue pressure, and a consumer wedged past stallBound fails fast
instead of parking the read loop or retaining the connection.
*/

import (
	"encoding/json"
	"kvmostb/internal/logging"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

const (
	wsReadLimit  = 1 << 20          // match the /api/login body cap
	wsPongWait   = 90 * time.Second // idle peer bound, refreshed by pongs
	wsPingPeriod = wsPongWait / 2
)

// wsBounds carries the connection bounds so tests can shrink them per
// handler instead of racing on package-level vars.
type wsBounds struct {
	readLimit     int64
	pongWait      time.Duration
	writeLimit    time.Duration // per-ACK and per-ping write deadline
	stallBound    time.Duration // consumer budget before rid sends fail fast
	teardownGrace time.Duration // bound on waiting for the consumer after close
}

func defaultWSBounds() wsBounds {
	return wsBounds{
		readLimit:     wsReadLimit,
		pongWait:      wsPongWait,
		writeLimit:    10 * time.Second,
		stallBound:    10 * time.Second,
		teardownGrace: 2 * time.Second,
	}
}

type ackReply struct {
	Rid    string `json:"rid"`
	Status string `json:"status"` // "ok" or "error"
}

// WebSocketHandler serves /ws/hid for one controller. Each connection has a
// bounded queue of 10 commands and drops the oldest fire-and-forget when
// full; rid commands are never dropped.
func WebSocketHandler(c *Controller) http.HandlerFunc {
	return WebSocketHandlerWith(c, defaultWSBounds())
}

func WebSocketHandlerWith(c *Controller, b wsBounds) http.HandlerFunc {
	return WebSocketHandlerWithRevoked(c, b, nil)
}

// WebSocketHandlerRevoked serves /ws/hid and closes the connection once
// revoked() reports true: the session was logged out or expired after the
// upgrade, and its commands must stop reaching the gadget.
func WebSocketHandlerRevoked(c *Controller, revoked func() bool) http.HandlerFunc {
	return WebSocketHandlerWithRevoked(c, defaultWSBounds(), revoked)
}

func WebSocketHandlerWithRevoked(c *Controller, b wsBounds, revoked func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			logging.Errorf("websocket upgrade: %v", err)
			return
		}
		defer conn.Close()

		conn.SetReadLimit(b.readLimit)
		conn.SetReadDeadline(time.Now().Add(b.pongWait))
		conn.SetPongHandler(func(string) error {
			conn.SetReadDeadline(time.Now().Add(b.pongWait))
			return nil
		})

		var wsMu sync.Mutex
		writeAck := func(rid, status string) {
			wsMu.Lock()
			conn.SetWriteDeadline(time.Now().Add(b.writeLimit))
			if writeErr := conn.WriteJSON(ackReply{Rid: rid, Status: status}); writeErr != nil {
				logging.Debugf("websocket ACK write: %v", writeErr)
			}
			conn.SetWriteDeadline(time.Time{})
			wsMu.Unlock()
		}

		const maxQueueSize = 10
		cmdQueue := make(chan *HIDCommand, maxQueueSize)
		done := make(chan struct{})
		stalled := make(chan struct{})
		var stalledOnce sync.Once
		markStalled := func() { stalledOnce.Do(func() { close(stalled) }) }

		// Idle detection: ping often enough that a live peer keeps answering.
		pingTicker := time.NewTicker(wsPingPeriod)
		go func() {
			defer pingTicker.Stop()
			for {
				select {
				case <-done:
					return
				case <-pingTicker.C:
					if revoked != nil && revoked() {
						conn.Close() // read loop breaks; teardown follows
						return
					}
					wsMu.Lock()
					conn.SetWriteDeadline(time.Now().Add(b.writeLimit))
					err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(b.writeLimit))
					conn.SetWriteDeadline(time.Time{})
					wsMu.Unlock()
					if err != nil {
						return
					}
				}
			}
		}()

		go func() {
			defer close(done)
			for cmd := range cmdQueue {
				stallTimer := time.AfterFunc(b.stallBound, markStalled)
				err := c.Handle(cmd)
				stallTimer.Stop()

				if cmd.Rid != "" {
					status := "ok"
					if err != nil {
						status = "error"
					}
					writeAck(cmd.Rid, status)
				} else if err != nil {
					logging.Errorf("HID command send: %v", err)
				}
			}
		}()

		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				if !strings.Contains(err.Error(), "close") {
					logging.Debugf("websocket read: %v", err)
				}
				break
			}

			var cmd HIDCommand
			if err := json.Unmarshal(message, &cmd); err != nil {
				logging.Warnf("websocket message parse: %v", err)
				continue
			}

			// A revoked session stops at the door: no queued command may
			// reach the gadget after logout or expiry.
			if revoked != nil && revoked() {
				break
			}

			// Record activity for mouse jiggler idle detection
			c.RecordActivity()

			// Commands with a reply ID are never dropped: the client waits for
			// the ACK. A stalled consumer fails fast with an error ACK instead
			// of parking the read loop.
			if cmd.Rid != "" {
				select {
				case cmdQueue <- &cmd:
				case <-stalled:
					writeAck(cmd.Rid, "error")
				}
				continue
			}

			// Fire-and-forget: enqueue, or drop the oldest when full. The
			// oldest is never a rid command: it still owes an ACK, so the
			// incoming fire-and-forget is dropped instead.
			select {
			case cmdQueue <- &cmd:
			default:
				old := <-cmdQueue
				if old.Rid != "" {
					cmdQueue <- old
					continue
				}
				cmdQueue <- &cmd
			}
		}

		close(cmdQueue)
		select {
		case <-done:
		case <-stalled: // consumer wedged past its bound; the deferred Close reclaims the fd
		case <-time.After(b.teardownGrace):
		}
	}
}
