# Takeover Handshake + Stripped Fullscreen Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the kick-first stream takeover with a 30-second old/new session handshake, strip Full Screen down to video plus the two floating handles, and ship as v1.1.1 with refreshed screenshots.

**Architecture:** Server keeps one pending handoff record (`from`, `action`, `deadline`) in `cmd/kvmostb`; `/api/status` exposes it; the waiting tab and the holding tab react to polls. `internal/capture` only regains the consumer-id tracking (`stream_cid`) that makes ownership observable. Fullscreen is pure CSS on `#console:fullscreen`.

**Tech Stack:** Go stdlib net/http, embedded vanilla JS/CSS console, existing test harness in `cmd/kvmostb/web_test.go`.

**Spec:** `docs/superpowers/specs/2026-12-12-handshake-fullscreen-design.md`

## Global Constraints

- No new Go dependencies; build offline with `GOPROXY=off`.
- Web assets embedded (`//go:embed all:web`); no framework, no CDN; console CSS in `index.html` using `shared-css.css` tokens only.
- Backend routes are additive: existing routes and `ServeVideoStream` single-consumer semantics unchanged.
- Release version is 1.1.1: CHANGELOG gains a `## [1.1.1]` section; builds use `VERSION=1.1.1`.
- Commit messages English, imperative, subject under 72 chars; no binary or `dist/` commits.
- Credentials never logged or committed.

## Review Focus

- Third client arrives while a handoff is pending: the pending record must move to the new owner pair, not stack.
- Holding tab reloads mid-handoff: its modal state must not resurrect a resolved handoff.
- Handoff answered after the deadline: the late answer is ignored, expiry already won.
- Fullscreen on a phone-width viewport: handles stay tappable and the stream keeps filling the screen.
- Old tab on a dead capture device during a pending handoff: reset must not trigger a false "taken over" logout.

---

### Task 1: Consumer id tracking in internal/capture

**Files:**
- Modify: `internal/capture/types.go` (`videoConsumer` struct)
- Modify: `internal/capture/video_device.go` (`ServeVideoStream`, `beginVideoConsumer`, new `StreamClientID`)
- Test: `internal/capture/video_device_test.go` (create)

**Interfaces:**
- Produces: `(*Instance).beginVideoConsumer(cid string) (*videoConsumer, bool)`, `(*Instance).StreamClientID() string` (empty when nobody streams). Task 2 consumes these.

- [ ] **Step 1: Write the failing test** — `TestStreamClientIDFollowsLatestConsumer`: idle instance returns ""; `beginVideoConsumer("client-a")` then `StreamClientID() == "client-a"`; close `first.done`, `beginVideoConsumer("client-b")` reports tookOver and `StreamClientID() == "client-b"`; `endVideoConsumer(second)` returns "".
- [ ] **Step 2: Run to verify fail** — `go test ./internal/capture/ -run TestStreamClientID` fails (no `cid` field / no method).
- [ ] **Step 3: Implement** — add `cid string` to `videoConsumer`; `ServeVideoStream` passes `req.URL.Query().Get("cid")`; `beginVideoConsumer(cid string)` stores it; add `StreamClientID()` guarded by `streamMu`.
- [ ] **Step 4: Run to verify pass** — same command passes.
- [ ] **Step 5: Commit** — `feat: track which client owns the video stream`.

### Task 2: Handoff state machine and routes

**Files:**
- Create: `cmd/kvmostb/handoff.go`
- Modify: `cmd/kvmostb/api.go` (`statusResponse` + `handleStatus`)
- Modify: `cmd/kvmostb/web.go` or wherever routes register (add `POST /api/handoff/request`, `POST /api/handoff/answer`)
- Test: `cmd/kvmostb/handoff_test.go` (create)

**Interfaces:**
- Consumes: `capture.StreamClientID()`.
- Produces: `statusResponse.StreamHandoff *handoffInfo` with JSON `stream_handoff` = `{"from": string, "action": "pending"|"allow"|"deny"|"expired", "seconds_left": int}` (null when no handoff); `handleHandoffRequest(w, r)` body `{"cid": string}`; `handleHandoffAnswer(w, r)` body `{"cid": string, "allow": bool}`. Rules: request replaces the record with `{From: current owner, Action: "pending", Deadline: now+30s}`; answer flips Action only while pending and `cid == From`; expiry sweeper (called from `handleStatus`) flips pending→expired past Deadline; a new `beginVideoConsumer` clears the record.

- [ ] **Step 1: Write the failing tests** — `TestHandoffRequestAndAnswer`: request sets pending with seconds_left≈30; answer allow/deny flips action; answer from a non-owner cid ignored. `TestHandoffExpires`: deadline in the past → status reports expired. `TestHandoffClearedOnNewConsumer`: beginVideoConsumer clears the record.
- [ ] **Step 2: Run to verify fail**.
- [ ] **Step 3: Implement** `handoff.go` (mutex-guarded struct + three methods) and wire routes + status field.
- [ ] **Step 4: Run to verify pass**; then `go vet ./...`.
- [ ] **Step 5: Commit** — `feat: add stream takeover handshake endpoints`.

### Task 3: Handshake UI in the console

**Files:**
- Modify: `cmd/kvmostb/web/index.html` (modal + waiting overlay markup and CSS)
- Modify: `cmd/kvmostb/web/app.js` (poll reactions, answer requests)
- Modify: `cmd/kvmostb/web_test.go` (markup ids)

**Interfaces:**
- Consumes: Task 2 status shape and both endpoints; `myCID` (per-tab id already needed in `streamURL`).
- Produces: ids `#handoff-modal`, `#handoff-allow`, `#handoff-deny`, `#handoff-wait` for the markup test.

- [ ] **Step 1: Add markup ids to `TestConsoleMarkup`** (failing first).
- [ ] **Step 2: Implement markup + CSS** — waiting overlay (`#handoff-wait`: "Another session wants the stream…Ns", hidden by default); modal (`#handoff-modal` with Allow/Deny buttons and countdown). Tokens from `shared-css.css` only.
- [ ] **Step 3: Implement app.js logic** — holding tab: `stream_handoff.from === myCID && action === "pending"` → show modal once; Allow → `POST /api/handoff/answer {allow:true}` then logout; Deny → answer `{allow:false}` and close. Waiting tab: pending && owner !== me → show overlay with countdown; `action === "allow"|"expired"` → attach stream; `action === "deny"` → logout. Attach rule otherwise unchanged.
- [ ] **Step 4: Run tests pass**; `gofmt`/`vet` clean.
- [ ] **Step 5: Commit** — `feat: ask the holding session before taking over the stream`.

### Task 4: Stripped fullscreen layout

**Files:**
- Modify: `cmd/kvmostb/web/index.html` (`.console:fullscreen` CSS block; `#console` id if missing)
- Modify: `cmd/kvmostb/web/app.js` (fullscreen button targets `#console`)

**Interfaces:**
- Produces: fullscreen shows video edge-to-edge plus `#sidebar-toggle` and `#kbd-handle` only.

- [ ] **Step 1: CSS** — `.console:fullscreen .statusbar { display: none; }`; sidebar collapses to its floating handle (transparent panel, no frame); stage/viewport padding and radius zeroed so the video fills the screen; handles keep z-index above the video.
- [ ] **Step 2: Point the fullscreen button at `#console`.**
- [ ] **Step 3: Verify in browser** (headed harness limitation: assert via wiring + computed styles, note it).
- [ ] **Step 4: Commit** — `feat: strip fullscreen to video and the two handles`.

### Task 5: v1.1.1 release alignment

**Files:**
- Modify: `CHANGELOG.md` (new `## [1.1.1]` section), `README.md` (screenshots/docs refresh), `screenshots/` (new captures)
- Build: `dist/kvmostb_1.1.1_arm64.deb` via `VERSION=1.1.1`

**Interfaces:**
- Consumes: Tasks 1–4 on `feat/ui-revamp`.

- [ ] **Step 1: CHANGELOG 1.1.1 entries** (handshake matrix, fullscreen strip, screenshots refresh) with root causes; mark untested items.
- [ ] **Step 2: Capture screenshots** in the deployed browser session: console, fullscreen mode, holding-tab modal, waiting overlay; save under `screenshots/`.
- [ ] **Step 3: Update README/docs references** to the new screenshots so `main` aligns after merge.
- [ ] **Step 4: Build + deploy** to homeUtils (`dpkg -i`, restart, `is-active`), verify allow/deny live and timeout via unit test.
- [ ] **Step 5: Commit** — `docs: refresh screenshots and changelog for 1.1.1`.

### Task 6: Live-session presence registry (rev 2, server)

Design ref: `docs/superpowers/specs/2026-12-12-handshake-fullscreen-design.md`
Revision 2. The handshake keys on live tabs, not on who holds the stream.

**Files:**
- Modify: `cmd/kvmostb/handoff.go` (presence registry), `cmd/kvmostb/api.go`
  (status reads `cid`, exposes `stream_sessions`, `/api/session/bye` route)
- Modify: `cmd/kvmostb/handoff_test.go`

**Interfaces:**
- Produces: `presence.touch(cid, now)`, `presence.live(now) []string` (newest
  first, TTL 20 s, lazy sweep), `presence.bye(cid)`; status field
  `stream_sessions`; handoff `from` = newest live cid other than the requester.

- [ ] **Step 1: RED** — tests: touch registers and orders newest-first; TTL
  expiry drops stale cids; bye removes; status exposes `stream_sessions`;
  handoff request picks the newest other cid.
- [ ] **Step 2: Implement** presence in `handoff.go`; wire in `api.go`.
- [ ] **Step 3: Commit** — `feat: track live console sessions for the handshake`.

### Task 7: Client waits on live sessions (rev 2, console)

**Files:**
- Modify: `cmd/kvmostb/web/app.js`

**Interfaces:**
- Produces: poll status carries `cid`; wait/attach trigger on other live cids;
  re-attach gate when another live session holds the stream; `pagehide` bye.

- [ ] **Step 1:** `pollStatus` sends `?cid=`; `others` = live cids minus mine;
  wait when `others.length`, attach only when empty and not pending.
- [ ] **Step 2:** on stream error, re-attach only when the holder is empty or
  mine; otherwise join the waiting flow (fixes hidden-tab ping-pong).
- [ ] **Step 3:** `pagehide` → `sendBeacon("/api/session/bye")`.
- [ ] **Step 4: Commit** — `feat: key the console handshake on live sessions`.

### Task 8: Re-deploy, live-verify, changelog fix (rev 2)

**Files:**
- Modify: `CHANGELOG.md` (1.1.1 Added entry: live-session trigger, bye route)

- [ ] **Step 1:** rebuild `VERSION=1.1.1` deb, deploy to homeUtils, `is-active`.
- [ ] **Step 2:** live matrix: B opens while A streams → modal on A + wait on B;
  deny → B logs out; open again, no answer → 30 s → B takes over, A logs out.
- [ ] **Step 3: Commit** — `docs: changelog for the live-session handshake`.