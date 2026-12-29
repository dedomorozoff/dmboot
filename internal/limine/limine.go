// Package limine works with the Limine bootloader configuration
// (limine.conf, as installed by CachyOS).
package limine

import (
	"os"
	"strings"

	"dmboot/internal/kvfile"
)

// DefaultConf is where CachyOS installs the Limine menu config.
const DefaultConf = "/boot/limine.conf"

// ConfigPath picks limine.conf based on a detected loader path: a .conf
// path is used directly, otherwise the first existing common location is
// chosen, falling back to the CachyOS default.
func ConfigPath(detected string) string {
	if strings.HasSuffix(detected, ".conf") {
		return detected
	}
	for _, p := range []string{DefaultConf, "/boot/limine/limine.conf", "/limine.conf"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return DefaultConf
}

// Load parses limine.conf. A missing file yields an empty in-memory
// config, so saving creates it.
func Load(path string) *kvfile.File {
	f, err := kvfile.Load(path, ": ", false, false)
	if err != nil {
		return kvfile.New(path, ": ", false, false)
	}
	return f
}
