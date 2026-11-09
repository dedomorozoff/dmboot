package detect

import (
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
          "parttypename":"FreeBSD UFS","size":"40G","partn":2,"pkname":"nvme0n1",
          "mountpoints":[null]}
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
