package capture

import (
	"os"
	"path/filepath"
	"testing"
)

// Mirrors the HG680-FJ layout: video1/device -> .../usb1/1-1/1-1:1.0, with
// "authorized" on the USB device 1-1, not on the interface.
func TestUSBDeviceDir(t *testing.T) {
	sys := t.TempDir()
	usbDev := filepath.Join(sys, "devices/platform/soc/xhci/usb1/1-1")
	iface := filepath.Join(usbDev, "1-1:1.0")
	v4l := filepath.Join(sys, "class/video4linux/video1")
	for _, d := range []string{iface, v4l} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(usbDev, "authorized"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(iface, filepath.Join(v4l, "device")); err != nil {
		t.Fatal(err)
	}

	got, err := usbDeviceDir(sys, "/dev/video1")
	if err != nil || got != usbDev {
		t.Fatalf("usbDeviceDir = %q, %v; want %q", got, err, usbDev)
	}
	if _, err := usbDeviceDir(sys, "/dev/video7"); err == nil {
		t.Fatal("missing node should fail")
	}
	os.Remove(filepath.Join(usbDev, "authorized"))
	if _, err := usbDeviceDir(sys, "/dev/video1"); err == nil {
		t.Fatal("no authorized attribute should fail")
	}
}
