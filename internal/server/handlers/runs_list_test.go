package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iw2rmb/ploy/internal/server/auth"
	"github.com/jackc/pgx/v5/pgtype"

	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/store"
)

func TestListRunsHandlerIncludesRepoMetadata(t *testing.T) {
	runID := domaintypes.NewRunID()
	migID := domaintypes.NewMigID()
	specID := domaintypes.NewSpecID()
	repoID := domaintypes.NewRepoID()
	sourceSHA := "0123456789abcdef0123456789abcdef01234567"
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	st := &handlerStore{
		listRunsWithMetadata: mockCall[store.ListRunsWithMetadataParams, []store.ListRunsWithMetadataRow]{
			val: []store.ListRunsWithMetadataRow{{
				Run: store.Run{
					ID:              runID,
					WaveID:          domaintypes.WaveID(runID.String()),
					MigID:           migID,
					SpecID:          specID,
					RepoID:          repoID,
					RepoBaseRef:     "main",
					SourceCommitSha: sourceSHA,
					RepoSha0:        sourceSHA,
					Status:          domaintypes.RunStatusRunning,
					Attempt:         1,
					CreatedAt:       now,
				},
				RepoUrl:          "https://gitlab.example.com/team/service.git",
				SpecName:         "upgrade-java",
				SpecSourceDomain: "gitlab.example.com",
				SpecSourceRepo:   "team/specs",
			}},
		},
	}

	rr := doRequest(t, listRunsHandler(st), http.MethodGet, "/v1/runs", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Runs []domaintypes.RunSummary `json:"runs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Runs) != 1 {
		t.Fatalf("runs length = %d, want 1", len(resp.Runs))
	}
	if resp.Runs[0].RepoURL != "https://gitlab.example.com/team/service.git" {
		t.Fatalf("repo_url = %q", resp.Runs[0].RepoURL)
	}
	if resp.Runs[0].SourceCommitSHA != sourceSHA {
		t.Fatalf("source_commit_sha = %q", resp.Runs[0].SourceCommitSHA)
	}
	if resp.Runs[0].SpecName != "upgrade-java" || resp.Runs[0].SpecSourceDomain != "gitlab.example.com" || resp.Runs[0].SpecSourceRepo != "team/specs" {
		t.Fatalf("spec display fields not propagated: %+v", resp.Runs[0])
	}
	st.getRunCleanupState.val.ListRunsWithMetadataRow = st.listRunsWithMetadata.val[0]
	one := doRequest(t, getRunHandler(st), http.MethodGet, "/v1/runs/"+runID.String(), nil, "run_id", runID.String())
	assertStatus(t, one, http.StatusOK)
	var parent domaintypes.RunSummary
	if err := json.Unmarshal(one.Body.Bytes(), &parent); err != nil {
		t.Fatal(err)
	}
	if parent.SpecName != resp.Runs[0].SpecName || parent.SpecSourceDomain != resp.Runs[0].SpecSourceDomain || parent.SpecSourceRepo != resp.Runs[0].SpecSourceRepo || parent.RepoURL != resp.Runs[0].RepoURL {
		t.Fatalf("single-run metadata differs from list: %+v", parent)
	}
	if !st.listRunsWithMetadata.called {
		t.Fatal("ListRunsWithMetadata was not called")
	}
	if !st.listRunsWithMetadata.params.AllRuns && st.listRunsWithMetadata.params.CreatedBy != "" {
		t.Fatalf("created_by filter = %q, want empty fallback without identity", st.listRunsWithMetadata.params.CreatedBy)
	}
}

func TestListRunsHandlerOwnershipFilter(t *testing.T) {
	tests := []struct {
		name           string
		target         string
		identity       auth.Identity
		tokenUsername  *string
		wantAll        bool
		wantCreatedBy  string
		wantTokenQuery bool
		wantStatus     int
	}{
		{
			name:           "token username wins over query fallback",
			target:         "/v1/runs?created_by=request-user",
			identity:       auth.Identity{Role: auth.RoleControlPlane, TokenID: "token-1"},
			tokenUsername:  stringPtrOrNil("token-user"),
			wantCreatedBy:  "token-user",
			wantTokenQuery: true,
		},
		{
			name:           "query fallback used when token has no username",
			target:         "/v1/runs?created_by=request-user",
			identity:       auth.Identity{Role: auth.RoleControlPlane, TokenID: "token-1"},
			wantCreatedBy:  "request-user",
			wantTokenQuery: true,
		},
		{
			name:          "admin selects another creator",
			target:        "/v1/runs?creator=%20request-user%20",
			identity:      auth.Identity{Role: auth.RoleCLIAdmin, TokenID: "token-1"},
			tokenUsername: stringPtrOrNil("token-user"),
			wantCreatedBy: "request-user",
		},
		{
			name:           "admin token username wins over CLI fallback",
			target:         "/v1/runs?created_by=request-user",
			identity:       auth.Identity{Role: auth.RoleCLIAdmin, TokenID: "token-1"},
			tokenUsername:  stringPtrOrNil("token-user"),
			wantCreatedBy:  "token-user",
			wantTokenQuery: true,
		},
		{
			name:          "control-plane cannot select a creator",
			target:        "/v1/runs?creator=request-user",
			identity:      auth.Identity{Role: auth.RoleControlPlane, TokenID: "token-1"},
			tokenUsername: stringPtrOrNil("token-user"),
			wantStatus:    http.StatusForbidden,
		},
		{
			name:       "admin creator conflicts with all",
			target:     "/v1/runs?creator=request-user&all=true",
			identity:   auth.Identity{Role: auth.RoleCLIAdmin, TokenID: "token-1"},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:           "admin default retains token username",
			target:         "/v1/runs",
			identity:       auth.Identity{Role: auth.RoleCLIAdmin, TokenID: "token-1"},
			tokenUsername:  stringPtrOrNil("token-user"),
			wantCreatedBy:  "token-user",
			wantTokenQuery: true,
		},
		{
			name:          "admin all disables creator fallback",
			target:        "/v1/runs?created_by=request-user&all=true",
			identity:      auth.Identity{Role: auth.RoleCLIAdmin, TokenID: "token-1"},
			tokenUsername: stringPtrOrNil("token-user"),
			wantAll:       true,
		},
		{
			name:          "all disables ownership filter",
			target:        "/v1/runs?created_by=request-user&all=true",
			identity:      auth.Identity{Role: auth.RoleControlPlane, TokenID: "token-1"},
			tokenUsername: stringPtrOrNil("token-user"),
			wantAll:       true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &handlerStore{
				getAPITokenByID: mockCall[string, store.GetAPITokenByIDRow]{
					val: store.GetAPITokenByIDRow{Username: tt.tokenUsername},
				},
			}
			body := bytes.NewReader(nil)
			req := httptest.NewRequest(http.MethodGet, tt.target, body)
			req = req.WithContext(auth.ContextWithIdentity(req.Context(), tt.identity))
			rr := httptest.NewRecorder()

			listRunsHandler(st).ServeHTTP(rr, req)

			wantStatus := tt.wantStatus
			if wantStatus == 0 {
				wantStatus = http.StatusOK
			}
			if rr.Code != wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rr.Code, wantStatus, rr.Body.String())
			}
			if wantStatus != http.StatusOK {
				if st.getAPITokenByID.called || st.listRunsWithMetadata.called {
					t.Fatal("invalid creator filter reached the store")
				}
				return
			}
			if st.getAPITokenByID.called != tt.wantTokenQuery {
				t.Fatalf("GetAPITokenByID called = %v, want %v", st.getAPITokenByID.called, tt.wantTokenQuery)
			}
			if !st.listRunsWithMetadata.called {
				t.Fatal("ListRunsWithMetadata was not called")
			}
			if st.listRunsWithMetadata.params.AllRuns != tt.wantAll {
				t.Fatalf("AllRuns = %v, want %v", st.listRunsWithMetadata.params.AllRuns, tt.wantAll)
			}
			if st.listRunsWithMetadata.params.CreatedBy != tt.wantCreatedBy {
				t.Fatalf("CreatedBy = %q, want %q", st.listRunsWithMetadata.params.CreatedBy, tt.wantCreatedBy)
			}
		})
	}
}

func TestListRunsHandlerRepoURLAppliesOwnershipFilter(t *testing.T) {
	tests := []struct {
		name          string
		target        string
		wantAll       bool
		wantCreatedBy string
		wantRepoURL   string
	}{
		{
			name:          "repo url normalized with owner",
			target:        "/v1/runs?repo_url=https://gitlab.example.com/team/service.git/&created_by=alice&limit=1",
			wantCreatedBy: "alice",
			wantRepoURL:   "https://gitlab.example.com/team/service",
		},
		{
			name:        "all bypasses owner filtering",
			target:      "/v1/runs?repo_url=https://gitlab.example.com/team/service&created_by=alice&all=true",
			wantAll:     true,
			wantRepoURL: "https://gitlab.example.com/team/service",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &handlerStore{}
			req := httptest.NewRequest(http.MethodGet, tt.target, nil)
			rr := httptest.NewRecorder()

			listRunsHandler(st).ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			if !st.listRunsWithMetadata.called {
				t.Fatal("ListRunsWithMetadata was not called")
			}
			if st.listDistinctRepos.called {
				t.Fatal("ListDistinctRepos should not be called for repo_url filtering")
			}
			if st.listRunsForRepo.called {
				t.Fatal("ListRunsForRepo should not be called for repo_url filtering")
			}
			if st.getRun.called {
				t.Fatal("GetRun should not be called for repo_url filtering")
			}
			if st.listRunsWithMetadata.params.AllRuns != tt.wantAll {
				t.Fatalf("AllRuns = %v, want %v", st.listRunsWithMetadata.params.AllRuns, tt.wantAll)
			}
			if st.listRunsWithMetadata.params.CreatedBy != tt.wantCreatedBy {
				t.Fatalf("CreatedBy = %q, want %q", st.listRunsWithMetadata.params.CreatedBy, tt.wantCreatedBy)
			}
			if st.listRunsWithMetadata.params.RepoUrl != tt.wantRepoURL {
				t.Fatalf("RepoUrl = %q, want %q", st.listRunsWithMetadata.params.RepoUrl, tt.wantRepoURL)
			}
		})
	}
}
