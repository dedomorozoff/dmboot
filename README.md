# dmboot

TUI-утилита на Go для простой настройки Boot Manager (UEFI): записи загрузки,
порядок, таймаут, конфиги загрузчиков. Дружит с GRUB, Windows Boot Manager,
BSD-разделами и загрузчиками, которые использует CachyOS (systemd-boot, Limine,
rEFInd).

Построено на [bubbletea v2](https://charm.land/bubbletea/v2) + lipgloss v2.

## Запуск

```sh
make            # = go build
./dmboot
```

- Чтение конфигурации доступно обычному пользователю.
- Изменения требуют root: `sudo ./dmboot`.
- `--dry-run` — показать все действия без выполнения (операции пишутся
  в журнал с пометкой `[dry-run]`).
- `--print` — дамп UEFI-конфигурации и сканирования в JSON, без TUI.
- `--version` — версия (подставляется при сборке через `-ldflags`).
- `make release` — статические бинари linux/amd64 и linux/arm64 в `dist/`.

### Горячие клавиши

Общие: `1`/`2`/`3`/`tab` — экраны, `u` — отменить последнюю операцию,
`r` — обновить, `q` — выход.

Экран «Записи UEFI»:

| Клавиша | Действие |
|---|---|
| `↑/↓` / `j/k` | выбор записи |
| `+` / `-` | переместить вверх/вниз по BootOrder (`+` добавляет запись вне порядка в конец) |
| `enter` / `d` | сделать запись дефолтной |
| `a` | включить/выключить запись (активная/неактивная) |
| `n` | загрузить запись один раз при следующей перезагрузке (BootNext) |
| `t` | изменить таймаут UEFI-меню |
| `c` | добавить запись: Windows Boot Manager / FreeBSD / OpenBSD / NetBSD (по файлам, найденным на ESP) |
| `x` | удалить запись (с подтверждением) |

Экран «Загрузчики» (GRUB / systemd-boot / Limine):

| Клавиша | Действие |
|---|---|
| `↑/↓` | выбор параметра/действия |
| `enter` | править значение (для перечислимых — переключение по кругу) |
| `p` | прогнать os-prober (найденные ОС показываются внизу экрана) |
| | GRUB: изменения копятся в памяти, затем «Сохранить», затем «Применить grub-mkconfig» |
| | systemd-boot/Limine: «Сохранить» пишет конфиг сразу |

Ниже — блок «Разделы и ОС»: ESP, Windows Boot Manager (файлы на ESP + наличие
UEFI-записи), BSD-разделы и результаты os-prober.

Экран «Журнал»:

- каждое изменение dmboot пишет в JSONL-журнал
  (`/var/lib/dmboot/history.jsonl` от root, иначе в `~/.local/state/`;
  переопределяется `DMBOOT_JOURNAL`);
- для операций efibootmgr хранятся forward- и undo-аргументы, для правок
  конфигов — путь и бэкап;
- `u` отменяет последнюю неотменённую операцию: efibootmgr-изменения
  откатываются командой из журнала, правки файлов — восстановлением из
  бэкапа (восстановление и создание файлов тоже обратимо — файл удаляется);
- удаление UEFI-записи необратимо — в журнале оно помечается соответствующе.

Перед любой записью файл сохраняется в `<файл>.dmboot.bak`.

## Структура

```
main.go                  # точка входа (+ --print, --dry-run, --version)
internal/efi/            # обёртка efibootmgr (парсер Boot####, порядок, таймаут, записи)
internal/detect/         # lsblk, ESP, детект загрузчиков, Windows/BSD-разделов, os-prober
internal/kvfile/         # правка KEY=VALUE-конфигов с сохранением комментариев + бэкап
internal/grub/           # /etc/default/grub + grub-mkconfig
internal/sdboot/         # systemd-boot: loader.conf и entries
internal/limine/         # limine.conf (формат CachyOS)
internal/journal/        # JSONL-журнал изменений с undo
internal/ui/             # bubbletea v2 приложение (вкладки, модалки)
```

## Роадмап

- [x] **Фаза 0 — каркас**: efibootmgr/lsblk-слой чтения, детект загрузчиков,
      дашборд на bubbletea v2
- [x] **Фаза 1 — управление записями**: reorder, default, timeout,
      delete/activate через efibootmgr, BootNext
- [x] **Фаза 2 — конфиги загрузчиков**: `/etc/default/grub` + `grub-mkconfig`;
      systemd-boot `loader.conf` и список entries; Limine `limine.conf`
      (правка timeout/default, бэкап при записи)
- [x] **Фаза 3 — Windows/BSD**: os-prober по клавише `p`; добавление
      Windows Boot Manager и записей BSD-загрузчиков (Loader.efi на ESP)
      через `efibootmgr -c`; структурированные BSD-разделы
- [x] **Фаза 4 — безопасность**: JSONL-журнал с undo (`u`), dry-run
      (`--dry-run`), бэкапы конфигов, подтверждения опасных действий
- [x] **Фаза 5 — релиз**: Makefile, статические бинари linux/amd64+arm64,
      версионирование через ldflags
