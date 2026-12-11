package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/store"
)

func TestClaim_Claim_ReturnsNoWorkWhenQueueEmpty(t *testing.T) {
	t.Parallel()

	nodeID := domaintypes.NodeID(domaintypes.NewNodeKey())
	st := &handlerStore{}
	st.claimJob.err = pgx.ErrNoRows
	st.getNode.val = store.Node{ID: nodeID}

	svc := newClaimer(st, nil, &ConfigHolder{}, "test-secret")
	_, err := svc.Claim(context.Background(), nodeID)
	var noWork *claimNoWork
	if !errors.As(err, &noWork) {
		t.Fatalf("expected claimNoWork, got %T (%v)", err, err)
	}
}

func TestClaim_Claim_SuccessBuildsPayloadAndTransitionsRepo(t *testing.T) {
	t.Parallel()

	nodeID := domaintypes.NodeID(domaintypes.NewNodeKey())
	runID := domaintypes.NewRunID()
	repoID := domaintypes.NewRepoID()
	specID := domaintypes.NewSpecID()
	jobID := domaintypes.NewJobID()
	sourceCommitSHA := "0123456789abcdef0123456789abcdef01234567"
	now := time.Now().UTC()

	st := &handlerStore{}
	st.getNode.val = store.Node{ID: nodeID}
	st.getRun.val = store.Run{
		ID:              runID,
		SpecID:          specID,
		RepoID:          repoID,
		RepoBaseRef:     "main",
		BuildDir:        "services/api",
		SourceCommitSha: sourceCommitSHA,
		RepoSha0:        sourceCommitSHA,
		Status:          domaintypes.RunStatusRunning,
		Attempt:         1,
		CreatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
	}
	st.getSpec.val = store.Spec{ID: specID, Spec: []byte(`{"steps":[{"image":"img"}]}`)}
	st.claimJob.val = store.Job{
		ID:          jobID,
		RunID:       runID,
		RepoID:      repoID,
		RepoBaseRef: "main",
		Attempt:     1,
		NodeID:      &nodeID,
		Name:        "mig-0",
		Status:      domaintypes.JobStatusRunning,
		JobType:     domaintypes.JobTypeMig,
		Meta:        []byte(`{}`),
	}

	svc := newClaimer(st, nil, &ConfigHolder{}, "test-secret")
	result, err := svc.Claim(context.Background(), nodeID)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if st.updateRunStatus.called {
		t.Fatal("claim must not change the already materialized run status")
	}
	if st.unclaimJob.called {
		t.Fatal("expected UnclaimJob to not be called on successful claim")
	}
	if result.BuildDir != st.getRun.val.BuildDir {
		t.Fatalf("claimed build_dir = %q, want %q", result.BuildDir, st.getRun.val.BuildDir)
	}
	if result.JobID != jobID {
		t.Fatalf("payload.job_id = %s, want %s", result.JobID, jobID)
	}
	if result.RunID != runID {
		t.Fatalf("payload.run_id = %s, want %s", result.RunID, runID)
	}
	if result.RepoURL == "" {
		t.Fatal("expected payload.repo_url to be populated")
	}
	if result.CommitSHA != domaintypes.CommitSHA(sourceCommitSHA) {
		t.Fatalf("payload.commit_sha = %s, want %s", result.CommitSHA, sourceCommitSHA)
	}
}

func TestClaim_Claim_RequeuesClaimedJobWhenPayloadBuildFails(t *testing.T) {
	t.Parallel()

	nodeID := domaintypes.NodeID(domaintypes.NewNodeKey())
	runID := domaintypes.NewRunID()
	repoID := domaintypes.NewRepoID()
	specID := domaintypes.NewSpecID()
	jobID := domaintypes.NewJobID()
	now := time.Now().UTC()

	st := &handlerStore{}
	st.getNode.val = store.Node{ID: nodeID}
	st.getRun.val = store.Run{
		ID:          runID,
		SpecID:      specID,
		RepoID:      repoID,
		RepoBaseRef: "main",
		Status:      domaintypes.RunStatusRunning,
		Attempt:     1,
		CreatedAt:   pgtype.Timestamptz{Time: now, Valid: true},
	}
	st.getSpec.val = store.Spec{ID: specID, Spec: []byte(`{"steps":[{"image":"img"}]}`)}
	st.claimJob.val = store.Job{
		ID:          jobID,
		RunID:       runID,
		RepoID:      repoID,
		RepoBaseRef: "main",
		Attempt:     1,
		NodeID:      &nodeID,
		Name:        "mig-0",
		Status:      domaintypes.JobStatusRunning,
		JobType:     "invalid",
		Meta:        []byte(`{}`),
	}

	svc := newClaimer(st, nil, &ConfigHolder{}, "test-secret")
	_, err := svc.Claim(context.Background(), nodeID)
	if err == nil {
		t.Fatal("expected Claim() to fail")
	}
	var internalErr *claimInternalError
	if !errors.As(err, &internalErr) {
		t.Fatalf("expected claimInternalError, got %T (%v)", err, err)
	}
	if !st.unclaimJob.called {
		t.Fatal("expected UnclaimJob to be called on payload build failure")
	}
	if got := st.unclaimJob.params.ID; got != jobID {
		t.Fatalf("unclaim job id = %s, want %s", got, jobID)
	}
	if got := st.unclaimJob.params.NodeID; got != nodeID {
		t.Fatalf("unclaim node id = %v, want %s", got, nodeID)
	}
	if st.updateRunStatus.called {
		t.Fatal("expected UpdateRunStatus to not be called when payload build fails")
	}
}
