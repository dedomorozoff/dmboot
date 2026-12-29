package detect

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

const lsblkSample = `{
   "blockdevices": [
      {"name":"nvme0n1","path":"/dev/nvme0n1","fstype":null,"parttypename":null,
       "size":"476.9G","partn":null,"pkname":null,"mountpoints":[null],
       "children":[
         {"name":"nvme0n1p1","path":"/dev/nvme0n1p1","fstype":"vfat",
          "parttypename":"EFI System","size":"1G","partn":1,"pkname":"nvme0n1",
          "mountpoints":["/efi"]},
         {"name":"nvme0n1p2","path":"/dev/nvme0n1p2","fstype":"ufs",
          "parttypename":"FreeBSD UFS","parttype":"516e7cb6-6ecf-11d6-8ff8-00022d09712b",
          "size":"40G","partn":2,"pkname":"nvme0n1","mountpoints":[null]}
       ]}
   ]
}`

func TestParseLsblk(t *testing.T) {
	parts, err := parseLsblk([]byte(lsblkSample))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || len(parts[0].Children) != 2 {
		t.Fatalf("unexpected tree: %+v", parts)
	}
	esp := parts[0].Children[0]
	if esp.PartN != 1 || esp.Parent != "nvme0n1" {
		t.Errorf("ESP part = %+v", esp)
	}
	if got := esp.DiskPath(); got != "/dev/nvme0n1" {
		t.Errorf("DiskPath = %q", got)
	}
	if got := parts[0].Children[1].PartTypeID; got != "516e7cb6-6ecf-11d6-8ff8-00022d09712b" {
		t.Errorf("PartTypeID = %q", got)
	}
}

func TestParseLsblkLegacy(t *testing.T) {
	// Older util-linux: no PATH/PARTTYPEID, singular MOUNTPOINT.
	legacy := `{
   "blockdevices": [
      {"name":"sda","kname":"sda","fstype":null,"parttypename":null,
       "size":"100G","partn":null,"pkname":null,"mountpoint":null,
       "children":[
         {"name":"sda1","kname":"sda1","fstype":"vfat",
          "parttypename":"EFI System","parttype":"c12a7328-f81f-11d2-ba4b-00a0c93ec93b",
          "size":"512M","partn":1,"pkname":"sda","mountpoint":"/boot/efi"},
         {"name":"sda2","kname":"sda2","fstype":"ext4",
          "parttypename":"Linux filesystem","size":"99G","partn":2,"pkname":"sda",
          "mountpoint":"/"}
       ]}
   ]
}`
	parts, err := parseLsblk([]byte(legacy))
	if err != nil {
		t.Fatal(err)
	}
	esp := parts[0].Children[0]
	if esp.Path != "/dev/sda1" {
		t.Errorf("Path = %q, want /dev/sda1", esp.Path)
	}
	if len(esp.MountPoints) != 1 || esp.MountPoints[0] != "/boot/efi" {
		t.Errorf("MountPoints = %v", esp.MountPoints)
	}
	if esp.PartTypeID != "c12a7328-f81f-11d2-ba4b-00a0c93ec93b" {
		t.Errorf("PartTypeID = %q", esp.PartTypeID)
	}
	root := parts[0].Children[1]
	if root.Path != "/dev/sda2" || len(root.MountPoints) != 1 || root.MountPoints[0] != "/" {
		t.Errorf("root = %+v", root)
	}
}

func TestParseProbes(t *testing.T) {
	out := []byte(`/dev/nvme0n1p1@/EFI/Microsoft/Boot/Bootmgfw.efi:Windows Boot Manager:Windows:efi
/dev/sda2:FreeBSD 14:FreeBSD:chain
broken-line
/dev/sda3:Debian:Debian:linux
`)
	probes := parseProbes(out)
	if len(probes) != 3 {
		t.Fatalf("probes = %d, want 3", len(probes))
	}
	if probes[0].Kind != "efi" || probes[0].Long != "Windows Boot Manager" {
		t.Errorf("probe[0] = %+v", probes[0])
	}
	if probes[1].Kind != "chain" {
		t.Errorf("probe[1] = %+v", probes[1])
	}
}

func TestProbeRootSnapshots(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string, mode os.FileMode) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("boot/grub/grub.cfg", `menuentry 'Ubuntu' --id 'ubuntu' {
}
submenu 'Advanced' --id 'adv' {
    menuentry 'Ubuntu old' --id 'ubuntu-old' {
    }
}
`, 0o644)
	write("etc/default/grub", "GRUB_DEFAULT=saved\n", 0o644)
	write("boot/grub/grubenv", "# GRUB Environment Block\nsaved_entry=adv>ubuntu-old\n", 0o644)
	write("bin/sh", "", 0o755)
	write("loader/loader.conf", "default arch.conf\ntimeout 3\n", 0o644)
	write("loader/entries/arch.conf", "title Arch Linux\nlinux /vmlinuz-linux\n", 0o644)

	loaders := ProbeRoot(root)
	byRel := map[string]Loader{}
	for _, l := range loaders {
		byRel[l.Rel] = l
	}
	grubL, ok := byRel["/boot/grub/grub.cfg"]
	if !ok {
		t.Fatalf("grub loader missing: %+v", loaders)
	}
	if !grubL.CanWrite {
		t.Error("external GRUB on a full OS root should be writable")
	}
	if grubL.DefaultHint != "adv>ubuntu-old" {
		t.Errorf("DefaultHint = %q", grubL.DefaultHint)
	}
	if len(grubL.MenuTitles) != 2 || len(grubL.MenuValues) != 2 {
		t.Fatalf("menu snapshot = %v / %v", grubL.MenuTitles, grubL.MenuValues)
	}
	if grubL.MenuValues[1] != "adv>ubuntu-old" {
		t.Errorf("submenu value = %q", grubL.MenuValues[1])
	}
	if grubL.ConfigText == "" {
		t.Error("config text not snapshotted")
	}

	sd, ok := byRel["/loader/loader.conf"]
	if !ok {
		t.Fatalf("systemd-boot loader missing: %+v", loaders)
	}
	if !sd.CanWrite || sd.ConfigText == "" {
		t.Errorf("systemd-boot snapshot = %+v", sd)
	}
	if len(sd.Entries) != 1 || sd.Entries[0].Title != "Arch Linux" {
		t.Errorf("systemd-boot entries = %+v", sd.Entries)
	}

	// Snapshots must remain usable even after the mountpoint disappears.
	os.RemoveAll(root)
	if len(grubL.MenuTitles) != 2 || len(sd.Entries) != 1 || sd.ConfigText == "" {
		t.Error("snapshot data lost after unmount")
	}
}

func TestPartTypeNameAliases(t *testing.T) {
	if got := partTypeName("0x7", "dos"); got != "NTFS/exFAT" {
		t.Errorf("partTypeName(0x7) = %q", got)
	}
	if got := partTypeName("0XEF", "dos"); got != "EFI System" {
		t.Errorf("partTypeName(0XEF) = %q", got)
	}
}

func TestProbeESP(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{
		"EFI/Microsoft/Bootmgfw.efi",
		"EFI/freebsd/Loader.efi",
		"loader/loader.conf",
	} {
		p := filepath.Join(dir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	rep := &Report{}
	probeESP(rep, dir)

	kinds := map[string]bool{}
	for _, l := range rep.Loaders {
		kinds[l.Kind] = true
		if l.ESP != dir {
			t.Errorf("loader %s: ESP = %q, want %q", l.Kind, l.ESP, dir)
		}
	}
	if !kinds["windows"] || !kinds["freebsd"] || !kinds["systemd-boot"] {
		t.Errorf("kinds = %v", kinds)
	}
	if !rep.HasWin {
		t.Error("HasWin = false")
	}
}

func TestProbePartitionType(t *testing.T) {
	dir := t.TempDir()

	mbr := make([]byte, 1024)
	mbr[510], mbr[511] = 0x55, 0xAA
	mbr[446+4] = 0x83
	mbr[446+16+4] = 0xef
	mbrPath := filepath.Join(dir, "mbr.img")
	if err := os.WriteFile(mbrPath, mbr, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := probePartitionType(mbrPath, 1, 512); got != "0x83" {
		t.Errorf("MBR part 1 = %q", got)
	}
	if got := probePartitionType(mbrPath, 2, 512); got != "0xef" {
		t.Errorf("MBR part 2 = %q", got)
	}
	if got := probePartitionType(mbrPath, 3, 512); got != "" {
		t.Errorf("empty MBR part 3 = %q", got)
	}

	gpt := make([]byte, 512*4)
	copy(gpt[512:], "EFI PART")
	binary.LittleEndian.PutUint64(gpt[512+72:], 2)
	binary.LittleEndian.PutUint32(gpt[512+80:], 128)
	binary.LittleEndian.PutUint32(gpt[512+84:], 128)
	guid := []byte{
		0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11,
		0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b,
	}
	copy(gpt[1024+128:], guid) // partition 2
	gptPath := filepath.Join(dir, "gpt.img")
	if err := os.WriteFile(gptPath, gpt, 0o644); err != nil {
		t.Fatal(err)
	}
	got := probePartitionType(gptPath, 2, 512)
	if got != "c12a7328-f81f-11d2-ba4b-00a0c93ec93b" {
		t.Errorf("GPT part 2 = %q", got)
	}
	if name := partTypeName(got, ""); name != "EFI System" {
		t.Errorf("partTypeName(GPT) = %q", name)
	}
	if got := probePartitionType(gptPath, 1, 512); got != "" {
		t.Errorf("unused GPT part 1 = %q", got)
	}
}

func TestProbeRootDoesNotReadBinaries(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "EFI", "Microsoft", "Boot", "bootmgfw.efi")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("MZ-binary-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	var win *Loader
	for _, l := range ProbeRoot(root) {
		if l.Kind == "windows" {
			l := l
			win = &l
			break
		}
	}
	if win == nil {
		t.Fatal("windows loader not detected")
	}
	if win.ConfigText != "" {
		t.Errorf("binary contents snapshotted into ConfigText: %q", win.ConfigText)
	}
}
