// Command dmboot is a TUI for configuring boot managers.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/detect"
	"dmboot/internal/efi"
	"dmboot/internal/i18n"
	"dmboot/internal/ui"
)

// version is overridden at build time: -ldflags "-X main.version=v1.0.0".
var version = "dev"

func main() {
	dry := flag.Bool("dry-run", false, "show actions without executing them")
	doPrint := flag.Bool("print", false, "dump configuration to JSON, no TUI")
	showVersion := flag.Bool("version", false, "print version and exit")
	langFlag := flag.String("lang", "", "UI language: en, ru (default: saved or en)")
	flag.Parse()

	if *showVersion {
		fmt.Println("dmboot", version)
		return
	}
	if *langFlag != "" {
		i18n.SetLang(*langFlag)
	} else {
		i18n.LoadSaved()
	}
	ui.SetDryRun(*dry)

	if *doPrint {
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
		fmt.Println("efibootmgr unavailable (not UEFI?)")
	}
	rep, err := detect.Scan()
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(b))
	return nil
}
