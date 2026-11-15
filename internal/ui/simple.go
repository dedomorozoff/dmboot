package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/devices"
	"dmboot/internal/efi"
	"dmboot/internal/freebsd"
	"dmboot/internal/grub"
	"dmboot/internal/i18n"
	"dmboot/internal/journal"
	"dmboot/internal/kvfile"
)

type simpleKind int

const (
	simpleEntry simpleKind = iota
	simpleCandidate
	simpleMenuEntry
	simpleSource
)

type simpleItem struct {
	kind       simpleKind
	entry      *displayItem
	cand       *createCandidate
	menuTitle  string
	menuSub    string
	menuKind   string // "systemd-boot" etc
	grubSecIdx int
	grubValue  string
	isDefault  bool
	sourceDev  string
}

func (m *appModel) simpleItems() []simpleItem {
	var items []simpleItem
	for _, it := range m.displayItems() {
		it := it
		items = append(items, simpleItem{kind: simpleEntry, entry: &it})
	}
	// show menu entries from bootloaders so users can see all systems
	for i, sec := range m.sections {
		switch sec.kind {
		case "systemd-boot":
			for _, e := range sec.entries {
				title := e.Title
				if title == "" {
					title = baseName(e.Path)
				}
				items = append(items, simpleItem{
					kind:      simpleMenuEntry,
					menuTitle: title,
					menuSub:   baseName(e.Path),
					menuKind:  sec.kind,
				})
			}
		case "grub":
			for idx, e := range sec.grubEntries {
				val := e.Title
				if e.ID != "" {
					val = e.ID
				}
				isDef := false
				if m.pendingDefault != "" {
					// while a selection is pending, show only that one
					if m.pendingDefault == val || m.pendingDefault == e.Title || m.pendingDefault == e.ID {
						isDef = true
					}
				} else {
					dh := strings.TrimSpace(sec.defaultHint)
					if dh != "" {
						if dh == val || dh == e.Title || dh == e.ID {
							isDef = true
						} else if n, err := strconv.Atoi(dh); err == nil && n == idx {
							isDef = true
						}
					}
				}
				items = append(items, simpleItem{
					kind:       simpleMenuEntry,
					menuTitle:  e.Title,
					menuSub:    sec.title,
					menuKind:   sec.kind,
					grubSecIdx: i,
					grubValue:  val,
					isDefault:  isDef,
				})
			}
		}
	}
	// show os-prober results only if nothing else was found (avoid duplicates/confusion)
	hasActionable := false
	for _, it := range items {
		if it.kind == simpleEntry || it.kind == simpleMenuEntry {
			hasActionable = true
			break
		}
	}
	if !hasActionable && len(m.probes) > 0 {
		seen := map[string]bool{}
		for _, p := range m.probes {
			key := p.Long + "|" + p.Device
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, simpleItem{
				kind:      simpleMenuEntry,
				menuTitle: p.Long,
				menuSub:   p.Device,
				menuKind:  "os-prober",
			})
		}
	}
	for _, c := range m.createCandidates() {
		if c.exists {
			continue
		}
		c := c
		items = append(items, simpleItem{kind: simpleCandidate, cand: &c})
	}
	// remembered external devices: always visible, can be scanned again
	seenSrc := map[string]bool{}
	for _, it := range items {
		if it.menuKind == "grub" && it.menuSub != "" {
			// menuSub for external grub is like "GRUB (/dev/sdb1)"; recover dev
			if i := strings.LastIndex(it.menuSub, "("); i >= 0 && strings.HasSuffix(it.menuSub, ")") {
				seenSrc[it.menuSub[i+1:len(it.menuSub)-1]] = true
			}
		}
	}
	for _, path := range devices.Load() {
		if seenSrc[path] {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		seenSrc[path] = true
		items = append(items, simpleItem{kind: simpleSource, menuTitle: path, menuKind: "device", sourceDev: path})
	}
	return items
}

func (m *appModel) updateSimple(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	items := m.simpleItems()
	if m.simpleCursor >= len(items) {
		m.simpleCursor = max(0, len(items)-1)
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "enter", "y":
		if m.pendingApply != nil {
			act := m.pendingApply
			m.pendingApply = nil
			m.pendingDefault = ""
			m.mode = modeNormal
			return m, act.run()
		}
		if m.simpleCursor < len(items) {
			si := items[m.simpleCursor]
			switch si.kind {
			case simpleCandidate:
				return m.addSimpleCandidate(*si.cand)
			case simpleEntry:
				return m.setDefaultSimple(*si.entry)
			case simpleMenuEntry:
				if si.menuKind == "os-prober" {
					m.status, m.statusErr = i18n.T("This is a detected OS (os-prober). Use the bootloader/device entry to set default."), false
					return m, nil
				}
				m.pendingDefault = si.grubValue
				if m.pendingDefault == "" {
					m.pendingDefault = si.menuTitle
				}
				act := m.buildMenuApplyAction(si)
				if act == nil {
					return m, nil
				}
				m.pendingApply = act
				m.status, m.statusErr = fmt.Sprintf(i18n.T("Selected: %s. Press Enter to confirm."), si.menuTitle), false
				return m, nil
			case simpleSource:
				p := devices.PartFromScan(m.scan, si.sourceDev)
				if m.isMounted(p.Path) {
					unmountDevice(p.Path)
				}
				m.status, m.statusErr = fmt.Sprintf(i18n.T("scan device %s"), p.Path), false
				return m, scanDeviceCmd(p)
			}
		}
	case "A":
		m.simpleMode = false
		m.status = ""
		m.pendingDefault = ""
		m.pendingApply = nil
		return m, nil
	case "esc":
		m.pendingDefault = ""
		m.pendingApply = nil
		return m, nil
	case "L":
		i18n.Toggle()
		_ = i18n.Save()
		if i18n.Lang() == "ru" {
			m.status, m.statusErr = "Язык: русский", false
		} else {
			m.status, m.statusErr = "Language: English", false
		}
		return m, nil
	case "r":
		m.status = ""
		return m, refreshAll()
	case "p":
		if !m.probing {
			m.probing = true
			m.status, m.statusErr = i18n.T("Scanning for installed operating systems (os-prober)…"), false
			return m, runProber()
		}
		return m, nil
	case "d":
		m.mode = modeDevice
		m.deviceCursor = 0
		m.status = ""
		return m, nil
	case "u":
		return m, undoLastCmd()
	case "up", "k":
		if m.simpleCursor > 0 {
			m.simpleCursor--
		}
	case "down", "j":
		if m.simpleCursor < len(items)-1 {
			m.simpleCursor++
		}
	case "+", "=":
		if m.simpleCursor < len(items) && items[m.simpleCursor].kind == simpleEntry {
			it := items[m.simpleCursor].entry
			return m.moveUpSimple(*it)
		}
	case "-":
		if m.simpleCursor < len(items) && items[m.simpleCursor].kind == simpleEntry {
			it := items[m.simpleCursor].entry
			return m.moveDownSimple(*it)
		}
	case "a":
		if m.simpleCursor < len(items) && items[m.simpleCursor].kind == simpleCandidate {
			return m.addSimpleCandidate(*items[m.simpleCursor].cand)
		}
	case "n":
		if m.simpleCursor < len(items) && items[m.simpleCursor].kind == simpleEntry {
			it := items[m.simpleCursor].entry
			undo := []string{"-N"}
			if m.boot != nil && m.boot.BootNext != "" {
				undo = []string{"-n", m.boot.BootNext}
			}
			j := &journal.Entry{Forward: []string{"-n", it.Num}, Undo: undo}
			return m, applyOp(fmt.Sprintf(i18n.T("BootNext Boot%s"), it.Num), j, func() error {
				return efi.SetBootNext(it.Num)
			}, nil)
		}
	}
	return m, nil
}

func (m *appModel) moveUpSimple(it displayItem) (tea.Model, tea.Cmd) {
	newOrder, res := moveInOrder(m.boot.Order, it.Num, -1)
	switch res {
	case notInOrder:
		added := appendToOrder(m.boot.Order, it.Num)
		j := &journal.Entry{Forward: []string{"-o", strings.Join(added, ",")}, Undo: orderUndoArgs(m.boot.Order)}
		return m, applyOp(i18n.T("add to boot order"), j, func() error { return efi.SetOrder(added) }, nil)
	case alreadyAtEdge:
		m.status, m.statusErr = i18n.T("already first in boot order"), false
		return m, nil
	}
	j := &journal.Entry{Forward: []string{"-o", strings.Join(newOrder, ",")}, Undo: orderUndoArgs(m.boot.Order)}
	return m, applyOp(i18n.T("move up"), j, func() error { return efi.SetOrder(newOrder) }, nil)
}

func (m *appModel) moveDownSimple(it displayItem) (tea.Model, tea.Cmd) {
	newOrder, res := moveInOrder(m.boot.Order, it.Num, +1)
	switch res {
	case notInOrder:
		m.status, m.statusErr = i18n.T("entry is already not in boot order"), false
		return m, nil
	case alreadyAtEdge:
		m.status, m.statusErr = i18n.T("already last in boot order"), false
		return m, nil
	}
	j := &journal.Entry{Forward: []string{"-o", strings.Join(newOrder, ",")}, Undo: orderUndoArgs(m.boot.Order)}
	return m, applyOp(i18n.T("move down"), j, func() error { return efi.SetOrder(newOrder) }, nil)
}

func (m *appModel) setDefaultSimple(it displayItem) (tea.Model, tea.Cmd) {
	newOrder, already := moveToFront(m.boot.Order, it.Num)
	if already {
		m.status, m.statusErr = i18n.T("already the default boot entry"), false
		return m, nil
	}
	j := &journal.Entry{Forward: []string{"-o", strings.Join(newOrder, ",")}, Undo: orderUndoArgs(m.boot.Order)}
	return m, applyOp(fmt.Sprintf(i18n.T("default entry Boot%s"), it.Num), j, func() error { return efi.SetOrder(newOrder) }, nil)
}

func (m *appModel) addSimpleCandidate(c createCandidate) (tea.Model, tea.Cmd) {
	if c.exists {
		m.status, m.statusErr = fmt.Sprintf(i18n.T("entry already exists: %s"), c.label), false
		return m, nil
	}
	if !c.canCreate {
		m.status, m.statusErr = i18n.T("✗ no ESP partition (disk/number) found for efibootmgr"), true
		return m, nil
	}
	j := &journal.Entry{Forward: []string{"-c", "-d", c.disk, "-p", strconv.Itoa(c.part), "-L", c.label, "-l", c.efiPath}}
	return m, applyOp(fmt.Sprintf(i18n.T("create entry %s"), c.label), j, func() error {
		return efi.CreateEntry(c.disk, c.part, c.label, c.efiPath)
	}, nil)
}

func (m *appModel) buildMenuApplyAction(si simpleItem) *confirmAction {
	switch si.menuKind {
	case "grub":
		sec := m.sectionAt(si.grubSecIdx)
		if sec == nil || sec.kv == nil {
			return nil
		}
		if sec.external {
			if sec.sourceDev == "" {
				m.status, m.statusErr = i18n.T("This GRUB menu is from another disk (read-only). Boot that OS's system to change its default, or I can add external GRUB editing if needed."), false
				return nil
			}
			dev := sec.sourceDev
			cfgRel := sec.cfgRel
			val := si.grubValue
			title := si.menuTitle
			secIdx := si.grubSecIdx
			return &confirmAction{
				title: i18n.T("Set default and apply GRUB"),
				desc:  fmt.Sprintf(i18n.T("Set GRUB default to \"%s\" on %s and regenerate config? (mounts disk read-write)"), title, dev),
				run: func() tea.Cmd {
					return applyOp(fmt.Sprintf(i18n.T("Default OS set to \"%s\" on %s"), title, dev), nil, func() error {
						return applyExternalGrubDefault(dev, cfgRel, val)
					}, func() {
						if s := m.sectionAt(secIdx); s != nil {
							s.defaultHint = val
						}
					})
				},
			}
		}
		sec.kv.Set(grub.KeyDefault, si.grubValue)
		j := &journal.Entry{File: &journal.FileChange{Path: sec.kv.Path, Backup: sec.kv.Path + ".dmboot.bak"}}
		secIdx := si.grubSecIdx
		val := si.grubValue
		title := si.menuTitle
		return &confirmAction{
			title: i18n.T("Set default and apply GRUB"),
			desc:  fmt.Sprintf(i18n.T("Set GRUB default to \"%s\" and regenerate %s?"), si.menuTitle, sec.applyPath),
			run: func() tea.Cmd {
				return applyOp(fmt.Sprintf(i18n.T("Default OS set to \"%s\""), title), j, func() error {
					if err := kvfile.SaveWithBackup(sec.kv.Path, sec.kv.Render()); err != nil {
						return err
					}
					return grub.Apply(sec.applyPath)
				}, func() {
					sec.clearDirty()
					if s := m.sectionAt(secIdx); s != nil {
						s.defaultHint = val
					}
				})
			},
		}
	case "systemd-boot":
		for _, sec := range m.sections {
			if sec.kind == "systemd-boot" && sec.kv != nil {
				sec.kv.Set("default", si.menuSub)
				j := &journal.Entry{File: &journal.FileChange{Path: sec.kv.Path, Backup: sec.kv.Path + ".dmboot.bak"}}
				title := si.menuTitle
				val := si.menuSub
				return &confirmAction{
					title: i18n.T("Set default and apply"),
					desc:  fmt.Sprintf(i18n.T("Set default entry to \"%s\" in %s?"), title, sec.kv.Path),
					run: func() tea.Cmd {
						return applyOp(fmt.Sprintf(i18n.T("Default OS set to \"%s\""), title), j, func() error {
							return kvfile.SaveWithBackup(sec.kv.Path, sec.kv.Render())
						}, func() {
							sec.clearDirty()
							if s := m.sectionAt(si.grubSecIdx); s != nil {
								s.defaultHint = val
							}
						})
					},
				}
			}
		}
	case "freebsd":
		var fsec *loaderSection
		for i := range m.sections {
			if m.sections[i].kind == "freebsd" {
				fsec = m.sections[i]
				break
			}
		}
		if fsec == nil || fsec.kv == nil {
			return nil
		}
		fsec.kv.Set(freebsd.KeyDefaultKernel, si.grubValue)
		fsec.kv.Set(freebsd.KeyAutobootDelay, si.grubValue)
		return &confirmAction{
			title: i18n.T("Set default and apply"),
			desc:  fmt.Sprintf(i18n.T("Set FreeBSD default kernel to \"%s\" in %s?"), si.menuTitle, fsec.kv.Path),
			run: func() tea.Cmd {
				return applyOp(fmt.Sprintf(i18n.T("Default OS set to \"%s\""), si.menuTitle), nil, func() error {
					return kvfile.SaveWithBackup(fsec.kv.Path, fsec.kv.Render())
				}, func() { fsec.clearDirty() })
			},
		}
	case "limine":
		return nil
	}
	m.status, m.statusErr = i18n.T("Menu entries are managed by the bootloader (open Advanced mode with A)"), false
	return nil
}

func (m *appModel) selectSimpleMenuEntry(si simpleItem) (tea.Model, tea.Cmd) {
	act := m.buildMenuApplyAction(si)
	if act == nil {
		return m, nil
	}
	m.mode = modeConfirm
	m.pendingConfirm = act
	return m, nil
}

func (m *appModel) renderSimple() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(" dmboot "))
	b.WriteString("  " + i18n.T("Simple boot setup"))
	if dryRun {
		b.WriteString(" " + badgeDry.Render(" dry-run "))
	}
	b.WriteString("\n\n")
	b.WriteString(sectionStyle.Render(i18n.T("Choose system and boot order")) + "\n")
	b.WriteString(dimStyle.Render(i18n.T("Top entry boots first. Move your OS up and press Enter to make it default.")) + "\n")
	if m.pendingDefault != "" {
		b.WriteString(defaultStyle.Render(fmt.Sprintf(i18n.T("Selected as default: %s — press Enter to confirm."), m.pendingDefault)) + "\n")
	}
	b.WriteString("\n")

	items := m.simpleItems()
	if m.bootErr != nil {
		b.WriteString("  " + dimStyle.Render(i18n.T("UEFI:")) + " " + errStyle.Render(m.bootErr.Error()) + "\n")
	} else if m.boot == nil {
		b.WriteString("  " + dimStyle.Render(i18n.T("reading efibootmgr…")) + "\n")
	}
	if m.scanErr != nil {
		b.WriteString("  " + dimStyle.Render(i18n.T("Scan:")) + " " + errStyle.Render(m.scanErr.Error()) + "\n")
	}
	if m.probing {
		b.WriteString("  " + dimStyle.Render(i18n.T("scanning systems…")) + "\n")
	} else if m.probeErr != nil {
		b.WriteString("  " + dimStyle.Render(i18n.T("os-prober:")) + " " + errStyle.Render(m.probeErr.Error()) + "\n")
	}
	if m.bootErr != nil || m.boot == nil || m.scanErr != nil || m.probing || m.probeErr != nil {
		b.WriteString("\n")
	}
	if len(items) == 0 {
		b.WriteString("  " + dimStyle.Render(i18n.T("No systems found. Press r to refresh, p to scan for OSes (os-prober), A for advanced mode.")) + "\n")
	}
	def := ""
	if m.boot != nil {
		def = m.boot.DefaultNum()
	}
	for i, si := range items {
		prefix := "  "
		if i == m.simpleCursor {
			prefix = cursorStyle.Render("▶ ")
		}
		switch si.kind {
		case simpleEntry:
			it := si.entry
			pos := "  "
			if it.inOrder {
				pos = fmt.Sprintf("%d.", it.pos+1)
			}
			marker := "  "
			if def != "" && it.Num == def {
				marker = defaultStyle.Render("★ ")
			}
			name := it.Name
			style := entryActiveStyle
			if !it.Active {
				style = inactiveStyle
			}
			b.WriteString(prefix + marker + style.Render(fmt.Sprintf("%-2s %s", pos, name)))
			if m.boot != nil && it.Num == m.boot.CurrentBoot {
				b.WriteString(" " + currentStyle.Render(i18n.T("[current]")))
			}
			b.WriteString("\n")
		case simpleMenuEntry:
			label := si.menuTitle
			marker := "  "
			if si.isDefault {
				marker = defaultStyle.Render("★ ")
			}
			switch si.menuKind {
			case "grub":
				src := "[GRUB]"
				b.WriteString(prefix + marker + "• " + label + dimStyle.Render("  "+src) + "\n")
			case "os-prober":
				b.WriteString(prefix + marker + "• " + label + dimStyle.Render("  [found OS]") + "\n")
			default:
				b.WriteString(prefix + marker + "• " + label + dimStyle.Render("  ["+si.menuKind+"]") + "\n")
			}
		case simpleCandidate:
			c := si.cand
			state := accentStyle.Render("+ ")
			extra := ""
			if !c.canCreate {
				state = errStyle.Render("! ")
				extra = " " + dimStyle.Render(i18n.T("(mount ESP to add)"))
			}
			b.WriteString(prefix + state + c.label + dimStyle.Render(i18n.T("  — not added yet")) + extra + "\n")
		case simpleSource:
			b.WriteString(prefix + "  " + accentStyle.Render(" ") + si.menuTitle + dimStyle.Render("  ["+i18n.T("saved device")+"]") + "\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(m.renderStatusAndFooter(i18n.T(
		" ↑/↓ select · +/- move · Enter default/add · n boot once · p scan OSes · d devices · r refresh · A advanced · L language · q quit ")))
	return b.String()
}
