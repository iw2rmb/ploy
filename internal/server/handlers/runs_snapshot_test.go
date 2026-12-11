package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/iw2rmb/ploy/internal/store"
)

type buildDirSnapshotStore struct {
	store.Store
	dir        string
	selections int
}

func (s *buildDirSnapshotStore) GetRunSnapshotMetadata(context.Context, types.RunID) (store.GetRunSnapshotMetadataRow, error) {
	return store.GetRunSnapshotMetadataRow{SourceCommitSha: strings.Repeat("a", 40), BuildDir: s.dir}, nil
}
func (*buildDirSnapshotStore) HasRunningJobForRunNode(context.Context, store.HasRunningJobForRunNodeParams) (bool, error) {
	return true, nil
}
func (s *buildDirSnapshotStore) SetRunBuildDir(_ context.Context, p store.SetRunBuildDirParams) (int64, error) {
	if s.dir != p.ExpectedBuildDir && s.dir != p.BuildDir {
		return 0, nil
	}
	s.dir = p.BuildDir
	s.selections++
	return 1, nil
}

func TestSnapshotPinsBuildDirBeforeStreamingCheckout(t *testing.T) {
	st := new(buildDirSnapshotStore)
	root := t.TempDir()
	add := func(name string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "settings.gradle"), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	add("backend")
	runID := types.NewRunID()
	hydrate := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/snapshot", nil)
		r.SetPathValue("run_id", runID.String())
		r.Header.Set("PLOY_NODE_UUID", "node01")
		w := httptest.NewRecorder()
		getRunSnapshotHandler(st, replaySnapshot{workspace: root})(w, r)
		return w
	}
	for i := 0; i < 2; i++ {
		w := hydrate()
		if w.Code != 200 || st.selections != 1 || st.dir != "backend" || w.Header().Get("X-Ploy-Build-Dir") != "backend" {
			t.Fatalf("response %d, selections %d, dir %q, headers %v", w.Code, st.selections, st.dir, w.Header())
		}
		add("sibling")
	}
	if err := os.Symlink("backend", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	st.dir = "alias"
	w := hydrate()
	if w.Code != 200 || w.Header().Get("X-Ploy-Build-Dir") != "backend" || st.dir != "backend" || st.selections != 2 {
		t.Fatalf("explicit alias response %d, stored %q, selections %d, headers %v", w.Code, st.dir, st.selections, w.Header())
	}
	st.dir = ""
	w = hydrate()
	if w.Code != 422 || !strings.Contains(w.Body.String(), "backend, sibling") || st.selections != 2 {
		t.Fatalf("ambiguous response %d %q", w.Code, w.Body.String())
	}
}
