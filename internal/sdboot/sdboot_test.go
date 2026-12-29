package sdboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadEntriesSplitsAnyWhitespace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "loader", "entries"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "loader", "entries", "foo.conf")
	if err := os.WriteFile(p, []byte("title\tMy OS\nlinux\t/vmlinuz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	es, err := ReadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Title != "My OS" || es[0].Linux != "/vmlinuz" {
		t.Fatalf("entries = %+v", es)
	}
}
