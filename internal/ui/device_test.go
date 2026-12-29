package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDirUnderRootRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "sub")); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureDirUnderRoot(root, "sub/inner", 0o755); err == nil {
		t.Fatal("expected symlink rejection")
	}
}

func TestSafeFileUnderRootRejectsSymlinkComponent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "real")); err != nil {
		t.Fatal(err)
	}
	if _, err := safeFileUnderRoot(root, "real/x.conf"); err == nil {
		t.Fatal("expected symlink rejection for parent component")
	}
}

func TestSafeFileUnderRootAllowsMissingFileWithExistingParent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := safeFileUnderRoot(root, filepath.Join("etc", "grub"))
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(root, "etc", "grub") {
		t.Fatalf("path = %q", p)
	}
}
