package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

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
	cfgRel      string // grub.cfg / loader.conf path relative to source device root (external)
	externalRW  bool   // external config can be modified by remounting the device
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
	grubLocal := false
	for _, l := range m.scan.Loaders {
		var sec *loaderSection
		if l.SourceDev != "" {
			// Loader found on a scanned (now unmounted) partition: build it
			// from the snapshot captured while the device was mounted.
			switch l.Kind {
			case "grub", "grub-config":
				if l.Kind != "grub-config" && !strings.HasSuffix(l.Rel, "grub.cfg") {
					continue // EFI binary, not a config file
				}
				key := "grubext:" + l.SourceDev + ":" + l.Rel
				if seen[key] {
					continue
				}
				seen[key] = true
				sec = grubExternalSection(l)
			case "systemd-boot":
				if !strings.HasSuffix(l.Rel, "loader/loader.conf") {
					continue
				}
				key := "sdbootext:" + l.SourceDev + ":" + l.Rel
				if seen[key] {
					continue
				}
				seen[key] = true
				sec = sdbootExternalSection(l)
			case "limine":
				if !strings.HasSuffix(l.Rel, ".conf") {
					continue
				}
				key := "limineext:" + l.SourceDev + ":" + l.Rel
				if seen[key] {
					continue
				}
				seen[key] = true
				sec = limineExternalSection(l)
			case "freebsd":
				if l.Rel != "/boot/loader.conf" {
					continue
				}
				key := "freebsdext:" + l.SourceDev + ":" + l.Rel
				if seen[key] {
					continue
				}
				seen[key] = true
				sec = freebsdExternalSection(l)
			}
			if sec != nil {
				m.sections = append(m.sections, sec)
			}
			continue
		}
		switch l.Kind {
		case "grub", "grub-config":
			if grubLocal {
				continue
			}
			sec = grubSectionFromLoader(l)
			if sec != nil {
				grubLocal = true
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
			// FreeBSD EFI binaries detected on an ESP are not config files.
			if !strings.HasSuffix(l.Path, "boot/loader.conf") {
				continue
			}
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
			if sec.kv != nil {
				if v, ok := sec.kv.Get(freebsd.KeyDefaultKernel); ok {
					sec.defaultHint = v
				}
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

func grubSectionFromLoader(l detect.Loader) *loaderSection {
	grubDir := ""
	if l.Kind == "grub" {
		if st, err := os.Stat(l.Path); err == nil && st.IsDir() {
			grubDir = l.Path
		}
	}
	cfg := findGrubCfg(grubDir)
	if cfg == "" {
		if grubDir != "" {
			cfg = filepath.Join(grubDir, "grub.cfg")
		} else {
			cfg = defaultGrubCfgPath()
		}
	}
	kv, err := grub.Load(grub.DefaultConf)
	if err != nil && !fileExists(cfg) {
		return nil
	}
	sec := &loaderSection{
		kind:        "grub",
		title:       "GRUB",
		kv:          kv,
		applyPath:   cfg,
		defaultHint: l.DefaultHint,
	}
	if kv != nil {
		sec.title = "GRUB (" + grub.DefaultConf + ")"
	} else {
		sec.title = "GRUB (" + cfg + ")"
		sec.kv = kvfile.New(grub.DefaultConf, "=", true, true)
	}
	if sec.defaultHint == "" && sec.kv != nil {
		if v, ok := sec.kv.Get(grub.KeyDefault); ok {
			sec.defaultHint = v
		}
	}
	if fileExists(cfg) {
		if ents, err := grub.ParseMenuEntries(cfg); err == nil {
			sec.grubEntries = ents
		}
	}
	return sec
}

func grubExternalSection(l detect.Loader) *loaderSection {
	cfgRel := l.Rel
	if cfgRel == "" {
		cfgRel = grub.DefaultCfg
	}
	sec := &loaderSection{
		kind:        "grub",
		title:       fmt.Sprintf("GRUB (%s)", l.SourceDev),
		external:    true,
		sourceDev:   l.SourceDev,
		cfgRel:      cfgRel,
		externalRW:  l.CanWrite,
		defaultHint: l.DefaultHint,
	}
	for i, t := range l.MenuTitles {
		val := t
		if i < len(l.MenuValues) && l.MenuValues[i] != "" {
			val = l.MenuValues[i]
		}
		sec.grubEntries = append(sec.grubEntries, grub.MenuEntry{Title: t, Value: val})
	}
	return sec
}

func sdbootExternalSection(l detect.Loader) *loaderSection {
	kv := kvfile.Parse(l.SourceDev+l.Rel, []byte(l.ConfigText), " ", false, false)
	sec := &loaderSection{
		kind:       "systemd-boot",
		title:      fmt.Sprintf("systemd-boot (%s%s)", l.SourceDev, l.Rel),
		kv:         kv,
		external:   true,
		sourceDev:  l.SourceDev,
		cfgRel:     l.Rel,
		externalRW: l.CanWrite,
	}
	if v, ok := kv.Get("default"); ok {
		sec.defaultHint = v
	}
	for _, e := range l.Entries {
		sec.entries = append(sec.entries, sdboot.Entry{
			Title: e.Title, Path: e.Path, Linux: e.Linux, EFI: e.EFI,
		})
	}
	return sec
}

func limineExternalSection(l detect.Loader) *loaderSection {
	kv := kvfile.Parse(l.SourceDev+l.Rel, []byte(l.ConfigText), ": ", false, false)
	return &loaderSection{
		kind:       "limine",
		title:      fmt.Sprintf("Limine (%s%s)", l.SourceDev, l.Rel),
		kv:         kv,
		external:   true,
		sourceDev:  l.SourceDev,
		cfgRel:     l.Rel,
		externalRW: l.CanWrite,
	}
}

func freebsdExternalSection(l detect.Loader) *loaderSection {
	kv := kvfile.Parse(l.SourceDev+l.Rel, []byte(l.ConfigText), "=", true, false)
	sec := &loaderSection{
		kind:       "freebsd",
		title:      fmt.Sprintf("FreeBSD (%s%s)", l.SourceDev, l.Rel),
		kv:         kv,
		external:   true,
		sourceDev:  l.SourceDev,
		cfgRel:     l.Rel,
		externalRW: l.CanWrite,
	}
	if v, ok := kv.Get(freebsd.KeyDefaultKernel); ok {
		sec.defaultHint = v
	}
	for _, e := range l.Entries {
		sec.entries = append(sec.entries, sdboot.Entry{Title: e.Title, Path: e.Path})
	}
	return sec
}

func defaultGrubCfgPath() string {
	if st, err := os.Stat("/boot/grub2"); err == nil && st.IsDir() {
		if st2, err := os.Stat("/boot/grub"); err != nil || !st2.IsDir() {
			return "/boot/grub2/grub.cfg"
		}
	}
	return grub.DefaultCfg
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
	if v, ok := sec.kv.Get("default"); ok {
		sec.defaultHint = v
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
		if sec.external {
			// Scanned loaders on other disks are snapshots; edits and saves
			// must go through the mount-aware flows in simple mode.
			continue
		}
		switch sec.kind {
		case "grub":
			applyPath := sec.applyPath
			if applyPath == "" {
				applyPath = defaultGrubCfgPath()
			}
			rows = append(rows,
				setting(sec, i, grub.KeyTimeout, i18n.T("GRUB_TIMEOUT (seconds, -1 = wait forever)"), true, true),
				setting(sec, i, grub.KeyDefault, i18n.T("GRUB_DEFAULT (number, id or saved)"), false, false),
				setting(sec, i, grub.KeyStyle, "GRUB_TIMEOUT_STYLE", false, false, "menu", "hidden", "countdown"),
				setting(sec, i, grub.KeyOSProber, "GRUB_DISABLE_OS_PROBER", false, false, "false", "true"),
				row{sec: sec, secIdx: i, kind: rowSave, label: i18n.T("[Save /etc/default/grub]")},
				row{sec: sec, secIdx: i, kind: rowApply, label: fmt.Sprintf(i18n.T("[Apply: grub-mkconfig → %s]"), baseName(applyPath))},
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
		case "freebsd":
			rows = append(rows,
				setting(sec, i, freebsd.KeyDefaultKernel, i18n.T("FreeBSD default kernel"), false, false),
				setting(sec, i, freebsd.KeyAutobootDelay, i18n.T("autoboot_delay (seconds, -1 = no wait)"), true, true),
				row{sec: sec, secIdx: i, kind: rowSave, label: i18n.T("[Save loader.conf]")},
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
		m.inputBuf, m.inputCursor = cur, utf8.RuneCountInString(cur)
		return m, nil

	case rowSave:
		sec := r.sec
		if sec.kv == nil {
			return m, nil
		}
		content := sec.kv.Render()
		j := &journal.Entry{}
		return m, m.startOp(fmt.Sprintf(i18n.T("save %s"), baseName(sec.kv.Path)), j, func() error {
			return saveConfigFile(j, sec.kv.Path, content)
		}, func() { sec.clearDirty() })

	case rowApply:
		sec := r.sec
		if sec.external {
			return m, nil
		}
		cfgPath := sec.applyPath
		if cfgPath == "" {
			cfgPath = defaultGrubCfgPath()
		}
		m.mode = modeConfirm
		m.pendingConfirm = &confirmAction{
			title: "grub-mkconfig",
			desc:  fmt.Sprintf(i18n.T("Regenerate %s from /etc/default/grub?\nThe current grub.cfg will be overwritten."), cfgPath),
			run: func() tea.Cmd {
				j := &journal.Entry{
					Forward: []string{"grub-mkconfig", "-o", cfgPath},
				}
				return m.startOp("grub-mkconfig", j, func() error {
					return grub.Apply(cfgPath)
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
			if sec.external {
				b.WriteString("  " + dimStyle.Render(i18n.T("read-only snapshot from external disk (use simple mode to set default)")) + "\n")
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
				if !sec.external {
					applyPath := sec.applyPath
					if applyPath == "" {
						applyPath = defaultGrubCfgPath()
					}
					b.WriteString(dimStyle.Render(fmt.Sprintf(i18n.T("apply: grub-mkconfig -o %s"), applyPath)) + "\n")
				}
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
