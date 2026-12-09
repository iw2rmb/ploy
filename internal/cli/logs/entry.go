package logs

import (
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	logstream "github.com/iw2rmb/ploy/internal/stream"
)

var stderrTimeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

var commandStyle = ansi.NewStyle(ansi.AttrWhiteForegroundColor)

type fileChange struct {
	Kind string
	Path string
}

var fileChangeMarkers = map[string]string{
	"delete": ansi.NewStyle(ansi.AttrBold, ansi.AttrRedForegroundColor).Styled("D"),
	"add":    ansi.NewStyle(ansi.AttrBold, ansi.AttrGreenForegroundColor).Styled("A"),
	"update": ansi.NewStyle(ansi.AttrBold, ansi.AttrYellowForegroundColor).Styled("C"),
}

func renderFileChanges(changes []fileChange) string {
	var rows strings.Builder
	for _, change := range changes {
		marker, ok := fileChangeMarkers[change.Kind]
		if !ok {
			marker = strings.ReplaceAll(PlainText(change.Kind), "\n", `\n`)
		}
		path := change.Path
		if relative, ok := strings.CutPrefix(path, "/workspace/"); ok {
			path = "./" + relative
		} else if path == "/workspace" {
			path = "./"
		}
		rows.WriteByte('\n')
		rows.WriteString(marker)
		rows.WriteByte(' ')
		rows.WriteString(strings.ReplaceAll(PlainText(path), "\n", `\n`))
	}
	return rows.String()
}

type Entry struct {
	logstream.LogRecord
	fileChangeRows       string
	started              *itemKey
	fragment             *fragmentID
	whiteStart, whiteEnd int
	markdown             string
	reasoning            bool
	inline               bool
	renderWidth          int
	rendered             string
}

func plainEntries(record logstream.LogRecord, migration bool) (*Entry, Entry) {
	entry := Entry{LogRecord: record}
	if migration {
		if reasoning, ok := strings.CutPrefix(record.Line, "| "); ok {
			entry.Line = ""
			entry.markdown = reasoning
			entry.reasoning = true
		}
	}
	return &entry, entry
}

func (event healEvent) entries(record logstream.LogRecord) (*Entry, Entry) {
	entry := Entry{LogRecord: record, markdown: event.prompt}
	entry.Line = event.headline
	if event.timestamp != "" {
		entry.Timestamp = event.timestamp
	}
	if event.stream != "" {
		entry.Stream = event.stream
	}
	if event.detail == "" {
		return &entry, entry
	}
	detail := entry
	detail.Line = event.detail
	detail.fileChangeRows = event.fileChangeRows
	detail.markdown = event.detailMarkdown
	detail.whiteStart, detail.whiteEnd = event.commandStart, event.commandEnd
	if event.summary == "" {
		return nil, detail
	}
	if event.commandStart > 0 {
		entry.Line += " "
		entry.whiteStart = len(entry.Line)
		entry.Line += event.summary
		entry.whiteEnd = len(entry.Line)
		return &entry, detail
	}
	entry.markdown = event.summary
	entry.inline = true
	return &entry, detail
}

func PlainText(text string) string {
	text = strings.ReplaceAll(ansi.Strip(text), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (entry *Entry) Render(width int) []string {
	record := entry.LogRecord
	timestamp := "--:--:--"
	if t, err := time.Parse(time.RFC3339Nano, record.Timestamp); err == nil {
		timestamp = t.UTC().Format(time.TimeOnly)
	}
	if record.Stream == "stderr" {
		timestamp = stderrTimeStyle.Render(timestamp)
	}
	const indent = "         "
	var text string
	if entry.whiteEnd > entry.whiteStart {
		text = PlainText(record.Line[:entry.whiteStart]) + commandStyle.Styled(PlainText(record.Line[entry.whiteStart:entry.whiteEnd])) + PlainText(record.Line[entry.whiteEnd:])
	} else {
		text = PlainText(record.Line) + entry.fileChangeRows
	}
	bodyWidth := width
	if width > len(indent) {
		bodyWidth -= len(indent)
	}
	if entry.markdown != "" {
		if entry.renderWidth != bodyWidth {
			entry.rendered = renderLogMarkdown(entry.markdown, bodyWidth, entry.reasoning)
			entry.renderWidth = bodyWidth
		}
		if entry.inline {
			text = ansi.Hardwrap(text+" "+entry.rendered, bodyWidth, true)
		} else {
			if text != "" {
				text = ansi.Hardwrap(text, bodyWidth, true) + "\n"
			}
			text += entry.rendered
		}
	} else {
		text = ansi.Hardwrap(text, bodyWidth, true)
	}
	if entry.markdown != "" || entry.whiteEnd > entry.whiteStart {
		// Both views may display only part of a wrapped entry. Balance styles on each row.
		if strings.Contains(text, "\n") {
			var balanced strings.Builder
			writer := lipgloss.NewWrapWriter(&balanced)
			_, _ = writer.Write([]byte(text))
			_ = writer.Close()
			text = balanced.String()
		}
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
