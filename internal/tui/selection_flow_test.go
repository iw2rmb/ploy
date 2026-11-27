package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iw2rmb/ploy/internal/domain/api"
	"github.com/iw2rmb/ploy/internal/domain/types"
	migsapi "github.com/iw2rmb/ploy/internal/migs/api"
)

// Both selection paths render the same parent, even when a global job belongs to an older attempt.
func TestGlobalJobOpensItsAttemptWithCanonicalRunRow(t *testing.T) {
	creator := "alice"
	run := types.RunSummary{ID: types.NewRunID(), RepoID: types.NewRepoID(), SpecID: types.NewSpecID(), MigID: types.NewMigID(), Attempt: 2, SpecName: "my-spec", CreatedBy: &creator, RepoURL: "https://example.com/team/app", Status: types.RunStatusSuccess}
	job := api.JobListItem{JobID: types.NewJobID(), RunID: run.ID, RepoID: run.RepoID, JobType: types.JobTypePreGate, Status: types.JobStatusSuccess, RepoURL: run.RepoURL}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response any
		switch r.URL.Path {
		case "/v1/jobs":
			response = api.JobListResponse{Jobs: []api.JobListItem{job}, Total: 120}
			if r.URL.Query().Has("status") {
				response = api.JobListResponse{}
			}
		case "/v1/runs/" + run.ID.String():
			response = run
		case "/v1/jobs/" + job.JobID.String() + "/status":
			response = api.JobStatusResponse{JobID: job.JobID, RunID: run.ID, RepoID: run.RepoID, Attempt: 1}
		case "/v1/runs/" + run.ID.String() + "/jobs":
			page := migsapi.ListRunJobsResponse{RunID: run.ID, RepoID: run.RepoID, RepoURL: run.RepoURL, Attempt: 2}
			if r.URL.Query().Get("attempt") == "1" {
				page.Attempt = 1
				page.Jobs = []migsapi.RunJob{{JobID: job.JobID, JobType: job.JobType, Status: job.Status}}
			}
			response = page
		case "/v1/jobs/" + job.JobID.String() + "/logs":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: log\ndata: {\"line\":\"old gate output\"}\n\nevent: done\ndata: {}\n\n")
			return
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	m := InitialModel(t.Context(), server.Client(), base)
	m.usersLoading = false
	m.runsLoading = false
	var dispatch func(tea.Msg)
	dispatch = func(msg tea.Msg) {
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				if cmd != nil {
					dispatch(cmd())
				}
			}
			return
		}
		next, cmd := m.Update(msg)
		m = next.(model)
		if cmd != nil {
			dispatch(cmd())
		}
	}
	dispatch(tea.WindowSizeMsg{Width: 150, Height: 30})
	dispatch(tea.KeyPressMsg{Code: tea.KeyDown})
	dispatch(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(ansi.Strip(m.View().Content), "total: 120") {
		t.Fatal("global Jobs total missing")
	}
	dispatch(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := runItem{run: run}
	got, ok := m.rootList.Items()[runsIndex].(runItem)
	if !ok || got.Title() != want.Title() || got.Description() != want.Description() {
		t.Fatalf("parent row = %#v", got)
	}
	if m.jobList.ConfirmedJobID() != job.JobID || !strings.Contains(ansi.Strip(m.View().Content), "old gate output") {
		t.Fatal("selected historical job or its LOG missing")
	}
	dispatch(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.screen != ScreenRunDetails || !strings.Contains(ansi.Strip(m.View().Content), "total: 1") {
		t.Fatal("Esc lost selected attempt total")
	}
}
