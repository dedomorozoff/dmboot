// Package sdboot works with systemd-boot: loader.conf and the list of
// boot entries on the ESP.
package sdboot

import (
	"os"
	"path/filepath"
	"strings"

	"dmboot/internal/kvfile"
)

// InferESP returns the ESP root for a detected systemd-boot path
// (either .../loader/loader.conf or .../EFI/systemd/systemd-bootx64.efi).
func InferESP(path string) string {
	if strings.HasSuffix(path, "/loader/loader.conf") {
		return filepath.Dir(filepath.Dir(path))
	}
	if strings.Contains(path, "/EFI/systemd/") {
		return filepath.Dir(filepath.Dir(filepath.Dir(path)))
	}
	return ""
}

// LoaderConfPath returns the loader.conf path inside the ESP.
func LoaderConfPath(esp string) string {
	return filepath.Join(esp, "loader", "loader.conf")
}

// Load parses loader.conf. A missing file yields an empty in-memory
// config, so saving creates it.
func Load(confPath string) *kvfile.File {
	f, err := kvfile.Load(confPath, " ", false, false)
	if err != nil {
		return kvfile.New(confPath, " ", false, false)
	}
	return f
}

// Entry is one systemd-boot boot entry (loader/entries/*.conf).
type Entry struct {
	Title   string
	Linux   string
	EFI     string
	Options string
	Initrd  []string
	Path    string
}

// ReadEntries parses all entry files on the given ESP.
func ReadEntries(esp string) ([]Entry, error) {
	dir := filepath.Join(esp, "loader", "entries")
	fis, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, fi := range fis {
		if fi.IsDir() || !strings.HasSuffix(fi.Name(), ".conf") {
			continue
		}
		p := filepath.Join(dir, fi.Name())
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		e := Entry{Path: p}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			idx := strings.IndexAny(line, " \t")
			if idx < 0 {
				continue
			}
			key := strings.TrimSpace(line[:idx])
			val := strings.TrimSpace(line[idx+1:])
			switch key {
			case "title":
				e.Title = val
			case "linux":
				e.Linux = val
			case "efi":
				e.EFI = val
			case "options":
				e.Options = val
			case "initrd":
				e.Initrd = append(e.Initrd, val)
			}
		}
		out = append(out, e)
	}
	return out, nil
}
