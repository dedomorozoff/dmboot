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

func TestSaveWithBackupUniqueMultiStepUndo(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "loader.conf")
	if err := os.WriteFile(p, []byte("default a.conf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b1, changed, err := SaveWithBackupUnique(p, "default b.conf\n")
	if err != nil || !changed || b1 == "" {
		t.Fatalf("first save: backup=%q changed=%v err=%v", b1, changed, err)
	}
	// Identical content is a no-op and must not create another backup.
	if b, changed, err := SaveWithBackupUnique(p, "default b.conf\n"); err != nil || changed || b != "" {
		t.Fatalf("no-op save: backup=%q changed=%v err=%v", b, changed, err)
	}
	b2, changed, err := SaveWithBackupUnique(p, "default c.conf\n")
	if err != nil || !changed || b2 == "" || b2 == b1 {
		t.Fatalf("second save: backup=%q changed=%v err=%v (b1=%q)", b2, changed, err, b1)
	}
	// Undo in reverse order: c→b then b→a.
	if err := RestoreFrom(p, b2); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "default b.conf\n" {
		t.Fatalf("after first undo = %q", got)
	}
	if _, err := os.Stat(b2); !os.IsNotExist(err) {
		t.Errorf("consumed backup %q still exists", b2)
	}
	if err := RestoreFrom(p, b1); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "default a.conf\n" {
		t.Fatalf("after second undo = %q", got)
	}
}

func TestSaveWithBackupUniqueNewFileUndo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new.conf")
	backup, changed, err := SaveWithBackupUnique(p, "x=1\n")
	if err != nil || !changed || backup != "" {
		t.Fatalf("new file save: backup=%q changed=%v err=%v", backup, changed, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if err := RestoreFrom(p, backup); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("newly created file was not removed on undo")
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

func TestParseSpaceSeparatorKeepsFreeText(t *testing.T) {
	// Limine headers are free text with spaces; they must stay raw.
	data := "timeout: 5\nArch:Linux\n\nArch   Linux\n  kernel_path: boot():/vmlinuz\n"
	f := Parse("/tmp/limine.conf", []byte(data), ": ", false, false)
	if got := f.Render(); got != data {
		t.Errorf("limine render changed free text: %q", got)
	}
	if _, ok := f.Get("Arch"); ok {
		t.Error("limine entry header parsed as a key")
	}
	if _, ok := f.Get("timeout"); !ok {
		t.Error("timeout directive not parsed")
	}
	if _, ok := f.Get("default_entry"); ok {
		t.Error("default_entry should not be present here")
	}
}

func TestRestoreMissingBackupDoesNotDelete(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "etc.conf")
	if err := os.WriteFile(p, []byte("keep=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreFrom(p, filepath.Join(dir, "missing.bak")); err == nil {
		t.Fatal("RestoreFrom with missing backup must fail")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "keep=1\n" {
		t.Fatalf("live file was altered: %q err=%v", b, err)
	}
}
