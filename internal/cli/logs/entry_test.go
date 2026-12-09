package logs

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iw2rmb/ploy/internal/stream"
)

// The timestamp appears once and only stderr timestamps have color.
func TestLogRecordWrapsUnderTimestamp(t *testing.T) {
	rec := Entry{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T12:30:00+03:00", Stream: "stderr", Line: "red\x1b[31m!\x1b[m\n  尾123\a"}}
	want := []string{stderrTimeStyle.Render("09:30:00") + " red!", "           尾", "         123"}
	if got := rec.Render(13); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	rec.Stream = "stdout"
	if got := rec.Render(13)[0]; got != "09:30:00 red!" {
		t.Fatalf("stdout = %q", got)
	}
}

// Step output keeps the execution label literal and formats only the summary.
func TestStepOutputSummaryMarkdown(t *testing.T) {
	record := logstream.LogRecord{Line: `{"at":"2026-12-09T12:00:21Z","kind":"step_output","step":{"flow":"@switch:main:1:0","index":0,"type":"codex"},"execution_label":"seq-000007-a01","summary":"**Analyzing migration gaps and verification fixes**","detail":"**raw output**"}`}
	update := new(Formatter).Apply(record, true)
	summary, detail := update.Summary, update.Detail
	if summary == nil {
		t.Fatal("missing summary")
	}
	for _, width := range []int{120, 28} {
		rows := summary.Render(width)
		out := strings.Join(rows, "\n")
		if strings.Contains(out, "**") || !strings.Contains(out, "\x1b[") {
			t.Fatalf("missing styled summary: %q", out)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > width {
				t.Fatalf("row exceeds %d columns: %q", width, row)
			}
		}
		if width == 120 && len(rows) != 1 {
			t.Fatalf("expected one row, got %q", rows)
		}
		if width == 120 && !strings.Contains(ansi.Strip(out), "12:00:21 @switch:main:1:0[0] codex seq-000007-a01 Analyzing migration gaps and verification fixes") {
			t.Fatalf("summary %q", out)
		}
	}
	if out := strings.Join(detail.Render(120), "\n"); !strings.Contains(out, "**raw output**") {
		t.Fatalf("detail %q", out)
	}
}

// A clipped preview must not carry bold text into the next terminal row.
func TestWrappedSummaryRowsResetStyles(t *testing.T) {
	entry := Entry{LogRecord: logstream.LogRecord{Line: "step"}, markdown: "**" + strings.Repeat("x", 90) + "**", inline: true}
	rows := entry.Render(80)
	if len(rows) < 2 || !strings.HasSuffix(rows[0], ansi.ResetStyle) || rows[1] == ansi.Strip(rows[1]) {
		t.Fatalf("wrapped styles: %q", rows)
	}
}

func TestCodexItemDetails(t *testing.T) {
	for _, tc := range []struct {
		name, payload, want string
	}{
		{"running command", `{"type":"item.started","item":{"type":"command_execution","command":"echo 1\necho second","status":"in_progress"}}`, "command_execution\n         echo 1\n         echo second\n         in_progress"},
		{"completed command", `{"type":"item.completed","item":{"type":"command_execution","command":"echo 1","status":"completed","aggregated_output":"1\n2"}}`, "command_execution\n         echo 1\n         1\n         2"},
		{"empty output", `{"type":"item.completed","item":{"type":"command_execution","command":"true","status":"completed"}}`, "command_execution\n         true\n         "},
		{"reasoning", `{"type":"item.completed","item":{"type":"reasoning","text":"**Analyze** this"}}`, "reasoning\n         Analyze this"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := `{"at":"2026-12-09T12:30:24Z","kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"execution_label":"seq-000007-a01","detail":` + tc.payload + "}"
			detail := new(Formatter).Apply(logstream.LogRecord{Line: line}, true).Detail
			out := strings.Join(detail.Render(120), "\n")
			want := "12:30:24 main[1] codex seq-000007-a01 " + tc.want
			if ansi.Strip(out) != want {
				t.Fatalf("got %q, want %q", ansi.Strip(out), want)
			}
			if tc.name == "reasoning" && ansi.Strip(out) == out {
				t.Fatal("missing Markdown styling")
			}
		})
	}
}

func TestCodexCommandIsLiteralWhite(t *testing.T) {
	const payload = `{"kind":"step_output","step":{"flow":"main","type":"codex"},"summary":"echo **literal**","detail":{"type":"item.completed","item":{"type":"command_execution","command":"echo **literal**","aggregated_output":"ok"}}}`
	u := new(Formatter).Apply(logstream.LogRecord{Line: payload}, true)
	for _, entry := range []*Entry{u.Summary, &u.Detail} {
		got := strings.Join(entry.Render(80), "\n")
		if !strings.Contains(got, commandStyle.Styled("echo **literal**")) {
			t.Fatalf("command style: %q", got)
		}
	}
}
