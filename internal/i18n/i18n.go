// Package i18n provides minimal localization: English source strings act
// as keys, an optional Russian table supplies translations. Unknown keys
// fall back to English, so partial translations degrade gracefully.
package i18n

import (
	"os"
	"path/filepath"
	"strings"
)

var lang = "en" // "en" | "ru"

var ru = map[string]string{
	// ui: header / tabs
	" read-only ":                  " только чтение ",
	"[1] UEFI Entries":             "[1] Записи UEFI",
	"[2] Bootloaders":              "[2] Загрузчики",
	"[3] Journal":                  "[3] Журнал",
	"Simple boot setup":            "Простая настройка загрузки",
	"Choose system and boot order": "Выбери систему и порядок загрузки",
	"Top entry boots first. Move your OS up and press Enter to make it default.": "Вверху — система, которая загрузится первой. Подними свою ОС и нажми Enter, чтобы сделать её по умолчанию.",
	"No boot entries found": "Загрузочные записи не найдены",
	"No systems found. Press r to refresh, p to scan for OSes (os-prober), A for advanced mode.": "Системы не найдены. Нажми r — обновить, p — поиск ОС (os-prober), A — расширенный режим.",
	"UEFI:":              "UEFI:",
	"Scan:":              "Сканирование:",
	"os-prober:":         "os-prober:",
	"  — not added yet":  "  — ещё не добавлено",
	"(mount ESP to add)": "(смонтируй ESP, чтобы добавить)",
	"Menu entries are managed by the bootloader (open Advanced mode with A)": "Пункты меню управляются загрузчиком (открой расширенный режим клавишей A)",
	"Set default and apply GRUB":                    "Сделать по умолчанию и применить GRUB",
	"Set GRUB default to \"%s\" and regenerate %s?": "Сделать «%s» системой по умолчанию в GRUB и пересобрать %s?",
	"This GRUB menu is from another disk (read-only). Boot that OS's system to change its default, or I can add external GRUB editing if needed.": "Это меню GRUB с другого диска (только просмотр). Чтобы сменить ОС по умолчанию там, загрузи ту систему. Если нужно — добавлю редактирование GRUB на внешнем диске.",
	"Set GRUB default to \"%s\" on %s and regenerate config? (mounts disk read-write)":                                                            "Сделать «%s» по умолчанию в GRUB на %s и пересобрать конфиг? (диск будет смонтирован на запись)",
	"set default on %s": "дефолт на %s",
	" ↑/↓ select · +/- move · Enter default/add · n boot once · r refresh · A advanced · L language · q quit ":                           " ↑/↓ выбор · +/- переместить · Enter по умолчанию/добавить · n загрузить один раз · r обновить · A расширенный · L язык · q выход ",
	" ↑/↓ select · +/- move · Enter default/add · n boot once · p scan OSes · r refresh · A advanced · L language · q quit ":             " ↑/↓ выбор · +/- переместить · Enter по умолчанию/добавить · n загрузить один раз · p поиск ОС · r обновить · A расширенный · L язык · q выход ",
	" ↑/↓ select · +/- move · Enter default/add · n boot once · p scan OSes · d devices · r refresh · A advanced · L language · q quit ": " ↑/↓ выбор · +/- переместить · Enter по умолчанию/добавить · n загрузить один раз · p найти ОС (os-prober) · d диски · r обновить · A расширенный · L язык · q выход ",
	"%s is currently mounted — unmount it first": "%s сейчас смонтирован — сначала размонтируй",
	"saved device":                                   "сохранённый диск",
	"Select device to scan":                          "Выбери устройство для сканирования",
	"No unmounted partitions to scan":                "Нет неподмонтированных разделов для сканирования",
	"Mount and scan selected partition (read-only)?": "Смонтировать и просканировать выбранный раздел (только чтение)?",
	"scan device %s":                                 "сканирование устройства %s",
	"No boot configs found on %s":                    "На %s не найдено конфигов загрузчика",
	"Found %d boot config(s) on %s":                  "Найдено конфигов загрузчика: %d на %s",
	"root required (run sudo dmboot)":                "нужен root (запусти sudo dmboot)",

	// ui: entries tab
	"UEFI Boot Entries":                  "UEFI Boot Entries",
	"reading efibootmgr…":                "читаю efibootmgr…",
	"error: %s":                          "ошибка: %s",
	"(machine not booted in UEFI mode?)": "(машина не в UEFI-режиме?)",
	"[current]":                          "[текущая]",
	"[not in order]":                     "[не в порядке]",
	"order: %s":                          "порядок: %s",
	"timeout: %ds":                       "таймаут: %ds",
	" ↑/↓ select · +/- reorder · enter default · a on/off · n BootNext · t timeout · c add · x delete · r refresh · tab screens · q quit ": " ↑/↓ выбор · +/- порядок · enter дефолт · a вкл/выкл · n BootNext · t таймаут · c добавить · x удалить · r обновить · tab экраны · q выход ",

	// ui: entry operations (journal descriptions)
	"already first in boot order":        "уже первый в порядке",
	"already last in boot order":         "уже последний в порядке",
	"entry is already not in boot order": "запись и так не в порядке загрузки",
	"already the default boot entry":     "уже загрузка по умолчанию",
	"toggle Boot%s":                      "вкл/выкл Boot%s",
	"BootNext Boot%s":                    "BootNext Boot%s",
	"add to boot order":                  "добавление в порядок",
	"move up":                            "перемещение вверх",
	"move down":                          "перемещение вниз",
	"default entry Boot%s":               "дефолтная запись Boot%s",
	"delete Boot%s":                      "удаление Boot%s",
	"create entry %s":                    "создание записи %s",
	"timeout %ds":                        "таймаут %ds",

	// ui: confirm dialog
	"Delete entry": "Удаление записи",
	"Delete Boot%s \"%s\"?\nThe entry will be removed from UEFI. This cannot be undone.": "Удалить Boot%s «%s»?\nЗапись исчезнет из UEFI. Действие необратимо.",
	" [enter/y] yes   [esc/n] cancel ":                                                   " [enter/y] да   [esc/n] отмена ",

	// ui: input dialog
	"Edit value":                      "Правка значения",
	"⏱ UEFI menu timeout (seconds)":   "⏱ Таймаут UEFI-меню (секунды)",
	"current: %s":                     "текущее: %s",
	"Edit %s — %s":                    "Правка %s — %s",
	" · enter — apply · esc — cancel": " · enter — применить · esc — отмена",
	"✗ enter a whole number":          "✗ нужно целое число",
	"changed: %s=%s (unsaved)":        "изменено: %s=%s (не сохранено)",

	// ui: add-entry dialog
	" Add boot entry ": " Добавить boot-запись ",
	"no candidates found (no loader files on ESP)":          "кандидатов не найдено (нет файлов загрузчиков на ESP)",
	"      entry already exists":                            "      запись уже существует",
	"      ESP not mounted — mount it and refresh (r)":      "      ESP не смонтирован — смонтируй и обнови (r)",
	" enter — create · esc — cancel ":                       " enter — создать · esc — отмена ",
	"entry already exists: %s":                              "запись уже есть: %s",
	"✗ no ESP partition (disk/number) found for efibootmgr": "✗ не найден ESP-раздел (диск/номер) для efibootmgr",

	// ui: bootloaders tab
	"GRUB_TIMEOUT (seconds, -1 = wait forever)":                        "GRUB_TIMEOUT (секунды, -1 = ждать вечно)",
	"GRUB_DEFAULT (number, id or saved)":                               "GRUB_DEFAULT (номер, id или saved)",
	"Default entry (file name, e.g. arch.conf, or @saved)":             "Запись по умолчанию (имя файла, напр. arch.conf, или @saved)",
	"Default menu entry (number or name)":                              "Пункт меню по умолчанию (номер или имя)",
	"timeout (seconds)":                                                "Таймаут (секунды)",
	"[Save /etc/default/grub]":                                         "[Сохранить /etc/default/grub]",
	"[Apply: grub-mkconfig → %s]":                                      "[Применить: grub-mkconfig → %s]",
	"[Save loader.conf]":                                               "[Сохранить loader.conf]",
	"[Save limine.conf]":                                               "[Сохранить limine.conf]",
	"Bootloader configuration":                                         "Конфигурация загрузчиков",
	"no configurable bootloaders (grub / systemd-boot / limine) found": "конфигурируемые загрузчики (grub / systemd-boot / limine) не найдены",
	"scan error: %s":                                                   "ошибка сканирования: %s",
	"entries: %s":                                                      "записи: %s",
	"(not set)":                                                        "(не задано)",
	"  entries:":                                                       "  записи:",
	"apply: grub-mkconfig -o %s":                                       "применение: grub-mkconfig -o %s",
	"▌ Partitions & OSes":                                              "▌ Разделы и ОС",
	"scanning disks…":                                                  "сканирую диски…",
	"Windows: not found":                                               "Windows: не найден",
	"  (UEFI entry exists)":                                            "  (UEFI-запись есть)",
	"  (no UEFI entry — press c on tab [1])":                           "  (UEFI-записи нет — клавиша c на вкладке [1])",
	"BSD partitions: none found":                                       "BSD-разделы: не найдены",
	"scanning systems…":                                                "сканирую системы…",
	"not run yet — press p":                                            "не запускался — нажми p",
	"os-prober started, this may take a while…":                        "os-prober запущен, это может занять время…",
	"Scanning for installed operating systems (os-prober)…":            "Поиск установленных операционных систем (os-prober)…",
	"Selected: %s. Press Enter to set as default.":                     "Выбрано: %s. Нажми Enter, чтобы сделать по умолчанию.",
	"Selected: %s. Press Enter to confirm.":                            "Выбрано: %s. Нажми Enter, чтобы подтвердить.",
	"Selected as default: %s — press Enter to confirm.":                "Выбрано по умолчанию: %s — нажми Enter, чтобы подтвердить.",
	"This is a detected OS (os-prober). Use the bootloader/device entry to set default.": "Это ОС, найденная os-prober. Чтобы выбрать её по умолчанию, используй запись загрузчика/диска.",
	"os-prober: %d systems found": "os-prober: найдено систем: %d",
	" ↑/↓ select · enter edit/apply · p os-prober · r refresh · tab screens · q quit ": " ↑/↓ выбор · enter править/действие · p os-prober · r обновить · tab экраны · q выход ",

	// ui: journal tab
	"Change journal":              "Журнал изменений",
	"empty — no changes made yet": "пусто — изменения пока не делались",
	"… showing last %d of %d":     "… показаны последние %d из %d",
	"[undone]":                    "[отменено]",
	"nothing to undo":             "нечего отменять",
	"undo: %s":                    "отмена: %s",
	" u undo last · r refresh · tab screens · q quit ": " u отменить последнее · r обновить · tab экраны · q выход ",

	// ui: loader saves / grub apply
	"save %s": "сохранение %s",
	"Regenerate %s from /etc/default/grub?\nThe current grub.cfg will be overwritten.": "Перегенерировать %s из /etc/default/grub?\nТекущий grub.cfg будет перезаписан.",

	// efi
	"efibootmgr utility not found in PATH":              "утилита efibootmgr не найдена в PATH",
	"system not booted in UEFI mode (no EFI variables)": "система загружена не в UEFI-режиме (EFI-переменных нет)",
	"cannot clear BootOrder completely":                 "нельзя очистить BootOrder полностью",
	"timeout must be 0..9999, got %d":                   "таймаут должен быть в диапазоне 0..9999, получено %d",

	// detect
	"os-prober not found in PATH": "os-prober не найден в PATH",

	// grub
	"%s not found: %w": "%s не найден: %w",

	// kvfile
	"failed to create backup: %w": "не удалось сделать бэкап: %w",
}

// T translates an English source string into the active language.
func T(s string) string {
	if lang == "ru" {
		if t, ok := ru[s]; ok {
			return t
		}
	}
	return s
}

// SetLang switches the UI language; unknown values fall back to English.
func SetLang(l string) {
	l = strings.ToLower(strings.TrimSpace(l))
	switch l {
	case "ru", "ru-ru", "russian":
		lang = "ru"
	default:
		lang = "en"
	}
}

// Lang returns the active language code.
func Lang() string { return lang }

// Toggle switches between English and Russian.
func Toggle() {
	if lang == "ru" {
		lang = "en"
	} else {
		lang = "ru"
	}
}

// ConfigFile is where the language preference is persisted.
func ConfigFile() string {
	if p := os.Getenv("DMBOOT_LANG_FILE"); p != "" {
		return p
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "dmboot", "lang")
	}
	return "dmboot-lang"
}

// LoadSaved reads the persisted language preference, if any.
func LoadSaved() {
	if b, err := os.ReadFile(ConfigFile()); err == nil {
		SetLang(string(b))
	}
}

// Save persists the current language preference.
func Save() error {
	if err := os.MkdirAll(filepath.Dir(ConfigFile()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(ConfigFile(), []byte(lang+"\n"), 0o644)
}
