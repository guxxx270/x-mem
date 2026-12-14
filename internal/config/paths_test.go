package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInside(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	for _, d := range []string{filepath.Join(app, "cmd"), filepath.Join(root, "app2")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		dir, root string
		want      bool
	}{
		{app, app, true},
		{filepath.Join(app, "cmd"), app, true},
		{filepath.Join(app, "not", "there", "yet"), app, true},
		{filepath.Join(root, "app2"), app, false}, // a name that only starts the same
		{root, app, false},
		{"", app, false},
		{app, "", false},
	} {
		if got := Inside(c.dir, c.root); got != c.want {
			t.Errorf("Inside(%q, %q) = %v, want %v", c.dir, c.root, got, c.want)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(app, link); err != nil {
		t.Fatal(err)
	}
	if !Inside(filepath.Join(link, "cmd"), app) {
		t.Error("a linked checkout is the same project")
	}
	t.Setenv("HOME", root)
	if !Inside(filepath.Join(app, "cmd"), "~/app") {
		t.Error("~/app should be read from the home folder")
	}
	if got := Short(app); got != "~/app" {
		t.Errorf("Short(%q) = %q", app, got)
	}
	if other := t.TempDir(); Short(other) != other {
		t.Errorf("a folder outside home is written whole, got %q", Short(other))
	}
}
