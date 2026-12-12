package hid

/*
Bounds and lifecycle tests for /ws/hid: read limit, rid delivery under queue
pressure, stalled-consumer fail-fast, ACK write deadline, and bounded
teardown. Each test fails against the pre-fix handler.
*/

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// blockingWriter wedges the consumer on the first mouse report; keyboard
// reports pass through and are recorded.
type blockingWriter struct {
	release chan struct{}
	kb      chan [8]byte
}

func newBlockingWriter() *blockingWriter {
	return &blockingWriter{release: make(chan struct{}), kb: make(chan [8]byte, 64)}
}

func (w *blockingWriter) WriteKeyboard(r [8]byte) error {
	select {
	case w.kb <- r:
	default:
	}
	return nil
}

func (w *blockingWriter) WriteMouse(r [6]byte) error {
	<-w.release
	return nil
}

func testWSBounds() wsBounds {
	return wsBounds{
		readLimit:     1 << 20,
		pongWait:      90 * time.Second,
		writeLimit:    100 * time.Millisecond,
		stallBound:    100 * time.Millisecond,
		teardownGrace: 500 * time.Millisecond,
	}
}

func wsTestServer(t *testing.T, w Writer) (*httptest.Server, *websocket.Conn, <-chan struct{}) {
	t.Helper()
	returned := make(chan struct{})
	c := NewController(nil, w)
	b := testWSBounds()
	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		WebSocketHandlerWith(c, b)(resp, req)
		close(returned)
	}))
	t.Cleanup(srv.Close)
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	dialer := websocket.Dialer{NetDial: func(network, addr string) (net.Conn, error) {
		c, err := net.Dial(network, addr)
		if err != nil {
			return nil, err
		}
		// Small client window: server ACK writes block when the client stops reading.
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetReadBuffer(4096)
		}
		return c, nil
	}}
	conn, _, err := dialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return srv, conn, returned
}

func writeJSON(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	if err := conn.WriteJSON(v); err != nil {
		t.Fatal(err)
	}
}

func readACK(t *testing.T, conn *websocket.Conn, want string) ackReply {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	for {
		var ack ackReply
		if err := conn.ReadJSON(&ack); err != nil {
			t.Fatalf("waiting for ACK %q: %v", want, err)
		}
		if ack.Rid == want {
			return ack
		}
	}
}

func TestWSReadLimitClosesOversized(t *testing.T) {
	_, conn, _ := wsTestServer(t, newBlockingWriter())
	big := strings.Repeat("x", 2<<20) // 2 MiB > the 1 MiB read limit
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 4, Rid: "r0"})
	readACK(t, conn, "r0")
	_ = conn.WriteMessage(websocket.TextMessage, []byte(big)) // may error on the close race
	var reply ackReply
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	err := conn.ReadJSON(&reply)
	if err == nil {
		t.Fatal("oversized message accepted; want close")
	}
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != 1009 {
		t.Fatalf("err = %v, want close 1009", err)
	}
}

func TestWRRidSurvivesQueuePressure(t *testing.T) {
	w := newBlockingWriter()
	_, conn, _ := wsTestServer(t, w)
	// Wedge the consumer on a mouse report, then fill the queue behind a rid
	// command; the 11th fire-and-forget triggers the drop path on the rid.
	writeJSON(t, conn, HIDCommand{Event: EventTypeMouseMove, MouseRelX: 1})
	time.Sleep(20 * time.Millisecond) // consumer parks in WriteMouse, stall timer not yet fired
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 4, Rid: "r1"})
	time.Sleep(20 * time.Millisecond) // rid enqueued
	for i := 0; i < 11; i++ {
		writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: i + 5})
	}
	close(w.release) // consumer drains; the rid must still owe its ACK
	ack := readACK(t, conn, "r1")
	if ack.Status != "ok" {
		t.Fatalf("ACK r1 status = %q, want ok", ack.Status)
	}
}

func TestWSStalledConsumerFailsFastAndTearsDown(t *testing.T) {
	w := newBlockingWriter()
	_, conn, returned := wsTestServer(t, w)
	writeJSON(t, conn, HIDCommand{Event: EventTypeMouseMove, MouseRelX: 1})
	time.Sleep(150 * time.Millisecond) // stall timer (100ms) must have fired
	for i := 0; i < 10; i++ {          // fill the queue behind the wedged consumer
		writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: i + 5})
	}
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 9, Rid: "r2"})
	ack := readACK(t, conn, "r2") // must come from the stalled branch, not the queue
	if ack.Status != "error" {
		t.Fatalf("ACK r2 status = %q, want error", ack.Status)
	}
	conn.Close()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("handler still retained after client close")
	}
}

func TestWSAckWriteDeadlineBoundsTeardown(t *testing.T) {
	w := newBlockingWriter()
	close(w.release) // keyboard flows; only the client's unread side wedges writes
	_, conn, _ := wsTestServer(t, w)
	const n = 300 // > client window (~3.5KB window vs ~10KB of ACKs): ACK writes must block and hit the deadline
	for i := 0; i < n; i++ {
		writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: i + 5, Rid: fmt.Sprintf("r%d", i)})
	}
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 7, Rid: "probe"})
	// Drain: every ACK must arrive, including the probe's. The pre-fix writer
	// parks mid-ACK and never processes the probe.
	seen := map[string]bool{}
	deadline := time.Now().Add(5 * time.Second)
	for len(seen) < n+1 && time.Now().Before(deadline) {
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var ack ackReply
		if err := conn.ReadJSON(&ack); err != nil {
			break
		}
		seen[ack.Rid] = true
	}
	if !seen["probe"] {
		t.Fatalf("probe ACK never arrived; only %d ACKs seen", len(seen))
	}
	conn.Close()
}

func TestWRRidDroppedByQueuePressure(t *testing.T) {
	w := newBlockingWriter()
	_, conn, _ := wsTestServer(t, w)
	// Wedge the consumer, enqueue the rid, then fill the queue: the 10th
	// fire-and-forget hits the drop path on the rid.
	writeJSON(t, conn, HIDCommand{Event: EventTypeMouseMove, MouseRelX: 1})
	time.Sleep(20 * time.Millisecond)
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 4, Rid: "r1"})
	time.Sleep(20 * time.Millisecond) // enqueued before the stall timer fires
	for i := 0; i < 10; i++ {         // fill: rid + 9 fire-and-forget
		writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: i + 5})
	}
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 99}) // drops the oldest: the rid
	close(w.release)
	ack := readACK(t, conn, "r1")
	if ack.Status != "ok" {
		t.Fatalf("ACK r1 status = %q, want ok (rid must not be dropped)", ack.Status)
	}
}

func TestWSRevokedClosesConnection(t *testing.T) {
	var revoked atomic.Bool
	w := newBlockingWriter()
	c := NewController(nil, w)
	b := testWSBounds()
	b.pongWait = 200 * time.Millisecond // ping tick every 100ms
	returned := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		WebSocketHandlerWithRevoked(c, b, revoked.Load)(resp, req)
		close(returned)
	}))
	t.Cleanup(srv.Close)
	conn := wsDial(t, srv.URL)
	go func() {
		time.Sleep(150 * time.Millisecond)
		revoked.Store(true)
	}()
	writeJSON(t, conn, HIDCommand{Event: EventTypeKeyPress, Keycode: 4})
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("revoked connection stayed open")
	}
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("handler retained after revocation")
	}
}

func wsDial(t *testing.T, srvURL string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srvURL, "http")
	dialer := websocket.Dialer{NetDial: func(network, addr string) (net.Conn, error) {
		c, err := net.Dial(network, addr)
		if err != nil {
			return nil, err
		}
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetReadBuffer(4096)
		}
		return c, nil
	}}
	conn, _, err := dialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}
