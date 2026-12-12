# Takeover handshake + stripped fullscreen — design

Date: 2026-12-12 · Branch: `feat/ui-revamp` · Version target: 1.1.1

## Intent

Two reworks after the v1.1.0 console review (rollback of `efbd826`):

1. Full Screen should show only the video plus the floating `#sidebar-toggle` and
   `#kbd-handle` buttons. No status bar, no sidebar panel frame.
2. Stream takeover becomes a handshake: a new session asks the active one before
   stealing the single-client stream, with a 30-second answer window.

## Revision 2 (Viki, 2026-12-12): the handshake keys on live sessions, not stream ownership

Rev 1 keyed the handshake on `stream_cid` (who holds the video). Hardware review
showed the inconsistency: an old session that is logged in but not streaming
(video down, frozen, no-signal) leaves `stream_cid` empty, so a new session took
the stream at once and the old session never saw a popup. Viki's rule:

> the popup and the wait trigger on "the old session is still **logged in**",
> and a new session may not stream before approval, except after 30 s of silence.

Chosen liveness model (option a, Viki): **the tab is alive**, not "the cookie
valid for 12 h".

- Every console tab reports its `cid` on each `/api/status` poll (already a 2 s
  heartbeat). The server keeps a presence registry `cid -> lastSeen`, TTL 20 s,
  swept lazily on read. No new route for the heartbeat itself.
- `POST /api/session/bye` (sendBeacon on `pagehide`) drops the cid immediately;
  best-effort, the TTL covers crashes and throttled hidden tabs.
- `/api/status` exposes `stream_sessions`: live cids, newest first.
- "Another session exists" = a live cid other than mine. `handoff.from` becomes
  the newest other cid, so the popup lands on the other live tab even when it is
  not streaming. The decision matrix above is unchanged.
- Client re-attach rule: on stream error, re-attach only when nobody else holds
  the stream (`stream_cid` empty or mine). When another live session holds it,
  the tab joins the waiting flow instead of stealing back — this also kills the
  hidden-tab ping-pong (background tabs poll at ~1/min and go stale, so the
  returning tab must ask, not steal).

`stream_cid` stays in `/api/status` (stream ownership display); the handshake no
longer reads it as the trigger.

## Takeover handshake — decision matrix (Viki, 2026-12-12)

| Old session | New session |
|---|---|
| answers YES | old logs out to `/login`, new streams |
| answers NO | new logs out to `/login`, old keeps streaming |
| no answer in 30 s | new takes over, old logs out to `/login` |

## Approaches considered (handshake)

- **A. Server-pending handoff, poll-driven (chosen).** A waiting client registers a
  handoff request (`from` owner id + 30 s deadline) in server state; the stream
  request still starts immediately once allowed. `/api/status` exposes the pending
  request; the old tab renders a modal (Allow / Deny) from it; answers go to
  `POST /api/handoff/answer`. Deadline expiry is evaluated lazily in the status
  poll, so no goroutine blocks and `ServeVideoStream` keeps its single-consumer
  semantics.
- **B. Kick-then-prompt (the rolled-back `efbd826`).** New client connects and
  kicks immediately; old tab prompts afterwards. Proven weak in hardware: the
  kicked img only freezes (multipart close fires no `error`), and both tabs
  re-attach on error, so ownership ping-pongs.
- **C. Block the stream request for up to 30 s.** One waiting HTTP request per
  new client. Works, but ties a connection to the answer window and complicates
  the redirect/TLS listener for no gain.

## Approaches considered (fullscreen)

- **A. Console fullscreen + CSS strip (chosen).** Keep `#console` as the
  fullscreen target; in `:fullscreen` hide `.statusbar`, collapse the sidebar to
  its floating handle (transparent panel), and let the stage fill edge-to-edge.
  Handles stay functional: opening the sidebar or keyboard still overlays in
  fullscreen. Smallest diff, no DOM moves, no duplicated controls.
- **B. Fullscreen `.viewport` and move the sidebar handle into it.** DOM surgery
  for a cosmetic win; the handle belongs to the sidebar's aria-controls story.
- **C. Overlay layer with duplicate handle buttons.** Violates one-component-one-
  place (RX-DS-01) and doubles focus/aria state.

## Constraints

- No new Go dependencies; web assets stay embedded, no framework/CDN.
- `shared-css.css` tokens only for new markup; console CSS lives in `index.html`.
- Backend route additions only (`/api/handoff/*`); existing routes untouched.
- Every user-visible change gets a CHANGELOG entry under 1.1.1.

## Left to the builder

- Exact modal markup/ids for the handshake dialog and the waiting overlay.
- Handoff state shape in `internal/capture` or `cmd/kvmostb` (single-flight: one
  pending request at a time; a third client replaces the pending one).
- Tests: handoff allow/deny/timeout at the HTTP layer; markup test for the modal.