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
	"dmboot/internal/ui"
)

// version is overridden at build time: -ldflags "-X main.version=v1.0.0".
var version = "dev"

func main() {
	dry := flag.Bool("dry-run", false, "показывать действия, не выполняя их")
	doPrint := flag.Bool("print", false, "дамп конфигурации в JSON без TUI")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()

	if *showVersion {
		fmt.Println("dmboot", version)
		return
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
