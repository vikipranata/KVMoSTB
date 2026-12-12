package main

/*
	HTTP routing and the JSON API the web UI drives.
*/

import (
	"encoding/json"
	"fmt"
	"kvmostb/internal/logging"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"kvmostb/internal/capture"
	"kvmostb/internal/gadget"
	"kvmostb/internal/hid"
	"kvmostb/internal/iso"
)

// Runtime holds the hardware handles the HTTP layer needs.
type Runtime struct {
	Capture *capture.Instance
	// HID is the USB gadget HID controller. nil = input disabled.
	HID *hid.Controller
	// Gadget is the configfs gadget (ISO hot-swap, UDC status).
	Gadget *gadget.Gadget
	// handoff tracks the in-flight stream takeover question.
	handoff handoffState
	// presence tracks live console tabs by cid.
	presence presence
}

// resolutionMu serialises resolution changes: StopVideoCapture followed by
// StartVideoCapture is not safe to run twice concurrently on one V4L2 device.
var resolutionMu sync.Mutex

func (r *Runtime) buildRouter() http.Handler {
	mux := http.NewServeMux()

	/* Media streams */
	mux.HandleFunc("/api/video/stream", r.handleVideoStream)
	mux.HandleFunc("/api/video/screenshot", r.handleScreenshot)

	/* HID input (USB gadget) */
	mux.HandleFunc("/ws/hid", func(w http.ResponseWriter, req *http.Request) {
		if r.HID == nil {
			writeError(w, http.StatusServiceUnavailable, fmt.Errorf("HID gadget not available"))
			return
		}
		if tok := SessionToken(req.Context()); tok != "" {
			hid.WebSocketHandlerRevoked(r.HID, func() bool { return !sessions.valid(tok) })(w, req)
			return
		}
		hid.WebSocketHandler(r.HID)(w, req)
	})
	mux.HandleFunc("/api/hid/reset", r.handleHIDReset)
	mux.HandleFunc("/api/hid/jiggler", r.handleHIDJiggler)

	/* ISO mount (f_mass_storage) */
	mux.HandleFunc("/api/iso/status", r.handleISOStatus)
	mux.HandleFunc("/api/iso/list", r.handleISOList)
	mux.HandleFunc("/api/iso/mount", r.handleISOMount)

	/* Session auth (login form + session endpoints) */
	mux.HandleFunc("/login", serveLoginPage)
	mux.HandleFunc("/login.html", serveLoginPage)
	mux.HandleFunc("/api/login", handleLogin)
	mux.HandleFunc("/api/logout", handleLogout)

	/* Status & capture control */
	mux.HandleFunc("/api/status", r.handleStatus)
	mux.HandleFunc("/api/video/resolutions", r.handleResolutions)
	mux.HandleFunc("/api/video/resolution", r.handleSetResolution)
	mux.HandleFunc("/api/video/reset", r.handleVideoReset)

	/* Power */
	mux.HandleFunc("/api/power/on", handlePowerOn)

	/* Stream takeover handshake */
	mux.HandleFunc("/api/handoff/request", r.handleHandoffRequest)
	mux.HandleFunc("/api/handoff/answer", r.handleHandoffAnswer)
	mux.HandleFunc("/api/session/bye", r.handleSessionBye)

	/* Web console (embedded) */
	mux.Handle("/", webHandler())

	// /healthz and the public paths bypass session auth
	return noCacheAPI(healthWrap(sessionAuth(mux)))
}

func healthWrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok\n"))
			return
		}
		next.ServeHTTP(w, req)
	})
}

// noCacheAPI stops browsers from caching API responses; the UI polls a few of
// these and a cached /api/status would freeze the on-screen indicators.
func noCacheAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if len(req.URL.Path) >= 5 && req.URL.Path[:5] == "/api/" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, req)
	})
}

type statusResponse struct {
	VideoDevice    string       `json:"video_device"`
	AudioAvailable bool         `json:"audio_available"`
	AudioNote      string       `json:"audio_note"`
	HIDAvailable   bool         `json:"hid_available"`
	UDCState       string       `json:"udc_state"`
	ISOFile        string       `json:"iso_file"`
	Capturing      bool         `json:"capturing"`
	StreamInfo     string       `json:"stream_info"`
	Width          int          `json:"width"`
	Height         int          `json:"height"`
	FPS            int          `json:"fps"`
	BitrateBps     int64        `json:"bitrate_bps"`
	PowerOnSource  string       `json:"power_on_source"`
	PowerOnMAC     string       `json:"power_on_mac"`
	PowerOnError   string       `json:"power_on_error"`
	StreamCID      string       `json:"stream_cid"`
	StreamSessions []string     `json:"stream_sessions"`
	StreamHandoff  *handoffInfo `json:"stream_handoff"`
	Version        string       `json:"version"`
}

func (r *Runtime) handleStatus(w http.ResponseWriter, req *http.Request) {
	status := statusResponse{
		AudioAvailable: false,
		AudioNote:      "audio unavailable: MS2109 exposes no PCM",
		HIDAvailable:   r.HID != nil,
		Version:        version,
	}
	if powerErr != nil {
		status.PowerOnError = powerErr.Error()
	} else {
		status.PowerOnSource, status.PowerOnMAC = power.Source, power.MAC
	}
	if r.Capture != nil {
		width, height, fps := r.Capture.GetCaptureDims()
		status.VideoDevice = r.Capture.Config.VideoDeviceName
		status.Capturing = r.Capture.IsCapturing()
		status.StreamInfo = r.Capture.GetStreamInfo()
		status.Width = width
		status.Height = height
		status.FPS = fps
		status.BitrateBps = r.Capture.GetBitrateBps()
		status.StreamCID = r.Capture.StreamClientID()
	} else {
		status.StreamInfo = "video offline: capture device unavailable"
	}
	now := time.Now()
	r.presence.touch(req.URL.Query().Get("cid"), now)
	status.StreamSessions = r.presence.live(now)
	status.StreamHandoff = r.handoff.snapshot(now)
	if r.Gadget != nil {
		status.UDCState = r.Gadget.UDCState()
		status.ISOFile = r.Gadget.ISOFile()
	}
	writeJSON(w, http.StatusOK, status)
}

type resolutionEntry struct {
	Width  int   `json:"width"`
	Height int   `json:"height"`
	FPS    []int `json:"fps"`
}

// handleResolutions serves the fixed stream menu (already intersected with
// the device's advertised modes at startup).
func (r *Runtime) handleResolutions(w http.ResponseWriter, req *http.Request) {
	if r.Capture == nil {
		writeJSON(w, http.StatusOK, []resolutionEntry{})
		return
	}
	entries := make([]resolutionEntry, 0, len(r.Capture.GetStreamMenu()))
	for _, m := range r.Capture.GetStreamMenu() {
		entries = append(entries, resolutionEntry{
			Width:  m.Width,
			Height: m.Height,
			FPS:    m.FPS,
		})
	}
	writeJSON(w, http.StatusOK, entries)
}

// With no video device the stream and screenshot endpoints answer 503.
func (r *Runtime) handleVideoStream(w http.ResponseWriter, req *http.Request) {
	if r.Capture == nil || !r.Capture.IsCapturing() {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("video offline"))
		return
	}
	r.Capture.ServeVideoStream(w, req)
}

func (r *Runtime) handleScreenshot(w http.ResponseWriter, req *http.Request) {
	if r.Capture == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("video offline"))
		return
	}
	r.Capture.ServeScreenshot(w, req)
}

func (r *Runtime) handleSetResolution(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	if r.Capture == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("video offline"))
		return
	}

	width, err := intParam(req, "width")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	height, err := intParam(req, "height")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	fps, err := intParam(req, "fps")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	resolutionMu.Lock()
	defer resolutionMu.Unlock()

	logging.Infof("Changing capture resolution to %dx%d @ %dfps", width, height, fps)
	err = r.Capture.ChangeResolution(&capture.CaptureResolution{
		Width:  width,
		Height: height,
		FPS:    fps,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"stream_info": r.Capture.GetStreamInfo(),
	})
}

// handleVideoReset re-enumerates a stuck capture dongle without restarting
// the service.
func (r *Runtime) handleVideoReset(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	if r.Capture == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("video offline"))
		return
	}
	resolutionMu.Lock()
	defer resolutionMu.Unlock()
	if err := r.Capture.Reset(); err != nil {
		logging.Errorf("video reset failed: %v", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"stream_info": r.Capture.GetStreamInfo(),
	})
}

/* HID control */

func (r *Runtime) handleHIDReset(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	if r.HID == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("HID gadget not available"))
		return
	}
	r.HID.ReleaseAll()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleHIDJiggler: GET = state, POST?enable=1|0 = start/stop.
func (r *Runtime) handleHIDJiggler(w http.ResponseWriter, req *http.Request) {
	if r.HID == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("HID gadget not available"))
		return
	}
	if req.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]bool{"running": r.HID.IsJigglerEnabled()})
		return
	}
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("GET or POST required"))
		return
	}
	enable := req.URL.Query().Get("enable") != "0"
	if enable {
		r.HID.StartJiggler()
	} else {
		r.HID.StopJiggler()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"running": r.HID.IsJigglerEnabled()})
}

/* ISO mount (f_mass_storage) */

func (r *Runtime) handleISOStatus(w http.ResponseWriter, req *http.Request) {
	isoFile, udcState := "", ""
	if r.Gadget != nil {
		isoFile = r.Gadget.ISOFile()
		udcState = r.Gadget.UDCState()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"iso_file":  isoFile,
		"udc_state": udcState,
	})
}

func (r *Runtime) handleISOList(w http.ResponseWriter, req *http.Request) {
	writeJSON(w, http.StatusOK, iso.List())
}

// handleISOMount: POST /api/iso/mount?file=<path> swaps the backing file; an
// empty file unmounts. The UDC rebinds, so the target re-enumerates the CD-ROM.
func (r *Runtime) handleISOMount(w http.ResponseWriter, req *http.Request) {
	if r.Gadget == nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("gadget not available"))
		return
	}
	if req.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	path := req.URL.Query().Get("file")
	if path != "" {
		if !strings.HasSuffix(path, ".iso") {
			writeError(w, http.StatusBadRequest, fmt.Errorf("only .iso files are allowed"))
			return
		}
		info, err := os.Stat(path)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("file not found: %s", path))
			return
		}
		if info.IsDir() {
			writeError(w, http.StatusBadRequest, fmt.Errorf("not a file: %s", path))
			return
		}
		// Confinement: the target's CD-ROM may only be backed by a file
		// inside the search roots (symlinks resolve first).
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("unresolvable path: %s", path))
			return
		}
		clean := filepath.Clean(resolved)
		inPool := false
		for _, root := range iso.Roots() {
			if clean == root || strings.HasPrefix(clean, root+string(os.PathSeparator)) {
				inPool = true
				break
			}
		}
		if !inPool {
			writeError(w, http.StatusBadRequest, fmt.Errorf("iso not in search roots: %s", path))
			return
		}
	}
	if err := r.Gadget.SetISOFile(path); err != nil {
		logging.Errorf("ISO mount failed: %v", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	logging.Infof("ISO mounted: %s", orNone(path))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"iso_file": path,
	})
}

func intParam(req *http.Request, name string) (int, error) {
	raw := req.URL.Query().Get(name)
	if raw == "" {
		return 0, fmt.Errorf("missing parameter %s", name)
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid value for %s: %s", name, raw)
	}
	return value, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		logging.Warnf("failed to write JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
