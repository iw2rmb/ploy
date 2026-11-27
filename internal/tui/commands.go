package tui

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	tea "charm.land/bubbletea/v2"

	cliruns "github.com/iw2rmb/ploy/internal/cli/runs"
	sharedclient "github.com/iw2rmb/ploy/internal/client"
	domainapi "github.com/iw2rmb/ploy/internal/domain/api"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	migsapi "github.com/iw2rmb/ploy/internal/migs/api"
)

// loadRunsCmd returns a tea.Cmd that fetches the runs list.
func loadRunsCmd(ctx context.Context, client *http.Client, baseURL *url.URL, requestID uint64, createdBy, creator string, all bool, selectedRunID domaintypes.RunID) tea.Cmd {
	return func() tea.Msg {
		cmd := sharedclient.ListRunsCommand{
			CreatedBy: createdBy,
			Creator:   creator,
			All:       all,
			Client:    client,
			BaseURL:   baseURL,
			Limit:     100,
		}
		result, err := cmd.Run(ctx)
		msg := runsLoadedMsg{runs: result, requestID: requestID, err: err}
		if selectedRunID.IsZero() || err != nil {
			return msg
		}
		for _, run := range result {
			if run.ID == selectedRunID {
				return msg
			}
		}
		run, err := (cliruns.GetStatusCommand{Client: client, BaseURL: baseURL, RunID: selectedRunID}).Run(ctx)
		msg.err = err
		if err == nil {
			msg.offPageRun = &run
		}
		return msg
	}
}

// loadJobsCmd returns a tea.Cmd that fetches the jobs list.
func loadJobsCmd(ctx context.Context, client *http.Client, baseURL *url.URL, scope runDetails, requestID uint64, previous []domainapi.JobListItem, createdBy string, repos map[domaintypes.RunID]string, needParent bool) tea.Cmd {
	return func() tea.Msg {
		runID := scope.runID
		msg := jobsLoadedMsg{runID: runID, attempt: scope.attempt, requestID: requestID}
		if client != nil && client.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, client.Timeout)
			defer cancel()
		}
		if runID.IsZero() {
			msg.jobs, msg.total, msg.err = loadGlobalJobs(ctx, client, baseURL, previous, createdBy)
		} else {
			if needParent {
				parent, err := (cliruns.GetStatusCommand{Client: client, BaseURL: baseURL, RunID: runID}).Run(ctx)
				msg.err = err
				if err == nil {
					msg.parent = &parent
					if repos == nil {
						repos = make(map[domaintypes.RunID]string)
					}
					repos[runID] = parent.RepoURL
				}
			}
			result, err := runJobsForAttempt(ctx, client, baseURL, runID, scope.attempt)
			if err != nil {
				msg.err = errors.Join(msg.err, err)
				return msg
			}
			msg.jobs = runJobItems(result)
			details, err := resolveRunDetails(ctx, client, baseURL, scope, result.Jobs)
			msg.total, msg.nodeName = details.jobTotal, details.nodeName
			msg.err = errors.Join(msg.err, err)
		}
		repoErr := fillJobRepoURLs(ctx, client, baseURL, msg.jobs, repos)
		msg.err = errors.Join(msg.err, repoErr)
		return msg
	}
}

type runDetails struct {
	runID    domaintypes.RunID
	attempt  int32
	jobTotal *int
	nodeName string
}

type runDetailsLoadedMsg struct {
	runDetails
	requestID uint64
	err       error
}

func loadRunDetailsCmd(ctx context.Context, client *http.Client, baseURL *url.URL, details runDetails, requestID uint64) tea.Cmd {
	return func() tea.Msg {
		msg := runDetailsLoadedMsg{runDetails: details, requestID: requestID}
		jobs, err := runJobsForAttempt(ctx, client, baseURL, details.runID, details.attempt)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.runDetails, msg.err = resolveRunDetails(ctx, client, baseURL, details, jobs.Jobs)
		return msg
	}
}

func runJobsForAttempt(ctx context.Context, client *http.Client, baseURL *url.URL, runID domaintypes.RunID, attempt int32) (migsapi.ListRunJobsResponse, error) {
	cmd := cliruns.ListRunJobsCommand{Client: client, BaseURL: baseURL, RunID: runID}
	if attempt > 0 {
		cmd.Attempt = &attempt
	}
	return cmd.Run(ctx)
}

func resolveRunDetails(ctx context.Context, client *http.Client, baseURL *url.URL, details runDetails, jobs []migsapi.RunJob) (runDetails, error) {
	total := len(jobs)
	details.jobTotal = &total
	if details.nodeName != "" {
		return details, nil
	}
	for _, job := range jobs {
		if job.NodeID == nil || job.NodeID.IsZero() {
			continue
		}
		nodes, err := (sharedclient.ListNodesCommand{Client: client, BaseURL: baseURL}).Run(ctx)
		if err != nil {
			return details, err
		}
		for _, node := range nodes {
			if node.ID == *job.NodeID {
				details.nodeName = node.Name
				return details, nil
			}
		}
		break
	}
	return details, nil
}
