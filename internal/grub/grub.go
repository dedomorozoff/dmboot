// Package grub edits /etc/default/grub and regenerates the main
// GRUB configuration.
package grub

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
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

// MenuEntry is a boot menu entry parsed from grub.cfg.
type MenuEntry struct {
	Title string
	ID    string
}

// ParseMenuEntries extracts menuentry titles/ids from grub.cfg (best-effort).
func ParseMenuEntries(cfgPath string) ([]MenuEntry, error) {
	f, err := os.Open(cfgPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	reQuoted := regexp.MustCompile(`^\s*menuentry\s+(['"])(.*?)\1`)
	reID := regexp.MustCompile(`--id\s+(['"])(.*?)\1`)
	var out []MenuEntry
	sc := bufio.NewScanner(f)
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		m := reQuoted.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		title := m[2]
		id := ""
		if im := reID.FindStringSubmatch(line); im != nil {
			id = im[2]
		}
		out = append(out, MenuEntry{Title: title, ID: id})
	}
	return out, sc.Err()
}
