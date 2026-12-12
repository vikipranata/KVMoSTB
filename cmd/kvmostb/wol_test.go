package main

import (
	"bytes"
	"testing"
)

func TestWoL(t *testing.T) {
	if parseWoLMAC("") != nil || parseWoLMAC("zz:00") != nil {
		t.Fatal("empty/invalid MAC must disable WoL")
	}
	mac := parseWoLMAC("b0-7b-25-81-d8-9d")
	if mac.String() != "b0:7b:25:81:d8:9d" {
		t.Fatalf("parse: got %v", mac)
	}
	p := magicPacket(mac)
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) ||
		!bytes.Equal(p[96:], mac) {
		t.Fatalf("bad magic packet % x", p)
	}
}
