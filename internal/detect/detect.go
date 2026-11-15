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
	PartTypeID  string   `json:"parttypeid"`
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
	Kind        string // grub, grub-config, systemd-boot, limine, refind, windows, freebsd, openbsd, netbsd
	Path        string
	ESP         string   // mountpoint of the ESP the file was found on ("" for grub on root)
	MenuTitles  []string // pre-parsed menu entry titles (for scanned/external configs)
	ConfigText  string   // pre-read config text when source may be unmounted
	DefaultHint string   // current default setting (e.g. GRUB_DEFAULT value)
	SourceDev   string   // device path of partition this was scanned from (e.g. /dev/sdb1)
}

// BSDPart is a detected BSD partition.
type BSDPart struct {
	Path       string
	FSType     string
	PartType   string
	PartTypeID string
	Size       string
	OS         string // "freebsd", "openbsd", "netbsd"
}

// Report is the result of a full system scan.
type Report struct {
	ESPs      []string // mountpoints of EFI System Partitions
	ESPParts  []Part   // partition devices backing ESPs (for efibootmgr -d/-p)
	Loaders   []Loader
	HasWin    bool
	BSDParts  []BSDPart
	Disks     []Part
	BootParts []Part // unmounted partitions that may contain boot configs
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
		ptid := strings.ToLower(p.PartTypeID)
		if strings.Contains(pt, "bsd") || fs == "ufs" ||
			strings.Contains(ptid, "516e7cb") || strings.Contains(ptid, "freebsd") ||
			strings.Contains(ptid, "free-openbsd") || strings.Contains(ptid, "free-netbsd") ||
			strings.Contains(ptid, "netbsd") || strings.Contains(ptid, "openbsd") {
			rep.BSDParts = append(rep.BSDParts, BSDPart{
				Path:       p.Path,
				FSType:     p.FSType,
				PartType:   p.PartType,
				PartTypeID: p.PartTypeID,
				Size:       p.Size,
				OS:         bsdOSName(p.PartTypeID, p.FSType),
			})
		}
		// unmounted partitions that may contain bootloader configs (other OSes)
		if p.Path != "" && p.FSType != "" && !hasMount(p) && isBootCandidate(p) {
			rep.BootParts = append(rep.BootParts, p)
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
		"-o", "NAME,PATH,FSTYPE,PARTTYPENAME,PARTTYPEID,SIZE,MOUNTPOINTS,PARTN,PKNAME").Output()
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

func hasMount(p Part) bool {
	for _, mp := range p.MountPoints {
		if mp != "" {
			return true
		}
	}
	return false
}

func isBootCandidate(p Part) bool {
	fs := strings.ToLower(p.FSType)
	pt := strings.ToLower(p.PartType)
	ptid := strings.ToLower(p.PartTypeID)
	if fs == "swap" || fs == "" || fs == "crypto_luks" || fs == "lvm2_member" {
		return false
	}
	switch fs {
	case "ext4", "ext3", "ext2", "xfs", "btrfs", "f2fs", "vfat", "ntfs", "ufs", "zfs":
		return true
	}
	if strings.Contains(pt, "efi") || strings.Contains(pt, "linux") ||
		strings.Contains(pt, "bsd") || strings.Contains(ptid, "freebsd") ||
		strings.Contains(ptid, "netbsd") || strings.Contains(ptid, "openbsd") {
		return true
	}
	return false
}

func bsdOSName(ptid, fs string) string {
	s := strings.ToLower(ptid + " " + fs)
	switch {
	case strings.Contains(s, "freebsd") || strings.Contains(s, "freebsd-ufs") || strings.Contains(s, "516e7cb"):
		return "freebsd"
	case strings.Contains(s, "openbsd"):
		return "openbsd"
	case strings.Contains(s, "netbsd"):
		return "netbsd"
	}
	return ""
}

// ProbeRoot looks for bootloader configs inside a mounted filesystem root
// (e.g. another OS partition mounted at /mnt/ubuntu).
func ProbeRoot(root string) []Loader {
	var loaders []Loader
	checks := []struct {
		kind string
		rels []string
	}{
		{"grub-config", []string{"boot/grub/grub.cfg", "grub/grub.cfg", "boot/grub2/grub.cfg", "grub2/grub.cfg"}},
		{"limine", []string{"boot/limine.conf", "limine.conf"}},
		{"systemd-boot", []string{"boot/loader/loader.conf", "loader/loader.conf"}},
		{"freebsd", []string{"boot/loader.conf"}},
	}
	seenPath := map[string]bool{}
	add := func(kind, p string) {
		if seenPath[p] {
			return
		}
		seenPath[p] = true
		l := Loader{Kind: kind, Path: p, ESP: root}
		if b, err := os.ReadFile(p); err == nil {
			l.ConfigText = string(b)
			if kind == "grub-config" || strings.HasSuffix(p, "grub.cfg") {
				l.MenuTitles = parseGrubMenuTitles(l.ConfigText)
				l.DefaultHint = readGrubDefaultHint(root)
			}
		}
		loaders = append(loaders, l)
	}
	for _, c := range checks {
		for _, rel := range c.rels {
			p := filepath.Join(root, rel)
			if fileExists(p) {
				add(c.kind, p)
				break
			}
		}
	}
	espProbes := []struct {
		kind string
		rels []string
	}{
		{"grub", []string{"EFI/GRUB/grubx64.efi", "EFI/grub/grubx64.efi", "EFI/ubuntu/grubx64.efi"}},
		{"systemd-boot", []string{"loader/loader.conf", "EFI/systemd/systemd-bootx64.efi"}},
		{"limine", []string{"limine.conf", "EFI/BOOT/LIMINE.EFI", "EFI/limine/limine.efi"}},
		{"windows", []string{"EFI/Microsoft/Bootmgfw.efi"}},
		{"freebsd", []string{"boot/loader.conf", "boot/kernel/kernel", "boot/defaults/loader.conf"}},
	}
	for _, pr := range espProbes {
		for _, rel := range pr.rels {
			p := filepath.Join(root, rel)
			if fileExists(p) {
				add(pr.kind, p)
				break
			}
		}
	}
	return loaders
}

func parseGrubMenuTitles(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "menuentry ") {
			continue
		}
		rest := strings.TrimPrefix(line, "menuentry ")
		var title string
		if strings.HasPrefix(rest, "'") {
			if i := strings.Index(rest[1:], "'"); i >= 0 {
				title = rest[1 : 1+i]
			}
		} else if strings.HasPrefix(rest, "\"") {
			if i := strings.Index(rest[1:], "\""); i >= 0 {
				title = rest[1 : 1+i]
			}
		}
		if title != "" {
			out = append(out, title)
		}
	}
	return out
}

func readGrubDefaultHint(root string) string {
	for _, p := range []string{
		filepath.Join(root, "etc", "default", "grub"),
		filepath.Join(root, "boot", "grub", "grubenv"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "GRUB_DEFAULT=") {
				v := strings.TrimPrefix(line, "GRUB_DEFAULT=")
				v = strings.Trim(v, "\"'")
				return v
			}
			if strings.HasPrefix(line, "saved_entry=") {
				v := strings.TrimPrefix(line, "saved_entry=")
				v = strings.Trim(v, "\"'")
				if v != "" {
					return v
				}
			}
		}
	}
	return ""
}
