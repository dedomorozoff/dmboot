// Command dmboot is a TUI for configuring boot managers.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/detect"
	"dmboot/internal/efi"
	"dmboot/internal/ui"
)

func main() {
	// Debug/print mode: dump what we detected, no TUI.
	if len(os.Args) > 1 && os.Args[1] == "--print" {
		if err := printReport(); err != nil {
			fmt.Fprintln(os.Stderr, "dmboot:", err)
			os.Exit(1)
		}
		return
	}

	p := tea.NewProgram(ui.New())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "dmboot:", err)
		os.Exit(1)
	}
}

func printReport() error {
	if efi.Available() {
		info, err := efi.Read()
		if err != nil {
			fmt.Fprintln(os.Stderr, "dmboot:", err)
		} else {
			b, _ := json.MarshalIndent(info, "", "  ")
			fmt.Println(string(b))
		}
	} else {
		fmt.Println("efibootmgr недоступен (не UEFI?)")
	}
	rep, err := detect.Scan()
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(b))
	return nil
}
