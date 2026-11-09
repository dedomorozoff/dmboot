package kvfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGrub(t *testing.T) {
	const content = `# GRUB boot loader configuration

GRUB_TIMEOUT=5
GRUB_DISTRIBUTOR="CachyOS"
export GRUB_CMDLINE_LINUX="quiet splash"
# GRUB_TIMEOUT_STYLE=hidden
GRUB_DISABLE_OS_PROBER=false
`
	// Load needs a real file; use a temp one.
	dir := t.TempDir()
	p := filepath.Join(dir, "grub")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(p, "=", true, true)
	if err != nil {
		t.Fatal(err)
	}

	if v, ok := f.Get("GRUB_TIMEOUT"); !ok || v != "5" {
		t.Errorf("GRUB_TIMEOUT = %q ok=%v", v, ok)
	}
	if v, ok := f.Get("GRUB_DISTRIBUTOR"); !ok || v != "CachyOS" {
		t.Errorf("GRUB_DISTRIBUTOR = %q ok=%v (dequote failed)", v, ok)
	}
	if v, ok := f.Get("GRUB_CMDLINE_LINUX"); !ok || v != "quiet splash" {
		t.Errorf("export line = %q ok=%v", v, ok)
	}
	if _, ok := f.Get("GRUB_TIMEOUT_STYLE"); ok {
		t.Error("commented GRUB_TIMEOUT_STYLE must not be visible")
	}

	f.Set("GRUB_TIMEOUT", "3")
	f.Set("GRUB_DISABLE_OS_PROBER", "true")
	f.Set("GRUB_TIMEOUT_STYLE", "menu") // new key → appended

	out := f.Render()
	if !strings.Contains(out, "GRUB_TIMEOUT=3") {
		t.Errorf("rendered: %s", out)
	}
	if !strings.Contains(out, "GRUB_DISABLE_OS_PROBER=true") {
		t.Errorf("rendered: %s", out)
	}
	if !strings.Contains(out, "GRUB_TIMEOUT_STYLE=menu\n") {
		t.Errorf("appended key missing: %s", out)
	}
	if !strings.Contains(out, "# GRUB_TIMEOUT_STYLE=hidden") {
		t.Errorf("comment was eaten: %s", out)
	}
	if !strings.Contains(out, `export GRUB_CMDLINE_LINUX="quiet splash"`) {
		t.Errorf("export prefix lost: %s", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Error("render must end with newline")
	}
}

func TestParseSpaceAndColonSeparators(t *testing.T) {
	dir := t.TempDir()

	// systemd-boot loader.conf (space separator).
	p1 := filepath.Join(dir, "loader.conf")
	os.WriteFile(p1, []byte("# loader.conf\ntimeout  3\ndefault @saved\neditor  no\n"), 0o644)
	f, err := Load(p1, " ", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Get("timeout"); v != "3" {
		t.Errorf("timeout = %q", v)
	}
	if v, _ := f.Get("default"); v != "@saved" {
		t.Errorf("default = %q", v)
	}
	f.Set("timeout", "10")
	if got := f.Render(); !strings.Contains(got, "timeout 10\n") {
		t.Errorf("space sep rewrite failed: %q", got)
	}

	// limine.conf (colon separator, indented directives must stay raw).
	p2 := filepath.Join(dir, "limine.conf")
	os.WriteFile(p2, []byte("timeout: 5\n\ndefault_entry: 1\n\nCachyOS Linux\n    kernel_path: boot():/vmlinuz-linux\n    kernel_cmdline: root=UUID=xx rw\n"), 0o644)
	f2, err := Load(p2, ": ", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := f2.Get("timeout"); v != "5" {
		t.Errorf("limine timeout = %q", v)
	}
	f2.Set("timeout", "7")
	got := f2.Render()
	if !strings.Contains(got, "timeout: 7\n") {
		t.Errorf("colon sep rewrite failed: %q", got)
	}
	if !strings.Contains(got, "    kernel_path: boot():/vmlinuz-linux") {
		t.Errorf("indented directive was touched: %q", got)
	}
	if !strings.Contains(got, "CachyOS Linux") {
		t.Errorf("entry header was touched: %q", got)
	}
}

func TestSetUnknownKeyQuoting(t *testing.T) {
	f := New("/tmp/x", "=", true, true)
	f.Set("GRUB_CMDLINE_LINUX", "quiet root=UUID=xx")
	got := f.Render()
	if !strings.Contains(got, `GRUB_CMDLINE_LINUX="quiet root=UUID=xx"`) {
		t.Errorf("value with spaces must be quoted: %q", got)
	}
}

func TestSaveWithBackup(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "etc.conf")
	os.WriteFile(p, []byte("a=1\n"), 0o600)

	if err := SaveWithBackup(p, "a=2\n"); err != nil {
		t.Fatal(err)
	}
	// New content written.
	b, _ := os.ReadFile(p)
	if string(b) != "a=2\n" {
		t.Errorf("content = %q", b)
	}
	// Backup holds the old content and mode.
	b, _ = os.ReadFile(p + ".dmboot.bak")
	if string(b) != "a=1\n" {
		t.Errorf("backup = %q", b)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
	// Identical content → no-op.
	if err := SaveWithBackup(p, "a=2\n"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p + ".dmboot.bak")
	if string(b) != "a=1\n" {
		t.Errorf("backup must not be overwritten by no-op save: %q", b)
	}
}
