package ui

import (
	"testing"

	"dmboot/internal/journal"
)

func TestSaveConfigFileFailureLeavesNoJournalFile(t *testing.T) {
	j := &journal.Entry{}
	dir := t.TempDir()
	if err := saveConfigFile(j, dir, "a=1\n"); err == nil {
		t.Fatal("expected save to fail for a directory path")
	}
	if j.File != nil {
		t.Fatalf("j.File = %+v, want nil", j.File)
	}
}
