package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iw2rmb/ploy/internal/cli/logs"
)

func (m model) renderJobLog(width int) string {
	styles := m.rootList.Styles
	label := "LOG"
	entries := m.jobLog.lines
	if m.canToggleLogDetails() {
		help := logDetailsKey.Help()
		action := help.Desc
		if m.jobLog.showDetails {
			entries = m.jobLog.detailLines
			action = "summary"
		}
		label += "  " + help.Key + " " + action
	}
	title := styles.TitleBar.Render(styles.Title.UnsetBackground().UnsetForeground().Render(ansi.Truncate(label, width, "")))
	available := m.windowHeight - lipgloss.Height(title)
	var rows []string
	if m.jobLog.err != nil {
		rows = strings.Split(ansi.Hardwrap(logs.PlainText(m.jobLog.err.Error()), width, true), "\n")
		slices.Reverse(rows)
	} else if m.jobLog.done && len(entries) == 0 {
		rows = []string{"No output"}
	}

	// Wrap from the tail so rendering cost depends on the visible records.
	for i := len(entries) - 1; i >= 0 && len(rows) < available; i-- {
		lines := entries[i].Render(width)
		slices.Reverse(lines)
		rows = append(rows, lines...)
	}
	rows = rows[:min(len(rows), max(0, available))]
	slices.Reverse(rows)
	if len(rows) == 0 {
		return title
	}
	return title + "\n" + strings.Join(rows, "\n")
}
