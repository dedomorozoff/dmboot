// Package detect inspects block devices and installed bootloaders.
package detect

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"dmboot/internal/freebsd"
	"dmboot/internal/grub"
	"dmboot/internal/i18n"
	"dmboot/internal/sdboot"
)

// Part is one block device as reported by lsblk.
type Part struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	FSType      string   `json:"fstype"`
	PartType    string   `json:"parttypename"`
	PartTypeID  string   `json:"parttype"`
	Size        string   `json:"size"`
	PartN       int      `json:"partn"`
	Parent      string   `json:"pkname"`
	MountPoints []string `json:"mountpoints"`
	Children    []Part   `json:"children"`
}

// UnmarshalJSON accepts both modern lsblk output (PATH, PARTTYPE,
// MOUNTPOINTS array) and older util-linux variants (no PATH, MOUNTPOINT
// as a single string or null).
func (p *Part) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name        string          `json:"name"`
		Path        string          `json:"path"`
		KName       string          `json:"kname"`
		FSType      string          `json:"fstype"`
		PartType    string          `json:"parttypename"`
		PartTypeID  string          `json:"parttype"`
		Size        string          `json:"size"`
		PartN       int             `json:"partn"`
		Parent      string          `json:"pkname"`
		MountPoints json.RawMessage `json:"mountpoints"`
		MountPoint  *string         `json:"mountpoint"`
		Children    []Part          `json:"children"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.Name = raw.Name
	p.Path = raw.Path
	if p.Path == "" {
		name := raw.KName
		if name == "" {
			name = raw.Name
		}
		if name != "" {
			if strings.HasPrefix(name, "/") {
				p.Path = name
			} else {
				p.Path = "/dev/" + name
			}
		}
	}
	p.FSType = raw.FSType
	p.PartType = raw.PartType
	p.PartTypeID = raw.PartTypeID
	p.Size = raw.Size
	p.PartN = raw.PartN
	p.Parent = raw.Parent
	p.Children = raw.Children
	p.MountPoints = nil
	if len(raw.MountPoints) > 0 && string(raw.MountPoints) != "null" {
		var mps []*string
		if err := json.Unmarshal(raw.MountPoints, &mps); err == nil {
			for _, mp := range mps {
				if mp != nil && *mp != "" {
					p.MountPoints = append(p.MountPoints, *mp)
				}
			}
		}
	}
	if len(p.MountPoints) == 0 && raw.MountPoint != nil && *raw.MountPoint != "" {
		p.MountPoints = append(p.MountPoints, *raw.MountPoint)
	}
	return nil
}

// DiskPath returns the parent disk device, e.g. /dev/nvme0n1.
func (p Part) DiskPath() string {
	if p.Parent == "" {
		return ""
	}
	return "/dev/" + p.Parent
}

// EntrySnapshot is a boot menu entry captured while a scanned device was
// still mounted (systemd-boot / FreeBSD entries).
type EntrySnapshot struct {
	Title string
	Path  string
	Linux string
	EFI   string
}

// Loader is an installed bootloader found on disk.
type Loader struct {
	Kind        string // grub, grub-config, systemd-boot, limine, refind, windows, freebsd, openbsd, netbsd
	Path        string
	ESP         string          // mountpoint of the ESP the file was found on ("" for grub on root)
	Rel         string          // config path relative to the scanned partition root (external scans)
	MenuTitles  []string        // pre-parsed menu entry titles (for scanned/external configs)
	MenuValues  []string        // matching GRUB_DEFAULT expressions for MenuTitles
	Entries     []EntrySnapshot // pre-parsed boot entries captured during a device scan
	ConfigText  string          // pre-read config text when source may be unmounted
	DefaultHint string          // current default setting (e.g. GRUB_DEFAULT value)
	SourceDev   string          // device path of partition this was scanned from (e.g. /dev/sdb1)
	CanWrite    bool            // external config has what is needed to update it in place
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
	disks, err := blockDevices()
	if err != nil {
		return nil, err
	}
	rep.Disks = disks

	walk(disks, func(p Part) {
		// EFI System Partition.
		if isESP(p) {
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
				OS:         bsdOSName(p.PartTypeID+" "+p.PartType, p.FSType),
			})
		}
		// unmounted partitions that may contain bootloader configs (other OSes)
		if bootPartCandidate(p) {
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

	// GRUB installed on the root filesystem (Debian/Ubuntu and Fedora/RHEL).
	grubHint := readGrubDefaultHint("/")
	for _, dir := range []string{"/boot/grub", "/boot/grub2"} {
		if dirExists(dir) {
			rep.Loaders = append(rep.Loaders, Loader{Kind: "grub", Path: dir, DefaultHint: grubHint})
		}
	}
	if fileExists("/etc/default/grub") {
		rep.Loaders = append(rep.Loaders, Loader{Kind: "grub-config", Path: "/etc/default/grub", DefaultHint: grubHint})
	}
	return rep, nil
}

func isESP(p Part) bool {
	pt := strings.ToLower(p.PartType)
	ptid := strings.ToLower(p.PartTypeID)
	return strings.Contains(pt, "efi") ||
		ptid == "c12a7328-f81f-11d2-ba4b-00a0c93ec93b" ||
		ptid == "0xef"
}

// blockDevices enumerates disks natively through sysfs and only falls back
// to lsblk when sysfs is unavailable or lacks metadata (e.g. no udev db).
func blockDevices() ([]Part, error) {
	disks, sysErr := scanSysfsBlock()
	if sysErr == nil && len(disks) > 0 {
		if needsEnrich(disks) {
			if ls, err := scanLsblk(); err == nil {
				mergeParts(disks, ls)
			}
		}
		return disks, nil
	}
	ls, lsErr := scanLsblk()
	if lsErr == nil && len(ls) > 0 {
		return ls, nil
	}
	if sysErr != nil && lsErr != nil {
		return nil, fmt.Errorf("%v; %w", sysErr, lsErr)
	}
	if sysErr == nil {
		return disks, nil
	}
	return nil, lsErr
}

func needsEnrich(parts []Part) bool {
	need := false
	walk(parts, func(p Part) {
		if p.PartN > 0 && p.PartType == "" && p.PartTypeID == "" {
			need = true
		}
	})
	return need
}

func mergeParts(dst, src []Part) {
	byName := map[string]Part{}
	walk(src, func(p Part) { byName[p.Name] = p })
	var merge func([]Part)
	merge = func(list []Part) {
		for i := range list {
			p := &list[i]
			if s, ok := byName[p.Name]; ok {
				if p.Path == "" {
					p.Path = s.Path
				}
				if p.FSType == "" {
					p.FSType = s.FSType
				}
				if p.PartType == "" {
					p.PartType = s.PartType
				}
				if p.PartTypeID == "" {
					p.PartTypeID = s.PartTypeID
				}
				if p.Size == "" {
					p.Size = s.Size
				}
				if p.PartN == 0 {
					p.PartN = s.PartN
				}
				if p.Parent == "" {
					p.Parent = s.Parent
				}
				if len(p.MountPoints) == 0 {
					p.MountPoints = s.MountPoints
				}
			}
			merge(p.Children)
		}
	}
	merge(dst)
}

func scanLsblk() ([]Part, error) {
	// util-linux versions differ: MOUNTPOINTS appeared in 2.37 (older
	// releases only know MOUNTPOINT), PATH appeared in 2.38 (fallback to
	// KNAME/NAME), and partition type is PARTTYPE (not PARTTYPEID).
	columns := []string{
		"NAME,PATH,FSTYPE,PARTTYPENAME,PARTTYPE,SIZE,MOUNTPOINTS,PARTN,PKNAME",
		"NAME,PATH,FSTYPE,PARTTYPENAME,PARTTYPE,SIZE,MOUNTPOINT,PARTN,PKNAME",
		"NAME,KNAME,FSTYPE,PARTTYPENAME,PARTTYPE,SIZE,MOUNTPOINT,PARTN,PKNAME",
		"NAME,KNAME,FSTYPE,PARTTYPENAME,SIZE,MOUNTPOINT,PARTN,PKNAME",
		"NAME,FSTYPE,PARTTYPENAME,SIZE,MOUNTPOINT,PARTN,PKNAME",
		"NAME,FSTYPE,SIZE,MOUNTPOINT,PARTN,PKNAME",
		"NAME,FSTYPE,SIZE,MOUNTPOINT",
	}
	var lastErr error
	for _, cols := range columns {
		cmd := exec.Command("lsblk", "--json", "-o", cols)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			lastErr = err
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				lastErr = fmt.Errorf("lsblk: %s", msg)
			}
			continue
		}
		return parseLsblk(out)
	}
	return nil, lastErr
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
		{"limine", []string{"limine.conf", "limine/limine.conf", "EFI/BOOT/LIMINE.EFI", "EFI/limine/limine.efi"}},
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

func bootPartCandidate(p Part) bool {
	if p.Path == "" || hasMount(p) {
		return false
	}
	if p.FSType != "" {
		return isBootCandidate(p)
	}
	// Without udev/root we may not know the filesystem; fall back to the
	// partition type so unmounted OS partitions are still offered for scan.
	if p.PartN <= 0 {
		return false
	}
	pt := strings.ToLower(p.PartType)
	switch {
	case strings.Contains(pt, "extended"), strings.Contains(pt, "swap"),
		strings.Contains(pt, "empty"), strings.Contains(pt, "bios boot"),
		strings.Contains(pt, "reserved"), strings.Contains(pt, "recovery"):
		return false
	case pt == "", strings.Contains(pt, "linux"), strings.Contains(pt, "efi"),
		strings.Contains(pt, "microsoft"), strings.Contains(pt, "ntfs"),
		strings.Contains(pt, "windows"), strings.Contains(pt, "bsd"),
		strings.Contains(pt, "fat"):
		return true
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
// (e.g. another OS partition mounted at /mnt/ubuntu). Config contents and
// entry lists are captured while the caller still has the filesystem mounted.
func ProbeRoot(root string) []Loader {
	var loaders []Loader
	checks := []struct {
		kind string
		rels []string
	}{
		{"grub-config", []string{"boot/grub/grub.cfg", "grub/grub.cfg", "boot/grub2/grub.cfg", "grub2/grub.cfg"}},
		{"limine", []string{"boot/limine.conf", "boot/limine/limine.conf", "limine.conf"}},
		{"systemd-boot", []string{"boot/loader/loader.conf", "loader/loader.conf"}},
		{"freebsd", []string{"boot/loader.conf"}},
	}
	seenPath := map[string]bool{}
	add := func(kind, rel string) {
		p := filepath.Join(root, rel)
		if !fileExists(p) || seenPath[p] {
			return
		}
		seenPath[p] = true
		l := Loader{
			Kind: kind,
			Path: p,
			ESP:  root,
			Rel:  "/" + filepath.ToSlash(filepath.Clean(rel)),
		}
		// Only read files that are actually text configs. EFI binaries and
		// kernels may be many megabytes and are never edited as text.
		isConfig := strings.HasSuffix(rel, "grub.cfg") ||
			strings.HasSuffix(rel, "loader/loader.conf") ||
			(kind == "limine" && strings.HasSuffix(rel, ".conf")) ||
			(kind == "freebsd" && rel == "boot/loader.conf")
		if isConfig {
			if b, err := os.ReadFile(p); err == nil {
				l.ConfigText = string(b)
				switch {
				case kind == "grub-config" || strings.HasSuffix(rel, "grub.cfg"):
					for _, e := range grub.ParseMenuEntriesText(l.ConfigText) {
						l.MenuTitles = append(l.MenuTitles, e.Title)
						l.MenuValues = append(l.MenuValues, e.Value)
					}
					l.DefaultHint = readGrubDefaultHint(root)
				case kind == "systemd-boot" && strings.HasSuffix(rel, "loader/loader.conf"):
					l.CanWrite = true
				case kind == "limine" && strings.HasSuffix(rel, ".conf"):
					l.CanWrite = true
				case kind == "freebsd" && rel == "boot/loader.conf":
					l.CanWrite = true
				}
			}
		}
		loaders = append(loaders, l)
	}
	for _, c := range checks {
		for _, rel := range c.rels {
			if fileExists(filepath.Join(root, rel)) {
				add(c.kind, rel)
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
		{"limine", []string{"limine.conf", "limine/limine.conf", "EFI/BOOT/LIMINE.EFI", "EFI/limine/limine.efi"}},
		{"windows", []string{"EFI/Microsoft/Bootmgfw.efi", "EFI/Microsoft/Boot/bootmgfw.efi"}},
		{"freebsd", []string{"boot/loader.conf"}},
	}
	for _, pr := range espProbes {
		for _, rel := range pr.rels {
			if fileExists(filepath.Join(root, rel)) {
				add(pr.kind, rel)
				break
			}
		}
	}
	for i := range loaders {
		l := &loaders[i]
		switch {
		case l.Kind == "grub-config" && strings.HasSuffix(l.Rel, "grub.cfg"):
			// External GRUB apply edits /etc/default/grub and runs
			// grub-mkconfig inside a chroot, so that partition must be a
			// real OS root (config + shell), not just a separate /boot.
			l.CanWrite = fileExists(filepath.Join(root, "etc", "default", "grub")) && hasShell(root)
		case l.Kind == "systemd-boot" && strings.HasSuffix(l.Rel, "loader/loader.conf"):
			esp := strings.TrimSuffix(l.Path, "/loader/loader.conf")
			if entries, err := sdboot.ReadEntries(esp); err == nil {
				for _, e := range entries {
					l.Entries = append(l.Entries, EntrySnapshot{
						Title: e.Title, Path: e.Path, Linux: e.Linux, EFI: e.EFI,
					})
				}
			}
		case l.Kind == "freebsd" && l.Rel == "/boot/loader.conf":
			for _, e := range freebsd.ReadEntries(root) {
				l.Entries = append(l.Entries, EntrySnapshot{Title: e.Name, Path: e.Source})
			}
		}
	}
	return loaders
}

func hasShell(root string) bool {
	for _, rel := range []string{"bin/sh", "usr/bin/sh", "sbin/sh", "usr/sbin/sh"} {
		if st, err := os.Stat(filepath.Join(root, rel)); err == nil && !st.IsDir() && st.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

func readGrubDefaultHint(root string) string {
	confDefault := ""
	if f, err := grub.Load(filepath.Join(root, "etc", "default", "grub")); err == nil {
		if v, ok := f.Get(grub.KeyDefault); ok {
			confDefault = v
		}
	}
	if confDefault != "" && confDefault != "saved" {
		return confDefault
	}
	for _, p := range []string{
		filepath.Join(root, "boot", "grub", "grubenv"),
		filepath.Join(root, "boot", "grub2", "grubenv"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "saved_entry=") {
				v := strings.TrimPrefix(line, "saved_entry=")
				v = strings.Trim(v, "\"'")
				if v != "" {
					return v
				}
			}
		}
	}
	return confDefault
}
