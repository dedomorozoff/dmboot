package ui

import (
	"testing"

	"dmboot/internal/detect"
	"dmboot/internal/efi"
)

func TestCreateCandidatesWindows(t *testing.T) {
	m := &appModel{
		boot: &efi.Info{Entries: []efi.Entry{
			{Num: "0002", Name: "CachyOS Linux", Path: `HD(1,GPT,x)/File(\EFI\systemd\systemd-bootx64.efi)`},
		}},
		scan: &detect.Report{
			ESPParts: []detect.Part{
				{Path: "/dev/nvme0n1p1", Parent: "nvme0n1", PartN: 1},
			},
			Loaders: []detect.Loader{
				{Kind: "windows", Path: "/efi/EFI/Microsoft/Bootmgfw.efi", ESP: "/efi"},
			},
		},
	}
	cands := m.createCandidates()
	if len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1", len(cands))
	}
	c := cands[0]
	if c.exists {
		t.Error("entry must not exist yet")
	}
	if !c.canCreate || c.disk != "/dev/nvme0n1" || c.part != 1 {
		t.Errorf("disk/part = %s/%d canCreate=%v", c.disk, c.part, c.canCreate)
	}
	if c.efiPath != `\EFI\Microsoft\Bootmgfw.efi` {
		t.Errorf("efiPath = %q", c.efiPath)
	}

	// Same but a Windows entry already present.
	m.boot.Entries = append(m.boot.Entries, efi.Entry{
		Num: "0003", Name: "Windows Boot Manager",
		Path: `HD(1,GPT,x)/File(\EFI\MICROSOFT\BOOT\BOOTMGFW.EFI)`,
	})
	if cands := m.createCandidates(); !cands[0].exists || cands[0].canCreate {
		t.Errorf("existing entry not detected: %+v", cands[0])
	}
}

func TestCreateCandidatesBSDAndNoESP(t *testing.T) {
	m := &appModel{
		boot: &efi.Info{},
		scan: &detect.Report{
			ESPParts: []detect.Part{
				{Path: "/dev/sda1", Parent: "sda", PartN: 1},
			},
			Loaders: []detect.Loader{
				{Kind: "freebsd", Path: "/boot/efi/EFI/freebsd/Loader.efi", ESP: "/boot/efi"},
			},
		},
	}
	cands := m.createCandidates()
	if len(cands) != 1 || cands[0].label != "FreeBSD" {
		t.Fatalf("cands = %+v", cands)
	}
	if cands[0].efiPath != `\EFI\freebsd\Loader.efi` {
		t.Errorf("efiPath = %q", cands[0].efiPath)
	}
	if cands[0].disk != "/dev/sda" || cands[0].part != 1 || !cands[0].canCreate {
		t.Errorf("disk/part = %s/%d", cands[0].disk, cands[0].part)
	}

	// No ESP partition info → cannot create.
	m.scan.ESPParts = nil
	for i := range m.createCandidates() {
		if c := m.createCandidates()[i]; c.canCreate {
			t.Error("canCreate must be false without ESP")
		}
	}
}
