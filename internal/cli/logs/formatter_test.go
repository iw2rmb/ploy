package logs

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	logstream "github.com/iw2rmb/ploy/internal/stream"
)

func codexLog(t *testing.T, execution string, detail any, part, parts int) logstream.LogRecord {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"kind": "step_output", "execution_label": execution, "summary": "progress",
		"step":   map[string]any{"flow": "repair", "index": 1, "type": "codex"},
		"stream": "stdout", "detail": detail, "part": part, "parts": parts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return logstream.LogRecord{JobID: "job", Line: string(data)}
}

func TestCompletionRemovesOnlyMatchingStartedItem(t *testing.T) {
	var f Formatter
	const start = `{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"ls","status":"in_progress"}}`
	const done = `{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"ls","aggregated_output":"ok"}}`
	a := f.Apply(codexLog(t, "a", json.RawMessage(start), 0, 0), true)
	b := f.Apply(codexLog(t, "b", json.RawMessage(start), 0, 0), true)
	anonymous := f.Apply(codexLog(t, "a", json.RawMessage(strings.Replace(start, "item_1", "", 1)), 0, 0), true)
	end := f.Apply(codexLog(t, "a", json.RawMessage(done), 0, 0), true)
	if !end.Removes(a.Summary) || !end.Removes(&a.Detail) || end.Removes(&b.Detail) || end.Removes(anonymous.Summary) || anonymous.Detail.Replaceable() {
		t.Fatal("completion must remove the matching start from summary and detail views")
	}
}

func TestFragmentedCompletionRemovesItsFragmentsAndStart(t *testing.T) {
	var f Formatter
	const start = `{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"ls","status":"in_progress"}}`
	a := f.Apply(codexLog(t, "a", json.RawMessage(start), 0, 0), true)
	pieces := []string{`{"type":"item.completed",`, `"item":{"id":"item_1",`, `"type":"command_execution",`, `"command":"ls",`, `"aggregated_output":"ok"}}`}
	var fragments []Entry
	other := f.Apply(codexLog(t, "b", pieces[0], 1, 0), true)
	for i, piece := range pieces[:4] {
		u := f.Apply(codexLog(t, "a", piece, i+1, 0), true)
		if u.HasRemovals() || !u.Detail.Replaceable() {
			t.Fatal("expected provisional detail")
		}
		fragments = append(fragments, u.Detail)
	}
	end := f.Apply(codexLog(t, "a", pieces[4], 5, 5), true)
	if !strings.HasSuffix(end.Detail.Line, "command_execution\nls\nok") || !end.Removes(&a.Detail) || end.Removes(&other.Detail) {
		t.Fatalf("completed detail: %q", end.Detail.Line)
	}
	for i := range fragments {
		if !end.Removes(&fragments[i]) {
			t.Fatalf("kept fragment %d", i+1)
		}
	}
}

func TestInvalidOrMissingFragmentKeepsOriginalRecords(t *testing.T) {
	for _, part := range []int{2, 3} {
		var f Formatter
		first := f.Apply(codexLog(t, "a", "invalid", 1, 0), true)
		end := f.Apply(codexLog(t, "a", " remainder", part, part), true)
		if end.Removes(&first.Detail) || !strings.HasSuffix(end.Detail.Line, " remainder") || len(f.pending) != 0 {
			t.Fatalf("part %d: %+v", part, end)
		}
	}
}

// File changes retain wire order and style only their markers, including after reassembly.
func TestFileChangeDetail(t *testing.T) {
	const payload = `{"type":"item.completed","item":{"type":"file_change","changes":[{"kind":"delete","path":"/workspace/path/to/file"},{"kind":"add","path":"/workspace/a **literal**.go"},{"kind":"update","path":"/workspace-old/src/main.go"}]}}`
	apply := func(f *Formatter, detail any, part, parts int) Update {
		rec := codexLog(t, "seq-000007-a01", detail, part, parts)
		rec.Timestamp = "2026-12-09T12:55:48Z"
		return f.Apply(rec, true)
	}
	direct := apply(new(Formatter), json.RawMessage(payload), 0, 0)
	got := direct.Detail.Render(120)
	want := []string{"12:55:48 repair[1] codex seq-000007-a01 file_change"}
	for _, change := range []struct {
		marker, path string
		color        int
	}{
		{"D", "./path/to/file", 31},
		{"A", "./a **literal**.go", 32},
		{"C", "/workspace-old/src/main.go", 33},
	} {
		want = append(want, "         "+ansi.NewStyle(1, change.color).Styled(change.marker)+" "+change.path)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("file change rows = %q, want %q", got, want)
	}
	var f Formatter
	first := apply(&f, payload[:40], 1, 0)
	last := apply(&f, payload[40:], 2, 2)
	if !last.Removes(&first.Detail) || !slices.Equal(last.Detail.Render(120), got) {
		t.Fatalf("assembled detail: %q", last.Detail.Render(120))
	}
}
