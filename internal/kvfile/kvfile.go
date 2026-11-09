// Package kvfile parses and edits simple KEY=VALUE-ish config files
// (grub /etc/default/grub, systemd-boot loader.conf, limine.conf)
// while preserving comments, blank lines and untouched lines verbatim.
package kvfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dmboot/internal/i18n"
)

// Line is one line of the file. Either it is a parsed setting (IsSet) or
// an opaque Raw line (comment, blank, indented directive, entry header…).
type Line struct {
	Raw    string
	IsSet  bool
	Prefix string // leading word like "export ", kept on rewrite
	Key    string
	Sep    string // "=" or ": " or " " as found in the file
	Value  string
	Quote  byte // 0, '"' or '\'' — quoting style of the original value
}

// File is a parsed config file with in-memory edits.
type File struct {
	Path         string
	Lines        []Line
	PreferredSep string // separator used when appending new keys
	Dequote      bool   // strip quotes when reading values
	QuoteSpaces  bool   // quote values containing spaces on write
}

// New returns an empty in-memory file (e.g. for a config that does not
// exist yet and will be created on save).
func New(path, preferredSep string, dequote, quoteSpaces bool) *File {
	return &File{Path: path, PreferredSep: preferredSep, Dequote: dequote, QuoteSpaces: quoteSpaces}
}

// Load parses the file at path.
func Load(path, preferredSep string, dequote, quoteSpaces bool) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := New(path, preferredSep, dequote, quoteSpaces)
	text := strings.TrimSuffix(string(data), "\n")
	if text != "" {
		for _, raw := range strings.Split(text, "\n") {
			f.Lines = append(f.Lines, parseLine(raw, dequote))
		}
	}
	return f, nil
}

func parseLine(raw string, dequote bool) Line {
	raw = strings.TrimSuffix(raw, "\r")
	l := Line{Raw: raw}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") ||
		strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
		return l // blank, comment or indented line
	}
	rest := trimmed
	if after, ok := strings.CutPrefix(rest, "export "); ok {
		l.Prefix = "export "
		rest = after
	}
	if i := strings.IndexAny(rest, "=:"); i > 0 && validKey(rest[:i]) {
		l.IsSet = true
		l.Key = rest[:i]
		if rest[i] == ':' {
			l.Sep = ": "
		} else {
			l.Sep = "="
		}
		l.Value = strings.TrimSpace(rest[i+1:])
		if dequote {
			l.dequote()
		}
		return l
	}
	// Space-separated key (systemd-boot style: "timeout 5").
	if i := strings.IndexAny(rest, " \t"); i > 0 && validKey(rest[:i]) {
		l.IsSet = true
		l.Key = rest[:i]
		l.Sep = " "
		l.Value = strings.TrimSpace(rest[i+1:])
		if dequote {
			l.dequote()
		}
	}
	return l
}

func validKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_.-", r):
		default:
			return false
		}
	}
	return true
}

func (l *Line) dequote() {
	if len(l.Value) >= 2 {
		q := l.Value[0]
		if (q == '"' || q == '\'') && l.Value[len(l.Value)-1] == q {
			l.Quote = q
			l.Value = l.Value[1 : len(l.Value)-1]
		}
	}
}

// Get returns the value of the last assignment to key.
func (f *File) Get(key string) (string, bool) {
	for i := len(f.Lines) - 1; i >= 0; i-- {
		if f.Lines[i].IsSet && f.Lines[i].Key == key {
			return f.Lines[i].Value, true
		}
	}
	return "", false
}

// Set assigns key; the line is rewritten in place, keeping its separator
// and quoting style. Unknown keys are appended at the end.
func (f *File) Set(key, value string) {
	for i := len(f.Lines) - 1; i >= 0; i-- {
		if f.Lines[i].IsSet && f.Lines[i].Key == key {
			f.Lines[i].Value = value
			return
		}
	}
	q := byte(0)
	if f.QuoteSpaces && strings.ContainsAny(value, " \t\"") {
		q = '"'
	}
	f.Lines = append(f.Lines, Line{
		IsSet: true, Key: key, Sep: f.PreferredSep, Value: value, Quote: q,
	})
}

// Render serializes the file, ending with a trailing newline.
func (f *File) Render() string {
	var b strings.Builder
	for _, l := range f.Lines {
		b.WriteString(f.renderLine(l))
		b.WriteByte('\n')
	}
	return b.String()
}

func (f *File) renderLine(l Line) string {
	if !l.IsSet {
		return l.Raw
	}
	v := l.Value
	q := l.Quote
	if q == 0 && f.QuoteSpaces && strings.ContainsAny(v, " \t\"") {
		q = '"'
	}
	if q != 0 {
		v = string(q) + strings.ReplaceAll(v, string(q), `\`+string(q)) + string(q)
	}
	return l.Prefix + l.Key + l.Sep + v
}

// SaveWithBackup writes content to path atomically (temp file + rename).
// When the file already exists and differs, a one-shot backup is kept
// at path+".dmboot.bak". Permissions of the original file are preserved.
func SaveWithBackup(path, content string) error {
	var mode os.FileMode = 0o644
	var old []byte
	if data, err := os.ReadFile(path); err == nil {
		if string(data) == content {
			return nil // nothing changed
		}
		old = data
		if st, statErr := os.Stat(path); statErr == nil {
			mode = st.Mode().Perm()
		}
		if err := os.WriteFile(path+".dmboot.bak", old, mode); err != nil {
			return fmt.Errorf(i18n.T("failed to create backup: %w"), err)
		}
	}
	return writeFileAtomic(path, []byte(content), mode)
}

// Restore reverts the effect of a previous SaveWithBackup: the backup
// content is written back, or the file is removed when it had no backup
// (i.e. it was newly created by dmboot). The backup itself is preserved.
func Restore(path string) error {
	bak, err := os.ReadFile(path + ".dmboot.bak")
	if err != nil {
		if os.IsNotExist(err) {
			return os.Remove(path)
		}
		return err
	}
	mode := os.FileMode(0o644)
	if st, statErr := os.Stat(path); statErr == nil {
		mode = st.Mode().Perm()
	}
	return writeFileAtomic(path, bak, mode)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dmboot-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
