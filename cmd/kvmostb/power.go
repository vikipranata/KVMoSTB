package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"kvmostb/internal/logging"
)

// powerOn is the configured power-on method. Source is wakeonlan (built-in
// UDP sender), etherwake (bundled Debian tool) or external (reserved).
type powerOn struct {
	Source string
	MAC    string
	Iface  string
}

var ifaceName = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,15}$`)

var power, powerErr = loadPowerOn(os.Getenv)

func init() {
	if powerErr != nil {
		logging.Warnf("power on disabled: %v", powerErr)
	}
}

func loadPowerOn(getenv func(string) string) (powerOn, error) {
	p := powerOn{Source: getenv("POWERON_SOURCE")}
	if p.Source == "" {
		p.Source = "wakeonlan"
	}
	var macKey string
	switch p.Source {
	case "wakeonlan":
		macKey = "MACADDR_WOL"
	case "etherwake":
		macKey = "MACADDR_ETHERWAKE"
	case "external":
		return p, errors.New("POWERON_SOURCE=external is not implemented yet")
	default:
		return p, fmt.Errorf("unknown POWERON_SOURCE %q (use wakeonlan or etherwake)", p.Source)
	}

	raw := getenv(macKey)
	if raw == "" {
		return p, fmt.Errorf("%s not set", macKey)
	}
	mac, err := net.ParseMAC(raw)
	if err != nil || len(mac) != 6 {
		return p, fmt.Errorf("invalid %s %q", macKey, raw)
	}

	if p.Source == "etherwake" {
		iface := getenv("INTERFACE_ETHERWAKE")
		if iface == "" {
			iface = "eth0"
		}
		if !ifaceName.MatchString(iface) {
			return p, fmt.Errorf("invalid INTERFACE_ETHERWAKE %q", iface)
		}
		p.Iface = iface
	}
	p.MAC = mac.String()
	return p, nil
}

// magicPacket is 6 x 0xFF followed by the MAC repeated 16 times.
func magicPacket(mac net.HardwareAddr) []byte {
	return append(bytes.Repeat([]byte{0xFF}, 6), bytes.Repeat(mac, 16)...)
}

func sendWakeOnLAN(mac string) error {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return err
	}
	// Go sets SO_BROADCAST on IPv4 UDP sockets, so the limited broadcast works.
	conn, err := net.Dial("udp4", "255.255.255.255:9")
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.Write(magicPacket(hw))
	return err
}

func handlePowerOn(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	if powerErr != nil {
		writeError(w, http.StatusPreconditionRequired, powerErr)
		return
	}

	switch power.Source {
	case "wakeonlan":
		if err := sendWakeOnLAN(power.MAC); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	case "etherwake":
		ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
		defer cancel()
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, "etherwake", "-i", power.Iface, power.MAC)
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if errors.Is(err, exec.ErrNotFound) {
				writeError(w, http.StatusServiceUnavailable, fmt.Errorf("etherwake not found in PATH"))
				return
			}
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			writeError(w, http.StatusBadGateway, fmt.Errorf("etherwake: %s", msg))
			return
		}
	}
	logging.Infof("power on: %s sent to %s", power.Source, power.MAC)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "source": power.Source, "mac": power.MAC})
}
