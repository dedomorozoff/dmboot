package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"dmboot/internal/detect"
	"dmboot/internal/devices"
	"dmboot/internal/grub"
	"dmboot/internal/i18n"
	"dmboot/internal/kvfile"
)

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

func (m *appModel) isMounted(path string) bool {
	if m.scan == nil {
		return false
	}
	for _, p := range m.scan.Disks {
		if p.Path == path && partHasMount(p) {
			return true
		}
		for _, c := range p.Children {
			if c.Path == path && partHasMount(c) {
				return true
			}
		}
	}
	return false
}

func partHasMount(p detect.Part) bool {
	for _, mp := range p.MountPoints {
		if mp != "" {
			return true
		}
	}
	return false
}

// unmountDevice unmounts all known mounts of a device (including stale
// dmboot-mnt leftovers and bind mounts), best-effort with lazy fallback.
func unmountDevice(path string) {
	targets := map[string]bool{}
	if m, err := os.ReadFile("/proc/self/mountinfo"); err == nil {
		for _, line := range strings.Split(string(m), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 5 {
				continue
			}
			src := fields[len(fields)-2]
			mp := fields[4]
			if strings.HasSuffix(src, strings.TrimPrefix(path, "/dev/")) || strings.HasPrefix(src, path) {
				targets[mp] = true
			}
		}
	}
	// also ask lsblk/findmnt for current mounts
	if out, err := exec.Command("findmnt", "-rn", "-S", path, "-o", "TARGET").Output(); err == nil {
		for _, mp := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if mp != "" {
				targets[mp] = true
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	list := make([]string, 0, len(targets))
	for t := range targets {
		list = append(list, t)
	}
	// sort by depth descending: unmount deepest first
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if strings.Count(list[j], "/") > strings.Count(list[i], "/") {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	for _, mp := range list {
		_ = exec.Command("umount", mp).Run()
	}
	for _, mp := range list {
		_ = exec.Command("umount", "-l", mp).Run()
	}
	if len(list) > 0 {
		_ = exec.Command("umount", "-R", list[len(list)-1]).Run()
	}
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
		if m.isMounted(p.Path) {
			unmountDevice(p.Path)
		}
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
	unmountDevice(p.Path)
	base := "/tmp/opencode/dmboot-scan"
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	mp, err := os.MkdirTemp(base, strings.ReplaceAll(filepath.Base(p.Path), "/", "_")+"-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(mp)

	args := []string{"-o", "ro"}
	if p.FSType != "" {
		args = append(args, "-t", p.FSType)
	}
	args = append(args, p.Path, mp)
	if out, err := exec.Command("mount", args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("mount %s: %v: %s", p.Path, err, strings.TrimSpace(string(out)))
	}
	defer exec.Command("umount", mp).Run()

	loaders := detect.ProbeRoot(mp)
	for _, sub := range []string{"boot", "boot/grub", "boot/grub2"} {
		sp := filepath.Join(mp, sub)
		if st, err := os.Stat(sp); err == nil && st.IsDir() {
			for _, l := range detect.ProbeRoot(sp) {
				if l.Kind == "grub-config" || l.Kind == "limine" || l.Kind == "systemd-boot" {
					loaders = append(loaders, l)
				}
			}
		}
	}
	for i := range loaders {
		loaders[i].SourceDev = p.Path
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

func applyExternalGrubDefault(dev, grubCfgRel, value string) error {
	if os.Geteuid() != 0 {
		return errors.New(i18n.T("root required (run sudo dmboot)"))
	}
	base := "/tmp/opencode/dmboot-mnt"
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	mp, err := os.MkdirTemp(base, strings.ReplaceAll(filepath.Base(dev), "/", "_")+"-")
	if err != nil {
		return err
	}
	defer os.Remove(mp)

	if out, err := exec.Command("mount", dev, mp).CombinedOutput(); err != nil {
		return fmt.Errorf("mount %s: %v: %s", dev, err, strings.TrimSpace(string(out)))
	}
	mountedDev := true
	defer func() {
		for _, b := range []string{"run", "sys", "proc", "dev/pts", "dev"} {
			_ = exec.Command("umount", "-l", filepath.Join(mp, b)).Run()
		}
		if mountedDev {
			_ = exec.Command("umount", "-l", mp).Run()
		}
	}()

	etcDefault := filepath.Join(mp, "etc", "default", "grub")
	kv, err := grub.Load(etcDefault)
	if err != nil {
		kv = kvfile.New(etcDefault, "=", true, true)
	}
	kv.Set(grub.KeyDefault, value)
	if err := kvfile.SaveWithBackup(etcDefault, kv.Render()); err != nil {
		return fmt.Errorf("save %s: %w", etcDefault, err)
	}

	for _, b := range []string{"dev", "dev/pts", "proc", "sys", "run"} {
		src := "/" + b
		dst := filepath.Join(mp, b)
		if st, err := os.Stat(src); err == nil && st.IsDir() {
			_ = os.MkdirAll(dst, 0o755)
			_ = exec.Command("mount", "--bind", src, dst).Run()
		}
	}

	cfg := grubCfgRel
	if cfg == "" {
		cfg = "/boot/grub/grub.cfg"
	}
	if _, err := exec.LookPath("chroot"); err == nil {
		script := fmt.Sprintf(`export PATH=/usr/sbin:/usr/bin:/sbin:/bin:$PATH; set -e; if command -v update-grub >/dev/null 2>&1; then update-grub; elif command -v update-grub2 >/dev/null 2>&1; then update-grub2; elif command -v grub-mkconfig >/dev/null 2>&1; then grub-mkconfig -o %s; elif command -v grub2-mkconfig >/dev/null 2>&1; then grub2-mkconfig -o %s; elif [ -x /usr/sbin/update-grub ]; then /usr/sbin/update-grub; elif [ -x /usr/sbin/grub-mkconfig ]; then /usr/sbin/grub-mkconfig -o %s; else echo 'no grub update command found' >&2; exit 127; fi`, cfg, cfg, cfg)
		if out, err := exec.Command("chroot", mp, "sh", "-c", script).CombinedOutput(); err != nil {
			return fmt.Errorf("update-grub/grub-mkconfig: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	return fmt.Errorf("chroot not available")
}
