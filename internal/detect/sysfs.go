package detect

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const sysBlock = "/sys/class/block"

// mountRec is one line of /proc/self/mountinfo.
type mountRec struct {
	dev        string // major:minor
	mountpoint string
	fstype     string
	source     string
}

// scanSysfsBlock enumerates block devices without lsblk by reading sysfs,
// /proc/self/mountinfo and (when available) the udev database.
func scanSysfsBlock() ([]Part, error) {
	entries, err := os.ReadDir(sysBlock)
	if err != nil {
		return nil, err
	}
	mounts := readMountInfo()
	byDev := map[string][]mountRec{}
	for _, m := range mounts {
		byDev[m.dev] = append(byDev[m.dev], m)
	}

	type node struct {
		part     Part
		children []int
	}
	var nodes []node
	byName := map[string]int{}
	for _, e := range entries {
		name := e.Name()
		base := filepath.Join(sysBlock, name)
		p := Part{Name: name, Path: "/dev/" + name}
		dev := readText(filepath.Join(base, "dev"))
		if sectors := readUint(filepath.Join(base, "size")); sectors > 0 {
			p.Size = humanSize(sectors * 512)
		}
		if n := readUint(filepath.Join(base, "partition")); n > 0 {
			p.PartN = int(n)
			if rp, err := filepath.EvalSymlinks(base); err == nil {
				parent := filepath.Base(filepath.Dir(rp))
				if parent != "" && parent != "block" && parent != name {
					p.Parent = parent
				}
			}
		}
		props := readUdevProps(dev)
		p.FSType = props["ID_FS_TYPE"]
		p.PartTypeID = props["ID_PART_ENTRY_TYPE"]
		p.PartType = partTypeName(p.PartTypeID, props["ID_PART_ENTRY_SCHEME"])
		if p.PartN > 0 && p.PartTypeID == "" && p.PartType == "" && p.Parent != "" {
			// udev metadata may be unavailable (e.g. early boot, minimal
			// container). Read the parent disk's partition table directly.
			bs := int(readUint(filepath.Join(sysBlock, p.Parent, "queue", "logical_block_size")))
			if bs <= 0 {
				bs = 512
			}
			if id := probePartitionType("/dev/"+p.Parent, p.PartN, bs); id != "" {
				p.PartTypeID = id
				p.PartType = partTypeName(id, "")
			}
		}
		for _, m := range byDev[dev] {
			if m.mountpoint != "" && !contains(p.MountPoints, m.mountpoint) {
				p.MountPoints = append(p.MountPoints, m.mountpoint)
			}
			if p.FSType == "" {
				p.FSType = m.fstype
			}
		}
		if p.FSType == "" && dev != "" {
			p.FSType = probeFSType(p.Path)
		}
		byName[name] = len(nodes)
		nodes = append(nodes, node{part: p})
	}
	for i := range nodes {
		parent := nodes[i].part.Parent
		if idx, ok := byName[parent]; ok && idx != i {
			nodes[idx].children = append(nodes[idx].children, i)
		}
	}
	var build func(int) Part
	build = func(i int) Part {
		p := nodes[i].part
		p.Children = nil
		for _, ci := range nodes[i].children {
			p.Children = append(p.Children, build(ci))
		}
		return p
	}
	var roots []Part
	for i := range nodes {
		parent := nodes[i].part.Parent
		if parent == "" {
			roots = append(roots, build(i))
			continue
		}
		if _, ok := byName[parent]; !ok {
			roots = append(roots, build(i))
		}
	}
	return roots, nil
}

func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readUint(path string) uint64 {
	s := readText(path)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func readMountInfo() []mountRec {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []mountRec
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		sep := -1
		for i := 6; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+2 >= len(fields) {
			continue
		}
		out = append(out, mountRec{
			dev:        fields[2],
			mountpoint: unescapeOctal(fields[4]),
			fstype:     fields[sep+1],
			source:     unescapeOctal(fields[sep+2]),
		})
	}
	return out
}

func unescapeOctal(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) &&
			s[i+1] >= '0' && s[i+1] <= '7' &&
			s[i+2] >= '0' && s[i+2] <= '7' &&
			s[i+3] >= '0' && s[i+3] <= '7' {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func readUdevProps(dev string) map[string]string {
	props := map[string]string{}
	if dev == "" {
		return props
	}
	f, err := os.Open("/run/udev/data/b" + dev)
	if err != nil {
		return props
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "E:") {
			continue
		}
		k, v, ok := strings.Cut(line[2:], "=")
		if !ok {
			continue
		}
		props[k] = unescapeUdev(v)
	}
	return props
}

func unescapeUdev(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var partTypeNames = map[string]string{
	"c12a7328-f81f-11d2-ba4b-00a0c93ec93b": "EFI System",
	"0fc63daf-8483-4772-8e79-3d69d8477de4": "Linux filesystem",
	"0657fd6d-a4ab-43c4-84e5-0933c84b4f4f": "Linux swap",
	"e6d6d379-f507-44c2-a23c-238f2a3df928": "Linux LVM",
	"a19d880f-05fc-4d3b-a006-743f0f84911e": "Linux RAID",
	"21686148-6449-6e6f-744e-656564454649": "BIOS boot",
	"ebd0a0a2-b9e5-4433-87c0-68b6b72699c7": "Microsoft basic data",
	"de94bba4-06d1-4d40-a16a-bfd50179d6ac": "Windows recovery environment",
	"e3c9e316-0b5c-4db8-817d-f92df00215ae": "Microsoft reserved",
	"516e7cb4-6ecf-11d6-8ff8-00022d09712b": "FreeBSD data",
	"516e7cb5-6ecf-11d6-8ff8-00022d09712b": "FreeBSD swap",
	"516e7cb6-6ecf-11d6-8ff8-00022d09712b": "FreeBSD UFS",
	"516e7cb8-6ecf-11d6-8ff8-00022d09712b": "FreeBSD ZFS",
	"824cc7a0-36a8-11e3-890a-952519ad3f62": "OpenBSD data",
	"49f48d5a-b10e-11dc-b99b-0019d1879648": "NetBSD swap",
	"49f48d82-b10e-11dc-b99b-0019d1879648": "NetBSD FFS",
	"49f48daa-b10e-11dc-b99b-0019d1879648": "NetBSD LFS",
	"0xef":                                 "EFI System",
	"0x83":                                 "Linux",
	"0x82":                                 "Linux swap / Solaris",
	"0x8e":                                 "Linux LVM",
	"0xfd":                                 "Linux raid autodetect",
	"0x07":                                 "NTFS/exFAT",
	"0x7":                                  "NTFS/exFAT",
	"0x0b":                                 "W95 FAT32",
	"0xb":                                  "W95 FAT32",
	"0x0c":                                 "W95 FAT32 (LBA)",
	"0xc":                                  "W95 FAT32 (LBA)",
	"0x05":                                 "Extended",
	"0x5":                                  "Extended",
	"0x0f":                                 "Extended",
	"0xf":                                  "Extended",
	"0x85":                                 "Extended",
	"0xa5":                                 "FreeBSD",
	"0xa6":                                 "OpenBSD",
	"0xa9":                                 "NetBSD",
	"0xee":                                 "GPT",
}

func partTypeName(id, scheme string) string {
	if id == "" {
		return ""
	}
	key := strings.ToLower(strings.TrimSpace(id))
	if name, ok := partTypeNames[key]; ok {
		return name
	}
	return id
}

func humanSize(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%dB", bytes)
	}
	div, exp := uint64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	const units = "KMGTPE"
	if exp >= len(units) {
		exp = len(units) - 1
	}
	return fmt.Sprintf("%.1f%c", float64(bytes)/float64(div), units[exp])
}

// probeFSType reads the filesystem superblock magic when udev metadata is
// unavailable. It silently gives up when the block device is not readable.
func probeFSType(dev string) string {
	f, err := os.Open(dev)
	if err != nil {
		return ""
	}
	defer f.Close()

	buf := make([]byte, 0x60)
	if n, _ := f.ReadAt(buf, 0); n >= 0x57 {
		b := buf[:n]
		if len(b) >= 11 {
			switch string(b[3:11]) {
			case "NTFS    ":
				return "ntfs"
			case "EXFAT   ":
				return "exfat"
			}
		}
		if len(b) >= 4 && string(b[:4]) == "XFSB" {
			return "xfs"
		}
		// FAT12/16 store the type at 0x36, FAT32 at 0x52. Some images
		// also put it in the OEM name at offset 3.
		for _, off := range []int{3, 0x36, 0x52} {
			if off+5 <= len(b) {
				switch string(b[off : off+5]) {
				case "FAT12", "FAT16", "FAT32":
					return "vfat"
				}
			}
		}
	}
	sb := make([]byte, 2048)
	if n, _ := f.ReadAt(sb, 0); n >= 2048 {
		if sb[0x438] == 0x53 && sb[0x439] == 0xEF {
			compat := binary.LittleEndian.Uint32(sb[0x45c:0x460])
			incompat := binary.LittleEndian.Uint32(sb[0x460:0x464])
			roCompat := binary.LittleEndian.Uint32(sb[0x464:0x468])
			// ext4 uses extents/64bit/flex_bg (incompat) or modern
			// ro-compat features; ext3 is ext2 + HAS_JOURNAL.
			if incompat&(0x40|0x80|0x200) != 0 ||
				roCompat&(0x8|0x10|0x20|0x40|0x100|0x400) != 0 {
				return "ext4"
			}
			if compat&0x4 != 0 {
				return "ext3"
			}
			return "ext2"
		}
		if binary.LittleEndian.Uint32(sb[1024:1028]) == 0xF2F52010 {
			return "f2fs"
		}
	}
	btr := make([]byte, 8)
	if n, _ := f.ReadAt(btr, 65600); n == 8 && string(btr) == "_BHRfS_M" {
		return "btrfs"
	}
	return ""
}

// formatGUID formats a 16-byte mixed-endian GPT GUID.
func formatGUID(b []byte) string {
	if len(b) < 16 {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x",
		binary.LittleEndian.Uint32(b[0:4]),
		binary.LittleEndian.Uint16(b[4:6]),
		binary.LittleEndian.Uint16(b[6:8]),
		b[8:10], b[10:16])
}

// probePartitionType reads the partition type from a GPT or MBR partition
// table without relying on udev or lsblk. It returns "" when the table is
// unreadable or the partition does not exist. blockSize is the logical
// sector size of the disk.
func probePartitionType(disk string, partN, blockSize int) string {
	if partN <= 0 || blockSize <= 0 {
		return ""
	}
	f, err := os.Open(disk)
	if err != nil {
		return ""
	}
	defer f.Close()

	// GPT: header is in LBA 1.
	hdr := make([]byte, blockSize)
	if n, _ := f.ReadAt(hdr, int64(blockSize)); n >= 92 && string(hdr[:8]) == "EFI PART" {
		entryLBA := binary.LittleEndian.Uint64(hdr[72:80])
		numEntries := binary.LittleEndian.Uint32(hdr[80:84])
		entrySize := binary.LittleEndian.Uint32(hdr[84:88])
		if entrySize < 128 || entrySize > 4096 || numEntries == 0 || numEntries > 4096 ||
			uint32(partN) > numEntries {
			return ""
		}
		entry := make([]byte, entrySize)
		off := int64(entryLBA)*int64(blockSize) + int64(partN-1)*int64(entrySize)
		if n, _ := f.ReadAt(entry, off); n < 16 {
			return ""
		}
		if string(entry[:16]) == string(make([]byte, 16)) {
			return ""
		}
		return formatGUID(entry[:16])
	}

	// MBR: partition table lives at offset 446 in the first sector.
	mbr := make([]byte, 512)
	if n, _ := f.ReadAt(mbr, 0); n < 512 || mbr[510] != 0x55 || mbr[511] != 0xAA {
		return ""
	}
	types := make([]byte, 4)
	for i := 0; i < 4; i++ {
		types[i] = mbr[446+i*16+4]
	}
	if partN <= 4 {
		if types[partN-1] == 0 {
			return ""
		}
		return fmt.Sprintf("0x%02x", types[partN-1])
	}
	// Logical partitions live in an EBR chain starting at the extended
	// partition (one of the four primary slots).
	extStart := uint32(0)
	for i := 0; i < 4; i++ {
		switch types[i] {
		case 0x05, 0x0f, 0x85:
			extStart = binary.LittleEndian.Uint32(mbr[446+i*16+8 : 446+i*16+12])
		}
	}
	if extStart == 0 {
		return ""
	}
	const maxLogical = 128
	cur := extStart
	for n := 5; n <= 4+maxLogical && cur != 0; n++ {
		sec := make([]byte, 512)
		if _, err := f.ReadAt(sec, int64(cur)*int64(blockSize)); err != nil ||
			sec[510] != 0x55 || sec[511] != 0xAA {
			return ""
		}
		typ := sec[446+4]
		next := binary.LittleEndian.Uint32(sec[462+8 : 462+12])
		if n == partN {
			if typ == 0 {
				return ""
			}
			return fmt.Sprintf("0x%02x", typ)
		}
		cur = extStart + next
	}
	return ""
}
