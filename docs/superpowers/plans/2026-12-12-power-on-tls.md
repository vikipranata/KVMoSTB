# Power-on sources and TLS Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let the operator choose how the target is powered on (the built-in Wake-on-LAN sender or the bundled Debian `etherwake`), rename the console button to Power On, right-align the status bar, and serve the console over HTTPS on request. Release stays v1.1.0 on `feat/ui-revamp`.

**Architecture:** `POWERON_SOURCE=wakeonlan` (default) keeps the Go UDP sender from `wol.go`, which sends the same magic packet as the Debian `wakeonlan` tool without needing Perl. `POWERON_SOURCE=etherwake` runs the bundled `etherwake` binary on `INTERFACE_ETHERWAKE`. TLS uses Go's `crypto/tls`; a self-signed certificate for `kvmostb.local` is generated once and kept on disk, unless the operator supplies one.

**Tech Stack:** Go 1.24 stdlib (`net`, `os/exec`, `crypto/x509`, `crypto/ecdsa`, `crypto/tls`), Debian trixie `etherwake` 1.09-5 (arm64, needs only libc).

**Spec:** Viki's messages in the vJournal thread, 2026-12-12, plus `AGENTS.md`.

## Global Constraints

- Version stays `1.1.0`. Nothing is merged to `main`, pushed or tagged without Viki's go-ahead.
- The `.deb` has no `Depends` and installs offline. `etherwake` ships inside it, fetched by `packaging/fetch-deps.sh`. The Debian `wakeonlan` script is not bundled: two of its Perl modules (`Net::hostent`, `Getopt::Std`) are outside `perl-base`.
- No new Go dependency; stdlib only.
- Env keys, exactly: `POWERON_SOURCE` (`wakeonlan` default, `etherwake`, `external`), `MACADDR_WOL`, `MACADDR_ETHERWAKE`, `INTERFACE_ETHERWAKE` (default `eth0`), `TLS_ENABLED`, `TLS_CERT_PATH`, `TLS_KEY_PATH`.
- Docs and comments follow `AGENTS.md` plus the anti-slop and humanizer skills. Remove comments that restate the code.

## Decisions (confirmed by Viki 2026-12-12 unless marked)

1. `ETHERWAKE_MACADDR` is dropped, not kept as an alias. It never shipped; homeUtils' env file is migrated by hand.
2. `POWERON_SOURCE=external` is accepted, reports "not implemented yet" and leaves the button disabled. (not yet confirmed)
3. TLS with only one of `TLS_CERT_PATH` / `TLS_KEY_PATH` set stops the service with an error naming both. (not yet confirmed)
4. The self-signed pair lives in `/var/lib/kvmostb/tls/` (ECDSA P-256, 10 years, SAN `kvmostb.local`) and is reused across restarts. (not yet confirmed)
5. With TLS on, the session cookie gets `Secure`. No HTTP-to-HTTPS redirect. (not yet confirmed)

## Review Focus

1. `etherwake` missing from PATH (package built without `fetch-deps.sh`): Power On answers 503 naming the tool.
2. Invalid MAC (`b0:7b:25`) or interface name with shell characters: button disabled, warning logged, never passed to a tool.
3. `etherwake` exits non-zero (wrong interface): response carries its stderr, console shows it.
4. `/var/lib/kvmostb/tls` holding a corrupt pair: start fails with the path in the error, the files are not overwritten.
5. Self-signed pair exists and both custom paths are set later: the custom pair wins.

---

### Task 1: Power-on sources

**Files:**
- Rename: `cmd/kvmostb/wol.go` to `cmd/kvmostb/power.go`, `wol_test.go` to `power_test.go`
- Modify: `cmd/kvmostb/api.go`, `cmd/kvmostb/web_test.go`, `cmd/kvmostb/web/index.html`, `cmd/kvmostb/web/app.js`, `packaging/kvmostb.env.example`, `packaging/fetch-deps.sh`

**Interfaces:**
- Produces: `type powerOn struct{ Source, MAC, Iface string }`; `func loadPowerOn(getenv func(string) string) (powerOn, error)`; route `POST /api/power/on` (replaces `/api/power/wol`); status JSON `power_on_source`, `power_on_mac`, `power_on_error` (replaces `wol_available`).

- [ ] **Step 1: Failing test** `TestLoadPowerOn` (table):
  - `{}` gives Source `wakeonlan`, error "MACADDR_WOL not set".
  - `{MACADDR_WOL: "B0-7B-25-81-D8-9D"}` gives Source `wakeonlan`, MAC `b0:7b:25:81:d8:9d`.
  - `{POWERON_SOURCE: "etherwake", MACADDR_ETHERWAKE: "b0:7b:25:81:d8:9d"}` gives Iface `eth0`.
  - The same with `INTERFACE_ETHERWAKE: "end0"` gives Iface `end0`. `INTERFACE_ETHERWAKE: "eth0;rm"` gives an "invalid INTERFACE_ETHERWAKE" error.
  - `{POWERON_SOURCE: "etherwake", MACADDR_WOL: "..."}` gives "MACADDR_ETHERWAKE not set".
  - `{MACADDR_WOL: "b0:7b:25"}` gives an "invalid" error.
  - `{POWERON_SOURCE: "external"}` gives "not implemented yet". `{POWERON_SOURCE: "bogus"}` gives "unknown POWERON_SOURCE".
- [ ] **Step 2:** Run, expect build FAIL.
- [ ] **Step 3:** Implement. `wakeonlan` keeps `magicPacket` and the UDP broadcast to `255.255.255.255:9`. `etherwake` runs `exec.CommandContext(ctx, "etherwake", "-i", iface, mac)` with a 5 s timeout. `exec.ErrNotFound` maps to 503 naming the tool; a non-zero exit maps to 502 with trimmed stderr; an unconfigured source maps to 428 with the load error. Interface names must match `^[A-Za-z0-9_.:-]{1,15}$`.
- [ ] **Step 4: Failing test** `TestPowerOnEtherwake`: a fake `etherwake` script in `t.TempDir()` on `PATH` records its args; assert 200 and args `-i eth0 b0:7b:25:81:d8:9d`. An empty `PATH` gives 503 containing `etherwake`; a script that exits 1 printing `boom` gives 502 containing `boom`.
- [ ] **Step 5:** Run, make it pass. Keep `TestMagicPacket`.
- [ ] **Step 6:** Console: button text `Power On`, `title` `Power on via <source> (<mac>)` or `Power on unavailable: <error>`. Error prefix `Power On:`.
- [ ] **Step 7:** `fetch-deps.sh` adds `etherwake` (copy `usr/sbin/etherwake`). Check `readelf -d`: NEEDED is libc only.
- [ ] **Step 8:** `env.example`: `POWERON_SOURCE=wakeonlan`, `#MACADDR_WOL=`, `#MACADDR_ETHERWAKE=`, `#INTERFACE_ETHERWAKE=eth0`, one comment line each.
- [ ] **Step 9:** `go test ./...` passes. Commit `feat: choose the power-on tool with POWERON_SOURCE`.

### Task 2: Status bar right-aligned (item 3)

**Files:** `cmd/kvmostb/web/index.html`, `cmd/kvmostb/web_test.go`

- [ ] **Step 1:** Extend `TestConsoleMarkup`: the `.statusbar` rule contains `justify-content: flex-end`. Run, expect FAIL.
- [ ] **Step 2:** Change `flex-start` to `flex-end`. Run, expect PASS. Commit `style(ui): right-align the status bar`.

### Task 3: TLS (item 4)

**Files:**
- Create: `cmd/kvmostb/tls.go`, `cmd/kvmostb/tls_test.go`
- Modify: `cmd/kvmostb/main.go` (serve), `cmd/kvmostb/auth.go` (cookie `Secure`), `packaging/kvmostb.env.example`

**Interfaces:**
- Produces: `func tlsConfig(getenv func(string) string, stateDir string) (*tls.Config, string, error)`. It returns nil when TLS is off; the string names the cert source (`self-signed <path>` or `custom <path>`). Also `var secureCookies bool`.

- [ ] **Step 1: Failing tests** in `tls_test.go`, each using `t.TempDir()` as stateDir:
  - `TLS_ENABLED` unset or `false` returns a nil config and no error.
  - `TLS_ENABLED=true` and no paths: `cert.pem` and `key.pem` are created with mode 0600 on the key. The leaf has `DNSNames == ["kvmostb.local"]` and is valid for about 10 years. A second call returns the same serial number, so it is not regenerated.
  - `TLS_ENABLED=true` with both paths set to a pair the test writes: that pair is used, its serial differs from the self-signed one, and the source string starts with `custom`.
  - Only `TLS_CERT_PATH` set: error mentions both variable names.
  - `cert.pem` present but garbage: error contains the path, and the file is not overwritten.
- [ ] **Step 2:** Run, expect build FAIL.
- [ ] **Step 3:** Implement with stdlib: ECDSA P-256, `x509.CreateCertificate`, PEM, `tls.LoadX509KeyPair`, `MinVersion: tls.VersionTLS12`. Accept `TLS_ENABLED` values `true`, `1` and `yes`.
- [ ] **Step 4:** Run, expect PASS.
- [ ] **Step 5:** `main.go`: call `tlsConfig(os.Getenv, "/var/lib/kvmostb/tls")` before serving. On error, `fatal`. When non-nil, set `server.TLSConfig`, set `secureCookies = true`, use `ListenAndServeTLS("", "")` and log `https://…` with the source. `setSessionCookie`/`clearSessionCookie` set `Secure: secureCookies`.
- [ ] **Step 6:** `env.example`: `#TLS_ENABLED=false`, `#TLS_CERT_PATH=`, `#TLS_KEY_PATH=`, one comment saying both paths or neither.
- [ ] **Step 7:** `go test ./...` passes. Commit `feat: optional HTTPS with a self-signed or supplied certificate`.

### Task 4: Docs, build, deploy, verify

**Files:** `README.md`, `CHANGELOG.md`, comments in files touched since `main`.

- [ ] **Step 1:** README (edit with `patch`, one section at a time), covering:
  - console layout, Refresh and the NFS note (carried over from the last plan);
  - env rows for every key in Global Constraints plus `STREAM_RESOLUTION` / `STREAM_FPS`;
  - API rows for `/api/power/on` and `/api/video/reset`;
  - install via `dpkg -i` with no dependencies;
  - a TLS section with the `openssl s_client` check;
  - a Limitations line: etherwake and wakeonlan reach only the STB's own segment.
- [ ] **Step 2:** `CHANGELOG.md` `## [1.1.0] - 2026-12-12` with Added / Changed / Fixed. Fixed carries the NFS root cause and the UVC-interface reset bug with their evidence. List what was not tested.
- [ ] **Step 3:** Run the anti-slop scan and a humanizer pass on README and CHANGELOG. Do a comment pass on the changed Go/JS files per `AGENTS.md`, and diff with comments stripped to prove the code is unchanged.
- [ ] **Step 4:** `go vet ./... && go test -count=1 ./...` passes. Run `fetch-deps.sh` and `VERSION=1.1.0 build-deb.sh`. Check `dpkg-deb -f` shows no Depends and `dpkg-deb -c` lists `usr/lib/kvmostb/bin/etherwake`.
- [ ] **Step 5:** Deploy to homeUtils. In the env file, replace `ETHERWAKE_MACADDR` with `POWERON_SOURCE=wakeonlan`, `INTERFACE_ETHERWAKE=eth0` and both `MACADDR_*` set to `b0:7b:25:81:d8:9d`. Then check:
  - the status JSON shows `power_on_source: wakeonlan`;
  - the button title matches;
  - `POWERON_SOURCE=etherwake` is checked the same way, and the bundled `etherwake -i eth0` prints its usage when run by hand.
  Do not press Power On: homeSrv is the target and is already running, so a packet changes nothing, but Viki runs the real test.
- [ ] **Step 6:** Set `TLS_ENABLED=true` on homeUtils and check:
  - `curl -k https://172.16.0.253:8080/healthz` gives 200;
  - `openssl s_client` shows the subject `kvmostb.local`;
  - the login cookie carries `Secure`;
  - `wss://` HID works in the browser;
  - the certificate serial is the same after a restart.
  Then set `TLS_ENABLED` back to Viki's choice and report it.
- [ ] **Step 7:** Commit `docs: 1.1.0 README and changelog`. Report and wait.
