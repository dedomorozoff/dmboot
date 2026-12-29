package efi

import (
	"strings"
	"testing"
)

const sample = `BootCurrent: 0002
BootNext: 0001
Timeout: 3 seconds
BootOrder: 0002,0001,0000,0003
Boot0000* UEFI QEMU DVD-ROM	PciRoot(0x00)/Pci(0x02)/Pci(0x01,0x00)/Pci(0x02,0x00)/Sata(0,0,0)
Boot0001* Windows Boot Manager	HD(1,GPT,1111-2222,0x800,0x100000)/File(\EFI\MICROSOFT\BOOT\BOOTMGFW.EFI)57494e444f57530001
Boot0002* CachyOS Linux	HD(1,GPT,3333-4444,0x1000,0x40000)/File(\EFI\systemd\systemd-bootx64.efi)
Boot0003* Linux Firmware Updater	HD(1,GPT,3333-4444,0x1000,0x40000)/\EFI\arch\fwupdx64.efi
Boot0004  Old Disabled Entry	HD(1,GPT,5555-6666,0x2000,0x40000)
`

func TestParseOrderFlexible(t *testing.T) {
	got := parseOrder("BootOrder: 000A, 0002 ,0001")
	want := []string{"000a", "0002", "0001"}
	if len(got) != len(want) {
		t.Fatalf("order = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("order[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParse(t *testing.T) {
	info, err := parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if info.CurrentBoot != "0002" {
		t.Errorf("CurrentBoot = %q, want 0002", info.CurrentBoot)
	}
	if info.BootNext != "0001" {
		t.Errorf("BootNext = %q, want 0001", info.BootNext)
	}
	if info.Timeout != 3 {
		t.Errorf("Timeout = %d, want 3", info.Timeout)
	}
	wantOrder := []string{"0002", "0001", "0000", "0003"}
	if len(info.Order) != len(wantOrder) {
		t.Fatalf("Order = %v, want %v", info.Order, wantOrder)
	}
	for i := range wantOrder {
		if info.Order[i] != wantOrder[i] {
			t.Errorf("Order[%d] = %q, want %q", i, info.Order[i], wantOrder[i])
		}
	}
	if info.DefaultNum() != "0002" {
		t.Errorf("DefaultNum = %q, want 0002", info.DefaultNum())
	}
	if len(info.Entries) != 5 {
		t.Fatalf("got %d entries, want 5", len(info.Entries))
	}
	win := info.Entries[1]
	if win.Name != "Windows Boot Manager" || !win.Active || win.Num != "0001" {
		t.Errorf("windows entry = %+v", win)
	}
	if win.Path == "" || !strings.Contains(win.Path, "BOOTMGFW") {
		t.Errorf("windows device path = %q", win.Path)
	}
	disabled := info.Entries[4]
	if disabled.Active {
		t.Errorf("disabled entry parsed as active: %+v", disabled)
	}
	if disabled.Name != "Old Disabled Entry" {
		t.Errorf("disabled name = %q", disabled.Name)
	}
}
