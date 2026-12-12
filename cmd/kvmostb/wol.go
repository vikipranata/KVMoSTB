package main

/*
	Wake-on-LAN: POST /api/power/wol broadcasts a magic packet to
	ETHERWAKE_MACADDR. Unset or invalid MAC = feature off (the endpoint
	answers 503, /api/status reports wol_available=false).
*/

import (
	"bytes"
	"fmt"
	"kvmostb/internal/logging"
	"net"
	"net/http"
	"os"
)

// wolMAC is parsed once at startup; nil = WoL disabled.
var wolMAC = parseWoLMAC(os.Getenv("ETHERWAKE_MACADDR"))

func parseWoLMAC(raw string) net.HardwareAddr {
	if raw == "" {
		return nil
	}
	mac, err := net.ParseMAC(raw)
	if err != nil || len(mac) != 6 {
		logging.Warnf("invalid ETHERWAKE_MACADDR %q, WoL disabled", raw)
		return nil
	}
	return mac
}

// magicPacket is 6 x 0xFF followed by the MAC repeated 16 times.
func magicPacket(mac net.HardwareAddr) []byte {
	return append(bytes.Repeat([]byte{0xFF}, 6), bytes.Repeat(mac, 16)...)
}

func handleWoL(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST only"))
		return
	}
	if wolMAC == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("WoL not configured (ETHERWAKE_MACADDR)"))
		return
	}
	// Go enables SO_BROADCAST on IPv4 UDP sockets, so the limited broadcast works.
	conn, err := net.Dial("udp4", "255.255.255.255:9")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	defer conn.Close()
	if _, err := conn.Write(magicPacket(wolMAC)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	logging.Infof("WoL magic packet sent to %s", wolMAC)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mac": wolMAC.String()})
}
