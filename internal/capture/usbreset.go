package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kvmostb/internal/logging"
)

// usbDeviceDir finds the sysfs USB device behind a video node. Interfaces
// also have "authorized", and deauthorizing one unbinds uvcvideo without
// re-probing, so match on "devnum", which only devices have.
func usbDeviceDir(sysRoot, videoNode string) (string, error) {
	link := filepath.Join(sysRoot, "class/video4linux", filepath.Base(videoNode), "device")
	dir, err := filepath.EvalSymlinks(link)
	if err != nil {
		return "", err
	}
	for d := dir; d != sysRoot && d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "devnum")); err == nil {
			return d, nil
		}
	}
	return "", fmt.Errorf("no USB device above %s", dir)
}

// Reset re-enumerates the capture dongle through sysfs and restarts the stream
// at the current mode. The node can change number after re-enumeration.
func (i *Instance) Reset() error {
	mode := CaptureResolution{Width: i.width, Height: i.height, FPS: i.fps}
	if mode.Width == 0 {
		mode = DefaultResolution
	}
	if err := i.StopVideoCapture(); err != nil {
		return fmt.Errorf("stop capture: %w", err)
	}

	if dir, err := usbDeviceDir("/sys", i.Config.VideoDeviceName); err != nil {
		logging.Warnf("video reset: %v; restarting capture only", err)
	} else {
		auth := filepath.Join(dir, "authorized")
		if err := os.WriteFile(auth, []byte("0"), 0); err != nil {
			logging.Warnf("video reset: deauthorize %s: %v", dir, err)
		}
		time.Sleep(500 * time.Millisecond)
		if err := os.WriteFile(auth, []byte("1"), 0); err != nil {
			return fmt.Errorf("re-authorize %s: %w", dir, err)
		}
		logging.Infof("video reset: re-enumerated %s", dir)
	}

	var dev string
	var err error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		if dev, err = GetDefaultCaptureDevice(); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("capture device did not come back: %w", err)
	}
	i.Config.VideoDeviceName = dev

	for attempt := 0; attempt < 3; attempt++ {
		if err = i.StartVideoCapture(&mode); err == nil {
			logging.Infof("video reset: capturing %s", i.GetStreamInfo())
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("start capture after reset: %w", err)
}
