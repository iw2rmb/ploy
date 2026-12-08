package tui

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var stderrTimeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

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
		rows = strings.Split(ansi.Hardwrap(plainLogText(m.jobLog.err.Error()), width, true), "\n")
		slices.Reverse(rows)
	} else if m.jobLog.done && len(entries) == 0 {
		rows = []string{"No output"}
	}

	// Wrap from the tail so rendering cost depends on the visible records.
	for i := len(entries) - 1; i >= 0 && len(rows) < available; i-- {
		lines := entries[i].render(width)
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

func plainLogText(text string) string {
	text = strings.ReplaceAll(ansi.Strip(text), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (entry *jobLogEntry) render(width int) []string {
	record := entry.LogRecord
	timestamp := "--:--:--"
	if t, err := time.Parse(time.RFC3339Nano, record.Timestamp); err == nil {
		timestamp = t.UTC().Format(time.TimeOnly)
	}
	if record.Stream == "stderr" {
		timestamp = stderrTimeStyle.Render(timestamp)
	}
	const indent = "         "
	text := plainLogText(record.Line)
	bodyWidth := width
	if width > len(indent) {
		bodyWidth -= len(indent)
	}
	if entry.markdown != "" {
		if entry.renderWidth != bodyWidth {
			entry.rendered = renderLogMarkdown(entry.markdown, bodyWidth, entry.reasoning)
			entry.renderWidth = bodyWidth
		}
		if text != "" {
			text = ansi.Hardwrap(text, bodyWidth, true) + "\n"
		}
		text += entry.rendered
	} else {
		text = ansi.Hardwrap(text, bodyWidth, true)
	}
	if width <= len(indent) {
		return append([]string{ansi.Truncate(timestamp, width, "")}, strings.Split(text, "\n")...)
	}
	rows := strings.Split(text, "\n")
	rows[0] = timestamp + " " + rows[0]
	for i := 1; i < len(rows); i++ {
		rows[i] = indent + rows[i]
	}
	return rows
}
