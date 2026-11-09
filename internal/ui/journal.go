package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/efi"
	"dmboot/internal/journal"
	"dmboot/internal/kvfile"
)

// undoLastCmd reverts the most recent journaled operation that still can
// be undone: efibootmgr mutations run with their undo args, config file
// saves are restored from the .dmboot.bak.
func undoLastCmd() tea.Cmd {
	return func() tea.Msg {
		p := journal.Path()
		i, e, ok := journal.LastUndoable(p)
		if !ok {
			return undoDoneMsg{desc: "нечего отменять"}
		}
		var err error
		switch {
		case e.Undo != nil:
			err = efi.Run(e.Undo...)
		case e.File != nil:
			err = kvfile.Restore(e.File.Path)
		}
		if err != nil {
			return undoDoneMsg{desc: "отмена: " + e.Desc, err: err}
		}
		if markErr := journal.MarkUndone(p, i); markErr != nil {
			return undoDoneMsg{desc: "отмена: " + e.Desc, err: markErr}
		}
		return undoDoneMsg{desc: "отмена: " + e.Desc}
	}
}

func (m *appModel) renderJournal() string {
	var b strings.Builder
	b.WriteString(m.renderHeader())
	b.WriteString(sectionStyle.Render("Журнал изменений") + "\n")

	entries, err := journal.Read(journal.Path())
	switch {
	case err != nil:
		b.WriteString("  " + errStyle.Render(err.Error()) + "\n")
	case len(entries) == 0:
		b.WriteString("  " + dimStyle.Render("пусто — изменения пока не делались") + "\n")
	default:
		const showLast = 30
		start := 0
		if len(entries) > showLast {
			start = len(entries) - showLast
			b.WriteString(dimStyle.Render(
				"  … показаны последние "+strconv.Itoa(showLast)+" из "+strconv.Itoa(len(entries))) + "\n")
		}
		for _, e := range entries[start:] {
			line := "  " + e.Time.Format("02.01 15:04:05") + "  " + e.Desc
			b.WriteString(line)
			var marks []string
			if e.Dry {
				marks = append(marks, "[dry-run]")
			}
			if e.Undone {
				marks = append(marks, "[отменено]")
			}
			if len(marks) > 0 {
				b.WriteString("  " + dimStyle.Render(strings.Join(marks, " ")))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString(m.renderStatusAndFooter(
		" u отменить последнее · r обновить · tab экраны · q выход "))
	return b.String()
}
