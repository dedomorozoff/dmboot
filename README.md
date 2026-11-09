# dmboot

TUI-утилита на Go для простой настройки Boot Manager (UEFI): записи загрузки,
порядок, таймаут, конфиги загрузчиков. Дружит с GRUB, Windows Boot Manager,
BSD-разделами и загрузчиками, которые использует CachyOS (systemd-boot, Limine,
rEFInd).

Построено на [bubbletea v2](https://charm.land/bubbletea/v2) + lipgloss v2.

## Запуск

```sh
go build -o dmboot .
./dmboot
```

- Чтение конфигурации доступно обычному пользователю.
- Изменения требуют root: `sudo ./dmboot`.
- `--print` — дамп UEFI-конфигурации и сканирования в JSON, без TUI.

### Горячие клавиши

Общие: `1`/`2`/`tab` — экраны, `r` — обновить, `q` — выход.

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

Перед любой записью файл сохраняется в `<файл>.dmboot.bak`.

## Структура

```
main.go                  # точка входа (+ --print — дамп без TUI)
internal/efi/            # обёртка efibootmgr (парсер Boot####, порядок, таймаут, записи)
internal/detect/         # lsblk, ESP, детект загрузчиков, Windows/BSD-разделов
internal/kvfile/         # правка KEY=VALUE-конфигов с сохранением комментариев + бэкап
internal/grub/           # /etc/default/grub + grub-mkconfig
internal/sdboot/         # systemd-boot: loader.conf и entries
internal/limine/         # limine.conf (формат CachyOS)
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
- [ ] **Фаза 4 — безопасность**: бэкап конфигов, dry-run, подтверждения
- [ ] **Фаза 5 — релиз**: сборка linux/amd64+arm64, README-скриншоты
