package tui

import (
	"slices"

	"charm.land/bubbles/v2/list"
	domainapi "github.com/iw2rmb/ploy/internal/domain/api"

	tea "charm.land/bubbletea/v2"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
)

func (m model) visibleRun() (runItem, bool) {
	var item list.Item
	switch {
	case m.runsVisible():
		item = m.rightPaneList.SelectedItem()
	case m.screen == ScreenRunDetails && m.rootList.Index() == runsIndex:
		return runItem{run: m.selectedRun}, !m.selectedRun.ID.IsZero()
	}
	run, ok := item.(runItem)
	return run, ok
}

func (m model) handleEnter() (tea.Model, tea.Cmd) {
	switch m.screen {
	case ScreenPloyList:
		return m.handleEnterFromRoot()
	case ScreenRunsList:
		return m.handleEnterFromRunsList()
	case ScreenRunDetails:
		if m.rootList.Index() == jobsIndex {
			m.screen = ScreenJobsList
			m.jobList = m.jobList.SetJobs(nil)
			cmd := m.loadJobs()
			return m, cmd
		}
	case ScreenJobsList:
		return m.handleEnterFromJobsList()
	case ScreenUsersList:
		return m.handleEnterFromUsersList()
	}
	return m, nil
}

func (m model) handleEnterFromRoot() (tea.Model, tea.Cmd) {
	switch m.rootList.Index() {
	case runsIndex:
		m.screen = ScreenRunsList
	case jobsIndex:
		m.screen = ScreenJobsList
	case usersIndex:
		if m.usersEnabled {
			m.screen = ScreenUsersList
		}
	}
	return m, nil
}

func (m *model) loadRootPreview() tea.Cmd {
	if m.usersLoading || m.screen != ScreenPloyList || !m.selectedRun.ID.IsZero() {
		return nil
	}
	switch m.rootList.Index() {
	case runsIndex:
		if !m.runsLoading {
			return m.loadRuns()
		}
	case jobsIndex:
		if !m.jobsLoading {
			return m.loadJobs()
		}
	}
	return nil
}

func (m model) handleEnterFromRunsList() (tea.Model, tea.Cmd) {
	item, ok := m.rightPaneList.SelectedItem().(runItem)
	if !ok {
		return m, nil
	}
	m.confirmRun(item.run, 0)
	m.rootList.Select(runsIndex)
	m.screen = ScreenRunDetails
	return m, nil
}

func (m model) handleEnterFromJobsList() (tea.Model, tea.Cmd) {
	selectedJob, ok := m.jobList.SelectedJob()
	if !ok {
		return m, nil
	}
	if m.selectedRun.ID.IsZero() && selectedJob.Attempt <= 0 {
		m.jobsRequest++
		m.jobsLoading = true
		return m, loadJobAttemptCmd(m.ctx, m.client, m.baseURL, selectedJob.RunID, selectedJob.JobID, m.jobsRequest)
	}
	return m.confirmJob(selectedJob)
}

func (m model) confirmJob(selectedJob domainapi.JobListItem) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if m.selectedRun.ID.IsZero() {
		parent := domaintypes.RunSummary{ID: selectedJob.RunID}
		missing := true
		for _, item := range m.rightPaneList.Items() {
			if run := item.(runItem).run; run.ID == parent.ID {
				parent = run
				missing = false
				break
			}
		}
		m.confirmRun(parent, selectedJob.Attempt)
		m.parentMissing = missing
		m.jobList = m.jobList.SetJobs([]domainapi.JobListItem{selectedJob})
		cmd = m.loadJobs()
	}
	m.jobList = m.jobList.SetSelectedJobID(selectedJob.JobID)
	m.rootList.Select(jobsIndex)
	return m, cmd
}

func (m *model) confirmRun(run domaintypes.RunSummary, attempt int32) {
	if m.selectedRun.ID != run.ID || m.selectedAttempt != attempt {
		m.jobList = m.jobList.SetJobs(nil)
		m.jobsLoading = false
		m.jobsRequest++
	}
	m.parentMissing = false
	m.selectedRun = run
	m.selectedAttempt = attempt
	if !run.ID.IsZero() && (run.ID != m.runDetails.runID || m.jobsAttempt() != m.runDetails.attempt) {
		m.detailsRequest++
		m.detailsLoading = false
		m.runDetails = runDetails{}
	}
}

func (m model) jobsAttempt() int32 {
	if m.selectedAttempt != 0 {
		return m.selectedAttempt
	}
	return m.selectedRun.Attempt
}

func (m *model) loadJobs() tea.Cmd {
	if m.usersLoading {
		return nil
	}
	m.jobsRequest++
	m.jobsLoading = true
	previous := slices.Clone(m.jobList.Jobs())
	repos := make(map[domaintypes.RunID]string)
	for _, job := range previous {
		if job.RepoURL != "" {
			repos[job.RunID] = job.RepoURL
		}
	}
	for _, item := range m.rightPaneList.Items() {
		run := item.(runItem).run
		if run.RepoURL != "" {
			repos[run.ID] = run.RepoURL
		}
	}
	if m.selectedRun.RepoURL != "" {
		repos[m.selectedRun.ID] = m.selectedRun.RepoURL
	}
	scope := runDetails{runID: m.selectedRun.ID, attempt: m.jobsAttempt()}
	if scope.runID == m.runDetails.runID && scope.attempt == m.runDetails.attempt {
		scope.nodeName = m.runDetails.nodeName
	}
	return loadJobsCmd(m.ctx, m.client, m.baseURL, scope, m.jobsRequest, previous, m.jobsCreatedBy(), repos, m.parentMissing)
}

func (m *model) resetRoot() {
	m.confirmRun(domaintypes.RunSummary{}, 0)
	m.jobList = m.jobList.SetSelectedJobID("")
}

func (m model) handleEsc() (tea.Model, tea.Cmd) {
	switch m.screen {
	case ScreenRunsList, ScreenUsersList:
		m.screen = ScreenPloyList
		m.resetRoot()
	case ScreenRunDetails:
		m.screen = ScreenRunsList
		m.resetRoot()
		m.rootList.Select(runsIndex)
	case ScreenJobsList:
		m.jobList = m.jobList.SetSelectedJobID("")
		if !m.selectedRun.ID.IsZero() {
			m.screen = ScreenRunDetails
			m.rootList.Select(jobsIndex)
		} else {
			m.jobsRequest++
			m.jobsLoading = false
			m.screen = ScreenPloyList
			m.resetRoot()
		}
	}
	return m, nil
}
