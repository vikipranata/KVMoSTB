# Changelog

All notable changes to KVMoSTB. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and versions follow [Semantic Versioning](https://semver.org/).

## [1.1.1] - 2026-12-12

Backward-compatible with 1.1.0. Upgrade with `dpkg -i`; the existing
`/etc/kvmostb/kvmostb.env` is kept.

### Added

- Stream takeover handshake. The trigger is "another console tab is live", not
  "who holds the video": every tab heartbeats its id on the status poll and the
  server keeps a 20-second presence registry, so an old session that is logged
  in with the video down still gets the popup. A second browser waits behind a
  countdown instead of stealing the stream, and the holder has 30 seconds to
  answer. Allow logs the holder out and the visitor streams; Deny logs the
  visitor out and the holder keeps streaming; no answer means the visitor takes
  over and the holder logs out. Routes: `POST /api/handoff/request`,
  `POST /api/handoff/answer` and `POST /api/session/bye`; `/api/status` gains
  `stream_cid`, `stream_sessions` and `stream_handoff`.

### Changed

- Full screen fills the whole console: top bar, side panel and status bar hide
  and only the video plus the two floating handles remain. Root cause: the
  previous full screen applied to the video stage only, which left the frame
  and the status bar around the picture. The full-screen screenshot was
  captured with the `:fullscreen` state emulated because headless Chromium
  refuses the Fullscreen API; check it on a real browser.

### Documentation

- Screenshots refreshed (console, full screen, takeover prompt, waiting
  overlay) and the README console-layout section now describes full screen and
  the takeover handshake.

### Fixed

- CapsLock paste round-trips: with CapsLock on, pasting `AbC, 09!~ def` used to
  deliver `abc, )(!~ def`. Root cause: the clipboard-to-keycode path inverted
  letter case twice and shifted digits against the guest caps state. Letters now
  invert with caps and digits keep their table shift; the physical and virtual
  keyboard paths were already correct.
- The takeover question now names its requester (`stream_handoff.to`), is asked
  of the stream holder instead of merely the newest tab, and closes immediately
  when the holder leaves. Root cause: the record was a global broadcast with no
  requester, the addressee came from presence order, and a bye left the question
  pending for the full 30 s window.
- ISO mounts are confined to the search roots: `POST /api/iso/mount?file=` takes
  a path outside the pool, a directory, or an unresolvable symlink as 400. Root
  cause: any readable `.iso`-named file on the STB could back the target's
  CD-ROM.
- Boot mode fallback is revalidated: when the dongle does not offer the default
  resolution (or the requested one), capture starts at the first offered menu
  entry instead of a mode the device never advertised.
- `GET /api/video/stream` while the capture is stopped answers 503
  (`video offline`) instead of an empty 200 multipart stream.
- Screenshots serve the frame the live stream cached instead of draining frames
  away from the active viewer.
- Operator booleans: a misspelled `TLS_ENABLED` fails startup with the value in
  the error; `ISO_AUTO_MOUNT` warns and stays off. Root cause: both switches
  matched only the literal `true`.
- TLS self-signed certificates expire and renew on startup, and the key
  directory (0700) and key file (0600) permissions are reasserted on every TLS
  start. Root cause: the pair was generated once and never inspected.
- The HTTP server bounds read-header, read and idle timeouts; the MJPEG write
  stays unbounded so long streams survive.
- Packaging: `/etc/kvmostb/kvmostb.env` is chmod 600 on every upgrade, not only
  on first creation; `kvmostb-gadget.service` fails when all five init attempts
  fail instead of reporting the retry loop's exit code.
- The auth gate cleans the request path before the public-path check, so
  `/favicon/..%2Fapp.js` no longer serves the console bundle to anonymous
  clients; GET on the mutator routes answers 405; `/login.html` serves the
  templated login page like `/login`.

### Internal hardening

Audit backlog (32 confirmed findings, all low): session revocation now reaches
the open HID websocket (logout or expiry stops commands), the websocket has a
read limit, ACK write deadline, ping/pong and stall fail-fast, the HID
controller state is locked, the capture frame clock is atomic with injective
stream tokens (`cid#seq`), the HID writer drop path never parks, presence keys
are pruned on sweep, handoff bodies cap at 1 MiB, and the gadget `isoFile` is
locked against status reads. New fixtures: `packaging/checks.sh` and
`cmd/kvmostb/web/check_test.cjs` (node). Live-checked on the STB after deploy
(gate, 405 mutators, ISO confinement, templated login, `stream_handoff.to`);
the CapsLock paste round-trip is fixture-verified, not yet typed on hardware.
- README captures refreshed against the audit-fix build (all 1920x1080, plus a
  412x915 mobile view), including the takeover modal and the mounted-ISO card.

## [1.1.0] - 2026-12-12

Backward-compatible: every route and setting from 1.0.0 still works. Upgrade with
`dpkg -i`; the existing `/etc/kvmostb/kvmostb.env` is kept.

### Added

- Power On button with a choice of method in `POWERON_SOURCE`. `wakeonlan` (default)
  sends the magic packet from the service as a UDP broadcast; `etherwake` runs the
  bundled Debian `etherwake` on `INTERFACE_ETHERWAKE` (default `eth0`). Each reads its
  own MAC from `MACADDR_WOL` or `MACADDR_ETHERWAKE`. The button tooltip shows the method
  and MAC, or why it is disabled. `POWERON_SOURCE=external` is reserved and not
  implemented. Route: `POST /api/power/on`.
- Refresh also re-detects the capture dongle (`POST /api/video/reset`), so a frozen
  picture comes back without restarting `kvmostb` and `kvmostb-gadget`.
- A "No video signal" panel covers the video stage while the capture stream is down,
  with the recovery hint (check the cable and capture dongle, then refresh). It hides
  again as soon as `/api/status` reports an active capture.
- Optional HTTPS: `TLS_ENABLED=true` serves the console over TLS on the same port with a
  self-signed certificate for `kvmostb.local`, created once in `/var/lib/kvmostb/tls`.
  `TLS_CERT_PATH` and `TLS_KEY_PATH` together load your own pair. The session cookie
  gets `Secure` under HTTPS, and plain HTTP on the same port redirects (308) to HTTPS.
- `STREAM_RESOLUTION` and `STREAM_FPS` set the stream mode at start-up.
- Ctrl+Shift+V on the console types the local clipboard into the target. The paste
  event carries the text, so it works over plain HTTP and HTTPS alike. The Clipboard
  card reports how many characters were sent.
- The version shows on the login page, in the console status bar and in `/api/status`.
- Shortcut buttons for Ctrl+Alt+Del, Alt+Tab and Ctrl+Alt+End, and a sticky Windows key
  on the on-screen keyboard.
- `packaging/fetch-deps.sh` downloads the bundled arm64 tools from Debian trixie. The
  release workflow runs it before the build.

### Changed

- Console layout: the video fills the window, and the controls sit in a side panel that
  slides over it (Shortcuts, Stream Config, Clipboard, Virtual Media). The input status
  sits next to the logo. The on-screen keyboard opens from a handle at the bottom of the
  video. The status bar is right-aligned.
- The `.deb` has no `Depends` and installs offline. `v4l2-ctl`, `modprobe` and
  `etherwake` ship in `/usr/lib/kvmostb/bin` with their libraries in a private folder.
  Only the two KVMoSTB units put that folder on `PATH`; `ld.so.conf` is not touched.
  `build-deb.sh` stops if the bundled tools are missing.

### Fixed

- **Virtual media listed nothing while the target was in its BIOS.** On the test setup
  the NFS server for `/mnt/shared` is the target PC, mounted `hard`. With the target in
  firmware every `readdir` on the share blocked, and the ISO list waited on it before
  reading the local folder. Each root now gets two seconds and is skipped with a warning
  if it does not answer, so local images still list and mount. One scan per hung root
  runs at a time.

### Not tested

- Power On against a powered-off target. Both methods were configured on the STB and the
  button showed the right method, but no packet was sent: the target was running.
- `etherwake` sending a packet. The bundled binary runs and prints its usage.
- A custom certificate from `TLS_CERT_PATH` and `TLS_KEY_PATH` on the STB. It is covered by
  unit tests; the self-signed path was checked on the STB.
- The ISO-list fix with the target actually in its BIOS. It is covered by unit tests that
  hang a fake root.
- Ctrl+Shift+V from a real keyboard. The paste handler was verified with a synthetic
  paste event in a headless browser; a physical key press is untested.

## [1.0.0] - 2026-11-25

First release. The project was developed as miniKVMoIP from 2026-11-19 and renamed
to KVMoSTB on 2026-11-25. The entries below fold the development log and the four
diagnosis reports into one history.

### Added

- Video: MJPEG stream from a MACROSILICON MS2109 (`534d:2109`) capture dongle with a
  fixed menu of 640x480, 1280x720 and 1920x1080 at 25, 30 and 60 fps, cut down to what
  the dongle advertises. The default is 1280x720 at 30 fps. The console shows live
  resolution, frame rate and bitrate, and can take screenshots.
- Input: a USB HID gadget on the dwc2 OTG port presents a boot keyboard and an absolute
  mouse to the target PC. The target needs no software.
- Virtual media: ISO images from the NFS share `/mnt/shared/iso` or `/var/lib/kvmostb/iso`
  mount as a USB CD-ROM through `f_mass_storage`. The console mounts and unmounts with
  one toggle button, and `ISO_AUTO_MOUNT` mounts the newest image at boot.
- Web console: a single page with light and dark themes, a full-size on-screen keyboard
  with sticky Ctrl and Alt and the F keys in groups (F1-F4, F5-F8, F9-F12), a collapsible
  clipboard card that types pasted text into the target, and fullscreen with local
  scaling. The keyboard card hides below 700 px.
- Authentication: form login with an in-memory session cookie (12 hours). Login fails
  closed when `ADMIN_USER` or `ADMIN_PASSWORD` is empty.
- Resilience: a missing capture device leaves input, ISO and the console running with
  video reported offline. The input chip shows online or offline.
- Packaging: a `.deb` for arm64 with two systemd units, `kvmostb-gadget.service` (oneshot,
  retries on `EBUSY`) and `kvmostb.service`. The unit starts at boot and the config is
  copied to `/etc/kvmostb/kvmostb.env` once, mode 600.
- Environment options `LISTEN_ADDRESS`, `LISTEN_PORT`, `ISO_AUTO_MOUNT`, `ISO_LOCATION_DIR`
  and `LOG_LEVEL`.
- A GitHub Actions workflow that builds and publishes the `.deb` when a `v*.*.*` tag is pushed.
- A reference copy of the HG680-FJ device tree (`hg680-fj/`, `.dts` and `.dtb`), documented in the README.

### Changed

- Renamed from miniKVMoIP: Go module, binary, package, units, `/etc/kvmostb`,
  `/var/lib/kvmostb`, gadget name, session cookie and UI branding.
- Upstream credits moved out of the product code into the README.
- Comments across the Go, JavaScript, HTML and packaging files were rewritten for the
  release. Code is unchanged.
- The HID report writer runs one goroutine and one 16-slot queue per device. A blocked
  keyboard write can no longer stall the mouse, `ReleaseAll` or `/api/hid/reset`, and a
  full queue drops the oldest report.
- `TestWebConsole_ServeStub` is opt-in (`KVMOSTB_UI_STUB=1`) so `go test ./...` finishes.
- `build-deb.sh` takes the version from `VERSION`, builds with the system cross compiler,
  and declares `kmod` and `v4l-utils` as dependencies.
- The unused `tarm/serial` dependency was dropped.

### Fixed

- **Gadget never reached `configured`.** The shared USB2 PHY (`usb2_phy1`) stayed in host
  mode, because `dr_mode` on the dwc2 node does not arm it. The gadget now writes `device`
  to `/sys/class/usb_role/*/role` before binding. An earlier test wrote `peripheral`, which
  the attribute rejects (it accepts `none`, `host` and `device`), and read that as a dead
  switch.
- **Host saw an `-75` (`EOVERFLOW`) interrupt flood and no input.** The report descriptors
  had no `Report Size` items, so the host parsed 0-bit fields. Both descriptors were
  rewritten as standard boot layouts and `TestReportDescriptorsMatchReportLength` fails
  the build if the descriptor and `report_length` drift apart. The keyboard usage maximum
  was later normalized to the standard 0x63.
- **Input stopped after an ISO mount or unmount.** Rebinding the UDC recreates
  `/dev/hidg0` and `/dev/hidg1`, and the old handles kept accepting writes silently. The
  gadget now reopens the handles after a rebind and compares inodes before each write.
- **ISO mount failed with `EINVAL`, then `EBUSY`.** Unbinding wrote zero bytes to the UDC
  attribute, which the kernel rejects with `-EFAULT` and does not unbind. It now writes a
  newline and checks the result. Separately, the LUN attributes were written in map order,
  and writing `file` activates the LUN, so `ro` and `cdrom` failed about half the time. They
  now go first and `file` last. Mounting also retries the rebind, because dwc2 needs a moment
  to release the port.
- **A stationary mouse click was dropped.** A click is a move frame with a new button mask
  at the same position, and the "no movement" check discarded it. A changed mask now
  forces a report.
- **One unpolled endpoint froze all input.** A write to `/dev/hidgN` blocks until the host
  polls that endpoint, and one shared mutex let it stall the other device and
  `/api/hid/reset`. Fixed by the per-device writer above. A first build of this fix
  deadlocked at startup on a doubled lock and was corrected before release.
- Stuck modifier keys on a real click: sticky Ctrl and Alt ignore `pointerup`.
- `>` typed as `?` by the clipboard paste: it now sends Shift plus period. Uppercase letters
  also send Shift.
- A nil-pointer panic at shutdown when the video device was offline.
- The login page icon redirected to `/login`; static assets and favicons are now public.
- `/favicon.ico` returned 404.
- The first video frame from the MS2109 is discarded because Chrome cannot decode it.

### Known issues

- **Foreground console.** Typing into the target's Linux console reaches the shell only
  when the foreground virtual terminal is the one on screen. In one test it was not, and
  `chvt 1` fixed it. The service does not set it yet. This applies when the target is a
  text console, not a graphical desktop or firmware setup.
- **Absolute mouse in firmware.** The mouse is declared as a boot mouse, whose protocol is
  a fixed 3-byte relative report. BIOS and UEFI that bind the boot protocol may misread
  the 6-byte absolute report. Operating-system drivers are unaffected. This was not tested
  against real firmware.
- **Full speed link.** In a test with an A-A cable the link negotiated full speed (12 Mbps).
  HID works, and ISO transfers are limited to roughly 1.5 MB/s. A later loopback test
  reached high speed, so the cable or the host port is the likely cause.
- **No power-cycle test.** Boot enabling after a cold power cycle was not verified. A reboot
  during the rename migration brought the gadget back cleanly.
- **Not tested on a real target PC.** Video, input and ISO mounting were tested on a
  loopback, with the STB as its own target. Mounting a real bootable ISO was not tested.
- **Audio is not available.** The MS2109 registers a sound card with no capture or playback
  stream, so the console reports audio as unavailable.
- Sessions are lost on restart, the 12 hour TTL never slides, and login attempts are not
  rate limited. Put the console behind a VPN or reverse proxy before exposing it.

### Development notes

- 2026-11-19: PRD and design approved; all hardware spikes done (video, gadget, ISO, network).
  The `go4vl` library uses cgo, so cross builds need an aarch64 C compiler.
- 2026-11-20: capture, HID, gadget, ISO, web console and packaging built and deployed; the
  reboot test passed.
- 2026-11-21 to 2026-11-24: UI polish, form login, virtual keyboard, role-switch fix, descriptor
  fix and ISO mount fixes.
- 2026-11-25: input starvation fix, rename to KVMoSTB, clipboard and keyboard polish.
