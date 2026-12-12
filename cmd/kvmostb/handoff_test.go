package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHandoffRequestSetsPendingFromOwner(t *testing.T) {
	var s handoffState
	now := time.Now()
	s.request("old-cid", now)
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
	allow.request("old-cid", now)
	allow.answer("someone-else", true, now)
	if info := allow.snapshot(now); info.Action != "pending" {
		t.Fatalf("foreign answer changed action to %q, want pending", info.Action)
	}
	allow.answer("old-cid", true, now)
	if info := allow.snapshot(now); info.Action != "allow" {
		t.Fatalf("Action = %q, want allow", info.Action)
	}

	deny := handoffState{}
	deny.request("old-cid", now)
	deny.answer("old-cid", false, now)
	if info := deny.snapshot(now); info.Action != "deny" {
		t.Fatalf("Action = %q, want deny", info.Action)
	}
}

func TestHandoffExpiresAfterDeadline(t *testing.T) {
	var s handoffState
	start := time.Now()
	s.request("old-cid", start)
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
	s.request("old-cid", start)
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
	s.request("first-owner", start)
	s.request("second-owner", start.Add(20*time.Second))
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
