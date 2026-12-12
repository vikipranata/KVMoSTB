package main

import (
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"
)

// handoffTimeout is the window the holding session gets to answer a takeover
// request before the waiting session takes over anyway.
const handoffTimeout = 30 * time.Second

// handoffInfo is the /api/status view of a takeover question: who is asked
// (from), where it stands (action) and how long is left (seconds_left).
type handoffInfo struct {
	From        string `json:"from"`
	Action      string `json:"action"` // pending, allow, deny, expired
	SecondsLeft int    `json:"seconds_left"`
}

// handoffState tracks the single in-flight takeover question. A new request
// replaces the record, so only one pair ever waits at a time.
type handoffState struct {
	mu       sync.Mutex
	from     string
	action   string
	deadline time.Time
}

func (s *handoffState) request(owner string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.from, s.action, s.deadline = owner, "pending", now.Add(handoffTimeout)
}

// answer records the holding session's decision; a late or foreign answer is
// ignored once the window closed or someone else answered.
func (s *handoffState) answer(cid string, allow bool, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	if s.action != "pending" || s.from != cid {
		return
	}
	if allow {
		s.action = "allow"
	} else {
		s.action = "deny"
	}
}

// expire closes the window lazily; every status poll calls it through
// snapshot, so no goroutine watches the clock.
func (s *handoffState) expire(now time.Time) {
	if s.action == "pending" && !now.Before(s.deadline) {
		s.action = "expired"
	}
}

func (s *handoffState) snapshot(now time.Time) *handoffInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	if s.action == "" {
		return nil
	}
	info := handoffInfo{From: s.from, Action: s.action}
	if s.action == "pending" {
		if left := s.deadline.Sub(now); left > 0 {
			info.SecondsLeft = int(math.Ceil(left.Seconds()))
		}
	}
	return &info
}

func decodeHandoffBody(r *http.Request, body any) {
	_ = json.NewDecoder(r.Body).Decode(body)
}

// handleHandoffRequest is called by a waiting tab: the current stream owner
// becomes the one being asked.
func (r *Runtime) handleHandoffRequest(w http.ResponseWriter, req *http.Request) {
	var body struct {
		CID string `json:"cid"`
	}
	decodeHandoffBody(req, &body)
	owner := ""
	if r.Capture != nil {
		owner = r.Capture.StreamClientID()
	}
	r.handoff.request(owner, time.Now())
	writeJSON(w, http.StatusOK, r.handoff.snapshot(time.Now()))
}

// handleHandoffAnswer carries the holding tab's decision back to the server.
func (r *Runtime) handleHandoffAnswer(w http.ResponseWriter, req *http.Request) {
	var body struct {
		CID   string `json:"cid"`
		Allow bool   `json:"allow"`
	}
	decodeHandoffBody(req, &body)
	r.handoff.answer(body.CID, body.Allow, time.Now())
	writeJSON(w, http.StatusOK, r.handoff.snapshot(time.Now()))
}
