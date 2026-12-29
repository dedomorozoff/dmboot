package ui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"dmboot/internal/detect"
	"dmboot/internal/devices"
	"dmboot/internal/grub"
	"dmboot/internal/i18n"
	"dmboot/internal/kvfile"
)

const mntDetach = 2 // syscall.MNT_DETACH

type uiMount struct {
	dev, mountpoint, fstype, source string
}

func readUIMounts() []uiMount {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []uiMount
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		sep := -1
		for i := 6; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+2 >= len(fields) {
			continue
		}
		out = append(out, uiMount{
			dev:        fields[2],
			mountpoint: unescapeMount(fields[4]),
			fstype:     fields[sep+1],
			source:     unescapeMount(fields[sep+2]),
		})
	}
	return out
}

func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) &&
			s[i+1] >= '0' && s[i+1] <= '7' &&
			s[i+2] >= '0' && s[i+2] <= '7' &&
			s[i+3] >= '0' && s[i+3] <= '7' {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func linuxMajor(dev uint64) uint64 {
	return (dev>>8)&0xfff | (dev>>32)&^uint64(0xfff)
}

func linuxMinor(dev uint64) uint64 {
	return dev&0xff | (dev>>12)&^uint64(0xff)
}

func unmountPath(mp string) {
	if err := syscall.Unmount(mp, 0); err != nil {
		_ = syscall.Unmount(mp, mntDetach)
	}
}

// mountFS mounts source at target using the kernel mount syscall. When
// fstype is unknown (or the kernel names it differently, e.g. ntfs/ntfs3),
// common filesystems are probed.
func mountFS(source, target, fstype string, flags uintptr) error {
	var lastErr error
	if fstype != "" {
		if err := syscall.Mount(source, target, fstype, flags, ""); err == nil {
			return nil
		} else if !errors.Is(err, syscall.ENODEV) && !errors.Is(err, syscall.EINVAL) {
			return err
		} else {
			lastErr = err
		}
	}
	for _, t := range []string{"ext4", "ext3", "ext2", "btrfs", "xfs", "vfat",
		"ntfs3", "ntfs", "exfat", "f2fs", "ufs"} {
		if t == fstype {
			continue
		}
		if err := syscall.Mount(source, target, t, flags, ""); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("unknown filesystem type")
	}
	return lastErr
}

type deviceScannedMsg struct {
	part    detect.Part
	loaders []detect.Loader
	err     error
}

func (m *appModel) deviceCandidates() []detect.Part {
	var out []detect.Part
	seen := map[string]bool{}
	if m.scan != nil {
		for _, p := range m.scan.BootParts {
			if seen[p.Path] {
				continue
			}
			seen[p.Path] = true
			out = append(out, p)
		}
	}
	// remember previously scanned devices across runs (and rescan if present)
	for _, path := range devices.Load() {
		if seen[path] {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		seen[path] = true
		out = append(out, devices.PartFromScan(m.scan, path))
	}
	return out
}

var (
	tempMountMu     sync.Mutex
	activeTempMount = map[string]bool{}
)

func registerTempMount(mp string) {
	tempMountMu.Lock()
	activeTempMount[filepath.Clean(mp)] = true
	tempMountMu.Unlock()
}

func unregisterTempMount(mp string) {
	tempMountMu.Lock()
	delete(activeTempMount, filepath.Clean(mp))
	tempMountMu.Unlock()
}

func deviceMajorMinor(path string) string {
	if st, err := os.Stat(path); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			rdev := uint64(sys.Rdev)
			return fmt.Sprintf("%d:%d", linuxMajor(rdev), linuxMinor(rdev))
		}
	}
	return ""
}

// findMountedPath returns an existing real mountpoint for a block device so
// scanning does not have to unmount a filesystem that the user is using.
func findMountedPath(path string) string {
	majmin := deviceMajorMinor(path)
	for _, m := range readUIMounts() {
		if isDmbootTempMount(m.mountpoint) {
			continue
		}
		if (majmin != "" && m.dev == majmin) || m.source == path {
			if st, err := os.Stat(m.mountpoint); err == nil && st.IsDir() {
				return m.mountpoint
			}
		}
	}
	return ""
}

func isDmbootTempMount(mp string) bool {
	mp = filepath.Clean(mp)
	bases := []string{filepath.Clean(os.TempDir()), "/tmp", "/var/tmp", "/tmp/opencode"}
	seen := map[string]bool{}
	for _, base := range bases {
		if seen[base] {
			continue
		}
		seen[base] = true
		for _, name := range []string{"dmboot-scan-", "dmboot-mnt-", "dmboot-scan/", "dmboot-mnt/"} {
			prefix := base + "/" + name
			if base == "/" {
				prefix = "/" + name
			}
			if strings.HasPrefix(mp, prefix) {
				return true
			}
		}
	}
	return false
}

func (m *appModel) updateDevice(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cands := m.deviceCandidates()
	switch msg.String() {
	case "esc", "q":
		m.mode = modeNormal
		return m, nil
	case "up", "k":
		if m.deviceCursor > 0 {
			m.deviceCursor--
		}
	case "down", "j":
		if m.deviceCursor < len(cands)-1 {
			m.deviceCursor++
		}
	case "enter":
		if m.deviceCursor >= len(cands) {
			return m, nil
		}
		p := cands[m.deviceCursor]
		m.mode = modeNormal
		m.status, m.statusErr = fmt.Sprintf(i18n.T("scan device %s"), p.Path), false
		return m, scanDeviceCmd(p)
	}
	return m, nil
}

func scanDeviceCmd(p detect.Part) tea.Cmd {
	return func() tea.Msg {
		loaders, err := scanPartition(p)
		return deviceScannedMsg{part: p, loaders: loaders, err: err}
	}
}

func scanPartition(p detect.Part) ([]detect.Loader, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New(i18n.T("root required (run sudo dmboot)"))
	}
	mp := findMountedPath(p.Path)
	if mp == "" {
		var err error
		mp, err = os.MkdirTemp("", "dmboot-scan-")
		if err != nil {
			return nil, err
		}
		if err := mountFS(p.Path, mp, p.FSType, syscall.MS_RDONLY); err != nil {
			os.Remove(mp)
			return nil, fmt.Errorf("mount %s: %w", p.Path, err)
		}
		registerTempMount(mp)
		defer func() {
			unmountPath(mp)
			unregisterTempMount(mp)
			os.Remove(mp)
		}()
	}

	loaders := detect.ProbeRoot(mp)
	for i := range loaders {
		loaders[i].SourceDev = p.Path
		if loaders[i].Rel != "" {
			// Replace temporary mount paths with stable device-relative
			// paths so later UI rendering never points at the deleted dir.
			loaders[i].Path = p.Path + loaders[i].Rel
			loaders[i].ESP = p.Path
		}
		for j := range loaders[i].Entries {
			ep := loaders[i].Entries[j].Path
			if strings.HasPrefix(ep, mp) {
				loaders[i].Entries[j].Path = p.Path + strings.TrimPrefix(ep, mp)
			}
		}
	}
	return loaders, nil
}

func (m *appModel) renderDevice() string {
	cands := m.deviceCandidates()
	var b strings.Builder
	b.WriteString(titleStyle.Render(" dmboot ") + "\n\n")
	b.WriteString(sectionStyle.Render(i18n.T("Select device to scan")) + "\n")
	b.WriteString(dimStyle.Render(i18n.T("Mount and scan selected partition (read-only)?")) + "\n\n")
	if len(cands) == 0 {
		b.WriteString("  " + dimStyle.Render(i18n.T("No unmounted partitions to scan")) + "\n")
	}
	for i, p := range cands {
		prefix := "  "
		if i == m.deviceCursor {
			prefix = cursorStyle.Render("▶ ")
		}
		info := strings.TrimSpace(strings.Join([]string{p.FSType, p.PartType, p.Size}, " · "))
		label := p.Path
		if info != "" {
			label += "  " + dimStyle.Render(info)
		}
		b.WriteString(prefix + label + "\n")
	}
	b.WriteString("\n" + footerStyle.Render(i18n.T(" enter — scan · esc — cancel ")))
	return lip.Place(m.modalWidth(72), 16, lip.Center, lip.Center, modalStyle.Render(b.String()))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// splitRelParts splits a config path relative to a mounted root and rejects
// traversal components. It never returns an absolute path component.
func splitRelParts(rel string) ([]string, error) {
	rel = filepath.ToSlash(strings.TrimPrefix(rel, "/"))
	if rel == "" || rel == "." {
		return nil, fmt.Errorf("empty path")
	}
	var parts []string
	for _, part := range strings.Split(rel, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			return nil, fmt.Errorf("invalid path %q", rel)
		default:
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty path")
	}
	return parts, nil
}

// ensureDirUnderRoot creates (when needed) a directory below root without
// following symlinks in any component. This prevents a crafted filesystem
// image from redirecting bind mounts or config writes onto the host root.
func ensureDirUnderRoot(root, rel string, mode os.FileMode) (string, error) {
	parts, err := splitRelParts(rel)
	if err != nil {
		return "", err
	}
	cur := filepath.Clean(root)
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			if mkErr := os.Mkdir(cur, mode); mkErr != nil && !os.IsExist(mkErr) {
				return "", mkErr
			}
			st, err = os.Lstat(cur)
		}
		if err != nil {
			return "", err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink %s in target root", cur)
		}
		if !st.IsDir() {
			return "", fmt.Errorf("%s is not a directory", cur)
		}
	}
	return cur, nil
}

// safeFileUnderRoot resolves rel below root, ensuring all parent directories
// exist as real directories (no symlinks) and the file itself is not a
// symlink. The file may not exist yet, but its parent must already exist.
func safeFileUnderRoot(root, rel string) (string, error) {
	parts, err := splitRelParts(rel)
	if err != nil {
		return "", err
	}
	cur := filepath.Clean(root)
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink %s in target root", cur)
		}
		if !st.IsDir() {
			return "", fmt.Errorf("%s is not a directory", cur)
		}
	}
	p := filepath.Join(cur, parts[len(parts)-1])
	st, err := os.Lstat(p)
	if err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink %s in target root", p)
		}
		if st.IsDir() {
			return "", fmt.Errorf("%s is a directory", p)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return p, nil
}

func applyExternalGrubDefault(dev, grubCfgRel, value string) error {
	if os.Geteuid() != 0 {
		return errors.New(i18n.T("root required (run sudo dmboot)"))
	}
	mp, err := os.MkdirTemp("", "dmboot-mnt-")
	if err != nil {
		return err
	}
	if err := mountFS(dev, mp, "", 0); err != nil {
		os.Remove(mp)
		return fmt.Errorf("mount %s: %w", dev, err)
	}
	registerTempMount(mp)
	defer func() {
		for _, b := range []string{"dev/pts", "dev", "proc", "sys", "run"} {
			_ = syscall.Unmount(filepath.Join(mp, b), mntDetach)
		}
		unmountPath(mp)
		unregisterTempMount(mp)
		os.Remove(mp)
	}()

	etcDefault, err := safeFileUnderRoot(mp, "etc/default/grub")
	if err != nil {
		return err
	}
	kv, err := grub.Load(etcDefault)
	if err != nil {
		return fmt.Errorf("load %s: %w", etcDefault, err)
	}
	kv.Set(grub.KeyDefault, value)
	if err := kvfile.SaveWithBackup(etcDefault, kv.Render()); err != nil {
		return fmt.Errorf("save %s: %w", etcDefault, err)
	}

	// Create bind-mount target directories in the target root before
	// exposing the host /dev, /proc, etc. Otherwise MkdirAll could create
	// directories on the host filesystem through the /dev bind mount.
	for _, b := range []string{"dev", "dev/pts", "proc", "sys", "run"} {
		if _, err := ensureDirUnderRoot(mp, b, 0o755); err != nil {
			return err
		}
	}
	for _, b := range []string{"dev", "dev/pts", "proc", "sys", "run"} {
		src := "/" + b
		dst := filepath.Join(mp, b)
		if st, err := os.Stat(src); err == nil && st.IsDir() {
			_ = syscall.Mount(src, dst, "", syscall.MS_BIND, "")
		}
	}

	cfg := grubCfgRel
	if cfg == "" {
		cfg = "/boot/grub/grub.cfg"
	}
	// update-grub always writes the distro's default grub.cfg, so only use
	// it for standard paths; custom cfgs need mkconfig -o explicitly.
	script := fmt.Sprintf(`export PATH=/usr/sbin:/usr/bin:/sbin:/bin:$PATH
set -e
cfg=%s
case "$cfg" in
  /boot/grub/grub.cfg|/boot/grub2/grub.cfg)
    for c in update-grub update-grub2 \
      /usr/sbin/update-grub /usr/bin/update-grub /sbin/update-grub /bin/update-grub \
      /usr/sbin/update-grub2 /usr/bin/update-grub2 /sbin/update-grub2 /bin/update-grub2; do
      if command -v "$c" >/dev/null 2>&1; then "$c"; exit $?; fi
    done
    ;;
esac
for c in grub-mkconfig grub2-mkconfig \
  /usr/sbin/grub-mkconfig /usr/bin/grub-mkconfig /sbin/grub-mkconfig /bin/grub-mkconfig \
  /usr/sbin/grub2-mkconfig /usr/bin/grub2-mkconfig /sbin/grub2-mkconfig /bin/grub2-mkconfig; do
  if command -v "$c" >/dev/null 2>&1; then "$c" -o "$cfg"; exit $?; fi
done
echo 'no grub update command found' >&2
exit 127
`, shellQuote(cfg))
	shell := ""
	for _, cand := range []string{"/bin/sh", "/usr/bin/sh", "/sbin/sh", "/usr/sbin/sh"} {
		p := filepath.Join(mp, strings.TrimPrefix(cand, "/"))
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode().Perm()&0o111 != 0 {
			shell = cand
			break
		}
	}
	if shell == "" {
		return errors.New("no /bin/sh in target root")
	}
	cmd := exec.Command(shell, "-c", script)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Chroot: mp}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("update-grub/grub-mkconfig: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// applyExternalKV mounts dev read-write, loads cfgRel, lets edit modify it,
// and saves it back with a backup. Used for systemd-boot / FreeBSD configs
// found on another (unmounted) partition.
func applyExternalKV(dev, cfgRel, sep string, edit func(*kvfile.File) error) error {
	if os.Geteuid() != 0 {
		return errors.New(i18n.T("root required (run sudo dmboot)"))
	}
	if _, err := splitRelParts(cfgRel); err != nil {
		return fmt.Errorf("invalid config path %q", cfgRel)
	}
	mp, err := os.MkdirTemp("", "dmboot-mnt-")
	if err != nil {
		return err
	}
	if err := mountFS(dev, mp, "", 0); err != nil {
		os.Remove(mp)
		return fmt.Errorf("mount %s: %w", dev, err)
	}
	registerTempMount(mp)
	defer func() {
		unmountPath(mp)
		unregisterTempMount(mp)
		os.Remove(mp)
	}()

	p, err := safeFileUnderRoot(mp, cfgRel)
	if err != nil {
		return err
	}
	f, err := kvfile.Load(p, sep, sep == "=", false)
	if err != nil {
		return fmt.Errorf("load %s: %w", p, err)
	}
	if err := edit(f); err != nil {
		return err
	}
	if err := kvfile.SaveWithBackup(p, f.Render()); err != nil {
		return fmt.Errorf("save %s: %w", p, err)
	}
	return nil
}
