package ui

import lip "charm.land/lipgloss/v2"

var (
	titleStyle = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("15")).
			Background(lip.Color("57")).
			Padding(0, 1)

	badgeRoot = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("15")).
			Background(lip.Color("2")).
			Padding(0, 1)

	statusOKStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("10"))

	statusErrStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("9"))

	modalStyle = lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(lip.Color("39")).
			Padding(1, 2)

	boldStyle = lip.NewStyle().Bold(true)

	subtitleStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("213"))

	accentStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("39"))

	tabActiveStyle = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("15")).
			Background(lip.Color("8")).
			Padding(0, 1)

	badgeUser = lip.NewStyle().
			Foreground(lip.Color("8")).
			Padding(0, 1)

	badgeDry = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("15")).
			Background(lip.Color("1")).
			Padding(0, 1)

	warnStyle = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("15")).
			Background(lip.Color("3")).
			Padding(0, 1)

	errStyle = lip.NewStyle().Foreground(lip.Color("9"))

	sectionStyle = lip.NewStyle().
			Bold(true).
			Foreground(lip.Color("39"))

	cursorStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("51"))

	defaultStyle = lip.NewStyle().Bold(true).Foreground(lip.Color("214"))

	entryActiveStyle = lip.NewStyle().Foreground(lip.Color("15"))

	currentStyle = lip.NewStyle().Foreground(lip.Color("10"))

	inactiveStyle = lip.NewStyle().Foreground(lip.Color("8"))

	dimStyle = lip.NewStyle().Foreground(lip.Color("8"))

	footerStyle = lip.NewStyle().
			Foreground(lip.Color("15")).
			Background(lip.Color("8")).
			Padding(0, 1)
)
