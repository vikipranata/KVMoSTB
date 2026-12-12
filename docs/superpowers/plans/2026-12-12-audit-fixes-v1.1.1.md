# Audit Fixes v1.1.1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix all 32 confirmed low-severity findings from security-audit run-1 (excluding the 6 needs_validation leads) on the v1.1.1 release branch.

**Architecture:** Fixes stay inside first-party code (`cmd/`, `internal/`, `packaging/`, `web/`); no new Go dependencies, no third_party edits. Each task is one theme with its own TDD cycle and commit. The audit run dir is the spec: `/home/viki/security-audit-skill/KVMoSTB/run-1/findings.json` (record per fingerprint: trace, conditions, remediation.code_changes).

**Tech Stack:** Go 1.24.2 (`GOPROXY=off`, `/usr/local/go/bin`), vanilla `net/http` + vendored gorilla websocket, bash/node fixtures for packaging and JS tasks.

**Spec:** `/home/viki/security-audit-skill/KVMoSTB/run-1/REPORT.md` sections 3-4 + `findings.json`.

## Global Constraints

- Version stays **1.1.1**; work on `feat/ui-revamp`, merge to `main` at the end, move the unpublished `v1.1.1` tag to the merge commit.
- No new Go dependencies; offline build `GOPROXY=off`; `internal/gadget` tests need `-timeout 150s`.
- Console adds no CSS tokens; `shared-css.css` untouched.
- Owner fact (2026-12-12): **no NFS — local ISO roots only**. The `u12:iso-auto-mount-nfs-boot-ordering` lead is closed as a deployment fact; no NFS retry/ordering work.
- Every user-visible change gets a CHANGELOG.md entry with root cause.
- Commit messages English, imperative, subject < 72 chars. No push, no GitHub release until Viki says so.
- Never log/print/commit credentials; do not echo `/etc/kvmostb/kvmostb.env` values.
- Findings fingerprints per task in parentheses; full record in findings.json.

## Review Focus

- A fix that tightens a gate must not break the shipped UI: after tasks 3/5/6/8, the console on homeUtils must still log in, stream, type (incl. CapsLock paste), screenshot, and complete a takeover.
- Tightened parsers (task 1) must accept every spelling the README documents and reject nothing valid.
- The moved tag and rebuilt `.deb` must carry the fixed binary (verify with a version-string probe, not just file existence).
- Race fixes (tasks 4/7/9) must pass `-race`, not just functional tests.

---

### Task 1: Shared operator-boolean parser (u5:tls-enabled-misspell-downgrade, u12:iso-auto-mount-strict-boolean-silent)

**Files:**
- Modify: `cmd/kvmostb/tls.go:35-39` (TLS_ENABLED switch)
- Modify: `cmd/kvmostb/main.go:129` (ISO_AUTO_MOUNT gate), `main.go:66` (startup log)
- Test: `cmd/kvmostb/envbool_test.go` (create)

**Interfaces:**
- Produces: `func envBool(v string) (val bool, ok bool)` in `cmd/kvmostb` — trims space, lowercases, accepts `true`/`1`/`yes`; `ok=false` for anything else so callers can log.

- [ ] **Step 1: Write the failing test** — table test: `true/TRUE/ true /1/yes` → ok; `""/off/no/enable/2/tru e` → not ok; TLS_ENABLED="yes" and ISO_AUTO_MOUNT="True" both accepted by the real `tlsConfig`/gate mirror.
- [ ] **Step 2: Run → FAIL** (`envBool` undefined).
- [ ] **Step 3: Implement** `envBool`; switch `tlsConfig` and the ISO gate to it; log the effective `ISO_AUTO_MOUNT`/`TLS_ENABLED` state in the startup line the way LOG_LEVEL already is.
- [ ] **Step 4: Run → PASS** (+ full `go test ./cmd/kvmostb/`).
- [ ] **Step 5: Commit** `fix: normalize TLS_ENABLED and ISO_AUTO_MOUNT booleans`

### Task 2: TLS server timeouts, cert expiry, key perms (u5:stalled-conn-no-timeout, u5:expired-cert-never-renewed, u5:key-perm-not-enforced-on-regen)

**Files:**
- Modify: `cmd/kvmostb/main.go:151-154` (http.Server literal)
- Modify: `cmd/kvmostb/tls.go:50` (generation branch), `:95` (WriteFile)
- Test: `cmd/kvmostb/tls_test.go` (extend)

**Interfaces:**
- Consumes: existing `writeSelfSigned`/`tlsConfig`.
- Produces: server with `ReadHeaderTimeout: 10s, ReadTimeout: 30s, WriteTimeout: 0, IdleTimeout: 120s` (WriteTimeout 0: stream responses are long-lived); `tlsConfig` regenerates when `NotAfter` is past; key/dir chmod 0600/0700 after every write.

- [ ] **Step 1: Failing tests** — (a) expired cert pair on disk → `tlsConfig` returns a config whose cert NotAfter is in the future; (b) pre-existing 0644 key + 0755 dir → after `tlsConfig` both are 0600/0700; (c) server literal field assertion via reflection or a table test on the struct.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement** the three changes.
- [ ] **Step 4: Run → PASS** (+ `go test ./cmd/kvmostb/`).
- [ ] **Step 5: Commit** `fix: bound server reads, renew expired TLS cert, enforce key perms`

### Task 3: WS connection bounds (u2:no-read-limit-rid-echo, u2:rid-dropped-by-queue-pressure, u10:stalled-consumer-retains-connection, u10:ack-write-no-deadline, u8:writer-droppath-parks-caller)

**Files:**
- Modify: `internal/hid/hid-handler.go:18-22` (upgrader), `:57` (ACK write), `:86-97` (rid branch), `:100-101` (teardown)
- Modify: `internal/gadget/gadget-writer.go:71-90` (drop-oldest re-send)
- Test: `internal/hid/ws_bounds_test.go` (create), `internal/gadget/gadget_writer_test.go` (extend)

**Interfaces:**
- Produces: `conn.SetReadLimit(64 << 10)` after upgrade; rid branch `select { case cmdQueue <- &cmd: case <-stalled: ackError(...) }` where `stalled` closes when the consumer exceeds its bound; ACK writes under a per-write deadline (`SetWriteDeadline` + `SetReadDeadline`/pong idle bound); gadget writer re-send made non-blocking (`select` with default on the rival channel).

- [ ] **Step 1: Failing tests** — (a) 1 MiB message → close 1009 before Handle; (b) rid command survives eviction of fire-and-forget neighbours (ACK owed head re-inserted); (c) parked consumer + client Close → handler returns within bound after release (u10 fixture shape); (d) non-reading client → ACK writer bounded, connection reclaimed on drain; (e) two producers + wedged writer → neither parks forever.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement** per the record's `remediation.code_changes` in findings.json.
- [ ] **Step 4: Run → PASS** (+ `-race`).
- [ ] **Step 5: Commit** `fix: bound WS reads, ACK writes, and rid delivery`

### Task 4: Controller state lock (u2:unsynchronized-KB-Mouse-state)

**Files:**
- Modify: `internal/hid/controller.go:54-84` (Handle), `:164-171` (ReleaseAll)
- Test: `internal/hid/controller_test.go` (extend)

**Interfaces:**
- Produces: one mutex guarding Keyboard/Mouse mutation inside `Controller`; `RecordActivity` keeps its existing lock (fold into the same mutex).

- [ ] **Step 1: Failing test** — 4 goroutines × 500 iterations of `Handle(MouseMove/KeyPress/KeyRelease/MouseScroll)` under `-race` → DATA RACE today.
- [ ] **Step 2: Run → FAIL under -race.**
- [ ] **Step 3: Implement** the lock; keep dispatch cost O(1) per command.
- [ ] **Step 4: Run → PASS under -race** (+ full hid suite).
- [ ] **Step 5: Commit** `fix: lock shared keyboard/mouse state in Controller`

### Task 5: Session revocation on live WS (u2:session-revocation-not-reached)

**Files:**
- Modify: `internal/hid/hid-handler.go` (WebSocketHandler signature or option), `cmd/kvmostb/main.go:143` + `api.go:49-55` (wiring), `cmd/kvmostb/auth.go` (expose `valid`)
- Test: `internal/hid/ws_revocation_test.go` (create)

**Interfaces:**
- Produces: `WebSocketHandler(c *Controller, valid func(token string) bool)` — read loop re-checks the connection's session token每 N commands or on a ticker; invalid → close 4001 + teardown. (Exact shape per finding's remediation sketch; keep the nil-valid default for tests.)

- [ ] **Step 1: Failing test** — logout while socket open → next command rejected/connection closed; stale-token dial → 401 at upgrade (already covered, keep).
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement** wiring; the jiggler must NOT keep a revoked session alive (assert).
- [ ] **Step 4: Run → PASS** (+ full suite).
- [ ] **Step 5: Commit** `fix: re-check session validity on the open HID websocket`

### Task 6: Auth gate, mutator methods, login template (u1:favicon-traversal-shell-leak, u1:ungated-get-mutators, u1:login-html-raw-template)

**Files:**
- Modify: `cmd/kvmostb/auth.go:189-206` (sessionAuth path match), `cmd/kvmostb/api.go:79-87` (route methods), `cmd/kvmostb/web.go` or wherever /login.html is served
- Test: `cmd/kvmostb/auth_test.go` (extend)

**Interfaces:**
- Produces: `sessionAuth` matches on `path.Clean(req.URL.Path)`; handoff/request|answer, session/bye, hid/reset reject GET with 405; `/login.html` served through the same templating as `/login`.

- [ ] **Step 1: Failing tests** — (a) cookieless `/favicon/..%2Fapp.js`, `%2e%2e`, `..%2Findex.html`, trailing `..%2F` → 302/401, never 200 shell; `site.webmanifest` still 200; (b) GET on the four mutators → 405, POST unchanged; (c) `/login.html` contains the rendered version, not `{{VERSION}}`.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS** (+ full suite).
- [ ] **Step 5: Commit** `fix: clean gate paths, 405 GET mutators, template login.html`

### Task 7: Capture single-consumer discipline (u9 ×4: capture-ownership-epoch-overlap, capture-screenshot-unowned-consumer, capture-streamcid-not-injective, capture-dead-window-empty-200)

**Files:**
- Modify: `internal/capture/types.go:68-72`, `internal/capture/video_device.go` (:174, :226, :245, :280-343, :471-489, StreamClientID), `cmd/kvmostb/api.go:195-209` (stream/screenshot guards)
- Test: `internal/capture/consumer_test.go` (create; reuse u9 probe fixtures from `agents/hunt-u9/scratch/u9_probe_test.go`)

**Interfaces:**
- Produces: `lastFrameAt atomic.Int64` (unixnano, 0 = none); `CaptureScreenshot` reads a cached last frame instead of draining `frames_buff`; `StreamClientID` returns `cid#seq` (seq bumped per consumer epoch) so it is injective; stream handler guards `IsCapturing()` → 503.

- [ ] **Step 1: Failing tests** — port the four u9 probes (race takeover overlap, race stop-vs-streamer, screenshot steals frames, lossy cid) + dead-window 200.
- [ ] **Step 2: Run → FAIL (races detected).**
- [ ] **Step 3: Implement** per findings.json remediation.code_changes.
- [ ] **Step 4: Run → PASS under -race** (+ full capture suite).
- [ ] **Step 5: Commit** `fix: single-writer stream state, owned screenshot, injective cid`

### Task 8: Handoff protocol ties (u4 ×4: anonymous-question-broadcast, addressee-presence-not-owner, untied-to-addressee-liveness, cid-identity-merge)

**Files:**
- Modify: `cmd/kvmostb/handoff.go:18-31, :94-162`, `cmd/kvmostb/web/app.js` (waiting/question branch), `cmd/kvmostb/api.go` (handoff routes)
- Test: `cmd/kvmostb/handoff_test.go` (extend; reuse u4 probes)

**Interfaces:**
- Produces: `handoffState` gains `Requester string`; question published only to the addressee; addressee = stream holder (`StreamClientID`) when live, else newest presence; addressee `bye`/TTL expiry flips the question to `expired`; per-tab server-minted token replaces the raw client cid for identity (client sends the token; server maps token→tab).

- [ ] **Step 1: Failing tests** — port the four u4 probes (question carries no requester; addressee == newest not holder; bye leaves pending; same-cid merge).
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS** (+ full cmd/kvmostb suite).
- [ ] **Step 5: Commit** `fix: tie handoff question to requester, holder, and liveness`

### Task 9: ISO confinement, gadget mutex, startup fallback (u3 ×2, u12:startup-fallback-default-not-revalidated)

**Files:**
- Modify: `cmd/kvmostb/api.go:334-354` (handleISOMount), `internal/gadget/gadget.go:311-341, :412` (isoMu), `cmd/kvmostb/main.go:209-221` (startupMode) + `internal/capture/modes.go`
- Test: `cmd/kvmostb/iso_mount_test.go` (extend), `internal/gadget/gadget_test.go` (extend), `internal/capture/modes_test.go` (extend)

**Interfaces:**
- Produces: mount validates the resolved path is inside `iso.Roots()` (400 otherwise); `gadget.isoFile` accessed under one mutex; `startupMode` re-validates its fallback against the device menu and falls back to the first menu entry when invalid.

- [ ] **Step 1: Failing tests** — outside-root/traversal/symlink/directory → 400; `-race` SetISOFile vs ISOFile; startupMode with a 1080p25-only menu returns a validated entry.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS** (+ `-race` gadget suite, `-timeout 150s`).
- [ ] **Step 5: Commit** `fix: confine ISO mounts, lock isoFile, validate startup fallback`

### Task 10: Presence pruning and body caps (u8:presence-seen-never-pruned, u8:handoff-body-uncapped)

**Files:**
- Modify: `cmd/kvmostb/handoff.go:79-81, :94-124`, `cmd/kvmostb/auth.go` (session store sweep if cheap — else leave; the nv lead covers volume)
- Test: `cmd/kvmostb/handoff_test.go` (extend)

**Interfaces:**
- Produces: `presence.live()` prunes expired entries as it sweeps; `decodeHandoffBody` reads through `io.LimitReader(r.Body, 1<<20)`.

- [ ] **Step 1: Failing tests** — 1000 stale cids → `live()==0` and `len(seen)` shrinks after one sweep; 2 MiB handoff body → 413/400 instead of full decode.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS** (+ full suite).
- [ ] **Step 5: Commit** `fix: prune presence cids and cap handoff body size`

### Task 11: Packaging truthfulness (u11:env-file-600-not-reasserted, u11:gadget-oneshot-masks-total-failure)

**Files:**
- Modify: `packaging/postinst:8-11` (chmod outside the creation branch), `packaging/kvmostb-gadget.service:14` (`&& exit 0 ... ; exit 1`)
- Test: shell fixture (reuse `agents/hunt-u11/artifacts/checks_u11.sh` shapes; promote a small `packaging/checks.sh`-style fixture into `packaging/` only if it earns its place — else keep in scratch and record in CHANGELOG)

- [ ] **Step 1: Failing fixture** — pre-existing 644 env → 600 after postinst; all-fail loop → rc 1.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS.**
- [ ] **Step 5: Commit** `fix: reassert env perms and fail the gadget oneshot`

### Task 12: Console JS correctness (u7:typeText-capslock-misencode, u7:iso-mounted-dom-readback)

**Files:**
- Modify: `cmd/kvmostb/web/app.js:575-605` (typeText), `:804-819` (isoMounted + poll), `cmd/kvmostb/web/index.html` (iso-current marker)
- Test: node harness (extend `agents/hunt-u7/scratch/check_u7.cjs` shapes into `cmd/kvmostb/web/check_test.cjs` or run harness from scratch and record)

**Interfaces:**
- Produces: `shift = /^[a-z]$/.test(ch) ? (capsOn ? 1 : 0) : (ch === up && ch !== low ? (capsOn ? 0 : 1) : shift)`; ISO mounted state from a JS variable set by pollStatus, not DOM readback (sentinel `(none)` only).

- [ ] **Step 1: Failing harness cases** — caps-on round-trip `"AbC, 09!~ def"`; placeholder `—` classified unmounted.
- [ ] **Step 2: Run → FAIL.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run → PASS** (+ browser sanity on homeUtils later).
- [ ] **Step 5: Commit** `fix: capslock paste encoding and ISO mounted state`

### Task 13: Docs, build, deploy, merge, tag

**Files:**
- Modify: `CHANGELOG.md` (1.1.1 entries per fix group with root cause), `run-1/run-metadata.json` + `NEEDS-VALIDATION.md` (record the no-NFS local-ISO owner fact closing the boot-ordering lead)
- Test: full `go test ./...` (`-timeout 150s` for gadget), `go vet ./...`, `./packaging/build-deb.sh` offline

- [ ] **Step 1:** Full suite + vet green.
- [ ] **Step 2:** CHANGELOG entries (one bullet per user-visible group; internal hardening in one grouped bullet).
- [ ] **Step 3:** Build `dist/kvmostb_1.1.1_arm64.deb` (VERSION=1.1.1, GOPROXY=off).
- [ ] **Step 4:** Deploy to homeUtils (172.16.0.253), `systemctl restart kvmostb`, live check: login, stream, CapsLock paste, screenshot, takeover flow, `/favicon/..%2Fapp.js` → 302/401.
- [ ] **Step 5:** Merge `feat/ui-revamp` → `main`, move tag `v1.1.1` to the merge commit (tag is unpublished). No push.
- [ ] **Step 6:** Commit docs.

## Self-review notes

- Coverage: 32 fingerprints → tasks 1(2) 2(3) 3(5) 4(1) 5(1) 6(3) 7(4) 8(4) 9(3) 10(2) 11(2) 12(2) = 32 ✓; the 6 nv leads excluded except the NFS fact recorded in task 13.
- Cross-task interfaces: `envBool` (task 1) used only in cmd/kvmostb; `valid` func (task 5) injected from auth.go; `StreamClientID` format change (task 7) is consumed by task 8's holder selection — task 8 must run after task 7.
- Review focus: browser sanity in task 13 step 4 covers the UI-regression risk.