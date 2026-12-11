package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/iw2rmb/ploy/internal/gitlabtoken"
	"github.com/jackc/pgx/v5"

	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/server/snapshot"
	"github.com/iw2rmb/ploy/internal/store"
	"github.com/iw2rmb/ploy/internal/workflow/stackdetect"
)

type repoSnapshotWriter interface {
	WithWorkspace(ctx context.Context, meta snapshot.Metadata, use func(string) error) error
}

func getRunSnapshotHandler(st store.Store, snapshots repoSnapshotWriter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if snapshots == nil {
			writeHTTPError(w, http.StatusBadGateway, "snapshot service unavailable")
			return
		}
		runID, ok := parseRequiredPathIDOrWriteError[domaintypes.RunID](w, r, "run_id")
		if !ok {
			return
		}
		nodeID, ok := requireNodeUUIDHeader(w, r)
		if !ok {
			return
		}

		metaRow, err := st.GetRunSnapshotMetadata(r.Context(), runID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeHTTPError(w, http.StatusNotFound, "run not found")
				return
			}
			serverError(w, "run snapshot", "load metadata", err, "run_id", runID.String())
			return
		}

		authorized, err := snapshotAuthorizedForNode(r.Context(), st, runID, nodeID)
		if err != nil {
			serverError(w, "run snapshot", "authorize", err, "run_id", runID.String(), "repo_id", metaRow.RepoID.String(), "node_id", nodeID.String())
			return
		}
		if !authorized {
			writeHTTPError(w, http.StatusForbidden, "node is not assigned current work for this run")
			return
		}

		sha := metaRow.SourceCommitSha
		if !domaintypes.IsCanonicalFullCommitSHA(sha) {
			writeHTTPError(w, http.StatusConflict, "run is not snapshot-ready")
			return
		}

		cleanURL := domaintypes.NormalizeRepoURL(metaRow.RepoUrl)
		var selectionErr error
		if err := snapshots.WithWorkspace(r.Context(), snapshot.Metadata{
			RepoURL:         cleanURL,
			BaseRef:         metaRow.RepoBaseRef,
			SourceCommitSHA: sha,
			GitLabTokenHash: gitlabtoken.HashFromRunStats(metaRow.Stats),
		}, func(workspace string) error {
			dir, err := stackdetect.ResolveBuildDir(workspace, metaRow.BuildDir)
			if err != nil {
				selectionErr = err
				return err
			}
			if dir != metaRow.BuildDir {
				count, err := st.SetRunBuildDir(r.Context(), store.SetRunBuildDirParams{ID: runID, ExpectedBuildDir: metaRow.BuildDir, BuildDir: dir})
				if err != nil {
					return err
				}
				if count != 1 {
					return fmt.Errorf("run build directory changed during hydration")
				}
			}
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("X-Ploy-Repo-SHA", sha)
			w.Header().Set("X-Ploy-Repo-URL", cleanURL)
			w.Header().Set("X-Ploy-Repo-Base-Ref", metaRow.RepoBaseRef)
			w.Header().Set("X-Ploy-Build-Dir", url.PathEscape(dir))
			return snapshot.WriteDirectoryTarGz(workspace, w)
		}); err != nil {
			if selectionErr != nil {
				writeHTTPError(w, http.StatusUnprocessableEntity, "%s", selectionErr)
				return
			}
			if errors.Is(err, snapshot.ErrMaterializeTimeout) || errors.Is(r.Context().Err(), context.DeadlineExceeded) {
				writeHTTPError(w, http.StatusGatewayTimeout, "snapshot materialization timed out")
				return
			}
			if errors.Is(err, snapshot.ErrEphemeralGitLabTokenUnavailable) {
				writeHTTPError(w, http.StatusConflict, "%s", gitlabtoken.MissingTokenMessage)
				return
			}
			writeHTTPError(w, http.StatusBadGateway, "snapshot materialization failed: %v", err)
			return
		}
	}
}

func snapshotAuthorizedForNode(ctx context.Context, st store.Store, runID domaintypes.RunID, nodeID domaintypes.NodeID) (bool, error) {
	ok, err := st.HasRunningJobForRunNode(ctx, store.HasRunningJobForRunNodeParams{
		RunID:  runID,
		NodeID: &nodeID,
	})
	if err != nil {
		return false, err
	}
	if ok {
		return true, nil
	}
	return false, nil
}
