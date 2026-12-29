package efi

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
)

const (
	efivarsDir = "/sys/firmware/efi/efivars"
	globalGUID = "8be4df61-93ca-11d2-aa0d-00e098032b8c"
)

// readEfivars reads UEFI boot variables directly from efivarfs, without
// efibootmgr. Returns an error when efivarfs is unavailable.
func readEfivars() (*Info, error) {
	entries, err := os.ReadDir(efivarsDir)
	if err != nil {
		return nil, err
	}
	suffix := "-" + globalGUID
	vars := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if len(name) <= len(suffix) || !strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			continue
		}
		base := name[:len(name)-len(suffix)]
		vars[base] = filepath.Join(efivarsDir, name)
	}
	if len(vars) == 0 {
		return nil, errors.New("no UEFI variables in efivars")
	}
	// BootOrder/Timeout are optional: a valid efivarfs can hold entries
	// without them, so decode what is present best-effort.
	orderPayload, _ := readEfivarPayload(vars["BootOrder"])
	info := &Info{Timeout: -1, Order: parseOrderBytes(orderPayload)}
	if b, err := readEfivarPayload(vars["BootCurrent"]); err == nil {
		info.CurrentBoot = parseBootNumBytes(b)
	}
	if b, err := readEfivarPayload(vars["BootNext"]); err == nil {
		info.BootNext = parseBootNumBytes(b)
	}
	if b, err := readEfivarPayload(vars["Timeout"]); err == nil {
		if len(b) >= 4 {
			info.Timeout = int(binary.LittleEndian.Uint32(b))
		} else if len(b) >= 2 {
			info.Timeout = int(binary.LittleEndian.Uint16(b))
		}
	}
	for base, path := range vars {
		if len(base) != 8 || !strings.HasPrefix(strings.ToLower(base), "boot") {
			continue
		}
		num := base[4:]
		if !isHex4(num) {
			continue
		}
		b, err := readEfivarPayload(path)
		if err != nil {
			continue
		}
		if ent, ok := parseBootOption(strings.ToLower(num), b); ok {
			info.Entries = append(info.Entries, ent)
		}
	}
	sort.Slice(info.Entries, func(i, j int) bool { return info.Entries[i].Num < info.Entries[j].Num })
	return info, nil
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

func readEfivarPayload(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("UEFI variable not found")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, errors.New("short UEFI variable")
	}
	return b[4:], nil
}

func parseOrderBytes(b []byte) []string {
	var out []string
	for i := 0; i+1 < len(b); i += 2 {
		out = append(out, formatBootNum(binary.LittleEndian.Uint16(b[i:])))
	}
	return out
}

func parseBootNumBytes(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	return formatBootNum(binary.LittleEndian.Uint16(b))
}

func formatBootNum(n uint16) string {
	const hex = "0123456789abcdef"
	return string([]byte{
		hex[(n>>12)&0xf], hex[(n>>8)&0xf], hex[(n>>4)&0xf], hex[n&0xf],
	})
}

// parseBootOption decodes EFI_LOAD_OPTION:
// attributes(u32), filePathListLength(u16), description(utf16, nul),
// devicePath, optionalData.
func parseBootOption(num string, payload []byte) (Entry, bool) {
	if len(payload) < 6 {
		return Entry{}, false
	}
	attrs := binary.LittleEndian.Uint32(payload[0:4])
	fpLen := int(binary.LittleEndian.Uint16(payload[4:6]))
	rest := payload[6:]
	var units []uint16
	i := 0
	for i+1 < len(rest) {
		u := binary.LittleEndian.Uint16(rest[i:])
		i += 2
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	fpEnd := i + fpLen
	if fpEnd > len(rest) {
		fpEnd = len(rest)
	}
	var devPath []byte
	if i <= len(rest) {
		devPath = rest[i:fpEnd]
	}
	return Entry{
		Num:    num,
		Name:   string(utf16.Decode(units)),
		Active: attrs&1 != 0,
		Path:   formatFilePath(devPath),
	}, true
}

// formatFilePath extracts File Path device path nodes from EFI device path.
func formatFilePath(dp []byte) string {
	var parts []string
	for i := 0; i+4 <= len(dp); {
		typ, sub := dp[i], dp[i+1]
		ln := int(binary.LittleEndian.Uint16(dp[i+2 : i+4]))
		if ln < 4 || i+ln > len(dp) {
			break
		}
		node := dp[i : i+ln]
		if typ == 4 && sub == 4 && len(node) > 4 {
			var units []uint16
			for j := 4; j+1 < len(node); j += 2 {
				u := binary.LittleEndian.Uint16(node[j:])
				if u == 0 {
					break
				}
				units = append(units, u)
			}
			if s := string(utf16.Decode(units)); s != "" {
				parts = append(parts, s)
			}
		}
		i += ln
	}
	return strings.Join(parts, "")
}
