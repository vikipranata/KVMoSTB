package iso

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// hangRoot makes readDir block on the NFS root until the test ends, the way
// a hard NFS mount does when its server is down.
func hangRoot(t *testing.T, local string) *atomic.Int32 {
	t.Helper()
	t.Setenv("ISO_LOCATION_DIR", local)
	release := make(chan struct{})
	var entered atomic.Int32
	old, oldTimeout := readDir, scanTimeout
	readDir = func(root string) ([]fs.DirEntry, error) {
		if root == nfsRoot {
			entered.Add(1)
			<-release
			return nil, os.ErrNotExist
		}
		return os.ReadDir(root)
	}
	scanTimeout = 200 * time.Millisecond
	t.Cleanup(func() {
		close(release)
		for inflightCount() > 0 {
			time.Sleep(time.Millisecond)
		}
		readDir, scanTimeout = old, oldTimeout
	})
	return &entered
}

func TestListSkipsHungRoot(t *testing.T) {
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "live.iso"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	hangRoot(t, local)

	start := time.Now()
	got := List()
	if d := time.Since(start); d > scanTimeout+500*time.Millisecond {
		t.Fatalf("List took %v with a hung NFS root", d)
	}
	if len(got) != 1 || got[0].Name != "live.iso" || got[0].Source != "local" {
		t.Fatalf("want the local ISO, got %+v", got)
	}
}

func TestListOneScanPerHungRoot(t *testing.T) {
	entered := hangRoot(t, t.TempDir())
	for range 3 {
		List()
	}
	if n := entered.Load(); n != 1 {
		t.Fatalf("hung root scanned %d times, want 1", n)
	}
}
