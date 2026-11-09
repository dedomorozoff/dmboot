package journal

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAppendReadRoundtrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.jsonl")
	t.Setenv("DMBOOT_JOURNAL", p)

	e1 := Entry{
		Time: time.Now(), Desc: "таймаут 5s",
		Forward: []string{"-t", "5"}, Undo: []string{"-t", "3"},
	}
	e2 := Entry{
		Time: time.Now(), Desc: "сохранение grub",
		File: &FileChange{Path: "/etc/default/grub", Backup: "/etc/default/grub.dmboot.bak"},
	}
	if err := Append(p, e1); err != nil {
		t.Fatal(err)
	}
	if err := Append(p, e2); err != nil {
		t.Fatal(err)
	}
	all, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Desc != "таймаут 5s" || all[1].File == nil {
		t.Errorf("roundtrip: %+v", all)
	}
}

func TestReadMissingFile(t *testing.T) {
	all, err := Read(filepath.Join(t.TempDir(), "nope.jsonl"))
	if err != nil || all != nil {
		t.Errorf("missing file: %v %v", all, err)
	}
}

func TestLastUndoableAndMark(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.jsonl")
	Append(p, Entry{Time: time.Now(), Desc: "необратимо", Forward: []string{"-b", "0001", "-B"}})
	Append(p, Entry{Time: time.Now(), Desc: "порядок", Undo: []string{"-o", "0002"}})
	Append(p, Entry{Time: time.Now(), Desc: "таймаут", Undo: []string{"-t", "5"}})

	i, e, ok := LastUndoable(p)
	if !ok || e.Desc != "таймаут" {
		t.Fatalf("last undoable = %+v ok=%v", e, ok)
	}
	if err := MarkUndone(p, i); err != nil {
		t.Fatal(err)
	}
	_, e2, ok := LastUndoable(p)
	if !ok || e2.Desc != "порядок" {
		t.Errorf("after mark: %+v ok=%v", e2, ok)
	}

	// Mark everything undone → nothing left.
	all, _ := Read(p)
	for i := range all {
		MarkUndone(p, i)
	}
	if _, _, ok := LastUndoable(p); ok {
		t.Error("want nothing undoable")
	}
}
