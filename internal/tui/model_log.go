package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/iw2rmb/ploy/internal/cli/logs"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
)

type jobLogState struct {
	sub         *jobLogSubscription
	formatter   logs.Formatter
	lines       []logs.Entry
	detailLines []logs.Entry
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
	migration := job.JobType == domaintypes.JobTypeMig
	for _, record := range msg.records {
		update := m.jobLog.formatter.Apply(record, migration)
		if update.HasRemovals() {
			remove := func(entry logs.Entry) bool { return update.Removes(&entry) }
			m.jobLog.lines = slices.DeleteFunc(m.jobLog.lines, remove)
			m.jobLog.detailLines = slices.DeleteFunc(m.jobLog.detailLines, remove)
		}
		if update.Summary != nil {
			m.jobLog.lines = append(m.jobLog.lines, *update.Summary)
		}
		if migration {
			m.jobLog.detailLines = append(m.jobLog.detailLines, update.Detail)
		}
	}
	// Keep detail-only traffic from evicting the latest progress summaries.
	limit := max(1024, m.windowHeight)
	m.jobLog.lines = logTail(m.jobLog.lines, limit)
	m.jobLog.detailLines = logTail(m.jobLog.detailLines, limit)
	m.jobLog.done = msg.done || msg.err != nil
	m.jobLog.err = msg.err
	if m.jobLog.done {
		m.jobLog.formatter = logs.Formatter{}
		return nil
	}
	return msg.sub.next
}

func logTail(entries []logs.Entry, limit int) []logs.Entry {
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
