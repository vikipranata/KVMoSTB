package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadPowerOn(t *testing.T) {
	const mac = "b0:7b:25:81:d8:9d"
	cases := []struct {
		env     map[string]string
		want    powerOn
		wantErr string
	}{
		{map[string]string{}, powerOn{Source: "wakeonlan"}, "MACADDR_WOL not set"},
		{map[string]string{"MACADDR_WOL": "B0-7B-25-81-D8-9D"}, powerOn{Source: "wakeonlan", MAC: mac}, ""},
		{map[string]string{"POWERON_SOURCE": "etherwake", "MACADDR_ETHERWAKE": mac}, powerOn{Source: "etherwake", MAC: mac, Iface: "eth0"}, ""},
		{map[string]string{"POWERON_SOURCE": "etherwake", "MACADDR_ETHERWAKE": mac, "INTERFACE_ETHERWAKE": "end0"}, powerOn{Source: "etherwake", MAC: mac, Iface: "end0"}, ""},
		{map[string]string{"POWERON_SOURCE": "etherwake", "MACADDR_ETHERWAKE": mac, "INTERFACE_ETHERWAKE": "eth0;rm"}, powerOn{Source: "etherwake"}, "invalid INTERFACE_ETHERWAKE"},
		{map[string]string{"POWERON_SOURCE": "etherwake", "MACADDR_WOL": mac}, powerOn{Source: "etherwake"}, "MACADDR_ETHERWAKE not set"},
		{map[string]string{"MACADDR_WOL": "b0:7b:25"}, powerOn{Source: "wakeonlan"}, "invalid MACADDR_WOL"},
		{map[string]string{"POWERON_SOURCE": "external"}, powerOn{Source: "external"}, "not implemented yet"},
		{map[string]string{"POWERON_SOURCE": "bogus"}, powerOn{Source: "bogus"}, "unknown POWERON_SOURCE"},
	}
	for _, c := range cases {
		got, err := loadPowerOn(envMap(c.env))
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%v: err = %v, want %q", c.env, err, c.wantErr)
			}
			if got.Source != c.want.Source {
				t.Errorf("%v: source = %q, want %q", c.env, got.Source, c.want.Source)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: got %+v, %v; want %+v", c.env, got, err, c.want)
		}
	}
}

func TestMagicPacket(t *testing.T) {
	mac, _ := net.ParseMAC("b0:7b:25:81:d8:9d")
	p := magicPacket(mac)
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) || !bytes.Equal(p[96:], mac) {
		t.Fatalf("bad magic packet % x", p)
	}
}

// fakeTool makes an executable script the only thing on PATH.
func fakeTool(t *testing.T, name, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func powerPost(t *testing.T, p powerOn, loadErr error) *httptest.ResponseRecorder {
	t.Helper()
	old, oldErr := power, powerErr
	power, powerErr = p, loadErr
	t.Cleanup(func() { power, powerErr = old, oldErr })
	w := httptest.NewRecorder()
	handlePowerOn(w, httptest.NewRequest("POST", "/api/power/on", nil))
	return w
}

func TestPowerOnEtherwake(t *testing.T) {
	ew := powerOn{Source: "etherwake", MAC: "b0:7b:25:81:d8:9d", Iface: "eth0"}

	out := filepath.Join(t.TempDir(), "args")
	fakeTool(t, "etherwake", `echo "$@" > `+out+"\n")
	if w := powerPost(t, ew, nil); w.Code != http.StatusOK {
		t.Fatalf("code = %d, body %s", w.Code, w.Body)
	}
	args, _ := os.ReadFile(out)
	if got := strings.TrimSpace(string(args)); got != "-i eth0 b0:7b:25:81:d8:9d" {
		t.Fatalf("etherwake args = %q", got)
	}

	t.Setenv("PATH", t.TempDir())
	if w := powerPost(t, ew, nil); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "etherwake") {
		t.Fatalf("missing tool: %d %s", w.Code, w.Body)
	}

	fakeTool(t, "etherwake", "echo boom >&2; exit 1\n")
	if w := powerPost(t, ew, nil); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "boom") {
		t.Fatalf("failing tool: %d %s", w.Code, w.Body)
	}
}

func TestPowerOnNotConfigured(t *testing.T) {
	w := powerPost(t, powerOn{Source: "wakeonlan"}, errString("MACADDR_WOL not set"))
	if w.Code != http.StatusPreconditionRequired || !strings.Contains(w.Body.String(), "MACADDR_WOL") {
		t.Fatalf("code = %d, body %s", w.Code, w.Body)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
