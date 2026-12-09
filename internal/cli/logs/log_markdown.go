package logs

import (
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

func renderLogMarkdown(source string, width int, reasoning bool) string {
	if width < 1 {
		return ""
	}
	prefix := ""
	if reasoning {
		prefix = "| "[:min(2, width-1)]
	}
	bodyWidth := width - len(prefix)
	style := styles.DraculaStyleConfig
	style.Document.Margin = nil
	style.Document.BlockPrefix, style.Document.BlockSuffix = "", ""
	renderer, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(bodyWidth), glamour.WithPreservedNewLines())
	body := PlainText(source)
	if err == nil {
		if rendered, err := renderer.Render(body); err == nil {
			body = logMarkdownStyles(rendered)
		}
	}
	lines := strings.Split(ansi.Hardwrap(body, bodyWidth, true), "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		// Glamour pads each row to the render width, including inline summaries.
		contentWidth := ansi.StringWidth(strings.TrimRight(ansi.Strip(lines[i]), " "))
		lines[i] = prefix + ansi.Truncate(lines[i], min(contentWidth, bodyWidth), "")
	}
	return strings.Join(lines, "\n")
}

// Keep Glamour's text styles. Markdown links and decoded entities can also emit terminal controls.
func logMarkdownStyles(rendered string) string {
	var result strings.Builder
	var state byte
	for len(rendered) > 0 {
		seq, cells, n, next := ansi.DecodeSequence(rendered, state, nil)
		if cells > 0 || seq == "\n" || strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
			result.WriteString(seq)
		}
		rendered, state = rendered[n:], next
	}
	return result.String()
}
