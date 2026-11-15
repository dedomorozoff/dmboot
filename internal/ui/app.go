// Package ui holds the bubbletea v2 application.
package ui

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"dmboot/internal/detect"
	"dmboot/internal/devices"
	"dmboot/internal/efi"
	"dmboot/internal/i18n"
	"dmboot/internal/journal"
)

// New returns the root model of the application.
func New() tea.Model { return &appModel{simpleMode: true} }

// dryRun disables all mutations; operations are only journaled.
var dryRun bool

// SetDryRun enables dry-run mode (all changes are shown, none executed).
func SetDryRun(v bool) { dryRun = v }

type mode int

const (
	modeNormal mode = iota
	modeConfirm
	modeInput
	modeCreate
	modeDevice
)

type appModel struct {
	width, height int

	boot    *efi.Info
	bootErr error

	scan    *detect.Report
	scanErr error

	tab        int // 0 = UEFI entries, 1 = loader settings, 2 = journal
	cursor     int // tab 0 cursor
	loadCursor int // tab 1 cursor

	simpleMode     bool
	simpleCursor   int
	pendingDefault string
	pendingApply   *confirmAction

	sections []*loaderSection

	mode           mode
	pendingConfirm *confirmAction
	pendingInput   *inputTarget
	inputBuf       string
	inputCursor    int

	createCursor int // cursor in the "add entry" modal
	deviceCursor int

	probing  bool // os-prober is running
	probes   []detect.OSProbe
	probeErr error

	status    string
	statusErr bool
}

// displayItem is a boot entry as shown in the list: either in BootOrder
// (with its position) or not in the order at all.
type displayItem struct {
	efi.Entry
	inOrder bool
	pos     int // 0-based position in BootOrder, -1 when not in order
}

// confirmAction is a dangerous operation awaiting confirmation.
type confirmAction struct {
	title string
	desc  string
	run   func() tea.Cmd
}

// inputTarget describes what an input modal edits. secIdx < 0 means the
// UEFI menu timeout handled through efibootmgr.
type inputTarget struct {
	secIdx   int
	key      string
	numeric  bool
	allowNeg bool
}

// messages -------------------------------------------------------------------

type bootLoadedMsg struct {
	info *efi.Info
	err  error
}

type scanDoneMsg struct {
	rep *detect.Report
	err error
}

type opDoneMsg struct {
	desc      string
	err       error
	onSuccess func()
}

type osProberMsg struct {
	probes []detect.OSProbe
	err    error
}

type undoDoneMsg struct {
	desc string
	err  error
}

func loadBoot() tea.Cmd {
	return func() tea.Msg {
		info, err := efi.Read()
		return bootLoadedMsg{info: info, err: err}
	}
}

func loadScan() tea.Cmd {
	return func() tea.Msg {
		rep, err := detect.Scan()
		return scanDoneMsg{rep: rep, err: err}
	}
}

func refreshAll() tea.Cmd {
	return tea.Batch(loadBoot(), loadScan())
}

// applyOp runs a mutating operation in the background and reports the
// outcome via opDoneMsg. Requires root. When j is non-nil, the operation
// is recorded in the journal (on success, or as dry-run entry).
func applyOp(desc string, j *journal.Entry, fn func() error, onSuccess func()) tea.Cmd {
	return func() tea.Msg {
		if dryRun {
			if j != nil {
				j.Time, j.Desc, j.Dry = time.Now(), desc, true
				_ = journal.Append(journal.Path(), *j)
			}
			return opDoneMsg{desc: "DRY-RUN: " + desc}
		}
		if os.Geteuid() != 0 {
			return opDoneMsg{desc: desc, err: errors.New(i18n.T("root required (run sudo dmboot)"))}
		}
		err := fn()
		if err == nil && j != nil {
			j.Time, j.Desc = time.Now(), desc
			_ = journal.Append(journal.Path(), *j)
		}
		return opDoneMsg{desc: desc, err: err, onSuccess: onSuccess}
	}
}

// model ----------------------------------------------------------------------

func (m *appModel) Init() tea.Cmd {
	return refreshAll()
}

func (m *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case bootLoadedMsg:
		m.boot, m.bootErr = msg.info, msg.err
		if n := len(m.displayItems()); m.cursor >= n {
			m.cursor = max(0, n-1)
		}

	case scanDoneMsg:
		m.scan, m.scanErr = msg.rep, msg.err
		if !m.anyDirty() {
			m.buildSections()
		}

	case opDoneMsg:
		m.mode = modeNormal
		if msg.err != nil {
			m.status, m.statusErr = "✗ "+msg.desc+": "+msg.err.Error(), true
			m.pendingDefault = ""
			m.pendingApply = nil
		} else {
			m.status, m.statusErr = "✓ "+msg.desc, false
			m.pendingDefault = ""
			m.pendingApply = nil
			if msg.onSuccess != nil {
				msg.onSuccess()
			}
		}
		return m, loadBoot()

	case osProberMsg:
		m.probing = false
		m.probes, m.probeErr = msg.probes, msg.err
		if msg.err != nil {
			m.status, m.statusErr = "✗ "+i18n.T("os-prober")+": "+msg.err.Error(), true
		} else {
			m.status, m.statusErr = "✓ "+fmt.Sprintf(i18n.T("os-prober: %d systems found"), len(msg.probes)), false
		}

	case deviceScannedMsg:
		if msg.err != nil {
			m.status, m.statusErr = "✗ "+fmt.Sprintf(i18n.T("scan device %s"), msg.part.Path)+": "+msg.err.Error(), true
		} else if len(msg.loaders) == 0 {
			m.status, m.statusErr = fmt.Sprintf(i18n.T("No boot configs found on %s"), msg.part.Path), false
		} else {
			if m.scan == nil {
				m.scan = &detect.Report{}
			}
			for _, l := range msg.loaders {
				dup := false
				for _, e := range m.scan.Loaders {
					if e.Kind == l.Kind && e.Path == l.Path {
						dup = true
						break
					}
				}
				if !dup {
					m.scan.Loaders = append(m.scan.Loaders, l)
				}
			}
			m.buildSections()
			devices.Add(msg.part.Path)
			m.status, m.statusErr = "✓ "+fmt.Sprintf(i18n.T("Found %d boot config(s) on %s"), len(msg.loaders), msg.part.Path), false
		}

	case undoDoneMsg:
		if msg.err != nil {
			m.status, m.statusErr = "✗ "+msg.desc+": "+msg.err.Error(), true
		} else {
			m.status, m.statusErr = "✓ "+msg.desc, false
		}
		return m, loadBoot()

	case tea.KeyPressMsg:
		switch m.mode {
		case modeConfirm:
			return m.updateConfirm(msg)
		case modeInput:
			return m.updateInput(msg)
		case modeCreate:
			return m.updateCreate(msg)
		case modeDevice:
			return m.updateDevice(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	return m, nil
}

func (m *appModel) updateNormal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.simpleMode {
		return m.updateSimple(msg)
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.tab == 0 {
			return m, tea.Quit
		}
		m.status = ""
		return m, nil

	case "tab", "left", "right":
		m.tab = (m.tab + 1) % 3
		m.status = ""
		return m, nil
	case "1", "2", "3":
		m.tab, m.status = int(msg.String()[0]-'1'), ""
		return m, nil

	case "A":
		m.simpleMode = true
		m.status = ""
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

	case "u":
		return m, undoLastCmd()

	case "r":
		m.status = ""
		return m, refreshAll()
	}
	if m.tab == 0 {
		return m.updateEntries(msg)
	}
	if m.tab == 1 {
		return m.updateLoader(msg)
	}
	return m, nil
}

// tab 0: UEFI entries ----------------------------------------------------------

func (m *appModel) updateEntries(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	items := m.displayItems()
	switch msg.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(items)-1 {
			m.cursor++
		}

	case "+", "=":
		return m.moveUp(items)
	case "-":
		return m.moveDown(items)

	case "d", "enter":
		return m.setDefault(items)
	case "a":
		if it := m.itemAt(items); it != nil {
			j := &journal.Entry{
				Forward: activeArgs(it.Num, !it.Active),
				Undo:    activeArgs(it.Num, it.Active),
			}
			return m, applyOp(
				fmt.Sprintf(i18n.T("toggle Boot%s"), it.Num), j, func() error {
					return efi.SetActive(it.Num, !it.Active)
				}, nil)
		}
	case "n":
		if it := m.itemAt(items); it != nil {
			undo := []string{"-N"} // no BootNext was set
			if m.boot != nil && m.boot.BootNext != "" {
				undo = []string{"-n", m.boot.BootNext}
			}
			j := &journal.Entry{
				Forward: []string{"-n", it.Num},
				Undo:    undo,
			}
			return m, applyOp(
				fmt.Sprintf(i18n.T("BootNext Boot%s"), it.Num), j, func() error {
					return efi.SetBootNext(it.Num)
				}, nil)
		}
	case "t":
		m.mode = modeInput
		m.pendingInput = &inputTarget{secIdx: -1, numeric: true}
		m.inputBuf, m.inputCursor = "", 0
	case "c":
		m.mode = modeCreate
		m.createCursor = 0
	case "x":
		if it := m.itemAt(items); it != nil {
			num := it.Num
			name := it.Name
			m.mode = modeConfirm
			m.pendingConfirm = &confirmAction{
				title: i18n.T("Delete entry"),
				desc:  fmt.Sprintf(i18n.T("Delete Boot%s \"%s\"?\nThe entry will be removed from UEFI. This cannot be undone."), num, name),
				run: func() tea.Cmd {
					j := &journal.Entry{
						Forward: []string{"-b", num, "-B"},
					}
					return applyOp(fmt.Sprintf(i18n.T("delete Boot%s"), num), j, func() error {
						return efi.Delete(num)
					}, nil)
				},
			}
		}
	}
	return m, nil
}

// modals -----------------------------------------------------------------------

func (m *appModel) updateConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "enter":
		act := m.pendingConfirm
		m.pendingConfirm, m.mode = nil, modeNormal
		if act != nil && act.run != nil {
			return m, act.run()
		}
	case "n", "esc", "q":
		m.pendingConfirm, m.mode = nil, modeNormal
		m.pendingDefault = ""
	}
	return m, nil
}

func (m *appModel) updateInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.pendingInput, m.mode = nil, modeNormal
		return m, nil
	case "enter":
		return m.submitInput()
	case "backspace", "delete", "ctrl+h":
		if m.inputCursor > 0 {
			i := m.inputCursor - 1
			m.inputBuf = m.inputBuf[:i] + m.inputBuf[i+1:]
			m.inputCursor--
		}
	case "left":
		if m.inputCursor > 0 {
			m.inputCursor--
		}
	case "right":
		if m.inputCursor < len(m.inputBuf) {
			m.inputCursor++
		}
	default:
		if s := msg.String(); len(s) > 0 && len([]rune(s)) == 1 && s[0] >= 32 &&
			len(m.inputBuf) < 64 {
			m.inputBuf = m.inputBuf[:m.inputCursor] + s + m.inputBuf[m.inputCursor:]
			m.inputCursor++
		}
	}
	return m, nil
}

func (m *appModel) submitInput() (tea.Model, tea.Cmd) {
	t := m.pendingInput
	val := strings.TrimSpace(m.inputBuf)
	m.pendingInput, m.mode = nil, modeNormal
	if t == nil {
		return m, nil
	}
	if t.numeric {
		n, err := strconv.Atoi(val)
		if err != nil || (n < 0 && !t.allowNeg) {
			m.status, m.statusErr = i18n.T("✗ enter a whole number"), true
			return m, nil
		}
	}
	if t.secIdx < 0 { // UEFI menu timeout
		n, _ := strconv.Atoi(val) // validated above
		undo := []string{"-T"}    // no timeout was set
		if m.boot != nil && m.boot.Timeout >= 0 {
			undo = []string{"-t", strconv.Itoa(m.boot.Timeout)}
		}
		j := &journal.Entry{
			Forward: []string{"-t", strconv.Itoa(n)},
			Undo:    undo,
		}
		return m, applyOp(fmt.Sprintf(i18n.T("timeout %ds"), n), j, func() error {
			return efi.SetTimeout(n)
		}, nil)
	}
	sec := m.sectionAt(t.secIdx)
	if sec == nil {
		return m, nil
	}
	sec.kv.Set(t.key, val)
	sec.markDirty(t.key)
	m.status, m.statusErr = fmt.Sprintf(i18n.T("changed: %s=%s (unsaved)"), t.key, val), false
	return m, nil
}

// tab 0 helpers ------------------------------------------------------------------

// createCandidate is an OS/bootloader on the ESP that has no UEFI entry yet.
type createCandidate struct {
	label     string
	efiPath   string // UEFI backslash path, e.g. \EFI\Microsoft\Bootmgfw.efi
	desc      string
	disk      string
	part      int
	exists    bool // an equivalent UEFI entry already exists
	canCreate bool // we know disk+partition to pass to efibootmgr
}

func (m *appModel) createCandidates() []createCandidate {
	if m.scan == nil {
		return nil
	}
	var cands []createCandidate

	add := func(label, nameSub, pathSub string, l detect.Loader) {
		c := createCandidate{
			label:   label,
			efiPath: efiPathFrom(l),
			desc:    l.Path,
			exists:  entryExists(m.boot, nameSub, pathSub),
		}
		m.fillESP(&c)
		c.canCreate = c.canCreate && !c.exists
		cands = append(cands, c)
	}

	if wl := windowsLoader(m.scan); wl != nil {
		add("Windows Boot Manager", "windows boot manager", `\efi\microsoft`, *wl)
	}
	for _, l := range m.scan.Loaders {
		switch l.Kind {
		case "freebsd":
			add("FreeBSD", "freebsd", `freebsd`, l)
		case "openbsd":
			add("OpenBSD", "openbsd", `openbsd`, l)
		case "netbsd":
			add("NetBSD", "netbsd", `netbsd`, l)
		}
	}
	return cands
}

// fillESP finds a usable ESP partition (disk + partition number) for
// efibootmgr -d/-p.
func (m *appModel) fillESP(c *createCandidate) {
	for i := range m.scan.ESPParts {
		p := m.scan.ESPParts[i]
		if p.Parent != "" && p.PartN > 0 {
			c.disk, c.part = p.DiskPath(), p.PartN
			c.canCreate = true
			return
		}
	}
	c.canCreate = false
}

// entryExists reports whether a UEFI entry matching name or path is present.
func entryExists(boot *efi.Info, nameSub, pathSub string) bool {
	if boot == nil {
		return false
	}
	for _, e := range boot.Entries {
		if strings.Contains(strings.ToLower(e.Name), nameSub) {
			return true
		}
		if strings.Contains(strings.ReplaceAll(strings.ToLower(e.Path), "/", `\`), pathSub) {
			return true
		}
	}
	return false
}

// windowsLoader picks the best Windows loader file (Bootmgfw.efi first).
func windowsLoader(rep *detect.Report) *detect.Loader {
	var best *detect.Loader
	for i := range rep.Loaders {
		l := &rep.Loaders[i]
		if l.Kind != "windows" {
			continue
		}
		if best == nil || (!strings.HasSuffix(strings.ToLower(best.Path), "bootmgfw.efi") &&
			strings.HasSuffix(strings.ToLower(l.Path), "bootmgfw.efi")) {
			best = l
		}
	}
	return best
}

// efiPathFrom converts an ESP file path to UEFI notation.
func efiPathFrom(l detect.Loader) string {
	p := l.Path
	if l.ESP != "" && strings.HasPrefix(p, l.ESP) {
		p = strings.TrimPrefix(p[len(l.ESP):], "/")
	}
	return `\` + strings.ReplaceAll(p, "/", `\`)
}

func (m *appModel) updateCreate(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cands := m.createCandidates()
	switch msg.String() {
	case "esc", "n", "q":
		m.mode = modeNormal
		return m, nil
	case "up", "k":
		if m.createCursor > 0 {
			m.createCursor--
		}
	case "down", "j":
		if m.createCursor < len(cands)-1 {
			m.createCursor++
		}
	case "enter":
		if m.createCursor >= len(cands) {
			return m, nil
		}
		c := cands[m.createCursor]
		m.mode = modeNormal
		switch {
		case c.exists:
			m.status, m.statusErr = fmt.Sprintf(i18n.T("entry already exists: %s"), c.label), false
		case !c.canCreate:
			m.status, m.statusErr = i18n.T("✗ no ESP partition (disk/number) found for efibootmgr"), true
		default:
			j := &journal.Entry{
				Forward: []string{
					"-c", "-d", c.disk, "-p", strconv.Itoa(c.part),
					"-L", c.label, "-l", c.efiPath,
				},
			}
			return m, applyOp(fmt.Sprintf(i18n.T("create entry %s"), c.label), j, func() error {
				return efi.CreateEntry(c.disk, c.part, c.label, c.efiPath)
			}, nil)
		}
	}
	return m, nil
}

func (m *appModel) renderCreate() string {
	cands := m.createCandidates()
	var body strings.Builder
	body.WriteString(sectionStyle.Render(i18n.T(" Add boot entry ")) + "\n\n")
	if len(cands) == 0 {
		body.WriteString(dimStyle.Render(i18n.T("no candidates found (no loader files on ESP)")) + "\n")
	}
	for i, c := range cands {
		prefix := "  "
		if i == m.createCursor {
			prefix = cursorStyle.Render("▶ ")
		}
		state := accentStyle.Render("+ ")
		if c.exists {
			state = dimStyle.Render("✓ ")
		} else if !c.canCreate {
			state = errStyle.Render("! ")
		}
		body.WriteString(prefix + state + c.label +
			dimStyle.Render("  "+c.efiPath) + "\n")
		body.WriteString(dimStyle.Render("      "+c.desc) + "\n")
		if c.exists {
			body.WriteString(dimStyle.Render(i18n.T("      entry already exists")) + "\n")
		} else if !c.canCreate {
			body.WriteString(errStyle.Render(i18n.T("      ESP not mounted — mount it and refresh (r)")) + "\n")
		}
	}
	body.WriteString("\n" + footerStyle.Render(i18n.T(" enter — create · esc — cancel ")))
	return lip.Place(m.modalWidth(64), 14, lip.Center, lip.Center, modalStyle.Render(body.String()))
}

func (m *appModel) itemAt(items []displayItem) *displayItem {
	if m.cursor < len(items) {
		return &items[m.cursor]
	}
	return nil
}

func (m *appModel) moveUp(items []displayItem) (tea.Model, tea.Cmd) {
	it := m.itemAt(items)
	if it == nil {
		return m, nil
	}
	newOrder, res := moveInOrder(m.boot.Order, it.Num, -1)
	switch res {
	case notInOrder:
		added := appendToOrder(m.boot.Order, it.Num)
		j := &journal.Entry{
			Forward: []string{"-o", strings.Join(added, ",")},
			Undo:    orderUndoArgs(m.boot.Order),
		}
		return m, applyOp(i18n.T("add to boot order"), j, func() error {
			return efi.SetOrder(added)
		}, nil)
	case alreadyAtEdge:
		m.status, m.statusErr = i18n.T("already first in boot order"), false
		return m, nil
	}
	j := &journal.Entry{
		Forward: []string{"-o", strings.Join(newOrder, ",")},
		Undo:    orderUndoArgs(m.boot.Order),
	}
	return m, applyOp(i18n.T("move up"), j, func() error {
		return efi.SetOrder(newOrder)
	}, nil)
}

func (m *appModel) moveDown(items []displayItem) (tea.Model, tea.Cmd) {
	it := m.itemAt(items)
	if it == nil {
		return m, nil
	}
	newOrder, res := moveInOrder(m.boot.Order, it.Num, +1)
	switch res {
	case notInOrder:
		m.status, m.statusErr = i18n.T("entry is already not in boot order"), false
		return m, nil
	case alreadyAtEdge:
		m.status, m.statusErr = i18n.T("already last in boot order"), false
		return m, nil
	}
	j := &journal.Entry{
		Forward: []string{"-o", strings.Join(newOrder, ",")},
		Undo:    orderUndoArgs(m.boot.Order),
	}
	return m, applyOp(i18n.T("move down"), j, func() error {
		return efi.SetOrder(newOrder)
	}, nil)
}

func (m *appModel) setDefault(items []displayItem) (tea.Model, tea.Cmd) {
	it := m.itemAt(items)
	if it == nil {
		return m, nil
	}
	newOrder, already := moveToFront(m.boot.Order, it.Num)
	if already {
		m.status, m.statusErr = i18n.T("already the default boot entry"), false
		return m, nil
	}
	j := &journal.Entry{
		Forward: []string{"-o", strings.Join(newOrder, ",")},
		Undo:    orderUndoArgs(m.boot.Order),
	}
	return m, applyOp(fmt.Sprintf(i18n.T("default entry Boot%s"), it.Num), j, func() error {
		return efi.SetOrder(newOrder)
	}, nil)
}

// journal arg helpers ---------------------------------------------------------

func orderUndoArgs(order []string) []string {
	if len(order) == 0 {
		return nil
	}
	return []string{"-o", strings.Join(order, ",")}
}

func activeArgs(num string, active bool) []string {
	if active {
		return []string{"-b", num, "-a"}
	}
	return []string{"-b", num, "-A"}
}

// display ---------------------------------------------------------------------

// displayItems returns entries in BootOrder first, the rest after.
func (m *appModel) displayItems() []displayItem {
	if m.boot == nil {
		return nil
	}
	byNum := make(map[string]efi.Entry, len(m.boot.Entries))
	for _, e := range m.boot.Entries {
		byNum[e.Num] = e
	}
	var items []displayItem
	for pos, num := range m.boot.Order {
		if e, ok := byNum[num]; ok {
			items = append(items, displayItem{Entry: e, inOrder: true, pos: pos})
			delete(byNum, num)
		}
	}
	var rest []efi.Entry
	for _, e := range byNum {
		rest = append(rest, e)
	}
	sortEntries(rest)
	for _, e := range rest {
		items = append(items, displayItem{Entry: e, inOrder: false, pos: -1})
	}
	return items
}

func (m *appModel) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m *appModel) render() string {
	switch m.mode {
	case modeConfirm:
		return m.renderConfirm()
	case modeInput:
		return m.renderInput()
	case modeCreate:
		return m.renderCreate()
	case modeDevice:
		return m.renderDevice()
	}
	if m.simpleMode {
		return m.renderSimple()
	}
	if m.tab == 0 {
		return m.renderEntries()
	}
	if m.tab == 1 {
		return m.renderLoader()
	}
	return m.renderJournal()
}

func (m *appModel) renderHeader() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(" dmboot "))
	b.WriteString("  Boot Manager TUI  ")
	if dryRun {
		b.WriteString(badgeDry.Render(" dry-run "))
	}
	if os.Geteuid() == 0 {
		b.WriteString(badgeRoot.Render(i18n.T(" root ")))
	} else {
		b.WriteString(badgeUser.Render(i18n.T(" read-only ")))
	}
	b.WriteString("\n  ")
	for i, name := range []string{
		i18n.T("[1] UEFI Entries"),
		i18n.T("[2] Bootloaders"),
		i18n.T("[3] Journal"),
	} {
		if i == m.tab {
			b.WriteString(tabActiveStyle.Render(" " + name + " "))
		} else {
			b.WriteString(dimStyle.Render(" " + name + " "))
		}
	}
	b.WriteString("\n\n")
	return b.String()
}

func (m *appModel) renderEntries() string {
	var b strings.Builder
	b.WriteString(m.renderHeader())

	b.WriteString(sectionStyle.Render(i18n.T("UEFI Boot Entries")))
	switch {
	case m.bootErr != nil:
		b.WriteString("\n  " + errStyle.Render(fmt.Sprintf(i18n.T("error: %s"), m.bootErr.Error())))
		if !efi.Available() {
			b.WriteString(" " + i18n.T("(machine not booted in UEFI mode?)"))
		}
		b.WriteString("\n")
	case m.boot == nil:
		b.WriteString("\n  " + dimStyle.Render(i18n.T("reading efibootmgr…")) + "\n")
	default:
		b.WriteString("\n")
		def := m.boot.DefaultNum()
		for i, it := range m.displayItems() {
			prefix := "  "
			if i == m.cursor {
				prefix = cursorStyle.Render("▶ ")
			}
			pos := dimStyle.Render("--")
			if it.inOrder {
				pos = dimStyle.Render("#" + strconv.Itoa(it.pos+1))
			}
			state, nameStyle := "●", entryActiveStyle
			if !it.Active {
				state, nameStyle = "○", inactiveStyle
			}
			b.WriteString(prefix + " " + pos + "  " + state + " " +
				nameStyle.Render("Boot"+it.Num+"  "+it.Name))

			var marks []string
			if it.Num == def {
				marks = append(marks, defaultStyle.Render("[default]"))
			}
			if it.Num == m.boot.CurrentBoot {
				marks = append(marks, currentStyle.Render(i18n.T("[current]")))
			}
			if !it.inOrder {
				marks = append(marks, dimStyle.Render(i18n.T("[not in order]")))
			}
			if len(marks) > 0 {
				b.WriteString("  " + strings.Join(marks, " "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n  ")
		b.WriteString(dimStyle.Render(fmt.Sprintf(i18n.T("order: %s"),
			strings.Join(m.boot.Order, " → "))))
		if m.boot.Timeout >= 0 {
			b.WriteString(dimStyle.Render(fmt.Sprintf(i18n.T("timeout: %ds"), m.boot.Timeout)))
		}
		b.WriteString("\n")
	}

	b.WriteString(m.renderStatusAndFooter(i18n.T(
		" ↑/↓ select · +/- reorder · enter default · a on/off · n BootNext · t timeout · c add · x delete · r refresh · tab screens · q quit ")))
	return b.String()
}

func (m *appModel) renderConfirm() string {
	act := m.pendingConfirm
	if act == nil {
		m.mode = modeNormal
		return m.render()
	}
	body := warnStyle.Render(" ⚠ "+act.title+" ") + "\n\n" +
		act.desc + "\n\n" +
		footerStyle.Render(i18n.T(" [enter/y] yes   [esc/n] cancel "))
	return lip.Place(m.modalWidth(60), 10, lip.Center, lip.Center, modalStyle.Render(body))
}

func (m *appModel) renderInput() string {
	title, hint := i18n.T("Edit value"), ""
	if t := m.pendingInput; t != nil {
		switch {
		case t.secIdx < 0:
			title = i18n.T("⏱ UEFI menu timeout (seconds)")
			if m.boot != nil && m.boot.Timeout >= 0 {
				hint = fmt.Sprintf(i18n.T("current: %s"), strconv.Itoa(m.boot.Timeout))
			}
		default:
			if sec := m.sectionAt(t.secIdx); sec != nil {
				title = fmt.Sprintf(i18n.T("Edit %s — %s"), t.key, baseName(sec.kv.Path))
			}
		}
	}
	buf := m.inputBuf
	cursor := "█"
	if m.inputCursor < len(buf) {
		cursor = string(buf[m.inputCursor])
		buf = buf[:m.inputCursor] + cursor + buf[m.inputCursor+1:]
	} else {
		buf += cursor
	}
	body := sectionStyle.Render(" "+title+" ") + "\n\n" +
		boldStyle.Render(buf) + "\n" +
		dimStyle.Render(strings.TrimSpace(hint+i18n.T(" · enter — apply · esc — cancel")))
	return lip.Place(m.modalWidth(56), 9, lip.Center, lip.Center, modalStyle.Render(body))
}

func (m *appModel) modalWidth(want int) int {
	if m.width > 0 {
		return min(want, m.width)
	}
	return want
}

func (m *appModel) renderStatusAndFooter(footer string) string {
	var b strings.Builder
	b.WriteString("\n")
	if m.status != "" {
		if m.statusErr {
			b.WriteString(statusErrStyle.Render(" "+m.status+" ") + "\n")
		} else {
			b.WriteString(statusOKStyle.Render(" "+m.status+" ") + "\n")
		}
	}
	b.WriteString(footerStyle.Render(footer))
	return b.String()
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func baseName(p string) string {
	i := strings.LastIndexByte(p, '/')
	if i >= 0 {
		return p[i+1:]
	}
	return p
}
