// Package freebsd works with the FreeBSD boot loader (loader.conf).
package freebsd

import (
	"os"
	"path/filepath"
	"strings"

	"dmboot/internal/kvfile"
)

const (
	KeyAutobootDelay = "autoboot_delay"
	KeyDefaultKernel = "kernel"
)

// InferRoot returns a plausible FreeBSD root path for a detected loader path.
// loader.conf lives at <root>/boot/loader.conf.
func InferRoot(path string) string {
	if strings.HasSuffix(path, "/boot/loader.conf") {
		return filepath.Dir(filepath.Dir(path))
	}
	if strings.HasSuffix(path, "loader.conf") {
		return filepath.Dir(filepath.Dir(path))
	}
	return ""
}

// LoadConf loads loader.conf if present, otherwise returns a new file bound to
// <root>/boot/loader.conf so it can be created on save.
func LoadConf(path string) *kvfile.File {
	if path == "" {
		return kvfile.New("", "=", false, false)
	}
	f, err := kvfile.Load(path, "=", false, false)
	if err != nil {
		return kvfile.New(path, "=", false, false)
	}
	return f
}

// ReadEntries lists kernel candidates from loader.conf "kernel" and
// /boot/kernel directories (best-effort, simple).
func ReadEntries(root string) []Entry {
	var out []Entry
	conf := filepath.Join(root, "boot", "loader.conf")
	if b, err := os.ReadFile(conf); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") || !strings.HasPrefix(line, KeyDefaultKernel+"=") {
				continue
			}
			v := strings.Trim(strings.TrimPrefix(line, KeyDefaultKernel+"="), "\"'")
			out = append(out, Entry{Name: v, Kind: "kernel", Source: conf})
		}
	}
	kdir := filepath.Join(root, "boot", "kernel")
	fis, err := os.ReadDir(kdir)
	if err == nil {
		for _, fi := range fis {
			if fi.IsDir() || !strings.HasPrefix(fi.Name(), "kernel") {
				continue
			}
			out = append(out, Entry{Name: fi.Name(), Kind: "kernel", Source: kdir})
		}
	}
	return out
}

type Entry struct {
	Name   string
	Kind   string
	Source string
}
