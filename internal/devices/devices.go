// Package devices persists the list of user-selected/scanned boot devices.
package devices

import (
	"encoding/json"
	"os"
	"path/filepath"

	"dmboot/internal/detect"
)

// Record is a device path saved between runs.
type Record struct {
	Path string `json:"path"`
}

// Path returns the state file location (root-owned dir when run as root).
func Path() string {
	if p := os.Getenv("DMBOOT_DEVICES_FILE"); p != "" {
		return p
	}
	if os.Geteuid() == 0 {
		return "/var/lib/dmboot/devices.json"
	}
	home, err := os.UserHomeDir()
	if err == nil {
		return filepath.Join(home, ".local", "state", "dmboot", "devices.json")
	}
	return "dmboot-devices.json"
}

// Load reads saved device paths.
func Load() []string {
	b, err := os.ReadFile(Path())
	if err != nil {
		return nil
	}
	var recs []Record
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil
	}
	var out []string
	for _, r := range recs {
		if r.Path != "" {
			out = append(out, r.Path)
		}
	}
	return out
}

// Save stores device paths, replacing the previous list.
func Save(paths []string) error {
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return err
	}
	recs := make([]Record, 0, len(paths))
	for _, p := range paths {
		recs = append(recs, Record{Path: p})
	}
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(Path(), b, 0o644)
}

// Add appends path when missing and saves.
func Add(path string) {
	if path == "" {
		return
	}
	paths := Load()
	for _, p := range paths {
		if p == path {
			return
		}
	}
	_ = Save(append(paths, path))
}

// PartFromScan builds a detect.Part for a saved path using lsblk info when available.
func PartFromScan(scan *detect.Report, path string) detect.Part {
	if scan != nil {
		for _, p := range scan.Disks {
			if p.Path == path {
				return p
			}
			for _, c := range p.Children {
				if c.Path == path {
					return c
				}
			}
		}
		for _, p := range scan.BootParts {
			if p.Path == path {
				return p
			}
		}
	}
	return detect.Part{Path: path, FSType: "", PartType: ""}
}
