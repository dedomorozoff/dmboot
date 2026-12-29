package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeRootFindsNestedLimineConfig(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "boot", "limine", "limine.conf")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("timeout: 5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var found *Loader
	for _, l := range ProbeRoot(root) {
		if l.Kind == "limine" {
			l := l
			found = &l
			break
		}
	}
	if found == nil {
		t.Fatal("limine not found")
	}
	if found.Rel != "/boot/limine/limine.conf" {
		t.Errorf("Rel = %q", found.Rel)
	}
	if found.CanWrite != true {
		t.Errorf("CanWrite = %v, want true", found.CanWrite)
	}
}
