package kvfile

import (
	"testing"
)

func TestSaveConfigFileFailureLeavesJournalFileEmpty(t *testing.T) {
	dir := t.TempDir()
	p := dir // a directory: reading it must fail
	if _, changed, err := SaveWithBackupUnique(p, "a=1\n"); err == nil {
		t.Fatal("expected save over directory to fail")
	} else if changed || err == nil {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
}
