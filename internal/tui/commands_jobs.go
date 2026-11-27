package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sync/errgroup"

	clijob "github.com/iw2rmb/ploy/internal/cli/job"
	cliruns "github.com/iw2rmb/ploy/internal/cli/runs"
	sharedclient "github.com/iw2rmb/ploy/internal/client"
	domainapi "github.com/iw2rmb/ploy/internal/domain/api"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	migsapi "github.com/iw2rmb/ploy/internal/migs/api"
)

type jobAttemptLoadedMsg struct {
	runID     domaintypes.RunID
	jobID     domaintypes.JobID
	requestID uint64
	attempt   int32
	err       error
}

func loadJobAttemptCmd(ctx context.Context, client *http.Client, baseURL *url.URL, runID domaintypes.RunID, jobID domaintypes.JobID, requestID uint64) tea.Cmd {
	return func() tea.Msg {
		msg := jobAttemptLoadedMsg{runID: runID, jobID: jobID, requestID: requestID}
		msg.attempt, msg.err = fetchJobAttempt(ctx, client, baseURL, runID, jobID)
		return msg
	}
}

func fetchJobAttempt(ctx context.Context, client *http.Client, baseURL *url.URL, runID domaintypes.RunID, jobID domaintypes.JobID) (int32, error) {
	status, err := (clijob.GetStatusCommand{Client: client, BaseURL: baseURL, JobID: jobID}).Run(ctx)
	if err != nil {
		return 0, err
	}
	if status.JobID != jobID || status.RunID != runID || status.Attempt < 1 {
		return 0, fmt.Errorf("job %s status did not identify its execution in run %s", jobID, runID)
	}
	return status.Attempt, nil
}

func runJobItems(result migsapi.ListRunJobsResponse) []domainapi.JobListItem {
	jobs := make([]domainapi.JobListItem, len(result.Jobs))
	for i, job := range result.Jobs {
		jobs[i] = domainapi.JobListItem{
			JobID: job.JobID, RunID: result.RunID, Attempt: result.Attempt, RepoID: result.RepoID, RepoURL: result.RepoURL,
			Name: job.Name, DisplayName: job.DisplayName, JobType: job.JobType,
			Status: job.Status, DurationMs: job.DurationMs,
			StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
			JobImage: job.JobImage, NodeID: job.NodeID,
		}
	}
	return jobs
}

// The global page owns membership and lifecycle state; run snapshots own names and timestamps.
// Only unchanged terminal rows can reuse timestamps: a running job can be claimed again between polls.
func loadGlobalJobs(ctx context.Context, client *http.Client, baseURL *url.URL, previous []domainapi.JobListItem, createdBy string) ([]domainapi.JobListItem, *int, error) {
	command := sharedclient.ListJobsCommand{Client: client, BaseURL: baseURL, Limit: 100, Creator: createdBy}
	page, err := command.Run(ctx)
	if err != nil {
		return nil, nil, err
	}
	// The unfiltered page can omit running jobs once the result exceeds the page limit.
	var failures []error
	if page.Total > int64(command.Limit) {
		status := domaintypes.JobStatusRunning
		command.Status = &status
		running, err := command.Run(ctx)
		if err != nil {
			failures = append(failures, err)
		} else {
			seen := make(map[domaintypes.JobID]bool, len(running.Jobs))
			for _, job := range running.Jobs {
				seen[job.JobID] = true
			}
			for _, job := range page.Jobs {
				if len(running.Jobs) >= int(command.Limit) {
					break
				}
				if !seen[job.JobID] {
					running.Jobs = append(running.Jobs, job)
				}
			}
			page.Jobs = running.Jobs
		}
	}
	prior := make(map[domaintypes.JobID]domainapi.JobListItem, len(previous))
	for _, job := range previous {
		prior[job.JobID] = job
	}
	jobs := append([]domainapi.JobListItem{}, page.Jobs...)
	byRun := make(map[domaintypes.RunID][]int)
	for index, job := range jobs {
		if old, ok := prior[job.JobID]; ok && old.RunID == job.RunID {
			jobs[index].DisplayName = old.DisplayName
			jobs[index].Attempt = old.Attempt
			if jobs[index].RepoURL == "" {
				jobs[index].RepoURL = old.RepoURL
			}
		}
		terminal := job.Status == domaintypes.JobStatusSuccess || job.Status == domaintypes.JobStatusFail || job.Status == domaintypes.JobStatusError || job.Status == domaintypes.JobStatusCancelled
		if old, ok := prior[job.JobID]; terminal && ok && old.RunID == job.RunID && old.Status == job.Status && old.StartedAt != nil && old.Attempt > 0 {
			copyJobPresentation(&jobs[index], old)
			continue
		}
		byRun[job.RunID] = append(byRun[job.RunID], index)
	}
	var group errgroup.Group
	group.SetLimit(4)
	var mu sync.Mutex
	recordFailure := func(err error) {
		mu.Lock()
		failures = append(failures, err)
		mu.Unlock()
	}
	for runID, indices := range byRun {
		group.Go(func() error {
			command := cliruns.ListRunJobsCommand{Client: client, BaseURL: baseURL, RunID: runID}
			snapshot, err := command.Run(ctx)
			if err != nil {
				recordFailure(err)
				return nil
			}
			byID := make(map[domaintypes.JobID]domainapi.JobListItem)
			for _, job := range runJobItems(snapshot) {
				byID[job.JobID] = job
			}
			attempts := map[int32]error{snapshot.Attempt: nil}
			for _, index := range indices {
				if page.Jobs[index].RepoURL == "" && snapshot.RepoURL != "" {
					jobs[index].RepoURL = snapshot.RepoURL
				}
				listed := page.Jobs[index]
				job, found := byID[listed.JobID]
				if !found {
					attempt, err := fetchJobAttempt(ctx, client, baseURL, runID, listed.JobID)
					if err != nil {
						recordFailure(err)
						continue
					}
					if _, loaded := attempts[attempt]; !loaded {
						command.Attempt = &attempt
						snapshot, err := command.Run(ctx)
						attempts[attempt] = err
						if err != nil {
							recordFailure(err)
							continue
						}
						for _, job := range runJobItems(snapshot) {
							byID[job.JobID] = job
						}
					}
					if attempts[attempt] != nil {
						continue
					}
					job, found = byID[listed.JobID]
					if !found {
						recordFailure(fmt.Errorf("job %s is missing from run %s attempt %d", listed.JobID, runID, attempt))
						continue
					}
				}
				copyJobPresentation(&jobs[index], job)
			}
			return nil
		})
	}
	_ = group.Wait()
	total := int(page.Total)
	return jobs, &total, errors.Join(failures...)
}

func copyJobPresentation(dst *domainapi.JobListItem, source domainapi.JobListItem) {
	dst.Attempt = source.Attempt
	dst.DisplayName = source.DisplayName
	if dst.RepoURL == "" {
		dst.RepoURL = source.RepoURL
	}
	if dst.Status == domaintypes.JobStatusCreated || dst.Status == domaintypes.JobStatusQueued {
		dst.StartedAt, dst.FinishedAt = nil, nil
		return
	}
	dst.StartedAt = source.StartedAt
	dst.FinishedAt = source.FinishedAt
}

// Jobs responses can omit repo_url. Each run summary identifies the repository for all of its jobs.
func fillJobRepoURLs(ctx context.Context, client *http.Client, baseURL *url.URL, jobs []domainapi.JobListItem, repos map[domaintypes.RunID]string) error {
	if repos == nil {
		repos = make(map[domaintypes.RunID]string)
	}
	for _, job := range jobs {
		if job.RepoURL != "" {
			repos[job.RunID] = job.RepoURL
		}
	}
	missing := make(map[domaintypes.RunID][]int)
	for index := range jobs {
		job := &jobs[index]
		if job.RepoURL == "" {
			job.RepoURL = repos[job.RunID]
			if job.RepoURL == "" {
				missing[job.RunID] = append(missing[job.RunID], index)
			}
		}
	}
	var group errgroup.Group
	group.SetLimit(4)
	for runID, indices := range missing {
		group.Go(func() error {
			run, err := (cliruns.GetStatusCommand{Client: client, BaseURL: baseURL, RunID: runID}).Run(ctx)
			if err != nil {
				return err
			}
			for _, index := range indices {
				jobs[index].RepoURL = run.RepoURL
			}
			return nil
		})
	}
	return group.Wait()
}
