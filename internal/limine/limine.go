// Package limine works with the Limine bootloader configuration
// (limine.conf, as installed by CachyOS).
package limine

import (
	"strings"

	"dmboot/internal/kvfile"
)

// DefaultConf is where CachyOS installs the Limine menu config.
const DefaultConf = "/boot/limine.conf"

// ConfigPath picks limine.conf based on a detected loader path:
// a .conf path is used directly, otherwise the CachyOS default.
func ConfigPath(detected string) string {
	if strings.HasSuffix(detected, ".conf") {
		return detected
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
