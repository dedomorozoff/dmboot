# dmboot

A Go TUI utility for simple Boot Manager (UEFI) configuration: boot entries,
boot order, timeout, bootloader configs.

Works with GRUB, Windows Boot Manager, BSD partitions and the bootloaders
CachyOS ships (systemd-boot, Limine, rEFInd).

Built on [bubbletea v2](https://charm.land/bubbletea/v2) + [lipgloss v2](https://charm.land/lipgloss/v2).

## Requirements

- Linux (UEFI or legacy BIOS)
- `go` 1.21+ (for building)
- Disk/loader scanning is done natively via `/sys`, `/proc` and the udev
  database — no `lsblk`, `mount`, `umount`, `findmnt` or `chroot` binaries
  are needed.
- For write operations: root (`sudo ./dmboot`)
- UEFI reads use efivarfs directly; changing UEFI entries uses `efibootmgr`
  when present. GRUB apply uses `grub-mkconfig` / `grub2-mkconfig` /
  `update-grub` / `update-grub2`; `os-prober` is optional. systemd-boot/Limine are edited
  directly.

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

## Simple mode (default)

The default screen is aimed at beginners: you pick a system and set the
order — no tabs, no raw config keys.

| Key | Action |
|---|---|
| `↑/↓` / `j/k` | select entry |
| `+` / `-` | move up/down in boot order |
| `enter` | make selected system the default (or add discovered OS) |
| `n` | boot this entry once on next reboot (BootNext) |
| `r` | refresh |
| `p` | scan for OSes via os-prober |
| `d` | scan another device/partition for boot configs |
| `A` | switch to Advanced mode |
| `L` | toggle language |
| `q` | quit |

For GRUB (including external disks scanned via `d`), selecting an entry
asks for confirmation and regenerates the config (`grub-mkconfig` / `update-grub` / `update-grub2` / chroot).

## Advanced mode

- **UEFI Entries** (`tab`/`1`): reorder, default, timeout, activate/deactivate,
  BootNext, add/delete entries.
- **Bootloaders** (`tab`/`2`): GRUB (`/etc/default/grub` + `grub-mkconfig`),
  systemd-boot (`loader.conf` + entries), Limine (`limine.conf`), FreeBSD
  (`loader.conf`).
- **Journal** (`tab`/`3`): JSONL change journal with undo, dry-run, backups.

## Layout

```
main.go                  # entry point (+ --print, --dry-run, --lang, --version)
internal/devices/       # saved device list (paths persisted between runs)
internal/detect/         # lsblk, ESP, loader detection, BSD partitions, os-prober
internal/efi/            # efibootmgr wrapper (Boot#### parser, order, timeout, entries)
internal/freebsd/        # FreeBSD loader.conf handling
internal/grub/           # /etc/default/grub + grub-mkconfig
internal/journal/        # JSONL change journal with undo
internal/i18n/           # minimal en/ru localization (English keys, ru table)
internal/kvfile/         # KEY=VALUE config editor preserving comments + backups
internal/limine/         # limine.conf (CachyOS format)
internal/sdboot/         # systemd-boot: loader.conf and entries
internal/ui/             # bubbletea v2 app (simple/advanced modes, modals, device picker)
```

## Roadmap

- [x] Phase 0 — scaffold: efibootmgr/lsblk read layer, loader detection,
      bubbletea v2 dashboard
- [x] Phase 1 — entry management: reorder, default, timeout, delete/activate
      via efibootmgr, BootNext
- [x] Phase 2 — bootloader configs: `/etc/default/grub` + `grub-mkconfig`;
      systemd-boot `loader.conf` and entries list; Limine `limine.conf`
      (timeout/default editing, backup on write)
- [x] Phase 3 — Windows/BSD: os-prober on key `p`; adding Windows Boot Manager
      and BSD loader entries via `efibootmgr -c`; structured BSD partitions
- [x] Phase 4 — safety: JSONL journal with undo (`u`), dry-run (`--dry-run`),
      config backups, confirmation for dangerous actions
- [x] Phase 5 — release: Makefile, static linux/amd64+arm64 binaries,
      versioning via ldflags
- [x] Phase 6 — i18n: English by default, optional Russian
      (`--lang ru` or `L` in the TUI, persisted)
- [x] Simple mode: unified OS list + reorder/default + external disk scanning
- [x] Device scanning: scan unmounted partitions for boot configs
      (mount read-only into temp dir, probe bootloaders)
- [x] FreeBSD loader support: `loader.conf` parsing/apply

## License

MIT
