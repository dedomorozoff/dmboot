package efi

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16z(s string) []byte {
	units := append(utf16.Encode([]rune(s)), 0)
	b := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(b[i*2:], u)
	}
	return b
}

func TestReadEfivarsHelpers(t *testing.T) {
	order := []byte{2, 0, 1, 0}
	got := parseOrderBytes(order)
	if len(got) != 2 || got[0] != "0002" || got[1] != "0001" {
		t.Fatalf("order = %v", got)
	}

	path := utf16z(`\EFI\Microsoft\Boot\bootmgfw.efi`)
	node := make([]byte, 4+len(path))
	node[0], node[1] = 4, 4
	binary.LittleEndian.PutUint16(node[2:4], uint16(len(node)))
	copy(node[4:], path)

	var opt []byte
	var hdr [6]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 1) // active
	binary.LittleEndian.PutUint16(hdr[4:6], uint16(len(node)))
	opt = append(opt, hdr[:]...)
	opt = append(opt, utf16z("Windows Boot Manager")...)
	opt = append(opt, node...)

	e, ok := parseBootOption("0001", opt)
	if !ok {
		t.Fatal("parseBootOption failed")
	}
	if e.Num != "0001" || !e.Active || e.Name != "Windows Boot Manager" {
		t.Errorf("entry = %+v", e)
	}
	if !strings.Contains(strings.ToLower(e.Path), `\efi\microsoft\boot\bootmgfw.efi`) {
		t.Errorf("path = %q", e.Path)
	}
}
