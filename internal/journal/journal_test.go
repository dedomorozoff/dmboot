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
		Time: time.Now(), Desc: "timeout 5s",
		Forward: []string{"-t", "5"}, Undo: []string{"-t", "3"},
	}
	e2 := Entry{
		Time: time.Now(), Desc: "save grub",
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
	if len(all) != 2 || all[0].Desc != "timeout 5s" || all[1].File == nil {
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
	Append(p, Entry{Time: time.Now(), Desc: "irreversible", Forward: []string{"-b", "0001", "-B"}})
	Append(p, Entry{Time: time.Now(), Desc: "order", Undo: []string{"-o", "0002"}})
	Append(p, Entry{Time: time.Now(), Desc: "timeout", Undo: []string{"-t", "5"}})

	i, e, ok := LastUndoable(p)
	if !ok || e.Desc != "timeout" {
		t.Fatalf("last undoable = %+v ok=%v", e, ok)
	}
	if err := MarkUndone(p, i); err != nil {
		t.Fatal(err)
	}
	_, e2, ok := LastUndoable(p)
	if !ok || e2.Desc != "order" {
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

func TestDryRunEntriesAreNotUndoable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.jsonl")
	Append(p, Entry{Time: time.Now(), Desc: "real", Undo: []string{"-t", "5"}})
	Append(p, Entry{Time: time.Now(), Desc: "dry", Undo: []string{"-t", "1"}, Dry: true})
	i, e, ok := LastUndoable(p)
	if !ok || e.Desc != "real" || i != 0 {
		t.Fatalf("got i=%d e=%+v ok=%v, want real entry", i, e, ok)
	}
}
