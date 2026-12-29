// Package journal keeps an append-only log of dmboot mutations with
// information needed to undo them.
package journal

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// FileChange describes a config file save that can be reverted.
type FileChange struct {
	Path   string `json:"path"`
	Backup string `json:"backup"` // exact backup file; empty → file was newly created
}

// Entry is one recorded operation.
type Entry struct {
	Time    time.Time   `json:"time"`
	Desc    string      `json:"desc"`
	Forward []string    `json:"forward,omitempty"` // command args that performed the op
	Undo    []string    `json:"undo,omitempty"`    // args that revert it (nil = irreversible)
	File    *FileChange `json:"file,omitempty"`    // set for config file saves
	Dry     bool        `json:"dry,omitempty"`     // dry-run: nothing was executed
	Undone  bool        `json:"undone,omitempty"`
}

// Path returns the journal file location. Override with DMBOOT_JOURNAL.
func Path() string {
	if p := os.Getenv("DMBOOT_JOURNAL"); p != "" {
		return p
	}
	if os.Geteuid() == 0 {
		return "/var/lib/dmboot/history.jsonl"
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "dmboot", "history.jsonl")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "dmboot-history.jsonl"
	}
	return filepath.Join(home, ".local", "state", "dmboot", "history.jsonl")
}

// Append adds an entry to the journal, creating the file if needed.
// Errors are non-fatal for the UI (best-effort logging).
func Append(path string, e Entry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// Read returns all journal entries (empty when the file is missing).
// Malformed lines are skipped.
func Read(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Desc != "" {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// LastUndoable returns the index of the most recent entry that can still
// be undone (has undo info and is not marked undone yet).
func LastUndoable(path string) (int, Entry, bool) {
	all, err := Read(path)
	if err != nil {
		return -1, Entry{}, false
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Dry {
			continue
		}
		if !all[i].Undone && (all[i].Undo != nil || all[i].File != nil) {
			return i, all[i], true
		}
	}
	return -1, Entry{}, false
}

// MarkUndone flags entry i as undone and rewrites the journal.
func MarkUndone(path string, i int) error {
	all, err := Read(path)
	if err != nil {
		return err
	}
	if i < 0 || i >= len(all) {
		return os.ErrInvalid
	}
	all[i].Undone = true
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, e := range all {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	return nil
}
