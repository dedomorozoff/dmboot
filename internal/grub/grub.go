// Package grub edits /etc/default/grub and regenerates the main
// GRUB configuration.
package grub

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"dmboot/internal/i18n"
	"dmboot/internal/kvfile"
)

const (
	DefaultConf = "/etc/default/grub"
	DefaultCfg  = "/boot/grub/grub.cfg"
	DefaultCfg2 = "/boot/grub2/grub.cfg"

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

// Apply regenerates the main configuration file with grub-mkconfig (or
// grub2-mkconfig / update-grub on distros that name it differently).
// Needs root.
func lookupPath(names ...string) string {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func Apply(cfgPath string) error {
	var cmd *exec.Cmd
	if path := lookupPath("grub-mkconfig", "grub2-mkconfig"); path != "" {
		cmd = exec.Command(path, "-o", cfgPath)
	}
	if cmd == nil && (cfgPath == DefaultCfg || cfgPath == DefaultCfg2) {
		if path := lookupPath("update-grub", "update-grub2"); path != "" {
			cmd = exec.Command(path)
		}
	}
	if cmd == nil {
		return errors.New(i18n.T("grub-mkconfig not found in PATH"))
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := []rune(strings.TrimSpace(string(out)))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return fmt.Errorf("%s: %s", filepath.Base(cmd.Path), string(msg))
	}
	return nil
}

// MenuEntry is a boot menu entry parsed from grub.cfg.
type MenuEntry struct {
	Title string
	ID    string
	// Value is the GRUB_DEFAULT expression selecting this entry, including
	// any submenu path (e.g. "Advanced options>Ubuntu, with Linux ...").
	Value string
}

var (
	reMenuLine = regexp.MustCompile(`^(menuentry|submenu)\s+(?:'([^']*)'|"([^"]*)")`)
	reEntryID  = regexp.MustCompile(`(?:\$menuentry_id_option|--id)\s+(?:'([^']*)'|"([^"]*)")`)
)

func parseMenuLine(line string) (kind, title string, ok bool) {
	m := reMenuLine.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	title = m[2]
	if title == "" {
		title = m[3]
	}
	return m[1], title, true
}

func parseEntryID(line string) string {
	im := reEntryID.FindStringSubmatch(line)
	if im == nil {
		return ""
	}
	if im[1] != "" {
		return im[1]
	}
	return im[2]
}

// ParseMenuEntriesText extracts menuentry titles, ids and GRUB_DEFAULT
// values from the text of grub.cfg (best-effort). Submenu context is
// tracked so nested entries get a "submenu>entry" value.
func ParseMenuEntriesText(text string) []MenuEntry {
	type block struct {
		submenu   bool
		title, id string
	}
	var stack []block
	var out []MenuEntry
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		if line == "}" {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if kind, title, ok := parseMenuLine(line); ok {
			id := parseEntryID(line)
			if kind == "submenu" {
				if strings.HasSuffix(line, "{") {
					stack = append(stack, block{submenu: true, title: title, id: id})
				}
				continue
			}
			var titles, ids []string
			allIDs := true
			for _, b := range stack {
				if !b.submenu {
					continue
				}
				titles = append(titles, b.title)
				if b.id == "" {
					allIDs = false
				} else {
					ids = append(ids, b.id)
				}
			}
			value := title
			switch {
			case len(titles) == 0:
				if id != "" {
					value = id
				}
			case id != "" && allIDs:
				ids = append(ids, id)
				value = strings.Join(ids, ">")
			default:
				titles = append(titles, title)
				value = strings.Join(titles, ">")
			}
			if title != "" {
				out = append(out, MenuEntry{Title: title, ID: id, Value: value})
			}
			if strings.HasSuffix(line, "{") {
				stack = append(stack, block{})
			}
			continue
		}
		if strings.HasSuffix(line, "{") {
			stack = append(stack, block{})
		}
	}
	return out
}

// ParseMenuEntries extracts menuentry titles/ids from grub.cfg (best-effort).
func ParseMenuEntries(cfgPath string) ([]MenuEntry, error) {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	return ParseMenuEntriesText(string(b)), nil
}
