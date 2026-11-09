package ui

import (
	"strings"
	"testing"

	"dmboot/internal/efi"
	"dmboot/internal/kvfile"
)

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
