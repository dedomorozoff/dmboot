package freebsd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfDequotesKernel(t *testing.T) {
	p := filepath.Join(t.TempDir(), "loader.conf")
	if err := os.WriteFile(p, []byte("kernel=\"kernel\"\nautoboot_delay=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := LoadConf(p)
	v, ok := f.Get(KeyDefaultKernel)
	if !ok || v != "kernel" {
		t.Fatalf("kernel = %q ok=%v", v, ok)
	}
	got := f.Render()
	if got != "kernel=\"kernel\"\nautoboot_delay=1\n" {
		t.Fatalf("render = %q", got)
	}
}
