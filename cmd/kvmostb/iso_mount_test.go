package main

/*
ISO mount confinement: only files inside the search roots may back the
mass-storage function (audit u3).
*/

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"kvmostb/internal/gadget"
)

func TestISOMountConfinedToRoots(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ISO_LOCATION_DIR", root)
	t.Chdir(t.TempDir()) // the fake gadget writes its configfs under here

	inside := filepath.Join(root, "in.iso")
	os.WriteFile(inside, nil, 0644)
	outside := filepath.Join(root, "..", "outside.iso")
	os.WriteFile(outside, nil, 0644)
	dir := filepath.Join(root, "adir")
	os.MkdirAll(dir, 0755)
	link := filepath.Join(root, "link.iso")
	os.Symlink(outside, link)
	// Traversal that resolves back into the root is fine.
	roundabout := filepath.Join(root, "..", filepath.Base(root), "in.iso")

	rt := &Runtime{Gadget: &gadget.Gadget{}}
	tok, _ := sessions.newSession()
	post := func(file string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/iso/mount?file="+file, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
		rec := httptest.NewRecorder()
		rt.buildRouter().ServeHTTP(rec, req)
		return rec.Code
	}

	cases := []struct {
		file string
		want int // 0 = any non-400: the bare fake gadget fails later in Open,
		// but confinement only owns the 400 gate
	}{
		{inside, 0},
		{roundabout, 0},
		{"", 0}, // unmount
		{outside, http.StatusBadRequest},
		{dir, http.StatusBadRequest},
		{link, http.StatusBadRequest},
	}
	for _, c := range cases {
		code := post(c.file)
		if c.want == 0 {
			if code == http.StatusBadRequest {
				t.Errorf("mount %q -> 400, want past the confinement gate", c.file)
			}
			continue
		}
		if code != c.want {
			t.Errorf("mount %q -> %d, want %d", c.file, code, c.want)
		}
	}
}
