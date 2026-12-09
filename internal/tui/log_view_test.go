package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iw2rmb/ploy/internal/cli/logs"
	domainapi "github.com/iw2rmb/ploy/internal/domain/api"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/stream"
)

// Equal timestamps keep separate records and the panel keeps the latest rows.
func TestLogPanelShowsLatestOutputAndTerminalState(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.windowHeight = 4
	for _, line := range []string{"old", "first", "second"} {
		m.jobLog.lines = append(m.jobLog.lines, logs.Entry{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T09:30:00Z", Line: line}})
	}
	rendered := ansi.Strip(m.renderJobLog(32))
	if strings.Contains(rendered, "old") || !strings.HasSuffix(rendered, "09:30:00 first\n09:30:00 second") {
		t.Fatalf("tail = %q", rendered)
	}
	m.jobLog.lines = nil
	m.jobLog.done = true
	if !strings.Contains(m.renderJobLog(32), "No output") {
		t.Fatal("missing empty result")
	}
	m.jobLog.err = errors.New("stream failed")
	if !strings.Contains(m.renderJobLog(32), "stream failed") {
		t.Fatal("missing stream error")
	}
}

// JOBS renders the selected post_gate output in a third column.
func TestJobsShowsLogBesideHighlightedPostGate(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.windowWidth, m.windowHeight = 115, 20
	m.applyWindowSize()
	m.rootList.Select(jobsIndex)
	m.jobList = m.jobList.SetJobs([]domainapi.JobListItem{{JobID: "gate", JobType: domaintypes.JobTypePostGate}, {JobID: "mig", JobType: domaintypes.JobTypeMig}})
	m.jobLog.lines = []logs.Entry{{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T09:30:00Z", Line: "build output"}}}
	for _, screen := range []Screen{ScreenPloyList, ScreenJobsList} {
		m.screen = screen
		rendered := ansi.Strip(m.View().Content)
		if firstLineWith(rendered, "JOBS") != firstLineWith(rendered, "LOG") || !strings.Contains(rendered, "09:30:00 build output") {
			t.Fatalf("screen %d missing log: %s", screen, rendered)
		}
	}
	m.jobList = m.jobList.Select(1)
	if !strings.Contains(m.View().Content, "LOG") {
		t.Fatal("mig log missing")
	}
}

func TestHighlightedHealingJobRendersAmataStepsAndMarkdown(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.screen = ScreenJobsList
	m.windowWidth, m.windowHeight = 155, 24
	m.applyWindowSize()
	m.jobList = m.jobList.SetJobs([]domainapi.JobListItem{{JobID: "heal", JobType: domaintypes.JobTypeMig, DisplayName: "healing"}})
	m.syncJobLog()
	if m.jobLog.sub == nil {
		t.Fatal("missing healing subscription")
	}
	defer m.jobLog.sub.cancel()
	m.applyJobLog(jobLogMsg{sub: m.jobLog.sub, records: []logstream.LogRecord{
		{Line: `{"at":"2026-11-25T08:14:30Z","kind":"step_started","step":{"flow":"repair","index":2,"type":"codex","status":"running","descriptor":{"detail_text":["**Repair** the build"]}}}`},
		{Timestamp: "2026-11-25T08:14:32Z", Line: "| Inspect **tests**"},
		{Line: "ordinary output"},
	}})
	output := ansi.Strip(m.View().Content)
	for _, want := range []string{"08:14:30 repair[2] codex running", "Repair the build", "08:14:32 | Inspect tests", "ordinary output"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in %s", want, output)
		}
	}
}

// Both views use the same live subscription and keep their tails independently.
func TestMigrationLogTogglesBetweenProgressAndDetails(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.screen = ScreenJobsList
	m.windowWidth, m.windowHeight = 160, 20
	m.applyWindowSize()
	m.jobList = m.jobList.SetJobs([]domainapi.JobListItem{
		{JobID: "migrate", JobType: domaintypes.JobTypeMig, DisplayName: "rewrite"},
		{JobID: "next", JobType: domaintypes.JobTypeMig},
	})
	m.syncJobLog()
	sub := m.jobLog.sub
	defer sub.cancel()
	m.applyJobLog(jobLogMsg{sub: sub, records: []logstream.LogRecord{
		{Line: `{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"at":"2026-11-25T08:14:32Z","execution_label":"a01","stream":"stdout","summary":"**dotnet build**","detail":{"type":"command","command":"dotnet build"}}`},
		{Line: `{"kind":"step_output","step":{"flow":"main","index":2,"type":"shell"},"execution_label":"a02","stream":"stderr","part":2,"parts":2,"detail":"build diagnostics"}`},
	}})
	render := func() string { return ansi.Strip(m.View().Content) }
	if got := render(); !strings.Contains(got, "v details") || !strings.Contains(got, "08:14:32 main[1] codex a01 dotnet build") || strings.Contains(got, "diagnostics") {
		t.Fatalf("summary view = %s", got)
	}
	toggle := tea.KeyPressMsg{Code: 'v', Text: "v"}
	next, _ := m.Update(toggle)
	m = next.(model)
	if got := render(); !strings.Contains(got, "v summary") || !strings.Contains(got, `{"type":"command","command":"dotnet build"}`) || !strings.Contains(got, "a02 [2/2] build diagnostics") {
		t.Fatalf("detail view = %s", got)
	}
	if m.jobLog.sub != sub || m.jobLog.detailLines[1].Stream != "stderr" {
		t.Fatal("detail toggle changed subscription or lost stderr")
	}
	detailLine := logstream.LogRecord{Line: `{"kind":"step_output","step":{"flow":"main","index":2,"type":"shell"},"stream":"stdout","detail":"more output"}`}
	burst := make([]logstream.LogRecord, 1025)
	for i := range burst {
		burst[i] = detailLine
	}
	m.applyJobLog(jobLogMsg{sub: sub, records: burst})
	next, _ = m.Update(toggle)
	m = next.(model)
	if len(m.jobLog.detailLines) != 1024 || m.jobLog.showDetails || !strings.Contains(render(), "dotnet build") {
		t.Fatal("toggle did not restore summary")
	}
	next, _ = m.Update(toggle)
	m = next.(model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(model)
	defer m.jobLog.sub.cancel()
	if m.jobLog.showDetails || m.jobLog.sub.jobID != "next" || len(m.jobLog.detailLines) != 0 {
		t.Fatal("new job retained previous details")
	}
}

// A completion removes the visible start across batches and follows intervening output.
func TestMigrationLogCompletionReplacesStartedItem(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.jobList = m.jobList.SetJobs([]domainapi.JobListItem{{JobID: "job", JobType: domaintypes.JobTypeMig}})
	sub := &jobLogSubscription{}
	m.jobLog.sub = sub
	const start = `{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"execution_label":"seq-1","summary":"starting","detail":{"type":"item.started","item":{"id":"a","type":"command_execution","command":"pwd","status":"in_progress"}}}`
	const done = `{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"execution_label":"seq-1","summary":"finished","detail":{"type":"item.completed","item":{"id":"a","type":"command_execution","command":"pwd","aggregated_output":"/work"}}}`
	m.applyJobLog(jobLogMsg{sub: sub, records: []logstream.LogRecord{{Line: start}, {Line: "intervening"}}})
	if len(m.jobLog.detailLines) != 2 || !strings.Contains(strings.Join(m.jobLog.detailLines[0].Render(80), "\n"), "in_progress") {
		t.Fatal("missing live item.started")
	}
	m.applyJobLog(jobLogMsg{sub: sub, done: true, records: []logstream.LogRecord{{Line: done}}})
	for _, entries := range [][]logs.Entry{m.jobLog.lines, m.jobLog.detailLines} {
		if len(entries) != 2 || entries[0].Line != "intervening" {
			t.Fatalf("unexpected retained entries: %v", entries)
		}
	}
	got := strings.Join(m.jobLog.detailLines[1].Render(80), "\n")
	if !strings.HasSuffix(ansi.Strip(got), "main[1] codex seq-1 command_execution\n         pwd\n         /work") {
		t.Fatalf("completion: %q", got)
	}
}
