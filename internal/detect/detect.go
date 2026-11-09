// Package detect inspects block devices and installed bootloaders.
package detect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"dmboot/internal/i18n"
)

// Part is one block device as reported by lsblk.
type Part struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	FSType      string   `json:"fstype"`
	PartType    string   `json:"parttypename"`
	Size        string   `json:"size"`
	PartN       int      `json:"partn"`
	Parent      string   `json:"pkname"`
	MountPoints []string `json:"mountpoints"`
	Children    []Part   `json:"children"`
}

// DiskPath returns the parent disk device, e.g. /dev/nvme0n1.
func (p Part) DiskPath() string {
	if p.Parent == "" {
		return ""
	}
	return "/dev/" + p.Parent
}

// Loader is an installed bootloader found on disk.
type Loader struct {
	Kind string // grub, grub-config, systemd-boot, limine, refind, windows, freebsd, openbsd, netbsd
	Path string
	ESP  string // mountpoint of the ESP the file was found on ("" for grub on root)
}

// BSDPart is a detected BSD partition.
type BSDPart struct {
	Path     string
	FSType   string
	PartType string
	Size     string
}

// Report is the result of a full system scan.
type Report struct {
	ESPs     []string // mountpoints of EFI System Partitions
	ESPParts []Part   // partition devices backing ESPs (for efibootmgr -d/-p)
	Loaders  []Loader
	HasWin   bool
	BSDParts []BSDPart
	Disks    []Part
}

// Scan collects everything dmboot needs for its dashboards.
func Scan() (*Report, error) {
	rep := &Report{}
	disks, err := lsblk()
	if err != nil {
		return nil, err
	}
	rep.Disks = disks

	walk(disks, func(p Part) {
		// EFI System Partition.
		if strings.Contains(strings.ToLower(p.PartType), "efi") {
			rep.ESPParts = append(rep.ESPParts, p)
			for _, mp := range p.MountPoints {
				if mp != "" {
					rep.ESPs = append(rep.ESPs, mp)
				}
			}
		}
		// BSD partitions (FreeBSD/OpenBSD/NetBSD disklabels, UFS).
		pt := strings.ToLower(p.PartType)
		fs := strings.ToLower(p.FSType)
		if strings.Contains(pt, "bsd") || fs == "ufs" {
			rep.BSDParts = append(rep.BSDParts, BSDPart{
				Path: p.Path, FSType: p.FSType, PartType: p.PartType, Size: p.Size,
			})
		}
	})

	// ESP may be unmounted right now; probe the usual suspects anyway.
	probed := append([]string{}, rep.ESPs...)
	for _, c := range []string{"/efi", "/boot/efi", "/boot", "/esp"} {
		if dirExists(c) && !contains(probed, c) {
			probed = append(probed, c)
		}
	}
	for _, esp := range probed {
		probeESP(rep, esp)
	}

	// GRUB installed on the root filesystem.
	if dirExists("/boot/grub") {
		rep.Loaders = append(rep.Loaders, Loader{Kind: "grub", Path: "/boot/grub"})
	}
	if fileExists("/etc/default/grub") {
		rep.Loaders = append(rep.Loaders, Loader{Kind: "grub-config", Path: "/etc/default/grub"})
	}
	return rep, nil
}

func lsblk() ([]Part, error) {
	out, err := exec.Command("lsblk", "--json",
		"-o", "NAME,PATH,FSTYPE,PARTTYPENAME,SIZE,MOUNTPOINTS,PARTN,PKNAME").Output()
	if err != nil {
		return nil, err
	}
	return parseLsblk(out)
}

func parseLsblk(data []byte) ([]Part, error) {
	var parsed struct {
		BlockDevices []Part `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	return parsed.BlockDevices, nil
}

func walk(parts []Part, fn func(Part)) {
	for _, p := range parts {
		fn(p)
		walk(p.Children, fn)
	}
}

// probeESP looks for bootloader files inside a mounted ESP.
func probeESP(rep *Report, esp string) {
	probes := []struct {
		kind string
		rels []string
	}{
		{"systemd-boot", []string{"loader/loader.conf", "EFI/systemd/systemd-bootx64.efi"}},
		{"limine", []string{"limine.conf", "EFI/BOOT/LIMINE.EFI", "EFI/limine/limine.efi"}},
		{"refind", []string{"EFI/refind/refind.conf", "EFI/refind/refind_x64.efi"}},
		{"windows", []string{"EFI/Microsoft/Bootmgfw.efi", "EFI/Microsoft/Boot/bootmgfw.efi"}},
		{"freebsd", []string{"EFI/freebsd/Loader.efi", "EFI/freebsd/BOOTX64.EFI"}},
		{"openbsd", []string{"EFI/openbsd/BOOTX64.EFI"}},
		{"netbsd", []string{"EFI/netbsd/BOOTX64.EFI"}},
		{"grub", []string{"EFI/GRUB/grubx64.efi", "EFI/grub/grubx64.efi"}},
	}
	for _, pr := range probes {
		for _, rel := range pr.rels {
			p := filepath.Join(esp, rel)
			if fileExists(p) {
				rep.Loaders = append(rep.Loaders, Loader{Kind: pr.kind, Path: p, ESP: esp})
				if pr.kind == "windows" {
					rep.HasWin = true
				}
				break
			}
		}
	}
}

// OSProbe is one OS found by os-prober.
type OSProbe struct {
	Device string // e.g. /dev/nvme0n1p1@/EFI/Microsoft/Boot/Bootmgfw.efi
	Long   string
	Short  string
	Kind   string // efi, chain, linux, macos…
}

// OSProber runs os-prober and parses its output. May need root to mount
// foreign filesystems; can take a while.
func OSProber() ([]OSProbe, error) {
	if _, err := exec.LookPath("os-prober"); err != nil {
		return nil, errors.New(i18n.T("os-prober not found in PATH"))
	}
	out, err := exec.Command("os-prober").Output()
	probes := parseProbes(out)
	if err != nil && len(probes) == 0 {
		return nil, fmt.Errorf("os-prober: %w", err)
	}
	return probes, nil
}

func parseProbes(data []byte) []OSProbe {
	var out []OSProbe
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 4)
		if len(parts) != 4 || parts[0] == "" {
			continue
		}
		out = append(out, OSProbe{
			Device: parts[0], Long: parts[1], Short: parts[2], Kind: parts[3],
		})
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
