# dmboot

A Go TUI utility for simple Boot Manager (UEFI) configuration: boot entries,
boot order, timeout, bootloader configs. Works with GRUB, Windows Boot Manager,
BSD partitions and the bootloaders CachyOS ships (systemd-boot, Limine, rEFInd).

Built on [bubbletea v2](https://charm.land/bubbletea/v2) + lipgloss v2.

> The UI and docs are in English by default. Russian is optional:
> run with `--lang ru` or press `L` inside the TUI. The choice is
> persisted in the config directory (`os.UserConfigDir()/dmboot/lang`).

## Running

```sh
make            # = go build
./dmboot
```

- Reading configuration works as a regular user.
- Changes require root: `sudo ./dmboot`.
- `--dry-run` — show all actions without executing them (operations are
  still written to the journal, marked `[dry-run]`).
- `--print` — dump UEFI configuration and scan results to JSON, no TUI.
- `--lang en|ru` — UI language (default: saved preference or `en`).
- `--version` — print version (injected at build time via `-ldflags`).
- `make release` — static linux/amd64 and linux/arm64 binaries in `dist/`.

### Hotkeys

Global: `1`/`2`/`3`/`tab` — screens, `L` — toggle language,
`u` — undo the last operation, `r` — refresh, `q` — quit.

The "UEFI Entries" screen:

| Key | Action |
|---|---|
| `↑/↓` / `j/k` | select entry |
| `+` / `-` | move up/down in BootOrder (`+` also appends an out-of-order entry) |
| `enter` / `d` | make entry the default |
| `a` | activate/deactivate an entry |
| `n` | boot this entry once on the next reboot (BootNext) |
| `t` | edit the UEFI menu timeout |
| `c` | add an entry: Windows Boot Manager / FreeBSD / OpenBSD / NetBSD (from loader files found on the ESP) |
| `x` | delete an entry (with confirmation) |

The "Bootloaders" screen (GRUB / systemd-boot / Limine):

| Key | Action |
|---|---|
| `↑/↓` | select a setting/action |
| `enter` | edit the value (enum-like settings cycle through values) |
| `p` | run os-prober (detected OSes are shown at the bottom) |
| | GRUB: edits accumulate in memory, then "Save", then "Apply grub-mkconfig" |
| | systemd-boot/Limine: "Save" writes the config immediately |

Below is the "Partitions & OSes" block: ESP, Windows Boot Manager
(loader files on the ESP + whether a UEFI entry exists), BSD partitions
and os-prober results.

The "Journal" screen:

- every change dmboot makes is recorded to a JSONL journal
  (`/var/lib/dmboot/history.jsonl` when run as root, otherwise
  `~/.local/state/`; override with `DMBOOT_JOURNAL`);
- efibootmgr operations store forward and undo arguments; config edits
  store the file path and its backup;
- `u` undoes the most recent not-yet-undone operation: efibootmgr changes
  are reverted with the journal command, file edits are restored from the
  backup (restore and create operations are reversible too — the file is
  removed);
- deleting a UEFI entry is irreversible — the journal marks it as such.

Before every write the target file is saved to `<file>.dmboot.bak`.

## Layout

```
main.go                  # entry point (+ --print, --dry-run, --lang, --version)
internal/efi/            # efibootmgr wrapper (Boot#### parser, order, timeout, entries)
internal/detect/         # lsblk, ESP, loader detection, Windows/BSD partitions, os-prober
internal/kvfile/         # KEY=VALUE config editor preserving comments + backups
internal/grub/           # /etc/default/grub + grub-mkconfig
internal/sdboot/         # systemd-boot: loader.conf and entries
internal/limine/         # limine.conf (CachyOS format)
internal/journal/        # JSONL change journal with undo
internal/i18n/           # minimal en/ru localization (English keys, ru table)
internal/ui/             # bubbletea v2 app (tabs, modals)
```

## Roadmap

- [x] **Phase 0 — scaffold**: efibootmgr/lsblk read layer, loader detection,
      bubbletea v2 dashboard
- [x] **Phase 1 — entry management**: reorder, default, timeout,
      delete/activate via efibootmgr, BootNext
- [x] **Phase 2 — bootloader configs**: `/etc/default/grub` + `grub-mkconfig`;
      systemd-boot `loader.conf` and the entries list; Limine `limine.conf`
      (timeout/default editing, backup on write)
- [x] **Phase 3 — Windows/BSD**: os-prober on key `p`; adding
      Windows Boot Manager and BSD loader entries (Loader.efi on the ESP)
      via `efibootmgr -c`; structured BSD partitions
- [x] **Phase 4 — safety**: JSONL journal with undo (`u`), dry-run
      (`--dry-run`), config backups, confirmation for dangerous actions
- [x] **Phase 5 — release**: Makefile, static linux/amd64+arm64 binaries,
      versioning via ldflags
- [x] **Phase 6 — i18n**: English by default, optional Russian
      (`--lang ru` or `L` in the TUI, persisted)
