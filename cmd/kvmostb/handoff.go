package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// handoffTimeout is the window the holding session gets to answer a takeover
// request before the waiting session takes over anyway.
const handoffTimeout = 30 * time.Second

// handoffInfo is the /api/status view of a takeover question: who is asked
// (from), who asked (to), where it stands (action) and how long is left
// (seconds_left). Only the two named tabs act on the answer; other tabs see
// the broadcast and stay inert.
type handoffInfo struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Action      string `json:"action"` // pending, allow, deny, expired
	SecondsLeft int    `json:"seconds_left"`
}

// handoffState tracks the single in-flight takeover question. A new request
// replaces the record, so only one pair ever waits at a time.
type handoffState struct {
	mu       sync.Mutex
	from     string
	to       string
	action   string
	deadline time.Time
}

func (s *handoffState) request(owner, requester string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.from, s.to, s.action, s.deadline = owner, requester, "pending", now.Add(handoffTimeout)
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

// closeFor flips a pending question to expired when its addressee leaves, so
// the waiting tab takes over immediately instead of idling out the window.
func (s *handoffState) closeFor(cid string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	if s.action == "pending" && s.from == cid {
		s.action = "expired" // addressee gone: the visitor takes over now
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
	info := handoffInfo{From: s.from, To: s.to, Action: s.action}
	if s.action == "pending" {
		if left := s.deadline.Sub(now); left > 0 {
			info.SecondsLeft = int(math.Ceil(left.Seconds()))
		}
	}
	return &info
}

// decodeHandoffBody reads at most 1 MiB: an authenticated LAN client has no
// reason to send more, and the decoder must not buffer a hostile body whole.
func decodeHandoffBody(r *http.Request, body any) {
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(body)
}

// presenceTTL is how long a tab counts as live without a status poll.
const presenceTTL = 20 * time.Second

// presence tracks live console tabs by cid: every status poll touches a tab,
// the bye beacon drops it. Liveness, not stream ownership, is what makes the
// handshake fire (design rev 2).
type presence struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (p *presence) touch(cid string, now time.Time) {
	if cid == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen == nil {
		p.seen = make(map[string]time.Time)
	}
	p.seen[cid] = now
}

func (p *presence) bye(cid string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.seen, cid)
}

// live returns the cids seen within presenceTTL, newest first, and prunes
// the expired keys as it sweeps so the map cannot grow without bound.
func (p *presence) live(now time.Time) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	live := make([]string, 0, len(p.seen))
	for cid, at := range p.seen {
		if now.Sub(at) <= presenceTTL {
			live = append(live, cid)
			continue
		}
		delete(p.seen, cid)
	}
	sort.Slice(live, func(i, j int) bool { return p.seen[live[i]].After(p.seen[live[j]]) })
	return live
}

// handleSessionBye drops the calling tab from presence on page hide.
func (r *Runtime) handleSessionBye(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var body struct {
		CID string `json:"cid"`
	}
	decodeHandoffBody(req, &body)
	r.presence.bye(body.CID)
	r.handoff.closeFor(body.CID, time.Now())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleHandoffRequest is called by a waiting tab: the stream holder becomes
// the one being asked when one exists, otherwise the newest live session
// other than the requester.
func (r *Runtime) handleHandoffRequest(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var body struct {
		CID string `json:"cid"`
	}
	decodeHandoffBody(req, &body)
	now := time.Now()
	from := ""
	if r.Capture != nil {
		// stream_cid is a "cid#seq" token; the tab identity is the prefix.
		from, _, _ = strings.Cut(r.Capture.StreamClientID(), "#")
	}
	if from == body.CID {
		from = "" // the requester holds the stream: nobody to ask
	}
	if from == "" {
		for _, cid := range r.presence.live(now) {
			if cid != body.CID {
				from = cid
				break
			}
		}
	}
	r.handoff.request(from, body.CID, now)
	writeJSON(w, http.StatusOK, r.handoff.snapshot(now))
}

// handleHandoffAnswer carries the holding tab's decision back to the server.
func (r *Runtime) handleHandoffAnswer(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var body struct {
		CID   string `json:"cid"`
		Allow bool   `json:"allow"`
	}
	decodeHandoffBody(req, &body)
	r.handoff.answer(body.CID, body.Allow, time.Now())
	writeJSON(w, http.StatusOK, r.handoff.snapshot(time.Now()))
}
