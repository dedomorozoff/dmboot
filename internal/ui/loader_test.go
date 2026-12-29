package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/detect"
	"dmboot/internal/efi"
	"dmboot/internal/grub"
	"dmboot/internal/kvfile"
)

func TestLoaderRowsSkipsExternal(t *testing.T) {
	ext := &loaderSection{
		kind:       "grub",
		title:      "GRUB (/dev/sdb1)",
		external:   true,
		sourceDev:  "/dev/sdb1",
		cfgRel:     "/boot/grub/grub.cfg",
		externalRW: true,
	}
	local := fakeSection("systemd-boot", "/efi/loader/loader.conf")
	m := &appModel{sections: []*loaderSection{ext, local}}
	rows := m.loaderRows()
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3 (external skipped)", len(rows))
	}
	for _, r := range rows {
		if r.sec == ext {
			t.Fatal("external section produced editable rows")
		}
	}
	// Rendering an external section with nil kv must not panic.
	m.tab = 1
	m.width, m.height = 100, 30
	if view := m.render(); !strings.Contains(view, "read-only") {
		t.Errorf("external read-only note missing: %s", view)
	}
}

func TestSimpleExternalGrubUsesValueAndSource(t *testing.T) {
	t.Setenv("DMBOOT_DEVICES_FILE", t.TempDir()+"/devices.json")
	sec := &loaderSection{
		kind:       "grub",
		title:      "GRUB (/dev/sdb1)",
		external:   true,
		sourceDev:  "/dev/sdb1",
		cfgRel:     "/boot/grub/grub.cfg",
		externalRW: true,
		grubEntries: []grub.MenuEntry{
			{Title: "Ubuntu old", ID: "ubuntu-old", Value: "Advanced>Ubuntu old"},
		},
	}
	m := &appModel{sections: []*loaderSection{sec}}
	var item *simpleItem
	for _, it := range m.simpleItems() {
		if it.kind == simpleMenuEntry && it.menuKind == "grub" {
			it := it
			item = &it
			break
		}
	}
	if item == nil {
		t.Fatal("external grub menu entry missing")
	}
	if item.grubValue != "Advanced>Ubuntu old" {
		t.Errorf("grubValue = %q, want submenu Value", item.grubValue)
	}
	if item.sourceDev != "/dev/sdb1" {
		t.Errorf("sourceDev = %q", item.sourceDev)
	}
	if act := m.buildMenuApplyAction(*item); act == nil {
		t.Error("external grub entry must be actionable (no nil kv panic)")
	}
}

func TestDeviceScannedRescanAndDirty(t *testing.T) {
	t.Setenv("DMBOOT_DEVICES_FILE", t.TempDir()+"/devices.json")
	m := &appModel{scan: &detect.Report{Loaders: []detect.Loader{
		{Kind: "grub", Path: "/boot/grub"},
		{Kind: "grub-config", Path: "/boot/grub/grub.cfg", Rel: "/boot/grub/grub.cfg", SourceDev: "/dev/sdb1"},
		{Kind: "systemd-boot", Path: "/dev/sdb1/loader/loader.conf", Rel: "/loader/loader.conf", SourceDev: "/dev/sdb1"},
	}}}
	// Rescan finding nothing must drop stale entries for that device only.
	m.Update(deviceScannedMsg{part: detect.Part{Path: "/dev/sdb1"}})
	if len(m.scan.Loaders) != 1 || m.scan.Loaders[0].SourceDev != "" {
		t.Fatalf("stale loaders not removed: %+v", m.scan.Loaders)
	}

	// While there are unsaved edits, a scan result must not rebuild sections.
	dirtySec := fakeSection("grub", "/etc/default/grub", "GRUB_DEFAULT", "1")
	dirtySec.markDirty("GRUB_DEFAULT")
	m.sections = []*loaderSection{dirtySec}
	newLoader := detect.Loader{
		Kind: "grub-config", Path: "/dev/sdb1/boot/grub/grub.cfg",
		Rel: "/boot/grub/grub.cfg", SourceDev: "/dev/sdb1", CanWrite: true,
		MenuTitles: []string{"Debian"}, MenuValues: []string{"Debian"},
	}
	m.Update(deviceScannedMsg{part: detect.Part{Path: "/dev/sdb1"}, loaders: []detect.Loader{newLoader}})
	if len(m.sections) != 1 || m.sections[0] != dirtySec || !m.anyDirty() {
		t.Fatalf("dirty sections were dropped/rebuilt: %+v", m.sections)
	}
	found := false
	for _, l := range m.scan.Loaders {
		if l.SourceDev == "/dev/sdb1" {
			found = true
		}
	}
	if !found {
		t.Errorf("new scan loader not added: %+v", m.scan.Loaders)
	}
	if !m.sectionsStale {
		t.Error("scan during dirty edits must mark sections stale")
	}
	// Once edits are discarded/saved, the deferred rebuild picks up scans.
	dirtySec.clearDirty()
	m.rebuildStaleSections()
	if m.sectionsStale {
		t.Error("stale flag not cleared after rebuild")
	}
	foundSec := false
	for _, s := range m.sections {
		if s.external && s.sourceDev == "/dev/sdb1" {
			foundSec = true
		}
	}
	if !foundSec {
		t.Errorf("deferred rebuild did not add scanned external loader: %+v", m.sections)
	}
}

func TestInputUTF8Editing(t *testing.T) {
	m := &appModel{mode: modeInput, pendingInput: &inputTarget{}}
	typeKey := func(s string) {
		m.updateInput(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]})
	}
	typeKey("é")
	typeKey("ü")
	m.updateInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	typeKey("x")
	typeKey(" ")
	if m.inputBuf != "éx ü" || m.inputCursor != 3 {
		t.Fatalf("after insert: buf=%q cursor=%d", m.inputBuf, m.inputCursor)
	}
	view := m.renderInput()
	if !strings.Contains(view, "éx █ü") {
		t.Errorf("multibyte input not rendered on rune boundary: %s", view)
	}
	m.updateInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	m.updateInput(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.inputBuf != "éxü" || m.inputCursor != 2 {
		t.Fatalf("after delete: buf=%q cursor=%d", m.inputBuf, m.inputCursor)
	}
	m.updateInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.inputBuf != "éü" || m.inputCursor != 1 {
		t.Fatalf("after backspace: buf=%q cursor=%d", m.inputBuf, m.inputCursor)
	}
	// Space may arrive as KeySpace with no Text field depending on terminal.
	m.inputBuf, m.inputCursor = "", 0
	m.updateInput(tea.KeyPressMsg{Code: tea.KeySpace})
	if m.inputBuf != " " {
		t.Fatalf("space key not inserted: %q", m.inputBuf)
	}
}

func fakeSection(kind, confPath string, pairs ...string) *loaderSection {
	sec := &loaderSection{
		kind:  kind,
		title: kind,
		kv:    kvfile.New(confPath, "=", true, true),
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		sec.kv.Set(pairs[i], pairs[i+1])
	}
	return sec
}

func TestLoaderRows(t *testing.T) {
	m := &appModel{sections: []*loaderSection{
		fakeSection("grub", "/etc/default/grub"),
		fakeSection("systemd-boot", "/efi/loader/loader.conf"),
		fakeSection("limine", "/boot/limine.conf"),
	}}
	rows := m.loaderRows()
	// grub: 4 settings + save + apply = 6
	// sdboot: 2 settings + save = 3
	// limine: 2 settings + save = 3
	if len(rows) != 12 {
		t.Fatalf("rows = %d, want 12", len(rows))
	}
	kinds := map[rowKind]int{}
	for _, r := range rows {
		kinds[r.kind]++
	}
	if kinds[rowSetting] != 8 || kinds[rowSave] != 3 || kinds[rowApply] != 1 {
		t.Errorf("kinds = %v", kinds)
	}
}

func TestNextInCycle(t *testing.T) {
	cycle := []string{"menu", "hidden", "countdown"}
	if got := nextInCycle(cycle, "menu"); got != "hidden" {
		t.Errorf("menu → %q", got)
	}
	if got := nextInCycle(cycle, "countdown"); got != "menu" {
		t.Errorf("countdown → %q", got)
	}
	if got := nextInCycle(cycle, ""); got != "menu" {
		t.Errorf("unset → %q", got)
	}
}

func TestLoaderViewRendersSections(t *testing.T) {
	sec := fakeSection("grub", "/etc/default/grub",
		"GRUB_TIMEOUT", "5",
		"GRUB_DEFAULT", "saved",
	)
	sec.title = "GRUB (/etc/default/grub)"
	sec.applyPath = "/boot/grub/grub.cfg"
	sec.markDirty("GRUB_DEFAULT")
	m := &appModel{sections: []*loaderSection{sec}, tab: 1, width: 100, height: 30}

	view := m.render()
	if !strings.Contains(view, "GRUB (") {
		t.Error("missing grub section title")
	}
	if !strings.Contains(view, "GRUB_TIMEOUT (seconds, -1 = wait forever): 5") {
		t.Error("missing GRUB_TIMEOUT row with value")
	}
	if !strings.Contains(view, "): saved") ||
		!strings.Contains(view, defaultStyle.Render(" *")) {
		t.Error("dirty mark missing")
	}
	if !strings.Contains(view, "grub-mkconfig") {
		t.Error("apply row missing")
	}
}

func TestLoaderViewEmptyEntries(t *testing.T) {
	m := &appModel{sections: nil, tab: 1, width: 100, height: 30}
	if view := m.render(); !strings.Contains(view, "no configurable bootloaders") {
		t.Errorf("empty sections view: %s", view)
	}
}

// Sanity: displayItems still fine after refactor (covered in order_test.go too).
func TestDisplayItemsSmoke(t *testing.T) {
	m := &appModel{boot: &efi.Info{Entries: []efi.Entry{{Num: "0001", Name: "X"}}}}
	if len(m.displayItems()) != 1 {
		t.Fatal("displayItems failed")
	}
}
