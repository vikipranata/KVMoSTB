package main

import (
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
	s.request("second-owner", start.Add(20 * time.Second))
	info := s.snapshot(start.Add(21 * time.Second))
	if info.From != "second-owner" || info.Action != "pending" || info.SecondsLeft != 29 {
		t.Fatalf("snapshot = %+v, want pending from second-owner with 29s left", info)
	}
}
