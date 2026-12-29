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
	return Parse(path, data, preferredSep, dequote, quoteSpaces), nil
}

// Parse parses config file contents held in memory (used for snapshots of
// configs on unmounted devices).
func Parse(path string, data []byte, preferredSep string, dequote, quoteSpaces bool) *File {
	f := New(path, preferredSep, dequote, quoteSpaces)
	text := strings.TrimSuffix(string(data), "\n")
	if text != "" {
		spaceSep := preferredSep == " "
		for _, raw := range strings.Split(text, "\n") {
			f.Lines = append(f.Lines, parseLine(raw, dequote, quoteSpaces, spaceSep, preferredSep != ": "))
		}
	}
	return f
}

func parseLine(raw string, dequote, shell, spaceSep, allowAnyKey bool) Line {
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
	if i := strings.IndexAny(rest, "=:"); i > 0 && validKey(rest[:i]) && (allowAnyKey || rest[:i] == "timeout" || rest[:i] == "default_entry") {
		l.IsSet = true
		l.Key = rest[:i]
		if rest[i] == ':' {
			l.Sep = ": "
		} else {
			l.Sep = "="
		}
		l.Value = strings.TrimSpace(rest[i+1:])
		if dequote {
			l.dequote(shell)
		}
		return l
	}
	// Space-separated key (systemd-boot style: "timeout 5"). Only parse
	// this when the caller actually uses space separators; otherwise free
	// text lines such as Limine entry titles would be mistaken for keys.
	if spaceSep {
		if i := strings.IndexAny(rest, " \t"); i > 0 && validKey(rest[:i]) {
			l.IsSet = true
			l.Key = rest[:i]
			l.Sep = " "
			l.Value = strings.TrimSpace(rest[i+1:])
			if dequote {
				l.dequote(shell)
			}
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

func (l *Line) dequote(shell bool) {
	if len(l.Value) >= 2 {
		q := l.Value[0]
		if (q == '"' || q == '\'') && l.Value[len(l.Value)-1] == q {
			l.Quote = q
			l.Value = l.Value[1 : len(l.Value)-1]
			if shell && q == '"' {
				l.Value = unescapeShellDouble(l.Value)
			}
		}
	}
}

func unescapeShellDouble(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '\\', '"', '$', '`':
				b.WriteByte(s[i+1])
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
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
	if f.QuoteSpaces && needsShellQuote(value) {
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
	if f.QuoteSpaces {
		// /etc/default/grub is sourced by shell scripts. Quote values that
		// could be interpreted as shell syntax (spaces, redirections, $,
		// backticks, …) so menu titles and submenu expressions stay literal.
		return l.Prefix + l.Key + l.Sep + quoteShellValue(l.Value, l.Quote)
	}
	v, q := l.Value, l.Quote
	if q != 0 {
		v = string(q) + strings.ReplaceAll(v, string(q), `\`+string(q)) + string(q)
	}
	return l.Prefix + l.Key + l.Sep + v
}

func needsShellQuote(v string) bool {
	for i := 0; i < len(v); i++ {
		c := v[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') {
			continue
		}
		switch c {
		case '_', '@', '%', '+', '=', ':', ',', '.', '/', '-':
			continue
		}
		return true
	}
	return false
}

func quoteShellValue(v string, q byte) string {
	if q == '\'' && strings.ContainsRune(v, '\'') {
		q = '"'
	}
	if q == 0 && needsShellQuote(v) {
		q = '"'
	}
	switch q {
	case '\'':
		return "'" + v + "'"
	case '"':
		var b strings.Builder
		b.WriteByte('"')
		for i := 0; i < len(v); i++ {
			switch v[i] {
			case '\\', '"', '$', '`':
				b.WriteByte('\\')
			}
			b.WriteByte(v[i])
		}
		b.WriteByte('"')
		return b.String()
	default:
		return v
	}
}

// SaveWithBackup writes content to path atomically (temp file + rename),
// keeping the previous file at path+".dmboot.bak". It is a convenience
// wrapper for single-shot saves; the UI uses SaveWithBackupUnique so that
// repeated saves and undo keep independent backups.
func SaveWithBackup(path, content string) error {
	_, _, err := saveWithBackup(path, content, false)
	return err
}

// SaveWithBackupUnique saves content atomically and returns a fresh backup
// path holding the previous file (or "" when the file was newly created).
// changed is false when an existing file already matches content; no file
// or backup is touched in that case. Each changed save gets its own backup,
// so a sequence of saves can be undone step by step.
func SaveWithBackupUnique(path, content string) (backup string, changed bool, err error) {
	return saveWithBackup(path, content, true)
}

func saveWithBackup(path, content string, unique bool) (string, bool, error) {
	mode := os.FileMode(0o644)
	var old []byte
	existed := false
	if data, err := os.ReadFile(path); err == nil {
		existed = true
		old = data
		if st, statErr := os.Stat(path); statErr == nil {
			mode = st.Mode().Perm()
		}
	} else if !os.IsNotExist(err) {
		// Do not treat an existing but unreadable file as new: saving over
		// it with an empty backup would make undo delete the original.
		return "", false, err
	}
	same := existed && string(old) == content
	if unique && same {
		return "", false, nil
	}
	backup := ""
	if existed {
		if unique {
			backup = nextBackupPath(path)
			if err := writeFileAtomic(backup, old, mode); err != nil {
				return "", false, fmt.Errorf(i18n.T("failed to create backup: %w"), err)
			}
		} else {
			bak := path + ".dmboot.bak"
			if same {
				// A no-op save still needs a backup if none existed so that
				// undo restores the existing file instead of deleting it.
				if _, statErr := os.Stat(bak); os.IsNotExist(statErr) {
					if err := writeFileAtomic(bak, old, mode); err != nil {
						return "", false, fmt.Errorf(i18n.T("failed to create backup: %w"), err)
					}
				}
				return bak, false, nil
			}
			if err := writeFileAtomic(bak, old, mode); err != nil {
				return "", false, fmt.Errorf(i18n.T("failed to create backup: %w"), err)
			}
			backup = bak
		}
	}
	if same {
		return backup, false, nil
	}
	if err := writeFileAtomic(path, []byte(content), mode); err != nil {
		if backup != "" {
			_ = os.Remove(backup)
		}
		return "", false, err
	}
	return backup, true, nil
}

func nextBackupPath(path string) string {
	base := path + ".dmboot.bak"
	if _, err := os.Lstat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; ; i++ {
		p := fmt.Sprintf("%s.%d", base, i)
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
	}
}

// Restore reverts the effect of a previous SaveWithBackup using the default
// backup path.
func Restore(path string) error {
	return RestoreFrom(path, path+".dmboot.bak")
}

// RestoreFrom reverts the file at path to backup. An empty backup means the
// file was newly created, so it is removed. A missing non-empty backup is an
// error (never delete the live file just because its backup disappeared). A
// consumed backup is deleted so repeated undo walks back through the save
// history.
func RestoreFrom(path, backup string) error {
	if backup == "" {
		return removeFileIfExists(path)
	}
	bak, err := os.ReadFile(backup)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if st, statErr := os.Stat(path); statErr == nil {
		mode = st.Mode().Perm()
	} else if st, statErr := os.Stat(backup); statErr == nil {
		mode = st.Mode().Perm()
	}
	if err := writeFileAtomic(path, bak, mode); err != nil {
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func removeFileIfExists(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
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
	// Some filesystems (vfat on an ESP) do not support chmod; the temp
	// file's usable permissions are already adequate there.
	_ = os.Chmod(tmpName, mode)
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
