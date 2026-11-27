package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	domainapi "github.com/iw2rmb/ploy/internal/domain/api"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/stream"
)

// The timestamp appears once and only stderr timestamps have color.
func TestLogRecordWrapsUnderTimestamp(t *testing.T) {
	rec := jobLogEntry{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T12:30:00+03:00", Stream: "stderr", Line: "red\x1b[31m!\x1b[m\n  尾123\a"}}
	want := []string{stderrTimeStyle.Render("09:30:00") + " red!", "           尾", "         123"}
	if got := rec.render(13); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	rec.Stream = "stdout"
	if got := rec.render(13)[0]; got != "09:30:00 red!" {
		t.Fatalf("stdout = %q", got)
	}
}

// Equal timestamps keep separate records and the panel keeps the latest rows.
func TestLogPanelShowsLatestOutputAndTerminalState(t *testing.T) {
	m := InitialModel(t.Context(), nil, nil)
	m.windowHeight = 4
	for _, line := range []string{"old", "first", "second"} {
		m.jobLog.lines = append(m.jobLog.lines, jobLogEntry{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T09:30:00Z", Line: line}})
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
	m.jobLog.lines = []jobLogEntry{{LogRecord: logstream.LogRecord{Timestamp: "2026-11-27T09:30:00Z", Line: "build output"}}}
	for _, screen := range []Screen{ScreenPloyList, ScreenJobsList} {
		m.screen = screen
		rendered := ansi.Strip(m.View().Content)
		if firstLineWith(rendered, "JOBS") != firstLineWith(rendered, "LOG") || !strings.Contains(rendered, "09:30:00 build output") {
			t.Fatalf("screen %d missing log: %s", screen, rendered)
		}
	}
	m.jobList = m.jobList.Select(1)
	if strings.Contains(m.View().Content, "LOG") {
		t.Fatal("mig shows LOG")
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
