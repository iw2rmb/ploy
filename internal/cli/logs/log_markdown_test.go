package logs

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestLogMarkdownRendersPromptAndReasoning(t *testing.T) {
	for _, reasoning := range []bool{false, true} {
		rendered := renderLogMarkdown("**Inspect** the [repository](https://example.com)\n\n- check the test output", 20, reasoning)
		plain := ansi.Strip(rendered)
		if !strings.Contains(plain, "Inspect") || strings.Contains(plain, "**") || strings.Contains(rendered, "\x1b]") || rendered == plain {
			t.Fatalf("expected styled Markdown text: %q", rendered)
		}
		for _, line := range strings.Split(rendered, "\n") {
			if strings.HasPrefix(line, "| ") != reasoning || ansi.StringWidth(line) > 20 {
				t.Fatalf("unexpected reasoning marker or width: %q", line)
			}
		}
	}
}

func TestLogMarkdownHandlesNarrowPane(t *testing.T) {
	for _, width := range []int{1, 2, 3, 6} {
		rendered := renderLogMarkdown("**x**", width, true)
		if !strings.Contains(ansi.Strip(rendered), "x") {
			t.Errorf("width %d lost body: %q", width, rendered)
		}
	}
}
