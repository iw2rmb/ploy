package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/tui/joblist"
)

var quitKey = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit"))

var logDetailsKey = key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "details"))

func InitialModel(ctx context.Context, client *http.Client, baseURL *url.URL) model {
	ploy := newPloyList("PLOY", buildPloyItems(false, "", nil))
	ploy.SetFilteringEnabled(false)
	details := newListWithWidth("RUN", nil, runsListWidth)
	details.SetFilteringEnabled(false)
	detailRows := newRunDelegate(false, 0)
	detailRows.SetHeight(2)
	details.SetDelegate(detailRows)
	return model{
		screen:         ScreenPloyList,
		rootList:       ploy,
		rightPaneList:  newRunsList("RUNS", nil),
		runDetailsList: details,
		jobList:        joblist.New("JOBS"),
		usersList:      newListWithWidth("USERS", nil, runsListWidth),
		usersLoading:   true,
		ctx:            ctx,
		client:         client,
		baseURL:        baseURL,
		now:            time.Now(),
		// Reserve the startup request while the token capability determines its creator scope.
		runsRequest: 1,
		runsLoading: true,
	}
}

func (m model) Init() tea.Cmd {
	return loadUsersCmd(m.ctx, m.client, m.baseURL)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, quitKey) {
		return m, tea.Quit
	}
	wasBrowsingRuns := m.screen == ScreenRunsList
	next, cmd := m.update(msg)
	m = next.(model)
	refresh := m.scheduleRefresh()
	loaded, ok := msg.(runsLoadedMsg)
	details := m.syncRunDetails(ok && loaded.requestID == m.runsRequest && loaded.err == nil, wasBrowsingRuns && m.screen == ScreenRunDetails)
	m.syncRootRows()
	logCmd := m.syncJobLog()
	return m, tea.Batch(cmd, refresh, details, logCmd)
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.settingFilter() || (msg.String() == "esc" && m.isFiltered()) {
			return m.updateActiveList(msg)
		}
		if key.Matches(msg, logDetailsKey) && m.canToggleLogDetails() {
			m.jobLog.showDetails = !m.jobLog.showDetails
			return m, nil
		}
		switch msg.String() {
		case "enter":
			return m.handleEnter()
		case "esc":
			return m.handleEsc()
		case "backspace":
			if m.screen == ScreenRunDetails && m.rootList.Index() == runsIndex {
				m.resetRoot()
				m.screen = ScreenPloyList
				return m, nil
			}
		}
	case refreshTickMsg:
		return m.handleRefreshTick(time.Time(msg))
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.windowWidth = msg.Width
		}
		if msg.Height > 0 {
			m.windowHeight = msg.Height
		}
		m.applyWindowSize()
		return m, nil
	case usersLoadedMsg:
		return m.handleUsersLoaded(msg)
	case runsLoadedMsg:
		previousAttempt := m.jobsAttempt()
		m = m.handleRunsLoaded(msg)
		if previousAttempt != m.jobsAttempt() {
			m.jobsRequest++
			m.jobsLoading = false
			m.jobList = m.jobList.SetJobs(nil)
			if m.screen == ScreenJobsList {
				cmd := m.loadJobs()
				return m, cmd
			}
		}
		return m, nil
	case runDetailsLoadedMsg:
		return m.handleRunDetailsLoaded(msg), nil
	case jobLogMsg:
		cmd := m.applyJobLog(msg)
		return m, cmd
	case jobAttemptLoadedMsg:
		if msg.requestID != m.jobsRequest {
			return m, nil
		}
		m.jobsLoading = false
		job, ok := m.jobList.SelectedJob()
		if m.screen != ScreenJobsList || !m.selectedRun.ID.IsZero() || !ok || job.JobID != msg.jobID || job.RunID != msg.runID {
			return m, nil
		}
		if msg.err != nil {
			m.lastErr = msg.err
			return m, nil
		}
		job.Attempt = msg.attempt
		return m.confirmJob(job)
	case jobsLoadedMsg:
		return m.handleJobsLoaded(msg), nil
	}
	return m.updateActiveList(msg)
}

func (m model) settingFilter() bool {
	switch m.screen {
	case ScreenRunsList:
		return m.rightPaneList.SettingFilter()
	case ScreenJobsList:
		return m.jobList.SettingFilter()
	case ScreenUsersList:
		return m.usersList.SettingFilter()
	}
	return false
}

func (m model) isFiltered() bool {
	switch m.screen {
	case ScreenRunsList:
		return m.rightPaneList.IsFiltered()
	case ScreenJobsList:
		return m.jobList.IsFiltered()
	case ScreenUsersList:
		return m.usersList.IsFiltered()
	}
	return false
}

func (m model) handleRunsLoaded(msg runsLoadedMsg) model {
	if msg.requestID != m.runsRequest {
		return m
	}
	m.runsLoading = false
	if msg.err != nil {
		m.lastErr = msg.err
		if msg.runs == nil {
			return m
		}
	}
	if msg.offPageRun != nil && msg.offPageRun.ID == m.selectedRun.ID {
		m.selectedRun = *msg.offPageRun
		m.parentMissing = false
	}
	items := make([]list.Item, len(msg.runs))
	for i, run := range msg.runs {
		items[i] = runItem{run: run}
		if run.ID == m.selectedRun.ID && !run.ID.IsZero() {
			m.selectedRun = run
			m.parentMissing = false
		}
	}
	selectedID := domaintypes.RunID("")
	if selected, ok := m.rightPaneList.SelectedItem().(runItem); ok {
		selectedID = selected.run.ID
	}
	m.rightPaneList.SetItems(items)
	m.refilterRuns()
	for index, item := range m.rightPaneList.VisibleItems() {
		if item.(runItem).run.ID == selectedID {
			m.rightPaneList.Select(index)
			break
		}
	}
	m.applyWindowSize()
	return m
}

func (m *model) refilterRuns() {
	state := m.rightPaneList.FilterState()
	if state == list.Unfiltered {
		return
	}
	input := m.rightPaneList.FilterInput
	selectedID := domaintypes.RunID("")
	if selected, ok := m.rightPaneList.SelectedItem().(runItem); ok {
		selectedID = selected.run.ID
	}
	m.rightPaneList.SetFilterText(input.Value())
	m.rightPaneList.SetFilterState(state)
	m.rightPaneList.FilterInput = input
	for index, item := range m.rightPaneList.VisibleItems() {
		if item.(runItem).run.ID == selectedID {
			m.rightPaneList.Select(index)
			break
		}
	}
}

func (m *model) syncRunDetails(refresh, confirmed bool) tea.Cmd {
	item, visible := m.visibleRun()
	if m.screen == ScreenRunDetails && !m.selectedRun.ID.IsZero() {
		item, visible = runItem{run: m.selectedRun}, true
		if m.jobsLoading {
			return nil
		}
	}
	if !visible {
		if m.selectedRun.ID.IsZero() {
			m.runDetails = runDetails{}
			m.detailsLoading = false
		}
		return nil
	}
	run := item.run
	attempt := run.Attempt
	if run.ID == m.selectedRun.ID {
		attempt = m.jobsAttempt()
	}
	if run.ID != m.runDetails.runID || attempt != m.runDetails.attempt {
		m.runDetails = runDetails{runID: run.ID, attempt: attempt}
	} else {
		retry := m.detailsStatus != run.Status || refresh && runNeedsRefresh(run.Status)
		if m.detailsLoading || (!confirmed && (m.runDetails.nodeName != "" || !retry)) {
			return nil
		}
	}
	m.detailsRequest++
	m.detailsLoading = true
	m.detailsStatus = run.Status
	return loadRunDetailsCmd(m.ctx, m.client, m.baseURL, m.runDetails, m.detailsRequest)
}

func (m model) handleRunDetailsLoaded(msg runDetailsLoadedMsg) model {
	if msg.requestID != m.detailsRequest || msg.runID != m.runDetails.runID || msg.attempt != m.runDetails.attempt {
		return m
	}
	m.detailsLoading = false
	if msg.err != nil {
		m.lastErr = msg.err
	}
	if msg.jobTotal != nil {
		m.runDetails = msg.runDetails
	}
	return m
}

func (m model) runJobsEntry() listItem {
	total := "total: —"
	n := m.globalJobTotal
	if !m.selectedRun.ID.IsZero() {
		n = nil
		if m.selectedRun.ID == m.runDetails.runID && m.jobsAttempt() == m.runDetails.attempt {
			n = m.runDetails.jobTotal
		}
	}
	if n != nil {
		total = fmt.Sprintf("total: %d", *n)
	}
	return listItem{title: "Jobs", description: total}
}

func (m model) handleJobsLoaded(msg jobsLoadedMsg) model {
	if msg.requestID != m.jobsRequest || msg.runID != m.selectedRun.ID || msg.attempt != m.jobsAttempt() {
		return m
	}
	m.jobsLoading = false
	if msg.parent != nil && msg.parent.ID == m.selectedRun.ID {
		m.selectedRun = *msg.parent
		m.parentMissing = false
	}

	if msg.err != nil {
		m.lastErr = msg.err
		if msg.jobs == nil {
			return m
		}
	}
	m.now = time.Now()
	if msg.total != nil {
		if msg.runID.IsZero() {
			m.globalJobTotal = msg.total
		} else {
			m.detailsRequest++
			m.detailsLoading = false
			m.runDetails = runDetails{runID: msg.runID, attempt: m.jobsAttempt(), jobTotal: msg.total, nodeName: msg.nodeName}
		}
	}
	previous, _ := m.jobList.SelectedJob()
	m.jobList = m.jobList.RefreshJobs(msg.jobs)
	current, _ := m.jobList.SelectedJob()
	if m.jobLog.sub != nil && previous.JobID == current.JobID && jobLogRestarted(previous.Status, current.Status) {
		m.jobLog.sub.cancel()
		m.jobLog = jobLogState{}
	}
	m.applyWindowSize()
	return m
}

func (m model) updateActiveList(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.screen {
	case ScreenPloyList:
		prevIdx := m.rootList.Index()
		m.rootList, cmd = m.rootList.Update(msg)
		if m.rootList.Index() != prevIdx {
			cmd = tea.Batch(cmd, m.loadRootPreview())
		}
	case ScreenRunDetails:
		m.rootList, cmd = m.rootList.Update(msg)
	case ScreenRunsList:
		if _, ok := msg.(list.FilterMatchesMsg); ok {
			// Filter results carry row snapshots that may predate a periodic refresh.
			m.refilterRuns()
			return m, nil
		}
		m.rightPaneList, cmd = m.rightPaneList.Update(msg)
	case ScreenJobsList:
		m.jobList, cmd = m.jobList.Update(msg)
	case ScreenUsersList:
		if _, ok := msg.(list.FilterMatchesMsg); ok {
			// Filter commands from another list can finish after focus changes.
			state, input := m.usersList.FilterState(), m.usersList.FilterInput
			selected, selectedOK := m.usersList.SelectedItem().(userItem)
			if state != list.Unfiltered {
				m.usersList.SetFilterText(input.Value())
				m.usersList.SetFilterState(state)
				m.usersList.FilterInput = input
				if selectedOK {
					for index, item := range m.usersList.VisibleItems() {
						if item.(userItem).username == selected.username {
							m.usersList.Select(index)
							break
						}
					}
				}
			}
			return m, nil
		}
		m.usersList, cmd = m.usersList.Update(msg)
	}
	return m, cmd
}

func (m *model) syncRootRows() {
	index := m.rootList.Index()
	items := buildPloyItems(m.usersEnabled, m.selectedUser, m.usersErr)
	if !m.selectedRun.ID.IsZero() {
		items = []list.Item{runItem{run: m.selectedRun}, m.runJobsEntry()}
		if job, ok := m.jobList.ConfirmedItem(m.now, m.spinnerFrame); ok {
			items[jobsIndex] = job
		}
	} else if m.jobsVisible() {
		items[jobsIndex] = m.runJobsEntry()
	}
	m.rootList.SetItems(items)
	m.rootList.Select(index)
}
