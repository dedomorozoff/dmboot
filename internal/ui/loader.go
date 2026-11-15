package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/detect"
	"dmboot/internal/efi"
	"dmboot/internal/freebsd"
	"dmboot/internal/grub"
	"dmboot/internal/i18n"
	"dmboot/internal/journal"
	"dmboot/internal/kvfile"
	"dmboot/internal/limine"
	"dmboot/internal/sdboot"
)

// loaderSection is one configurable bootloader found on the system.
type loaderSection struct {
	kind        string // "grub" | "systemd-boot" | "limine"
	title       string
	kv          *kvfile.File
	applyPath   string // grub.cfg to regenerate (grub only)
	entries     []sdboot.Entry
	grubEntries []grub.MenuEntry
	loadErr     error
	dirty       map[string]bool
	external    bool
	sourceDev   string
	cfgRel      string // grub.cfg path relative to source device root (external)
	defaultHint string
}

func (s *loaderSection) markDirty(key string) {
	if s.dirty == nil {
		s.dirty = map[string]bool{}
	}
	s.dirty[key] = true
}

func (s *loaderSection) clearDirty() { s.dirty = nil }

func (m *appModel) sectionAt(i int) *loaderSection {
	if i >= 0 && i < len(m.sections) {
		return m.sections[i]
	}
	return nil
}

func (m *appModel) anyDirty() bool {
	for _, s := range m.sections {
		if len(s.dirty) > 0 {
			return true
		}
	}
	return false
}

// building ---------------------------------------------------------------------

// buildSections (re)opens configs for every configurable loader detected
// by the scan. Unsaved edits are lost — callers check anyDirty() first.
func (m *appModel) buildSections() {
	m.sections = nil
	if m.scan == nil {
		return
	}
	seen := map[string]bool{}
	for _, l := range m.scan.Loaders {
		var sec *loaderSection
		switch l.Kind {
		case "grub", "grub-config":
			key := "grub:" + l.Path
			if l.MenuTitles != nil {
				key = "grubext:" + l.Path
			}
			if seen[key] {
				continue
			}
			// allow multiple grub sources if external scanned ones
			if l.MenuTitles == nil {
				if seen["grub-local"] {
					continue
				}
				seen["grub-local"] = true
				seen[key] = true
				if strings.HasSuffix(l.Path, "grub.cfg") {
					sec = grubSectionFromLoader(filepath.Dir(l.Path), l.Path, l)
				} else {
					sec = grubSectionFromLoader(filepath.Dir(l.Path), "", l)
				}
			} else {
				seen[key] = true
				sec = grubSectionFromLoader(filepath.Dir(l.Path), l.Path, l)
			}
		case "systemd-boot":
			if seen["systemd-boot"] {
				continue
			}
			seen["systemd-boot"] = true
			sec = sdbootSection(l.Path)
		case "limine":
			if seen["limine"] {
				continue
			}
			seen["limine"] = true
			conf := limine.ConfigPath(l.Path)
			sec = &loaderSection{
				kind:  "limine",
				title: "Limine (" + conf + ")",
				kv:    limine.Load(conf),
			}
		case "freebsd":
			if seen["freebsd:"+l.Path] {
				continue
			}
			seen["freebsd:"+l.Path] = true
			root := freebsd.InferRoot(l.Path)
			sec = &loaderSection{
				kind:  "freebsd",
				title: "FreeBSD (" + l.Path + ")",
				kv:    freebsd.LoadConf(l.Path),
			}
			if root != "" {
				for _, e := range freebsd.ReadEntries(root) {
					sec.entries = append(sec.entries, sdboot.Entry{Title: e.Name, Path: e.Source})
				}
			}
		}
		if sec != nil {
			m.sections = append(m.sections, sec)
		}
	}
}

func grubSectionFromLoader(grubDir, cfgHint string, l detect.Loader) *loaderSection {
	cfg := ""
	if cfgHint != "" && strings.HasSuffix(cfgHint, "grub.cfg") {
		if fileExists(cfgHint) {
			cfg = cfgHint
		} else if len(l.MenuTitles) > 0 || l.ConfigText != "" {
			cfg = cfgHint // external, may not exist on disk now
		}
	}
	if cfg == "" {
		cfg = findGrubCfg(grubDir)
	}
	kv, err := grub.Load(grub.DefaultConf)
	if err != nil && cfg == "" && len(l.MenuTitles) == 0 {
		return nil
	}
	sec := &loaderSection{
		kind:      "grub",
		title:     "GRUB",
		kv:        kv,
		applyPath: cfg,
	}
	if kv != nil {
		sec.title = "GRUB (" + grub.DefaultConf + ")"
	} else if cfg != "" {
		sec.title = "GRUB (" + cfg + ")"
		sec.kv = kvfile.New(grub.DefaultConf, "=", true, true)
	}
	if len(l.MenuTitles) > 0 {
		for _, t := range l.MenuTitles {
			sec.grubEntries = append(sec.grubEntries, grub.MenuEntry{Title: t})
		}
		sec.external = true
		sec.sourceDev = l.SourceDev
		if l.Path != "" {
			// Path was like /tmp/.../boot/grub/grub.cfg while mounted; store relative tail
			if i := strings.Index(l.Path, "/boot/grub/"); i >= 0 {
				sec.cfgRel = l.Path[i:]
			} else if i := strings.Index(l.Path, "/grub/grub.cfg"); i >= 0 {
				sec.cfgRel = l.Path[i:]
			} else {
				sec.cfgRel = "/boot/grub/grub.cfg"
			}
		}
	} else if cfg != "" && fileExists(cfg) {
		if ents, err := grub.ParseMenuEntries(cfg); err == nil {
			sec.grubEntries = ents
		}
	}
	if sec.external {
		sec.title = fmt.Sprintf("GRUB (%s)", l.SourceDev)
	}
	sec.defaultHint = l.DefaultHint
	if sec.defaultHint == "" && sec.kv != nil {
		if v, ok := sec.kv.Get(grub.KeyDefault); ok {
			sec.defaultHint = v
		}
	}
	return sec
}

func findGrubCfg(grubDir string) string {
	var cands []string
	if grubDir != "" {
		cands = append(cands, filepath.Join(grubDir, "grub.cfg"))
	}
	cands = append(cands,
		"/boot/grub/grub.cfg",
		"/boot/grub2/grub.cfg",
		"/boot/efi/EFI/grub/grub.cfg",
		"/boot/efi/EFI/GRUB/grub.cfg",
	)
	if matches, _ := filepath.Glob("/boot/efi/EFI/*/grub.cfg"); len(matches) > 0 {
		cands = append(cands, matches...)
	}
	for _, p := range cands {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func sdbootSection(loaderPath string) *loaderSection {
	esp := sdboot.InferESP(loaderPath)
	if esp == "" {
		return nil
	}
	conf := sdboot.LoaderConfPath(esp)
	sec := &loaderSection{
		kind:  "systemd-boot",
		title: "systemd-boot (" + conf + ")",
		kv:    sdboot.Load(conf),
	}
	entries, err := sdboot.ReadEntries(esp)
	if err != nil {
		sec.loadErr = err
	}
	sec.entries = entries
	return sec
}

// rows ---------------------------------------------------------------------------

type rowKind int

const (
	rowSetting rowKind = iota
	rowSave
	rowApply
)

type row struct {
	sec      *loaderSection
	secIdx   int
	kind     rowKind
	key      string
	label    string
	cycle    []string
	numeric  bool
	allowNeg bool
}

func setting(sec *loaderSection, secIdx int, key, label string, numeric, allowNeg bool, cycle ...string) row {
	return row{sec: sec, secIdx: secIdx, kind: rowSetting, key: key, label: label,
		numeric: numeric, allowNeg: allowNeg, cycle: cycle}
}

func (m *appModel) loaderRows() []row {
	var rows []row
	for i, sec := range m.sections {
		switch sec.kind {
		case "grub":
			rows = append(rows,
				setting(sec, i, grub.KeyTimeout, i18n.T("GRUB_TIMEOUT (seconds, -1 = wait forever)"), true, true),
				setting(sec, i, grub.KeyDefault, i18n.T("GRUB_DEFAULT (number, id or saved)"), false, false),
				setting(sec, i, grub.KeyStyle, "GRUB_TIMEOUT_STYLE", false, false, "menu", "hidden", "countdown"),
				setting(sec, i, grub.KeyOSProber, "GRUB_DISABLE_OS_PROBER", false, false, "false", "true"),
				row{sec: sec, secIdx: i, kind: rowSave, label: i18n.T("[Save /etc/default/grub]")},
				row{sec: sec, secIdx: i, kind: rowApply, label: fmt.Sprintf(i18n.T("[Apply: grub-mkconfig → %s]"), baseName(sec.applyPath))},
			)
		case "systemd-boot":
			rows = append(rows,
				setting(sec, i, "default", i18n.T("Default entry (file name, e.g. arch.conf, or @saved)"), false, false),
				setting(sec, i, "timeout", i18n.T("timeout (seconds)"), true, false),
				row{sec: sec, secIdx: i, kind: rowSave, label: i18n.T("[Save loader.conf]")},
			)
		case "limine":
			rows = append(rows,
				setting(sec, i, "timeout", i18n.T("timeout (seconds)"), true, false),
				setting(sec, i, "default_entry", i18n.T("Default menu entry (number or name)"), false, false),
				row{sec: sec, secIdx: i, kind: rowSave, label: i18n.T("[Save limine.conf]")},
			)
		}
	}
	return rows
}

func (m *appModel) updateLoader(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	rows := m.loaderRows()
	switch msg.String() {
	case "up", "k":
		if m.loadCursor > 0 {
			m.loadCursor--
		}
	case "down", "j":
		if m.loadCursor < len(rows)-1 {
			m.loadCursor++
		}
	case "enter":
		return m.activateLoaderRow(rows)
	case "p":
		if !m.probing {
			m.probing = true
			m.status, m.statusErr = i18n.T("os-prober started, this may take a while…"), false
			return m, runProber()
		}
	}
	return m, nil
}

func runProber() tea.Cmd {
	return func() tea.Msg {
		probes, err := detect.OSProber()
		return osProberMsg{probes: probes, err: err}
	}
}

func (m *appModel) activateLoaderRow(rows []row) (tea.Model, tea.Cmd) {
	if m.loadCursor >= len(rows) {
		return m, nil
	}
	r := rows[m.loadCursor]
	switch r.kind {
	case rowSetting:
		if len(r.cycle) > 0 {
			cur, _ := r.sec.kv.Get(r.key)
			next := nextInCycle(r.cycle, cur)
			r.sec.kv.Set(r.key, next)
			r.sec.markDirty(r.key)
			m.status, m.statusErr = fmt.Sprintf(i18n.T("changed: %s=%s (unsaved)"), r.key, next), false
			return m, nil
		}
		cur, _ := r.sec.kv.Get(r.key)
		m.mode = modeInput
		m.pendingInput = &inputTarget{secIdx: r.secIdx, key: r.key, numeric: r.numeric, allowNeg: r.allowNeg}
		m.inputBuf, m.inputCursor = cur, len(cur)
		return m, nil

	case rowSave:
		sec := r.sec
		j := &journal.Entry{
			File: &journal.FileChange{
				Path:   sec.kv.Path,
				Backup: sec.kv.Path + ".dmboot.bak",
			},
		}
		return m, applyOp(fmt.Sprintf(i18n.T("save %s"), baseName(sec.kv.Path)), j, func() error {
			return kvfile.SaveWithBackup(sec.kv.Path, sec.kv.Render())
		}, func() { sec.clearDirty() })

	case rowApply:
		sec := r.sec
		m.mode = modeConfirm
		m.pendingConfirm = &confirmAction{
			title: "grub-mkconfig",
			desc:  fmt.Sprintf(i18n.T("Regenerate %s from /etc/default/grub?\nThe current grub.cfg will be overwritten."), sec.applyPath),
			run: func() tea.Cmd {
				j := &journal.Entry{
					Forward: []string{"grub-mkconfig", "-o", sec.applyPath},
				}
				return applyOp("grub-mkconfig", j, func() error {
					return grub.Apply(sec.applyPath)
				}, nil)
			},
		}
	}
	return m, nil
}

func nextInCycle(cycle []string, cur string) string {
	for i, v := range cycle {
		if v == cur {
			return cycle[(i+1)%len(cycle)]
		}
	}
	return cycle[0]
}

// view -----------------------------------------------------------------------

func (m *appModel) renderLoader() string {
	var b strings.Builder
	b.WriteString(m.renderHeader())
	b.WriteString(sectionStyle.Render(i18n.T("Bootloader configuration")) + "\n")

	switch {
	case m.scanErr != nil:
		b.WriteString("  " + errStyle.Render(fmt.Sprintf(i18n.T("scan error: %s"), m.scanErr.Error())) + "\n")
	case len(m.sections) == 0:
		b.WriteString("  " + dimStyle.Render(i18n.T("no configurable bootloaders (grub / systemd-boot / limine) found")) + "\n")
	default:
		rows := m.loaderRows()
		rowIdx := 0
		for si, sec := range m.sections {
			b.WriteString("\n" + subtitleStyle.Render("▌ "+sec.title) + "\n")
			if sec.loadErr != nil {
				b.WriteString("  " + errStyle.Render(fmt.Sprintf(i18n.T("entries: %s"), sec.loadErr.Error())) + "\n")
			}
			for _, r := range rows {
				if r.secIdx != si {
					continue
				}
				prefix := "  "
				if rowIdx == m.loadCursor {
					prefix = cursorStyle.Render("▶ ")
				}
				switch r.kind {
				case rowSetting:
					val, ok := r.sec.kv.Get(r.key)
					if !ok {
						val = dimStyle.Render(i18n.T("(not set)"))
					}
					mark := ""
					if r.sec.dirty[r.key] {
						mark = defaultStyle.Render(" *")
					}
					b.WriteString(prefix + r.label + ": " + val + mark + "\n")
				case rowSave, rowApply:
					b.WriteString(prefix + accentStyle.Render(r.label) + "\n")
				}
				rowIdx++
			}
			switch sec.kind {
			case "systemd-boot":
				if len(sec.entries) > 0 {
					b.WriteString(dimStyle.Render(i18n.T("  entries:")) + "\n")
					for _, e := range sec.entries {
						src := e.Linux
						if src == "" {
							src = e.EFI
						}
						b.WriteString("  • " + e.Title +
							dimStyle.Render("  "+baseName(e.Path)))
						if src != "" {
							b.WriteString(dimStyle.Render("  " + src))
						}
						b.WriteString("\n")
					}
				}
			case "grub":
				b.WriteString(dimStyle.Render(fmt.Sprintf(i18n.T("apply: grub-mkconfig -o %s"), sec.applyPath)) + "\n")
			}
		}
	}

	b.WriteString("\n" + subtitleStyle.Render(i18n.T("▌ Partitions & OSes")) + "\n")
	if m.scan == nil {
		b.WriteString("  " + dimStyle.Render(i18n.T("scanning disks…")) + "\n")
	} else {
		if len(m.scan.ESPs) > 0 {
			b.WriteString(fmt.Sprintf(i18n.T("ESP: %s"), strings.Join(m.scan.ESPs, ", ")) + "\n")
		}
		if wl := windowsLoader(m.scan); wl != nil {
			b.WriteString("  Windows: " + wl.Path)
			if entryExists(m.boot, "windows boot manager", `\efi\microsoft`) {
				b.WriteString(dimStyle.Render(i18n.T("  (UEFI entry exists)")))
			} else {
				b.WriteString(accentStyle.Render(i18n.T("  (no UEFI entry — press c on tab [1])")))
			}
			b.WriteString("\n")
		} else {
			b.WriteString(i18n.T("Windows: not found") + "\n")
		}
		if len(m.scan.BSDParts) == 0 {
			b.WriteString(i18n.T("BSD partitions: none found") + "\n")
		}
		for _, p := range m.scan.BSDParts {
			info := strings.Join(nonEmpty([]string{p.FSType, p.PartType, p.Size}), ", ")
			b.WriteString(fmt.Sprintf(i18n.T("BSD: %s"), p.Path) + dimStyle.Render("  ("+info+")") + "\n")
		}
	}

	b.WriteString("\n" + subtitleStyle.Render("▌ os-prober") + "\n")
	switch {
	case m.probing:
		b.WriteString("  " + dimStyle.Render(i18n.T("scanning systems…")) + "\n")
	case m.probeErr != nil:
		b.WriteString("  " + errStyle.Render(m.probeErr.Error()) + "\n")
	case len(m.probes) == 0:
		b.WriteString("  " + dimStyle.Render(i18n.T("not run yet — press p")) + "\n")
	default:
		for _, pr := range m.probes {
			b.WriteString("  • " + pr.Long +
				dimStyle.Render("  ["+pr.Kind+"]  "+pr.Device) + "\n")
		}
	}

	b.WriteString(m.renderStatusAndFooter(i18n.T(
		" ↑/↓ select · enter edit/apply · p os-prober · r refresh · tab screens · q quit ")))
	return b.String()
}

func nonEmpty(list []string) []string {
	var out []string
	for _, s := range list {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func sortEntries(entries []efi.Entry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Num < entries[j].Num })
}
