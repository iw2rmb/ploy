package runs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/iw2rmb/ploy/internal/cli/logs"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	logstream "github.com/iw2rmb/ploy/internal/stream"
	"github.com/iw2rmb/ploy/internal/testutil/assertx"
)

// singleJobReport builds a minimal RunStatusReport with one repo and one job,
// reducing boilerplate in tests that only vary job-level fields.
func singleJobReport(migName string, repoStatus domaintypes.RunStatus, job RunJobEntry) RunStatusReport {
	repoID := domaintypes.NewRepoID()
	return RunStatusReport{
		RunID:   domaintypes.NewRunID(),
		MigID:   domaintypes.NewMigID(),
		MigName: migName,
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:  repoID,
				RepoURL: "https://github.com/acme/" + migName + ".git",
				BaseRef: "main",
				Status:  repoStatus,
				Attempt: 1,
				Jobs:    []RunJobEntry{job},
			},
		},
	}
}

func renderText(t *testing.T, report RunStatusReport, opts TextRenderOptions) string {
	t.Helper()
	var buf bytes.Buffer
	if err := RenderRunStatusReportText(&buf, report, opts); err != nil {
		t.Fatalf("RenderRunStatusReportText error: %v", err)
	}
	return buf.String()
}

func TestRenderRepoPathLabel(t *testing.T) {
	t.Parallel()

	repoID := domaintypes.NewRepoID()
	tests := []struct {
		name string
		repo RunEntry
		want string
	}{
		{
			name: "https repo",
			repo: RunEntry{RepoID: repoID, RepoURL: "https://github.com/acme/service.git"},
			want: "acme/service",
		},
		{
			name: "nested namespace",
			repo: RunEntry{RepoID: repoID, RepoURL: "ssh://git@gitlab.example.test/platform/team/service.git"},
			want: "platform/team/service",
		},
		{
			name: "scp style",
			repo: RunEntry{RepoID: repoID, RepoURL: "git@gitlab.example.test:platform/team/service.git"},
			want: "platform/team/service",
		},
		{
			name: "missing url",
			repo: RunEntry{RepoID: repoID},
			want: repoID.String(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := renderRepoPathLabel(tc.repo); got != tc.want {
				t.Fatalf("renderRepoPathLabel()=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestRepoNodeID(t *testing.T) {
	t.Parallel()

	nodeID := domaintypes.NodeID(domaintypes.NewNodeKey())
	var zero domaintypes.NodeID
	tests := []struct {
		name string
		repo RunEntry
		want string
	}{
		{
			name: "first nonzero job node",
			repo: RunEntry{Jobs: []RunJobEntry{
				{NodeID: nil},
				{NodeID: &zero},
				{NodeID: &nodeID},
			}},
			want: nodeID.String(),
		},
		{
			name: "none",
			repo: RunEntry{Jobs: []RunJobEntry{{NodeID: nil}, {NodeID: &zero}}},
			want: "-",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := repoNodeID(tc.repo); got != tc.want {
				t.Fatalf("repoNodeID()=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestRenderRunStatusReportTextHeadersAndArtifacts(t *testing.T) {
	t.Parallel()

	runID := domaintypes.NewRunID()
	migID := domaintypes.NewMigID()
	specID := domaintypes.NewSpecID()
	repoID := domaintypes.NewRepoID()
	preGateID := domaintypes.NewJobID()
	migJobID := domaintypes.NewJobID()
	nodeID := domaintypes.NodeID(domaintypes.NewNodeKey())

	report := RunStatusReport{
		RunID:   runID,
		MigID:   migID,
		MigName: "java17-upgrade",
		SpecID:  specID,
		Repos: []RunEntry{
			{
				RepoID:          repoID,
				RepoURL:         "https://github.com/acme/service.git",
				BaseRef:         "main",
				SourceCommitSHA: "0123456789abcdef0123456789abcdef01234567",
				Attempt:         1,
				Status:          "Running",
				Jobs: []RunJobEntry{
					{
						JobID:      preGateID,
						JobType:    "pre_gate",
						JobImage:   "ghcr.io/acme/pre-gate:1",
						NodeID:     &nodeID,
						Status:     "Running",
						DurationMs: 2450,
						JobLogURL:  "https://example.test/v1/jobs/" + preGateID.String() + "/logs",
					},
					{
						JobID:      migJobID,
						JobType:    "mig",
						JobImage:   "ghcr.io/acme/mig:1",
						Status:     "Success",
						DurationMs: 3000,
						JobLogURL:  "https://example.test/v1/jobs/" + migJobID.String() + "/logs",
						Outcome:    []RunJobOutcome{{Label: "Patch", URL: "https://example.test/v1/runs/" + runID.String() + "/diffs?download=true&diff_id=abc"}},
					},
				},
			},
		},
	}

	baseURL, err := url.Parse("https://example.test")
	if err != nil {
		t.Fatalf("parse base url: %v", err)
	}

	out := renderText(t, report, TextRenderOptions{EnableOSC8: false, BaseURL: baseURL})
	if !strings.HasPrefix(out, "\n   Run:   ") {
		t.Fatalf("expected leading blank line before Run header, got %q", out)
	}
	assertx.NotContains(t, out, "   Mig:")
	assertx.NotContains(t, out, "   Repos:")
	assertx.Contains(t, out, "\n   Run:   "+runID.String()+
		"\n   Repo:  acme/service:"+colorizeNeutralText("01234567")+
		"\n   Spec:  "+specID.String()+" (https://example.test/v1/migs/"+migID.String()+"/specs/latest)"+
		"\n   Node:  "+colorizeNeutralText(nodeID.String())+"\n\n")
	assertx.NotContains(t, out, " @ ")
	assertx.NotContains(t, out, "["+repoID.String()+"]")
	assertx.NotContains(t, out, "github.com/acme/service")
	assertx.NotContains(t, out, "https://github.com/acme/service.git")
	assertx.NotContains(t, out, " -> ")
	assertx.NotContains(t, out, "Artefacts")
	assertx.NotContains(t, out, "State")
	assertx.NotContains(t, out, "Logs (https://example.test/v1/runs/")
	if strings.Count(out, "Patch (https://example.test/v1/runs/") != 1 {
		t.Fatalf("expected exactly one patch link in output, got: %q", out)
	}
	assertx.Contains(t, out, "Patch (https://example.test/v1/runs/")
	assertx.Contains(t, out, colorizeNeutralText(migJobID.String())+" (https://example.test/v1/jobs/"+migJobID.String()+"/logs)")
	assertx.Contains(t, out, "⣾")
	plain := stripCSI(out)
	assertx.Contains(t, plain, "    2.5s  pre_gate")
	assertx.Contains(t, plain, "Patch (https://example.test/v1/runs/")
	if strings.Count(plain, nodeID.String()) != 1 {
		t.Fatalf("expected node id only in Node header, got %q", plain)
	}

	namedOut := renderText(t, report, TextRenderOptions{EnableOSC8: false, BaseURL: baseURL, SpecDisplayName: "github.com/acme/specs:upgrade-java"})
	assertx.Contains(t, namedOut, "\n   Spec:  github.com/acme/specs:upgrade-java (https://example.test/v1/migs/"+migID.String()+"/specs/latest)")
	assertx.NotContains(t, namedOut, "\n   Spec:  "+specID.String())
}

func TestRenderRunStatusReportTextUsesDisplayName(t *testing.T) {
	t.Parallel()

	jobID := domaintypes.NewJobID()
	report := singleJobReport("named-step", domaintypes.RunStatusRunning, RunJobEntry{
		JobID:       jobID,
		JobType:     "mig",
		DisplayName: "deprecations",
		Status:      domaintypes.JobStatusRunning,
		JobLogURL:   "https://example.test/v1/jobs/" + jobID.String() + "/logs",
	})

	tests := []struct {
		name   string
		render func(t *testing.T, report RunStatusReport) string
	}{
		{
			name: "follow report text",
			render: func(t *testing.T, report RunStatusReport) string {
				t.Helper()
				var buf bytes.Buffer
				if err := RenderRunStatusReportText(&buf, report, TextRenderOptions{EnableOSC8: false}); err != nil {
					t.Fatalf("RenderRunStatusReportText error: %v", err)
				}
				return buf.String()
			},
		},
		{
			name: "snapshot text",
			render: func(t *testing.T, report RunStatusReport) string {
				t.Helper()
				var buf bytes.Buffer
				if err := RenderRunStatusSnapshotText(&buf, report, TextRenderOptions{EnableOSC8: false}); err != nil {
					t.Fatalf("RenderRunStatusSnapshotText error: %v", err)
				}
				return buf.String()
			},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plain := stripCSI(tt.render(t, report))
			assertx.Contains(t, plain, "deprecations")
			assertx.NotContains(t, plain, "  mig  ")
		})
	}
}

func TestRenderRunStatusReportTextVisibilityRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		report     RunStatusReport
		contains   []string
		notContain []string
	}{
		{
			name: "renders compact repo header",
			report: func() RunStatusReport {
				repoID := domaintypes.NewRepoID()
				return RunStatusReport{
					RunID:   domaintypes.NewRunID(),
					MigID:   domaintypes.NewMigID(),
					MigName: "no-mr-target",
					SpecID:  domaintypes.NewSpecID(),
					Repos: []RunEntry{
						{
							RepoID:          repoID,
							RepoURL:         "https://github.com/acme/no-mr.git",
							BaseRef:         "main",
							SourceCommitSHA: "fedcba9876543210fedcba9876543210fedcba98",
							Status:          "Queued",
							Attempt:         1,
						},
					},
				}
			}(),
			contains: []string{
				"   Repo:  acme/no-mr:" + colorizeNeutralText("fedcba98"),
				"   Node:  " + colorizeNeutralText("-"),
			},
			notContain: []string{"github.com/acme/no-mr", "https://github.com/acme/no-mr.git", "feature/no-mr", " -> "},
		},
		{
			name: "hides patch artifacts for cancelled jobs",
			report: func() RunStatusReport {
				runID := domaintypes.NewRunID()
				repoID := domaintypes.NewRepoID()
				cancelledJobID := domaintypes.NewJobID()
				return RunStatusReport{
					RunID:   runID,
					MigID:   domaintypes.NewMigID(),
					MigName: "cancelled-run",
					SpecID:  domaintypes.NewSpecID(),
					Repos: []RunEntry{
						{
							RepoID:  repoID,
							RepoURL: "https://github.com/acme/cancelled.git",
							BaseRef: "main",
							Status:  "Cancelled",
							Attempt: 1,
							Jobs: []RunJobEntry{
								{
									JobID:      cancelledJobID,
									JobType:    "mig",
									JobImage:   "ghcr.io/acme/mig:1",
									Status:     "Cancelled",
									DurationMs: 0,
									JobLogURL:  "https://example.test/v1/jobs/" + cancelledJobID.String() + "/logs",
								},
							},
						},
					},
				}
			}(),
			notContain: []string{"Patch ("},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := renderText(t, tc.report, TextRenderOptions{EnableOSC8: false})
			for _, needle := range tc.contains {
				assertx.Contains(t, out, needle)
			}
			for _, needle := range tc.notContain {
				assertx.NotContains(t, out, needle)
			}
		})
	}
}

func TestFormatRunStatusReportText_FilterRunningRepos(t *testing.T) {
	t.Parallel()

	runningJobID := domaintypes.NewJobID()
	doneJobID := domaintypes.NewJobID()
	report := RunStatusReport{
		RunID:   domaintypes.NewRunID(),
		MigID:   domaintypes.NewMigID(),
		MigName: "running-only",
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:  domaintypes.NewRepoID(),
				RepoURL: "https://github.com/acme/running.git",
				BaseRef: "main",
				Status:  domaintypes.RunStatusRunning,
				Jobs: []RunJobEntry{
					{
						JobID:   runningJobID,
						JobType: "mig",
						Status:  domaintypes.JobStatusRunning,
					},
				},
			},
			{
				RepoID:  domaintypes.NewRepoID(),
				RepoURL: "https://github.com/acme/done.git",
				BaseRef: "main",
				Status:  domaintypes.RunStatusFail,
				Jobs: []RunJobEntry{
					{
						JobID:   doneJobID,
						JobType: "mig",
						Status:  domaintypes.JobStatusFail,
					},
				},
			},
		},
	}

	text := FormatRunStatusReportText(report, TextRenderOptions{
		FilterRunningRepos: true,
		EnableOSC8:         false,
	})
	assertx.NotContains(t, text, "   Repos:")
	assertx.Contains(t, text, "acme/running")
	assertx.NotContains(t, text, "acme/done")
}

func TestFormatRunStatusReportText_FilterRunningReposEmptyMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		report     RunStatusReport
		contains   []string
		notContain []string
	}{
		{
			name: "terminal",
			report: RunStatusReport{
				RunID:   domaintypes.NewRunID(),
				MigID:   domaintypes.NewMigID(),
				MigName: "none-running",
				SpecID:  domaintypes.NewSpecID(),
				Repos: []RunEntry{
					{
						RepoID:  domaintypes.NewRepoID(),
						RepoURL: "https://github.com/acme/done.git",
						BaseRef: "main",
						Status:  domaintypes.RunStatusSuccess,
						Jobs: []RunJobEntry{
							{
								JobID:   domaintypes.NewJobID(),
								JobType: "mig",
								Status:  domaintypes.JobStatusSuccess,
							},
						},
					},
				},
			},
			contains:   []string{"No repos with in-progress jobs.", "   Repo:  acme/done:"},
			notContain: []string{"   Repos:", "Waiting for"},
		},
		{
			name: "waiting",
			report: RunStatusReport{
				RunID:       domaintypes.NewRunID(),
				MigID:       domaintypes.NewMigID(),
				MigName:     "waiting",
				SpecID:      domaintypes.NewSpecID(),
				WaitingRuns: 3,
				Repos: []RunEntry{
					{
						RepoID:  domaintypes.NewRepoID(),
						RepoURL: "https://github.com/acme/waiting-a.git",
						BaseRef: "main",
						Status:  domaintypes.RunStatusQueued,
						Jobs: []RunJobEntry{
							{
								JobID:   domaintypes.NewJobID(),
								JobType: "mig",
								Status:  domaintypes.JobStatusQueued,
							},
						},
					},
					{
						RepoID:  domaintypes.NewRepoID(),
						RepoURL: "https://github.com/acme/waiting-b.git",
						BaseRef: "main",
						Status:  domaintypes.RunStatusRunning,
						Jobs: []RunJobEntry{
							{
								JobID:   domaintypes.NewJobID(),
								JobType: "mig",
								Status:  domaintypes.JobStatusCreated,
							},
						},
					},
				},
			},
			contains: []string{
				"\n   Run:   ",
				"\n   Repo:  acme/waiting-a:",
				"\n   Spec:  ",
				"\n\n   Waiting for 3 run(s) to finish.",
			},
			notContain: []string{"No repos with in-progress jobs.", "   Repos:", "   Node:"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			text := FormatRunStatusReportText(tc.report, TextRenderOptions{
				FilterRunningRepos: true,
				EmptyReposLine:     "No repos with in-progress jobs.",
				EnableOSC8:         false,
			})
			for _, needle := range tc.contains {
				assertx.Contains(t, text, needle)
			}
			for _, needle := range tc.notContain {
				assertx.NotContains(t, text, needle)
			}
		})
	}
}

func TestRenderRunStatusReportTextExitOneLiners(t *testing.T) {
	t.Parallel()

	runID := domaintypes.NewRunID()
	migID := domaintypes.NewMigID()
	specID := domaintypes.NewSpecID()
	repoID := domaintypes.NewRepoID()
	preGateID := domaintypes.NewJobID()
	migJobID := domaintypes.NewJobID()
	errText := "compile\nfailed at step 2"
	failCode := int32(137)
	migCode := int32(0)

	report := RunStatusReport{
		RunID:   runID,
		MigID:   migID,
		MigName: "java17-run",
		SpecID:  specID,
		Repos: []RunEntry{
			{
				RepoID:    repoID,
				RepoURL:   "https://github.com/acme/mig.git",
				BaseRef:   "main",
				Attempt:   1,
				Status:    "Fail",
				LastError: &errText,
				Jobs: []RunJobEntry{
					{
						JobID:      preGateID,
						JobType:    "pre_gate",
						JobImage:   "ghcr.io/acme/pre-gate:1",
						Status:     "Failed",
						ExitCode:   &failCode,
						DurationMs: 1500,
					},
					{
						JobID:      migJobID,
						JobType:    "mig",
						JobImage:   "ghcr.io/acme/mig:1",
						Status:     "Success",
						ExitCode:   &migCode,
						DurationMs: 1200,
						BugSummary: "Missing dependency lockfile",
					},
				},
			},
		},
	}

	out := renderText(t, report, TextRenderOptions{EnableOSC8: false})
	assertx.Contains(t, out, ColoredStatusGlyph("failed", 0))
	assertx.Contains(t, out, "pre_gate")
	assertx.Contains(t, out, "└  Exit 137: ")
	assertx.Contains(t, out, "compile failed at step 2")
	assertx.Contains(t, out, "✓")
	assertx.Contains(t, out, "mig")
	assertx.NotContains(t, out, "Exit 0")
}

func TestRenderRunStatusReportTextExitOneLinerVariants(t *testing.T) {
	t.Parallel()

	failCode := int32(1)
	failCode42 := int32(42)
	longSummary := strings.Repeat("x", 210)
	amataProviderError := "exceeded retry limit, last status: 429 Too Many Requests, request id: req_123"

	prefix42 := "└  Exit 42: "
	indent42 := strings.Repeat(" ", len(prefix42))
	wrappedExpected := prefix42 + colorizeErrorText(strings.Repeat("x", 100)) + "\n" +
		indent42 + colorizeErrorText(strings.Repeat("x", 100)) + "\n" +
		indent42 + colorizeErrorText(strings.Repeat("x", 10))

	tests := []struct {
		name          string
		job           RunJobEntry
		repoLastError *string
		contains      []string
		notContain    []string
	}{
		{
			name: "prefers bug summary over error",
			job: RunJobEntry{
				JobID:      domaintypes.NewJobID(),
				JobType:    "pre_gate",
				JobImage:   "ghcr.io/acme/pre-gate:1",
				Status:     "Failed",
				ExitCode:   &failCode,
				DurationMs: 750,
				BugSummary: "missing ; in Foo.java",
			},
			contains:   []string{"0.8s"},
			notContain: []string{"<code>"},
		},
		{
			name: "uses repo last error for failed mig without summary",
			job: RunJobEntry{
				JobID:      domaintypes.NewJobID(),
				JobType:    "mig",
				JobImage:   "ghcr.io/acme/mig:1",
				Status:     "Failed",
				ExitCode:   &failCode,
				DurationMs: 1000,
			},
			repoLastError: &amataProviderError,
			contains:      []string{"└  Exit 1: ", amataProviderError},
		},
		{
			name: "gate without repo error emits nothing",
			job: RunJobEntry{
				JobID:      domaintypes.NewJobID(),
				JobType:    "post_gate",
				JobImage:   "ghcr.io/acme/post-gate:1",
				Status:     "Failed",
				ExitCode:   &failCode,
				DurationMs: 1000,
				BugSummary: "post-gate failed",
			},
			contains:   []string{},
			notContain: []string{"└  Exit 1: " + colorizeErrorText("Error"), "post-gate failed"},
		},
		{
			name: "wraps at 100 symbols",
			job: RunJobEntry{
				JobID:      domaintypes.NewJobID(),
				JobType:    "mig",
				JobImage:   "ghcr.io/acme/mig:1",
				Status:     "Failed",
				ExitCode:   &failCode42,
				DurationMs: 900,
				BugSummary: longSummary,
			},
			contains: []string{wrappedExpected},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			report := singleJobReport("exit-variant", "Fail", tc.job)
			report.Repos[0].LastError = tc.repoLastError
			out := renderText(t, report, TextRenderOptions{EnableOSC8: false})
			for _, needle := range tc.contains {
				assertx.Contains(t, out, needle)
			}
			for _, needle := range tc.notContain {
				assertx.NotContains(t, out, needle)
			}
		})
	}
}

func TestRenderRunStatusReportTextOSC8OnAndOff(t *testing.T) {
	t.Parallel()

	runID := domaintypes.NewRunID()
	migID := domaintypes.NewMigID()
	repoID := domaintypes.NewRepoID()
	jobID := domaintypes.NewJobID()
	jobLogURL := "https://example.test/v1/jobs/" + jobID.String() + "/logs?auth_token=job-secret&view=raw"
	safeJobLogURL := jobLogURL
	patchURL := "https://example.test/v1/runs/" + runID.String() + "/diffs?auth_token=patch-secret&download=true&diff_id=abc"
	baseURL, err := url.Parse("https://example.test")
	if err != nil {
		t.Fatalf("parse base url: %v", err)
	}

	report := RunStatusReport{
		RunID:   runID,
		MigID:   migID,
		MigName: "links-run",
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:   repoID,
				RepoURL:  "https://github.com/acme/links.git",
				BaseRef:  "main",
				Status:   "Success",
				Attempt:  1,
				PatchURL: patchURL,
				Jobs: []RunJobEntry{
					{
						JobID:      jobID,
						JobType:    "mig",
						JobImage:   "ghcr.io/acme/mig:1",
						Status:     "Success",
						DurationMs: 1000,
						JobLogURL:  jobLogURL,
						Outcome:    []RunJobOutcome{{Label: "Patch", URL: patchURL}},
					},
				},
			},
		},
	}

	plainOut := renderText(t, report, TextRenderOptions{EnableOSC8: false, BaseURL: baseURL})
	assertx.NotContains(t, plainOut, "Logs (")
	assertx.Contains(t, plainOut, colorizeNeutralText(jobID.String())+" ("+safeJobLogURL+")")
	assertx.Contains(t, plainOut, report.SpecID.String()+" (https://example.test/v1/migs/"+migID.String()+"/specs/latest)")
	assertx.Contains(t, plainOut, "acme/links:")
	assertx.NotContains(t, plainOut, "github.com/acme/links")
	assertx.NotContains(t, plainOut, "https://github.com/acme/links.git")
	assertx.Contains(t, plainOut, "Patch (https://example.test/v1/runs/"+runID.String()+"/diffs?")
	assertx.Contains(t, plainOut, "job-secret")
	assertx.Contains(t, plainOut, "patch-secret")
	assertx.Contains(t, plainOut, "auth_token")
	assertx.Contains(t, plainOut, "diff_id=abc")
	assertx.Contains(t, plainOut, "download=true")
	if strings.Contains(plainOut, "\x1b]8;;") {
		t.Fatalf("plain output unexpectedly contains OSC8 sequence: %q", plainOut)
	}

	linkedOut := renderText(t, report, TextRenderOptions{EnableOSC8: true, BaseURL: baseURL})
	assertx.Contains(t, linkedOut, "\x1b]8;;"+safeJobLogURL+"\x1b\\"+colorizeNeutralText(jobID.String())+"\x1b]8;;\x1b\\")
	assertx.Contains(t, linkedOut, "\x1b]8;;https://example.test/v1/migs/"+migID.String()+"/specs/latest")
	assertx.Contains(t, linkedOut, "\x1b]8;;https://github.com/acme/links.git\x1b\\acme/links\x1b]8;;\x1b\\")
	assertx.Contains(t, linkedOut, "\x1b]8;;https://example.test/v1/runs/"+runID.String()+"/diffs?")
	assertx.Contains(t, linkedOut, "job-secret")
	assertx.Contains(t, linkedOut, "patch-secret")
	assertx.Contains(t, linkedOut, "auth_token")
}

func TestSanitizeRenderedURLRemovesCredentials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "userinfo and credential query parameters",
			raw:  "https://oauth2:password@example.test/logs?auth_token=one&private-token=two&view=raw",
			want: "https://example.test/logs?auth_token=one&view=raw",
		},
		{
			name: "presigned credential parameters",
			raw:  "https://example.test/artifact?X-Amz-Credential=one&X-Amz-Signature=two&download=true",
			want: "https://example.test/artifact?download=true",
		},
		{
			name: "noncredential query parameters",
			raw:  "https://example.test/diffs?download=true&diff_id=abc",
			want: "https://example.test/diffs?diff_id=abc&download=true",
		},
		{
			name: "malformed url",
			raw:  "https://example.test/%zz",
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := sanitizeRenderedURL(tc.raw); got != tc.want {
				t.Fatalf("sanitizeRenderedURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRenderRunStatusReportTextIOPreviewModes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		report     RunStatusReport
		opts       TextRenderOptions
		contains   []string
		notContain []string
	}{
		{
			name: "running collapsed",
			report: func() RunStatusReport {
				jobID := domaintypes.NewJobID()
				job := RunJobEntry{
					JobID:      jobID,
					JobType:    "mig",
					JobImage:   "ghcr.io/acme/mig:1",
					Status:     domaintypes.JobStatusRunning,
					DurationMs: 1000,
				}
				return singleJobReport("io-collapsed", "Running", job)
			}(),
			opts: TextRenderOptions{
				EnableOSC8: false,
			},
			contains: []string{
				"STD[O]UT",
				"STD[E]RR",
				strings.Repeat("o", 68) + "...",
				"warning line" + "\n\n",
			},
			notContain: []string{"\n     first\n", "\n     warning line\n"},
		},
		{
			name: "running expanded",
			report: func() RunStatusReport {
				jobID := domaintypes.NewJobID()
				job := RunJobEntry{
					JobID:      jobID,
					JobType:    "mig",
					JobImage:   "ghcr.io/acme/mig:1",
					Status:     domaintypes.JobStatusRunning,
					DurationMs: 1000,
				}
				return singleJobReport("io-expanded", "Running", job)
			}(),
			opts: TextRenderOptions{
				EnableOSC8:   false,
				ExpandStdout: true,
				ExpandStderr: true,
			},
			contains: []string{
				"\n     12:00:21 two\n",
				"\n     12:00:21 " + strings.Repeat("z", 71) + "\n",
				"\n              " + strings.Repeat("z", 19) + "\n",
				"\n     12:00:21 tail\n",
				"err-one",
				"err-two",
			},
			notContain: []string{"STD[O]UT tail", "STD[E]RR err-two"},
		},
		{
			name: "failed hides preview",
			report: func() RunStatusReport {
				jobID := domaintypes.NewJobID()
				job := RunJobEntry{
					JobID:      jobID,
					JobType:    "post_gate",
					JobImage:   "ghcr.io/acme/post-gate:1",
					Status:     domaintypes.JobStatusFail,
					DurationMs: 2200,
				}
				return singleJobReport("io-failed", "Fail", job)
			}(),
			opts: TextRenderOptions{
				EnableOSC8:   false,
				ExpandStdout: false,
				ExpandStderr: false,
			},
			notContain: []string{
				"STD[O]UT",
				"STD[E]RR",
				"__preview_stdout_line_1__",
				"__preview_stdout_line_2__",
				"__preview_stdout_line_3__",
				"__preview_stderr_line_1__",
			},
		},
		{
			name: "success hides preview even when expand flags are set",
			report: func() RunStatusReport {
				jobID := domaintypes.NewJobID()
				job := RunJobEntry{
					JobID:      jobID,
					JobType:    "mig",
					JobImage:   "ghcr.io/acme/mig:1",
					Status:     domaintypes.JobStatusSuccess,
					DurationMs: 1200,
				}
				return singleJobReport("io-hidden", "Success", job)
			}(),
			opts: TextRenderOptions{
				EnableOSC8:   false,
				ExpandStdout: true,
				ExpandStderr: true,
			},
			notContain: []string{"STD[O]UT", "STD[E]RR", "should not render"},
		},
		{
			name: "running expanded collapses overly wrapped line",
			report: func() RunStatusReport {
				jobID := domaintypes.NewJobID()
				job := RunJobEntry{
					JobID:      jobID,
					JobType:    "mig",
					JobImage:   "ghcr.io/acme/mig:1",
					Status:     domaintypes.JobStatusRunning,
					DurationMs: 1000,
				}
				return singleJobReport("io-long-line", "Running", job)
			}(),
			opts: TextRenderOptions{
				EnableOSC8:   false,
				ExpandStdout: true,
				ExpandStderr: false,
			},
			contains: []string{
				"\n     12:00:21 " + strings.Repeat("a", 71) + "\n",
				"\n              " + strings.Repeat("b", 71) + "\n",
				"\n              " + strings.Repeat("c", 71) + "\n",
				"\n     ... +2 rows\n",
				"\n              " + strings.Repeat("f", 71) + "\n",
				"\n              " + strings.Repeat("g", 71) + "\n",
				"\n              " + strings.Repeat("h", 71) + "\n",
			},
			notContain: []string{
				"\n              " + strings.Repeat("d", 71) + "\n",
				"\n              " + strings.Repeat("e", 71) + "\n",
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := tc.opts
			jobID := tc.report.Repos[0].Jobs[0].JobID
			switch tc.name {
			case "running expanded":
				opts.JobIOPreviews = map[domaintypes.JobID]RunJobIOPreview{
					jobID: previewFixture([]string{"one", "two", strings.Repeat("z", 90), "tail"}, []string{"err-one", "err-two"}),
				}
			case "failed hides preview":
				opts.JobIOPreviews = map[domaintypes.JobID]RunJobIOPreview{
					jobID: previewFixture([]string{
						"__preview_stdout_line_1__",
						"__preview_stdout_line_2__",
						"__preview_stdout_line_3__",
					}, []string{"__preview_stderr_line_1__"}),
				}
			case "success hides preview even when expand flags are set":
				opts.JobIOPreviews = map[domaintypes.JobID]RunJobIOPreview{
					jobID: previewFixture([]string{"should not render"}, []string{"should not render"}),
				}
			case "running collapsed":
				opts.JobIOPreviews = map[domaintypes.JobID]RunJobIOPreview{
					jobID: previewFixture([]string{"first", strings.Repeat("o", 95)}, []string{"warning line"}),
				}
			case "running expanded collapses overly wrapped line":
				opts.JobIOPreviews = map[domaintypes.JobID]RunJobIOPreview{
					jobID: previewFixture([]string{
						strings.Repeat("a", 71) +
							strings.Repeat("b", 71) +
							strings.Repeat("c", 71) +
							strings.Repeat("d", 71) +
							strings.Repeat("e", 71) +
							strings.Repeat("f", 71) +
							strings.Repeat("g", 71) +
							strings.Repeat("h", 71),
					}, []string{"warning line"}),
				}
			}

			out := renderText(t, tc.report, opts)
			for _, needle := range tc.contains {
				assertx.Contains(t, out, needle)
			}
			for _, needle := range tc.notContain {
				assertx.NotContains(t, out, needle)
			}
		})
	}
}

func TestRenderRunStatusReportTextSpinnerFrameAndLiveDuration(t *testing.T) {
	t.Parallel()

	runID := domaintypes.NewRunID()
	repoID := domaintypes.NewRepoID()
	jobID := domaintypes.NewJobID()
	startedAt := time.Date(2026, time.February, 26, 10, 0, 0, 0, time.UTC)

	report := RunStatusReport{
		RunID:   runID,
		MigID:   domaintypes.NewMigID(),
		MigName: "live-run",
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:  repoID,
				RepoURL: "https://github.com/acme/live.git",
				BaseRef: "main",
				Status:  "Running",
				Attempt: 1,
				Jobs: []RunJobEntry{
					{
						JobID:      jobID,
						JobType:    "mig",
						JobImage:   "ghcr.io/acme/mig:live",
						Status:     "Running",
						StartedAt:  &startedAt,
						DurationMs: 0,
					},
				},
			},
		},
	}

	now := time.Date(2026, time.February, 26, 10, 0, 5, 0, time.UTC)

	tests := []struct {
		name  string
		frame int
		glyph string
	}{
		{"frame 0", 0, "⣾"},
		{"frame 1", 1, "⣷"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := renderText(t, report, TextRenderOptions{
				EnableOSC8:    false,
				SpinnerFrame:  tc.frame,
				LiveDurations: true,
				Now:           now,
			})
			assertx.Contains(t, out, tc.glyph)
			assertx.Contains(t, out, "5.0s")
		})
	}
}

func TestRenderRunStatusSnapshotText_NormalizesFollowOnlyOptions(t *testing.T) {
	t.Parallel()

	runningJobID := domaintypes.NewJobID()
	doneJobID := domaintypes.NewJobID()
	report := RunStatusReport{
		RunID:   domaintypes.NewRunID(),
		MigID:   domaintypes.NewMigID(),
		MigName: "status-snapshot",
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:  domaintypes.NewRepoID(),
				RepoURL: "https://github.com/acme/running.git",
				BaseRef: "main",
				Status:  domaintypes.RunStatusRunning,
				Jobs: []RunJobEntry{
					{
						JobID:   runningJobID,
						JobType: "mig",
						Status:  domaintypes.JobStatusRunning,
					},
				},
			},
			{
				RepoID:  domaintypes.NewRepoID(),
				RepoURL: "https://github.com/acme/done.git",
				BaseRef: "main",
				Status:  domaintypes.RunStatusSuccess,
				Jobs: []RunJobEntry{
					{
						JobID:   doneJobID,
						JobType: "mig",
						Status:  domaintypes.JobStatusSuccess,
					},
				},
			},
		},
	}

	var out bytes.Buffer
	err := RenderRunStatusSnapshotText(&out, report, TextRenderOptions{
		FilterRunningRepos: true,
		EmptyReposLine:     "No repos with in-progress jobs.",
		LiveDurations:      true,
		SpinnerFrame:       4,
		JobIOPreviews: map[domaintypes.JobID]RunJobIOPreview{
			runningJobID: previewFixture([]string{"preview"}, nil),
		},
		ExpandStdout: true,
		ExpandStderr: true,
	})
	if err != nil {
		t.Fatalf("RenderRunStatusSnapshotText error: %v", err)
	}

	rendered := out.String()
	assertx.NotContains(t, rendered, "   Repos:")
	assertx.Contains(t, rendered, "acme/running")
	assertx.Contains(t, rendered, doneJobID.String())
	assertx.NotContains(t, rendered, "No repos with in-progress jobs.")
	assertx.NotContains(t, rendered, "preview")
}

func TestRenderRunStatusReportTextCreatedJobDurationKeepsStepAdjacent(t *testing.T) {
	t.Parallel()

	report := RunStatusReport{
		RunID:   domaintypes.NewRunID(),
		MigID:   domaintypes.NewMigID(),
		MigName: "duration-placeholder",
		SpecID:  domaintypes.NewSpecID(),
		Repos: []RunEntry{
			{
				RepoID:  domaintypes.NewRepoID(),
				RepoURL: "https://github.com/acme/duration-placeholder.git",
				BaseRef: "main",
				Status:  "Running",
				Attempt: 1,
				Jobs: []RunJobEntry{
					{
						JobID:      domaintypes.NewJobID(),
						JobType:    "mig",
						JobImage:   "ghcr.io/acme/mig:1",
						Status:     "Running",
						DurationMs: 295400,
					},
					{
						JobID:      domaintypes.NewJobID(),
						JobType:    "post_gate",
						Status:     "Created",
						DurationMs: 0,
					},
				},
			},
		},
	}

	out := stripCSI(renderText(t, report, TextRenderOptions{EnableOSC8: false}))
	assertx.Contains(t, out, "-  post_gate")
	assertx.NotContains(t, out, "-          post_gate")
}

func previewFixture(stdout, stderr []string) RunJobIOPreview {
	var p RunJobIOPreview
	var f logs.Formatter
	for name, lines := range map[string][]string{"stdout": stdout, "stderr": stderr} {
		for _, line := range lines {
			p.apply(f.Apply(logstream.LogRecord{Timestamp: "2026-12-09T12:00:21Z", Stream: name, Line: line}, true))
		}
	}
	return p
}

// Detail-only migration output preserves the latest summary in its effective stream.
func TestPreviewSeparatesMigrationSummaryAndDetails(t *testing.T) {
	var p RunJobIOPreview
	var f logs.Formatter
	p.apply(f.Apply(logstream.LogRecord{Stream: "stdout", Line: `{"kind":"step_output","at":"2026-12-09T12:00:21Z","step":{"flow":"@switch:main:1:0","index":0,"type":"codex"},"stream":"stderr","execution_label":"seq-000007-a01","summary":"**Analyzing gaps**","detail":"first detail"}`}, true))
	for _, text := range []string{"second", "third", "fourth"} {
		p.apply(f.Apply(logstream.LogRecord{Stream: "stdout", Line: `{"kind":"step_output","step":{"type":"codex"},"stream":"stderr","detail":"` + text + `"}`}, true))
	}
	collapsed := ansi.Strip(strings.Join(renderStreamPreviewLines(p, false, false), "\n"))
	if !strings.Contains(collapsed, "STD[O]UT (none yet)") || !strings.Contains(collapsed, "STD[E]RR 12:00:21 @switch:main:1:0[0] codex seq-000007-a01 Analyzing gaps") {
		t.Fatalf("collapsed preview: %q", collapsed)
	}
	expanded := ansi.Strip(strings.Join(renderStreamPreviewLines(p, false, true), "\n"))
	for _, detail := range []string{"second", "third", "fourth"} {
		if !strings.Contains(expanded, detail) {
			t.Fatalf("missing %s: %q", detail, expanded)
		}
	}
	if strings.Contains(expanded, "first detail") || strings.Contains(expanded, "Analyzing gaps") {
		t.Fatalf("expanded preview: %q", expanded)
	}
}

// Seven display rows fit without a cut.
func TestPreviewPreservesSevenRows(t *testing.T) {
	p := previewFixture([]string{strings.Repeat("x", 71*7)}, nil)
	expanded := strings.Join(renderStreamPreviewLines(p, true, false), "\n")
	if strings.Contains(expanded, "... +") || strings.Count(expanded, strings.Repeat("x", 71)) != 7 {
		t.Fatalf("expanded preview: %q", expanded)
	}
}

// A summaryless completion replaces its start and restores the preceding summary.
func TestPreviewCompletedCommandReplacesStartedItem(t *testing.T) {
	var preview RunJobIOPreview
	var f logs.Formatter
	add := func(line string) {
		preview.apply(f.Apply(logstream.LogRecord{Stream: "stdout", Line: line}, true))
	}
	add("baseline")
	add(`{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"stream":"stdout","summary":"temporary","detail":{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"make","status":"in_progress"}}}`)
	before := preview
	add(`{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"stream":"stdout","detail":{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"make","aggregated_output":"build succeeded"}}}`)
	collapsed := ansi.Strip(strings.Join(renderStreamPreviewLines(preview, false, false), "\n"))
	if strings.Contains(collapsed, "temporary") || !strings.Contains(collapsed, "baseline") {
		t.Fatalf("collapsed: %q", collapsed)
	}
	expanded := ansi.Strip(strings.Join(renderStreamPreviewLines(preview, true, false), "\n"))
	if strings.Contains(expanded, "in_progress") || strings.Contains(expanded, "item.completed") || strings.Count(expanded, "command_execution") != 1 || !strings.Contains(expanded, "build succeeded") {
		t.Fatalf("expanded: %q", expanded)
	}
	if !strings.Contains(ansi.Strip(strings.Join(renderStreamPreviewLines(before, false, false), "\n")), "temporary") {
		t.Fatal("previous preview was modified")
	}
}

// Earlier output returns to the expanded preview when a multipart item becomes one entry.
func TestPreviewCompletedFragmentsRetainPreviousDetails(t *testing.T) {
	var preview RunJobIOPreview
	var f logs.Formatter
	add := func(line string) {
		preview.apply(f.Apply(logstream.LogRecord{Stream: "stdout", Line: line}, true))
	}
	add("first output")
	add("second output")
	parts := []string{`{"type":"item.completed",`, `"item":{"type":"command_execution",`, `"command":"make",`, `"aggregated_output":"build succeeded"}}`}
	for i, part := range parts {
		numParts := 0
		if i+1 == len(parts) {
			numParts = len(parts)
		}
		b, err := json.Marshal(part)
		if err != nil {
			t.Fatal(err)
		}
		add(fmt.Sprintf(`{"kind":"step_output","step":{"flow":"main","index":1,"type":"codex"},"stream":"stdout","part":%d,"parts":%d,"detail":%s}`, i+1, numParts, b))
	}
	got := ansi.Strip(strings.Join(renderStreamPreviewLines(preview, true, false), "\n"))
	for _, want := range []string{"first output", "second output", "build succeeded"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s: %q", want, got)
		}
	}
	if strings.Contains(got, "item.completed") {
		t.Fatalf("fragments remain: %q", got)
	}
}

// The expanded preview counts the file-change header and each rendered change row.
func TestFileChangePreviewRowCut(t *testing.T) {
	var changes []string
	for i := 1; i <= 7; i++ {
		changes = append(changes, fmt.Sprintf(`{"kind":"add","path":"/workspace/f%d"}`, i))
	}
	line := `{"kind":"step_output","step":{"type":"codex"},"detail":{"type":"item.completed","item":{"type":"file_change","changes":[` + strings.Join(changes, ",") + `]}}}`
	p := previewFixture([]string{line}, nil)
	got := ansi.Strip(strings.Join(renderStreamPreviewLines(p, true, false), "\n"))
	want := "file_change\n              A ./f1\n              A ./f2\n     ... +2 rows\n              A ./f5\n              A ./f6\n              A ./f7"
	if !strings.Contains(got, want) {
		t.Fatalf("expanded preview: %q", got)
	}
}
