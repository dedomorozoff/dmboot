package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFallbackToEnglish(t *testing.T) {
	SetLang("en")
	if got := T("no configurable bootloaders (grub / systemd-boot / limine) found"); got != "no configurable bootloaders (grub / systemd-boot / limine) found" {
		t.Errorf("en mode must return the key itself, got %q", got)
	}
	// Unknown key in ru mode still falls back to the English source.
	SetLang("ru")
	defer SetLang("en")
	if got := T("totally unknown key"); got != "totally unknown key" {
		t.Errorf("unknown key must fall back, got %q", got)
	}
}

func TestRuTranslations(t *testing.T) {
	SetLang("ru")
	defer SetLang("en")
	if got := T("Delete entry"); got != "Удаление записи" {
		t.Errorf("Delete entry → %q", got)
	}
	if got := T("[undone]"); got != "[отменено]" {
		t.Errorf("[undone] → %q", got)
	}
	SetLang("Ru-RU") // case-insensitive
	if Lang() != "ru" {
		t.Errorf("SetLang(Ru-RU) → %q", Lang())
	}
	SetLang("de") // unknown → en
	if Lang() != "en" {
		t.Errorf("SetLang(de) → %q", Lang())
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DMBOOT_LANG_FILE", filepath.Join(dir, "lang"))

	SetLang("ru")
	if err := Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Simulate a fresh process.
	SetLang("en")
	LoadSaved()
	if Lang() != "ru" {
		t.Errorf("LoadSaved after ru Save → %q", Lang())
	}

	SetLang("en")
	if err := Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	SetLang("ru")
	LoadSaved()
	if Lang() != "en" {
		t.Errorf("LoadSaved after en Save → %q", Lang())
	}

	// Missing file must not change anything and must not panic.
	if err := os.Remove(filepath.Join(dir, "lang")); err != nil {
		t.Fatal(err)
	}
	LoadSaved()
}
