# PROGRESS / BACKLOG

## Backlog

### 1. HID writer: recover from transport shutdown (ESHUTDOWN)

Observed 2026-12-04 (host: homeSrv): after the USB transport died
WITHOUT recreating the /dev/hidgN nodes (cable unplug, host reset,
UDC transport stop), every write fails with
`cannot send after transport endpoint shutdown` (-ESHUTDOWN) and
input stays dead until a manual UDC rebind or service restart. The
writer's inode check only catches node *recreation*, so a stale fd on
a same-inode dead transport is never re-opened.

Fix plan: in the internal/gadget writer, treat write errors ESHUTDOWN
and ECONNRESET as device-gone - close and re-open the hidg fd (same
path as the inode-change recovery) and retry once. Optionally expose
a transport-down state so the UI input chip can reflect it.

Repro: unplug the OTG cable while input is active, re-plug after a
short pause; the service keeps logging the ESHUTDOWN WARN and no
evdev events reach the host until a manual UDC rebind.

Verify: input ping (write 8-byte 'a' report + zero report to
/dev/hidg0, expect EV_KEY 30 on the host event node) passes after
re-plug with no manual UDC rebind or restart.
