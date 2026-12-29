package grub

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseMenuEntries(t *testing.T) {
	cfg := `
menuentry 'Ubuntu 24.04' --class ubuntu --id 'gnulinux-simple-123' {
	linux /vmlinuz
}
menuentry "Windows Boot Manager (on /dev/sda2)" --class windows {
	chainloader +1
}
submenu 'Advanced options' {
	menuentry 'Ubuntu (recovery)' --id 'recovery' { }
}
`
	p := filepath.Join(t.TempDir(), "grub.cfg")
	if err := os.WriteFile(p, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ParseMenuEntries(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("entries = %+v, want 3", got)
	}
	if got[0].Title != "Ubuntu 24.04" || got[0].ID != "gnulinux-simple-123" {
		t.Errorf("entry[0] = %+v", got[0])
	}
	if got[1].Title != "Windows Boot Manager (on /dev/sda2)" || got[1].ID != "" {
		t.Errorf("entry[1] = %+v", got[1])
	}
	if got[2].Title != "Ubuntu (recovery)" || got[2].ID != "recovery" {
		t.Errorf("entry[2] = %+v", got[2])
	}
}

func TestApplyFallsBackToUpdateGrub2(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "called")
	script := filepath.Join(dir, "update-grub2")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n: > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := Apply(DefaultCfg2); err != nil {
		t.Fatalf("Apply(DefaultCfg2): %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("update-grub2 was not invoked: %v", err)
	}
}

func TestApplyUsesMkconfigForCustomCfg(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := filepath.Join(dir, "grub-mkconfig")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+argsFile+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	cfg := filepath.Join(t.TempDir(), "custom.cfg")
	if err := Apply(cfg); err != nil {
		t.Fatalf("Apply(custom): %v", err)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "-o\n" + cfg + "\n"
	if string(got) != want {
		t.Fatalf("args = %q, want %q", got, want)
	}
}

func TestApplyDoesNotUseUpdateGrubForCustomCfg(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "update-grub2")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := Apply("/tmp/custom.cfg"); err == nil {
		t.Fatal("expected error: update-grub2 must not be used for a custom cfg")
	}
}
