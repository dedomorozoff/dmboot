package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeFSTypeFat16(t *testing.T) {
	p := filepath.Join(t.TempDir(), "disk.img")
	b := make([]byte, 512)
	b[510], b[511] = 0x55, 0xAA
	copy(b[0x36:0x3b], "FAT16   ")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := probeFSType(p); got != "vfat" {
		t.Fatalf("vfat = %q", got)
	}
}
