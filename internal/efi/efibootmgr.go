// Package efi wraps the efibootmgr utility for reading and, later,
// modifying UEFI boot entries.
package efi

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"dmboot/internal/i18n"
)

// Entry is a single UEFI boot entry (a Boot#### variable).
type Entry struct {
	Num    string // zero-padded number, e.g. "0001"
	Name   string
	Active bool
	Path   string // device path as reported by efibootmgr -v
}

// Info is a snapshot of the UEFI boot configuration.
type Info struct {
	CurrentBoot string   // BootCurrent
	BootNext    string   // BootNext, empty when unset
	Timeout     int      // seconds; -1 when unset
	Order       []string // BootOrder, most preferred first
	Entries     []Entry
}

// DefaultNum returns the entry booted by default (head of BootOrder).
func (i *Info) DefaultNum() string {
	if len(i.Order) == 0 {
		return ""
	}
	return i.Order[0]
}

// Available reports whether the efibootmgr utility can be executed.
func Available() bool {
	_, err := exec.LookPath("efibootmgr")
	return err == nil
}

// Read returns a snapshot of the current UEFI boot configuration.
// Reading works for unprivileged users on most systems; changing
// entries requires root.
func Read() (*Info, error) {
	if !Available() {
		return nil, errors.New(i18n.T("efibootmgr utility not found in PATH"))
	}
	out, err := exec.Command("efibootmgr", "-v").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && strings.Contains(string(exitErr.Stderr), "not supported") {
			return nil, errors.New(i18n.T("system not booted in UEFI mode (no EFI variables)"))
		}
		return nil, fmt.Errorf("efibootmgr: %w", err)
	}
	return parse(string(out))
}

func parse(s string) (*Info, error) {
	info := &Info{Timeout: -1}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "BootCurrent:"):
			info.CurrentBoot = strings.TrimSpace(strings.TrimPrefix(line, "BootCurrent:"))
		case strings.HasPrefix(line, "BootNext:"):
			info.BootNext = strings.TrimSpace(strings.TrimPrefix(line, "BootNext:"))
		case strings.HasPrefix(line, "Timeout:"):
			info.Timeout = parseTimeout(line)
		case strings.HasPrefix(line, "BootOrder:"):
			info.Order = parseOrder(line)
		case isEntryLine(line):
			info.Entries = append(info.Entries, parseEntry(line))
		}
	}
	return info, nil
}

func parseTimeout(line string) int {
	f := strings.Fields(strings.TrimPrefix(line, "Timeout:"))
	if len(f) == 0 {
		return -1
	}
	v, err := strconv.Atoi(f[0])
	if err != nil {
		return -1
	}
	return v
}

func parseOrder(line string) []string {
	fields := strings.Fields(strings.TrimPrefix(line, "BootOrder:"))
	if len(fields) == 0 {
		return nil
	}
	var order []string
	for _, f := range fields {
		order = append(order, strings.Split(f, ",")...)
	}
	return order
}

// isEntryLine matches lines like:
//
//	Boot0001* Windows Boot Manager	HD(1,GPT,...)/File(\EFI\Microsoft\Bootmgfw.efi)
//	Boot0002  Linux Firmware Updater
func isEntryLine(line string) bool {
	if len(line) < 10 || !strings.HasPrefix(line, "Boot") {
		return false
	}
	for _, r := range line[4:8] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return line[8] == '*' || line[8] == ' '
}

func parseEntry(line string) Entry {
	e := Entry{
		Num:    strings.ToLower(line[4:8]),
		Active: line[8] == '*',
	}
	rest := line[10:] // skip "Boot####" + separator + space
	if i := strings.IndexByte(rest, '\t'); i >= 0 {
		e.Name = strings.TrimSpace(rest[:i])
		e.Path = strings.TrimSpace(rest[i+1:])
	} else {
		e.Name = strings.TrimSpace(rest)
	}
	return e
}

// write operations (all require root) ---------------------------------------

func run(args ...string) error {
	out, err := exec.Command("efibootmgr", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("efibootmgr %s: %s", strings.Join(args, " "), msg)
	}
	return nil
}

// SetOrder replaces the BootOrder (most preferred entry first).
func SetOrder(order []string) error {
	if len(order) == 0 {
		return errors.New(i18n.T("cannot clear BootOrder completely"))
	}
	return run("-o", strings.Join(order, ","))
}

// SetTimeout sets the boot menu timeout in seconds (0..9999).
func SetTimeout(sec int) error {
	if sec < 0 || sec > 9999 {
		return fmt.Errorf(i18n.T("timeout must be 0..9999, got %d"), sec)
	}
	return run("-t", strconv.Itoa(sec))
}

// Delete removes a boot entry: efibootmgr -b NUM -B.
func Delete(num string) error {
	return run("-b", num, "-B")
}

// SetActive activates or deactivates a boot entry (-a / -A).
func SetActive(num string, active bool) error {
	if active {
		return run("-b", num, "-a")
	}
	return run("-b", num, "-A")
}

// SetBootNext boots the given entry once on the next reboot (-n).
func SetBootNext(num string) error {
	return run("-n", num)
}

// Run executes efibootmgr with raw arguments (used by the undo machinery).
func Run(args ...string) error { return run(args...) }

// CreateEntry adds a new boot entry pointing at an .efi loader located on
// the given disk/partition. loaderPath uses UEFI backslash notation,
// e.g. `\EFI\Microsoft\Bootmgfw.efi`. Requires root.
func CreateEntry(disk string, part int, label, loaderPath string) error {
	return run("-c", "-d", disk, "-p", strconv.Itoa(part),
		"-L", label, "-l", loaderPath)
}
