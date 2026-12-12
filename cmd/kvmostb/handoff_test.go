package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kvmostb/internal/capture"
)

func TestHandoffRequestSetsPendingFromOwner(t *testing.T) {
	var s handoffState
	now := time.Now()
	s.request("old-cid", "visitor", now)
	info := s.snapshot(now)
	if info == nil {
		t.Fatal("snapshot nil after request")
	}
	if info.From != "old-cid" {
		t.Fatalf("From = %q, want old-cid", info.From)
	}
	if info.Action != "pending" {
		t.Fatalf("Action = %q, want pending", info.Action)
	}
	if info.SecondsLeft != 30 {
		t.Fatalf("SecondsLeft = %d, want 30", info.SecondsLeft)
	}
}

func TestHandoffAnswerFlipsAction(t *testing.T) {
	now := time.Now()
	allow := handoffState{}
	allow.request("old-cid", "visitor", now)
	allow.answer("someone-else", true, now)
	if info := allow.snapshot(now); info.Action != "pending" {
		t.Fatalf("foreign answer changed action to %q, want pending", info.Action)
	}
	allow.answer("old-cid", true, now)
	if info := allow.snapshot(now); info.Action != "allow" {
		t.Fatalf("Action = %q, want allow", info.Action)
	}

	deny := handoffState{}
	deny.request("old-cid", "visitor", now)
	deny.answer("old-cid", false, now)
	if info := deny.snapshot(now); info.Action != "deny" {
		t.Fatalf("Action = %q, want deny", info.Action)
	}
}

func TestHandoffExpiresAfterDeadline(t *testing.T) {
	var s handoffState
	start := time.Now()
	s.request("old-cid", "visitor", start)
	if info := s.snapshot(start.Add(29 * time.Second)); info.Action != "pending" {
		t.Fatalf("Action at +29s = %q, want pending", info.Action)
	}
	info := s.snapshot(start.Add(31 * time.Second))
	if info.Action != "expired" {
		t.Fatalf("Action at +31s = %q, want expired", info.Action)
	}
}

func TestHandoffLateAnswerIgnored(t *testing.T) {
	var s handoffState
	start := time.Now()
	s.request("old-cid", "visitor", start)
	s.answer("old-cid", true, start.Add(31*time.Second))
	if info := s.snapshot(start.Add(32 * time.Second)); info.Action != "expired" {
		t.Fatalf("Action = %q, want expired (late answer ignored)", info.Action)
	}
}

func TestHandoffNilWhenNeverRequested(t *testing.T) {
	var s handoffState
	if info := s.snapshot(time.Now()); info != nil {
		t.Fatalf("snapshot = %+v, want nil before any request", info)
	}
}

// A third client replaces the pending question instead of stacking a second
// one; the deadline restarts with the new request.
func TestHandoffRequestReplacesPending(t *testing.T) {
	var s handoffState
	start := time.Now()
	s.request("first-owner", "visitor", start)
	s.request("second-owner", "visitor", start.Add(20*time.Second))
	info := s.snapshot(start.Add(21 * time.Second))
	if info.From != "second-owner" || info.Action != "pending" || info.SecondsLeft != 29 {
		t.Fatalf("snapshot = %+v, want pending from second-owner with 29s left", info)
	}
}

func TestPresenceTouchOrdersNewestFirst(t *testing.T) {
	var p presence
	start := time.Now()
	p.touch("a", start)
	p.touch("b", start.Add(time.Second))
	p.touch("c", start.Add(2*time.Second))
	live := p.live(start.Add(3 * time.Second))
	if len(live) != 3 || live[0] != "c" || live[1] != "b" || live[2] != "a" {
		t.Fatalf("live = %v, want [c b a]", live)
	}
}

func TestPresenceExpiresStaleCids(t *testing.T) {
	var p presence
	start := time.Now()
	p.touch("a", start)
	p.touch("b", start.Add(10*time.Second))
	live := p.live(start.Add(25 * time.Second))
	if len(live) != 1 || live[0] != "b" {
		t.Fatalf("live = %v, want [b] (a stale past the 20s TTL)", live)
	}
}

func TestPresenceByeRemoves(t *testing.T) {
	var p presence
	now := time.Now()
	p.touch("a", now)
	p.touch("b", now)
	p.bye("a")
	live := p.live(now)
	if len(live) != 1 || live[0] != "b" {
		t.Fatalf("live = %v, want [b] after bye", live)
	}
}

func TestStatusExposesStreamSessions(t *testing.T) {
	rt := &Runtime{}
	rec := httptest.NewRecorder()
	rt.handleStatus(rec, httptest.NewRequest("GET", "/api/status?cid=tab-a", nil))
	if !strings.Contains(rec.Body.String(), `"stream_sessions":["tab-a"]`) {
		t.Fatalf("status body = %s, want stream_sessions [tab-a]", rec.Body.String())
	}
}

func TestHandoffRequestTargetsNewestOtherSession(t *testing.T) {
	rt := &Runtime{}
	start := time.Now()
	rt.presence.touch("old-tab", start)
	rt.presence.touch("new-tab", start.Add(time.Second))
	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"cid":"visitor"}`)
	rt.handleHandoffRequest(rec, httptest.NewRequest("POST", "/api/handoff/request", body))
	info := rt.handoff.snapshot(start.Add(2 * time.Second))
	if info == nil || info.From != "new-tab" {
		t.Fatalf("handoff = %+v, want pending from new-tab", info)
	}
}

// The question carries its requester so only the waiting tab acts on the
// answer; other tabs see the broadcast but stay inert.
func TestHandoffSnapshotCarriesRequester(t *testing.T) {
	var s handoffState
	s.request("holder", "visitor", time.Now())
	info := s.snapshot(time.Now())
	if info.To != "visitor" {
		t.Fatalf("To = %q, want visitor", info.To)
	}
}

// A bye from the addressee closes the question immediately: the visitor
// takes over now instead of waiting out the 30 s window.
func TestHandoffCloseForOnlyAddressee(t *testing.T) {
	var s handoffState
	start := time.Now()
	s.request("holder", "visitor", start)
	s.closeFor("stranger", start.Add(time.Second))
	if info := s.snapshot(start.Add(2 * time.Second)); info.Action != "pending" {
		t.Fatalf("foreign close flipped action to %q", info.Action)
	}
	s.closeFor("holder", start.Add(3*time.Second))
	if info := s.snapshot(start.Add(4 * time.Second)); info.Action != "expired" {
		t.Fatalf("Action = %q, want expired after addressee bye", info.Action)
	}
}

// The bye endpoint must close an open question from the departing tab.
func TestHandoffByeEndpointExpiresQuestion(t *testing.T) {
	rt := &Runtime{}
	rt.presence.touch("holder", time.Now())
	rt.handleHandoffRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/handoff/request",
		strings.NewReader(`{"cid":"visitor"}`)))
	rt.handleSessionBye(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/session/bye",
		strings.NewReader(`{"cid":"holder"}`)))
	info := rt.handoff.snapshot(time.Now())
	if info == nil || info.Action != "expired" {
		t.Fatalf("handoff = %+v, want expired after holder bye", info)
	}
}

// The addressee is the stream holder when one exists, not merely the newest
// presence entry: a newer poller does not steal the question.
func TestHandoffAddresseeIsStreamHolder(t *testing.T) {
	rt := &Runtime{}
	cap := &capture.Instance{}
	consumer, _ := cap.BeginConsumer("holder")
	rt.Capture = cap
	start := time.Now()
	rt.presence.touch("holder", start)
	rt.presence.touch("newer-tab", start.Add(time.Second)) // newest by presence
	rec := httptest.NewRecorder()
	rt.handleHandoffRequest(rec, httptest.NewRequest("POST", "/api/handoff/request",
		strings.NewReader(`{"cid":"visitor"}`)))
	info := rt.handoff.snapshot(start.Add(2 * time.Second))
	if info == nil || info.From != "holder" {
		t.Fatalf("From = %+v, want holder (stream owner, not newest presence)", info)
	}
	if info.To != "visitor" {
		t.Fatalf("To = %q, want visitor", info.To)
	}
	_ = consumer
}

// A long-lived appliance must not accumulate dead keys: live() prunes
// expired cids as it sweeps (audit u8).
func TestPresenceLivePrunesStaleCids(t *testing.T) {
	var p presence
	start := time.Now()
	for i := 0; i < 1000; i++ {
		// Every key ages past the 20 s TTL.
		p.touch(fmt.Sprintf("old-%d", i), start.Add(-time.Duration(i+25)*time.Second))
	}
	p.touch("fresh", start)
	live := p.live(start)
	if len(live) != 1 || live[0] != "fresh" {
		t.Fatalf("live = %v, want [fresh]", live)
	}
	p.mu.Lock()
	n := len(p.seen)
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("seen = %d keys after one sweep, want 1", n)
	}
}

// A 2 MiB handoff body must not be buffered whole: the decoder stops at the
// 1 MiB cap (audit u8).
func TestHandoffBodyCapped(t *testing.T) {
	rt := &Runtime{}
	big := `{"cid":"` + strings.Repeat("a", 2<<20) + `"}`
	cr := &countingReader{r: strings.NewReader(big)}
	req := httptest.NewRequest("POST", "/api/handoff/request", cr)
	req.ContentLength = int64(len(big))
	rt.handleHandoffRequest(httptest.NewRecorder(), req)
	if cr.n > 1<<20+4096 {
		t.Fatalf("read %d bytes, want the 1 MiB cap", cr.n)
	}
}

type countingReader struct {
	r *strings.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}
