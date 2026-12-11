package api

import (
	"time"

	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
)

type AddMigRepoRequest struct {
	RepoURL  domaintypes.RepoURL `json:"repo_url"`
	BaseRef  domaintypes.GitRef  `json:"base_ref"`
	BuildDir string              `json:"build_dir,omitempty"`
}

// MigRepoSummary is the canonical DTO for a single repo entry within a mig's repo set.
// It is the authoritative response shape for:
//   - GET /v1/migs/{id}/repos — individual items in the repo list
//   - POST /v1/migs/{id}/repos — the added repo in the 201 response
//
// Wire shape is stable: JSON field names must not change.
type MigRepoSummary struct {
	BuildDir  string                `json:"build_dir,omitempty"`
	ID        domaintypes.MigRepoID `json:"id"`
	MigID     domaintypes.MigID     `json:"mig_id"`
	RepoURL   string                `json:"repo_url"`
	BaseRef   string                `json:"base_ref"`
	CreatedAt time.Time             `json:"created_at"`
}

// MigRepoListResponse is the canonical response envelope for GET /v1/migs/{id}/repos.
type MigRepoListResponse struct {
	Repos []MigRepoSummary `json:"repos"`
}

// MigRepoImportError identifies one failed CSV input line.
type MigRepoImportError struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// MigRepoImportResponse reports the result of a bulk repository import.
type MigRepoImportResponse struct {
	Created int                  `json:"created"`
	Updated int                  `json:"updated"`
	Failed  int                  `json:"failed"`
	Errors  []MigRepoImportError `json:"errors"`
}
