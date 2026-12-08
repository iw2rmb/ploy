package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	logstream "github.com/iw2rmb/ploy/internal/stream"
)

type jobLogState struct {
	sub         *jobLogSubscription
	lines       []jobLogEntry
	detailLines []jobLogEntry
	showDetails bool
	done        bool
	err         error
}

func (m model) highlightedLogJob() domaintypes.JobID {
	if !m.jobsVisible() {
		return ""
	}
	job, ok := m.jobList.SelectedJob()
	if !ok {
		return ""
	}
	switch job.JobType {
	case domaintypes.JobTypePreGate, domaintypes.JobTypePostGate, domaintypes.JobTypeMig:
		return job.JobID
	}
	return ""
}

func (m *model) syncJobLog() tea.Cmd {
	id := m.highlightedLogJob()
	if sub := m.jobLog.sub; sub != nil {
		if sub.jobID == id {
			return nil
		}
		sub.cancel()
		m.jobLog = jobLogState{}
	}
	if id.IsZero() {
		return nil
	}
	sub, cmd := openJobLog(m.ctx, m.client, m.baseURL, id)
	m.jobLog.sub = sub
	return cmd
}

func (m *model) applyJobLog(msg jobLogMsg) tea.Cmd {
	if msg.sub != m.jobLog.sub || m.jobLog.done {
		return nil
	}
	job, _ := m.jobList.SelectedJob()
	for _, record := range msg.records {
		entry := jobLogEntry{LogRecord: record}
		var detail string
		if job.JobType == domaintypes.JobTypeMig {
			if event, ok := decodeHealEvent(record.Line); ok {
				entry.Line = event.headline
				if event.timestamp != "" {
					entry.Timestamp = event.timestamp
				}
				entry.markdown = event.prompt
				detail = event.detail
				if event.stream != "" {
					entry.Stream = event.stream
				}
			} else if reasoning, ok := strings.CutPrefix(record.Line, "| "); ok {
				entry.Line = ""
				entry.markdown = reasoning
				entry.reasoning = true
			}
		}
		if detail == "" || entry.Line != "" {
			m.jobLog.lines = append(m.jobLog.lines, entry)
		}
		if job.JobType == domaintypes.JobTypeMig {
			if detail != "" {
				entry.Line = detail
			}
			m.jobLog.detailLines = append(m.jobLog.detailLines, entry)
		}
	}
	// Keep detail-only traffic from evicting the latest progress summaries.
	limit := max(1024, m.windowHeight)
	m.jobLog.lines = logTail(m.jobLog.lines, limit)
	m.jobLog.detailLines = logTail(m.jobLog.detailLines, limit)
	m.jobLog.done = msg.done || msg.err != nil
	m.jobLog.err = msg.err
	if m.jobLog.done {
		return nil
	}
	return msg.sub.next
}

func logTail(entries []jobLogEntry, limit int) []jobLogEntry {
	if drop := len(entries) - limit; drop > 0 {
		clear(entries[:drop])
		return entries[drop:]
	}
	return entries
}

func (m model) canToggleLogDetails() bool {
	job, ok := m.jobList.SelectedJob()
	return ok && job.JobType == domaintypes.JobTypeMig && m.jobsVisible()
}

func jobLogRestarted(previous, current domaintypes.JobStatus) bool {
	switch previous {
	case domaintypes.JobStatusSuccess, domaintypes.JobStatusCancelled, domaintypes.JobStatusFail, domaintypes.JobStatusError:
		return current == domaintypes.JobStatusRunning || current == domaintypes.JobStatusQueued || current == domaintypes.JobStatusCreated
	}
	return false
}

type jobLogEntry struct {
	logstream.LogRecord
	markdown    string
	reasoning   bool
	renderWidth int
	rendered    string
}
