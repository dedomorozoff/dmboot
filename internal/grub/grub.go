// Package grub edits /etc/default/grub and regenerates the main
// GRUB configuration.
package grub

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"dmboot/internal/i18n"
	"dmboot/internal/kvfile"
)

const (
	DefaultConf = "/etc/default/grub"
	DefaultCfg  = "/boot/grub/grub.cfg"

	KeyTimeout  = "GRUB_TIMEOUT"
	KeyDefault  = "GRUB_DEFAULT"
	KeyStyle    = "GRUB_TIMEOUT_STYLE"
	KeyOSProber = "GRUB_DISABLE_OS_PROBER"
)

// Load parses /etc/default/grub. A missing file yields an error — GRUB
// without that file is not configurable.
func Load(path string) (*kvfile.File, error) {
	return kvfile.Load(path, "=", true, true)
}

// Apply regenerates the main configuration file with grub-mkconfig.
// Needs root.
func Apply(cfgPath string) error {
	if _, err := os.Stat(cfgPath); err != nil {
		return fmt.Errorf(i18n.T("%s not found: %w"), cfgPath, err)
	}
	out, err := exec.Command("grub-mkconfig", "-o", cfgPath).CombinedOutput()
	if err != nil {
		msg := string(out)
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return fmt.Errorf("grub-mkconfig: %s", strings.TrimSpace(msg))
	}
	return nil
}
