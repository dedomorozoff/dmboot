package ui

import (
	"strings"
	"testing"

	"dmboot/internal/efi"
)

func TestMoveInOrder(t *testing.T) {
	order := []string{"0002", "0001", "0000"}

	// Move down.
	got, res := moveInOrder(order, "0002", +1)
	if res != moved || !equal(got, []string{"0001", "0002", "0000"}) {
		t.Errorf("move down: got %v (%v)", got, res)
	}
	// Move up.
	got, res = moveInOrder(order, "0001", -1)
	if res != moved || !equal(got, []string{"0001", "0002", "0000"}) {
		t.Errorf("move up: got %v (%v)", got, res)
	}
	// Edges.
	if _, res := moveInOrder(order, "0002", -1); res != alreadyAtEdge {
		t.Errorf("top edge: want alreadyAtEdge, got %v", res)
	}
	if _, res := moveInOrder(order, "0000", +1); res != alreadyAtEdge {
		t.Errorf("bottom edge: want alreadyAtEdge, got %v", res)
	}
	// Unknown entry.
	if _, res := moveInOrder(order, "0009", +1); res != notInOrder {
		t.Errorf("unknown: want notInOrder, got %v", res)
	}
	// Original slice must not be mutated.
	if !equal(order, []string{"0002", "0001", "0000"}) {
		t.Errorf("order was mutated: %v", order)
	}
}

func TestAppendAndDefault(t *testing.T) {
	got := appendToOrder([]string{"0002"}, "0001")
	if !equal(got, []string{"0002", "0001"}) {
		t.Errorf("appendToOrder: got %v", got)
	}
	got, already := moveToFront([]string{"0002", "0001"}, "0001")
	if already || !equal(got, []string{"0001", "0002"}) {
		t.Errorf("moveToFront: got %v already=%v", got, already)
	}
	if _, already := moveToFront([]string{"0001", "0002"}, "0001"); !already {
		t.Errorf("moveToFront: want already=true")
	}
	// Not present at all: still becomes the head.
	got, already = moveToFront([]string{"0002"}, "0007")
	if already || !equal(got, []string{"0007", "0002"}) {
		t.Errorf("moveToFront absent: got %v already=%v", got, already)
	}
}

func TestDisplayItems(t *testing.T) {
	m := &appModel{boot: &efi.Info{
		Order: []string{"0002", "0001"},
		Entries: []efi.Entry{
			{Num: "0001", Name: "Windows Boot Manager", Active: true},
			{Num: "0002", Name: "CachyOS Linux", Active: true},
			{Num: "0005", Name: "Old Entry", Active: false},
		},
	}}
	items := m.displayItems()
	if len(items) != 3 {
		t.Fatalf("len = %d, want 3", len(items))
	}
	// In-order entries first, in order position; the rest after, sorted by num.
	if items[0].Num != "0002" || items[0].pos != 0 || !items[0].inOrder {
		t.Errorf("items[0] = %+v", items[0])
	}
	if items[1].Num != "0001" || items[1].pos != 1 || !items[1].inOrder {
		t.Errorf("items[1] = %+v", items[1])
	}
	if items[2].Num != "0005" || items[2].inOrder || items[2].pos != -1 {
		t.Errorf("items[2] = %+v", items[2])
	}
	// Default resolution.
	if m.boot.DefaultNum() != "0002" {
		t.Errorf("DefaultNum = %q", m.boot.DefaultNum())
	}
}

func TestDisplayItemsEmptyOrder(t *testing.T) {
	m := &appModel{boot: &efi.Info{
		Entries: []efi.Entry{
			{Num: "000b", Name: "B"},
			{Num: "000a", Name: "A"},
		},
	}}
	items := m.displayItems()
	if items[0].Num != "000a" || items[1].Num != "000b" {
		t.Errorf("want sorted by num, got %s, %s", items[0].Num, items[1].Num)
	}
}

func TestConfirmViewShowsEntryName(t *testing.T) {
	m := &appModel{
		boot: &efi.Info{
			Entries: []efi.Entry{{Num: "0001", Name: "Windows Boot Manager"}},
		},
		mode: modeConfirm,
		pendingConfirm: &confirmAction{
			title: "Удаление записи",
			desc:  "Удалить Boot0001 «Windows Boot Manager»?",
		},
		width:  80,
		height: 24,
	}
	if !strings.Contains(m.render(), "Windows Boot Manager") {
		t.Error("confirm dialog must show the entry name")
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
