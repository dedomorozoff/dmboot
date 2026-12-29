package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"dmboot/internal/efi"
	"dmboot/internal/i18n"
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
			return undoDoneMsg{desc: i18n.T("nothing to undo")}
		}
		if dryRun {
			return undoDoneMsg{desc: "DRY-RUN: " + fmt.Sprintf(i18n.T("undo: %s"), e.Desc)}
		}
		var err error
		switch {
		case e.Undo != nil:
			err = efi.Run(e.Undo...)
		case e.File != nil:
			err = kvfile.RestoreFrom(e.File.Path, e.File.Backup)
		}
		if err != nil {
			return undoDoneMsg{desc: fmt.Sprintf(i18n.T("undo: %s"), e.Desc), err: err}
		}
		if markErr := journal.MarkUndone(p, i); markErr != nil {
			return undoDoneMsg{desc: fmt.Sprintf(i18n.T("undo: %s"), e.Desc), err: markErr}
		}
		return undoDoneMsg{desc: fmt.Sprintf(i18n.T("undo: %s"), e.Desc)}
	}
}

func (m *appModel) renderJournal() string {
	var b strings.Builder
	b.WriteString(m.renderHeader())
	b.WriteString(sectionStyle.Render(i18n.T("Change journal")) + "\n")

	entries, err := journal.Read(journal.Path())
	switch {
	case err != nil:
		b.WriteString("  " + errStyle.Render(err.Error()) + "\n")
	case len(entries) == 0:
		b.WriteString("  " + dimStyle.Render(i18n.T("empty — no changes made yet")) + "\n")
	default:
		const showLast = 30
		start := 0
		if len(entries) > showLast {
			start = len(entries) - showLast
			b.WriteString(dimStyle.Render(fmt.Sprintf(i18n.T("… showing last %d of %d"),
				showLast, len(entries))) + "\n")
		}
		for _, e := range entries[start:] {
			line := "  " + e.Time.Format("02.01 15:04:05") + "  " + e.Desc
			b.WriteString(line)
			var marks []string
			if e.Dry {
				marks = append(marks, "[dry-run]")
			}
			if e.Undone {
				marks = append(marks, i18n.T("[undone]"))
			}
			if len(marks) > 0 {
				b.WriteString("  " + dimStyle.Render(strings.Join(marks, " ")))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString(m.renderStatusAndFooter(i18n.T(
		" u undo last · r refresh · tab screens · q quit ")))
	return b.String()
}
