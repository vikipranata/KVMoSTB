package iso

/*
	ISO source resolution for the f_mass_storage backing file.

	The NFS share /mnt/shared/iso is the primary pool because the STB eMMC is
	small; the local directory is the fallback. The gadget starts without mass
	storage and picks an ISO up at runtime via POST /api/iso/mount.
*/

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"kvmostb/internal/logging"
)

const nfsRoot = "/mnt/shared/iso"

var (
	readDir = os.ReadDir
	// A hard NFS mount blocks readdir until its server returns, and the
	// server can be the KVM target itself, which is down while in BIOS.
	scanTimeout = 2 * time.Second

	inflightMu sync.Mutex
	inflight   = map[string]bool{}
)

// Roots lists the search roots in priority order: the NFS share, then
// ISO_LOCATION_DIR (default /var/lib/kvmostb/iso).
func Roots() []string {
	local := os.Getenv("ISO_LOCATION_DIR")
	if local == "" {
		local = "/var/lib/kvmostb/iso"
	}
	roots := []string{nfsRoot, local}
	if roots[0] == roots[1] {
		roots = roots[:1]
	}
	return roots
}

// Entry is one candidate ISO.
type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Source  string `json:"source"` // "nfs" or "local"
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

// List returns every *.iso in the search roots (newest first). A root that
// does not answer within scanTimeout is skipped.
func List() []Entry {
	var entries []Entry
	for _, root := range Roots() {
		entries = append(entries, scanWithTimeout(root)...)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ModTime != entries[j].ModTime {
			return entries[i].ModTime > entries[j].ModTime
		}
		return entries[i].Name > entries[j].Name
	})
	return entries
}

// scanWithTimeout keeps at most one scan per root in flight, so a root that
// stays blocked does not collect a stuck goroutine on every poll.
func scanWithTimeout(root string) []Entry {
	inflightMu.Lock()
	if inflight[root] {
		inflightMu.Unlock()
		return nil
	}
	inflight[root] = true
	inflightMu.Unlock()

	done := make(chan []Entry, 1)
	go func() {
		defer func() {
			inflightMu.Lock()
			delete(inflight, root)
			inflightMu.Unlock()
		}()
		done <- scan(root)
	}()
	select {
	case e := <-done:
		return e
	case <-time.After(scanTimeout):
		logging.Warnf("ISO root %s did not answer in %v, skipped", root, scanTimeout)
		return nil
	}
}

func scan(root string) []Entry {
	files, err := readDir(root)
	if err != nil {
		return nil
	}
	source := "local"
	if strings.HasPrefix(root, "/mnt/shared") {
		source = "nfs"
	}
	var entries []Entry
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".iso") {
			continue
		}
		fi, err := f.Info()
		if err != nil {
			continue
		}
		entries = append(entries, Entry{
			Name:    f.Name(),
			Path:    filepath.Join(root, f.Name()),
			Source:  source,
			Size:    fi.Size(),
			ModTime: fi.ModTime().Unix(),
		})
	}
	return entries
}

func inflightCount() int {
	inflightMu.Lock()
	defer inflightMu.Unlock()
	return len(inflight)
}
