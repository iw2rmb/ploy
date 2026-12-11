package runs

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iw2rmb/ploy/internal/cli/logs"
	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
)

// TextRenderOptions controls optional features for the text report renderer.
type TextRenderOptions struct {
	EnableOSC8         bool
	BaseURL            *url.URL
	SpinnerFrame       int
	LiveDurations      bool
	Now                time.Time
	JobIOPreviews      map[domaintypes.JobID]RunJobIOPreview
	ExpandStdout       bool
	ExpandStderr       bool
	FilterRunningRepos bool
	EmptyReposLine     string
	SpecDisplayName    string
}

// RunJobIOPreview contains bounded stdout/stderr previews for a single job.
type RunJobIOPreview struct {
	stdout streamPreview
	stderr streamPreview
}

const previewDepth = 3

type streamPreview struct {
	summaries []*logs.Entry
	details   []*logs.Entry
}

// Retain three permanent and three provisional entries so a completed item can
// replace many fragments without evicting the preceding permanent entries.
func previewTail(entries []*logs.Entry, update logs.Update, next *logs.Entry) []*logs.Entry {
	if next == nil && !update.HasRemovals() {
		return entries
	}
	tail := slices.Clone(entries)
	if update.HasRemovals() {
		tail = slices.DeleteFunc(tail, update.Removes)
	}
	if next == nil {
		return tail
	}
	count := 0
	for i := len(tail) - 1; i >= 0; i-- {
		if tail[i].Replaceable() == next.Replaceable() {
			count++
			if count == previewDepth {
				tail = slices.Delete(tail, i, i+1)
				break
			}
		}
	}
	return append(tail, next)
}

func (p *RunJobIOPreview) apply(update logs.Update) {
	target := &p.stdout
	if normalizeStatus(update.Detail.Stream) == "stderr" {
		target = &p.stderr
	}
	for _, stream := range []*streamPreview{&p.stdout, &p.stderr} {
		var summary, detail *logs.Entry
		if stream == target {
			summary, detail = update.Summary, &update.Detail
		}
		if summary != nil && !summary.Replaceable() {
			stream.summaries = nil
		}
		stream.summaries = previewTail(stream.summaries, update, summary)
		stream.details = previewTail(stream.details, update, detail)
	}
}

// RenderRunStatusReportText renders a one-shot, follow-style run snapshot.
func RenderRunStatusReportText(w io.Writer, report RunStatusReport, opts TextRenderOptions) error {
	if w == nil {
		return fmt.Errorf("run status report text: output writer required")
	}

	_, _ = io.WriteString(w, FormatRunStatusReportText(report, opts))
	return nil
}

// RenderRunStatusSnapshotText renders a static status snapshot using the same
// output shape as `ploy run status`.
func RenderRunStatusSnapshotText(w io.Writer, report RunStatusReport, opts TextRenderOptions) error {
	opts.SpinnerFrame = 0
	opts.LiveDurations = false
	opts.Now = time.Time{}
	opts.JobIOPreviews = nil
	opts.ExpandStdout = false
	opts.ExpandStderr = false
	opts.FilterRunningRepos = false
	opts.EmptyReposLine = ""
	return RenderRunStatusReportText(w, report, opts)
}

func FormatRunStatusReportText(report RunStatusReport, opts TextRenderOptions) string {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	repos := report.Repos
	if opts.FilterRunningRepos {
		repos = filterRunningRepos(report.Repos)
	}
	emptyReposLine := strings.TrimSpace(opts.EmptyReposLine)
	if emptyReposLine == "" {
		emptyReposLine = "No repos found in this run."
	}
	headerRepo := firstRunRepo(report.Repos)

	headerLines := []string{
		"",
		fmt.Sprintf("   Run:   %s", valueOrDash(report.RunID.String())),
		fmt.Sprintf("   Repo:  %s", renderRepoHeaderValue(headerRepo, opts)),
		fmt.Sprintf("   Spec:  %s", renderOptionalLink(renderSpecHeaderValue(report, opts), buildSpecDownloadURL(report, opts.BaseURL), opts.EnableOSC8)),
	}

	if headerRepo.BuildDir != "" {
		headerLines = append(headerLines, fmt.Sprintf("   Build directory: %s", headerRepo.BuildDir))
	}

	if len(repos) == 0 {
		if waiting := waitingRunCount(report); opts.FilterRunningRepos && waiting > 0 {
			emptyReposLine = fmt.Sprintf("   Waiting for %d run(s) to finish.", waiting)
		} else {
			headerLines = append(headerLines, fmt.Sprintf("   Node:  %s", colorizeNeutralText(repoNodeID(headerRepo))))
		}
		headerLines = append(headerLines, "")
		block := strings.Join(append(headerLines, emptyReposLine), "\n")
		rendered := lipgloss.NewStyle().Render(block) + "\n"
		return rendered
	}

	frame := FollowFrame{
		Repos: make([]FollowRepoFrame, 0, len(repos)),
	}

	for _, repo := range repos {
		repoFrame := FollowRepoFrame{
			HeaderLine: "",
		}

		if len(repo.Jobs) == 0 {
			repoFrame.EmptyLine = "  Jobs: none"
			frame.Repos = append(frame.Repos, repoFrame)
			continue
		}

		repoFrame.Columns = nil
		repoFrame.Rows = make([]FollowStepRow, 0, len(repo.Jobs))
		repoErrorOwnerIdx := lastFailedOrCrashedJobIndex(repo.Jobs)
		for _, job := range repo.Jobs {
			jobIdx := len(repoFrame.Rows)
			state := ColoredStatusGlyph(job.Status.String(), opts.SpinnerFrame)
			step := renderStepName(job.DisplayName, job.JobType.String())
			jobIDLabel := valueOrDash(job.JobID.String())
			if jobIDLabel != "-" {
				jobIDLabel = colorizeNeutralText(jobIDLabel)
			}
			jobIDCell := renderOptionalLink(jobIDLabel, job.JobLogURL, opts.EnableOSC8)
			duration := FormatDurationForStatus(job.Status.String(), job.DurationMs, job.StartedAt, job.FinishedAt, now)
			if !opts.LiveDurations && !isTerminalJobStatus(job.Status.String()) {
				duration = FormatDurationCompact(job.DurationMs)
			}
			durationCell := fmt.Sprintf("%8s", duration)

			repoFrame.Rows = append(repoFrame.Rows, FollowStepRow{
				Cells: []string{
					state,
					durationCell,
					step,
					jobIDCell,
					renderOutcome(job.Outcome, opts),
				},
				ExitOneLiner: renderExitOneLiner(job, repo.LastError, jobIdx == repoErrorOwnerIdx),
				DetailLines:  renderJobIOPreviewLines(job, opts),
			})
		}
		frame.Repos = append(frame.Repos, repoFrame)
	}

	frameText := RenderFollowFrameText(frame)

	var out strings.Builder
	headerLines = append(headerLines, fmt.Sprintf("   Node:  %s", colorizeNeutralText(repoNodeID(headerRepo))), "")
	for _, line := range headerLines {
		out.WriteString(line)
		out.WriteByte('\n')
	}
	out.WriteString(frameText)

	return lipgloss.NewStyle().Render(out.String())
}

func renderLink(label, rawURL string, enableOSC8 bool) string {
	safeURL := sanitizeRenderedURL(rawURL)
	if safeURL == "" {
		return "-"
	}
	if !enableOSC8 {
		return fmt.Sprintf("%s (%s)", label, safeURL)
	}
	return "\x1b]8;;" + safeURL + "\x1b\\" + label + "\x1b]8;;\x1b\\"
}

func renderOptionalLink(label, rawURL string, enableOSC8 bool) string {
	if strings.TrimSpace(rawURL) == "" {
		return label
	}
	linked := renderLink(label, rawURL, enableOSC8)
	if linked == "-" {
		return label
	}
	return linked
}

func renderOptionalOSC8Link(label, rawURL string, enableOSC8 bool) string {
	if strings.TrimSpace(rawURL) == "" || !enableOSC8 {
		return label
	}
	return renderLink(label, rawURL, true)
}

func renderOutcome(outcome []RunJobOutcome, opts TextRenderOptions) string {
	links := make([]string, 0, len(outcome))
	for _, item := range outcome {
		links = append(links, renderLink(item.Label, item.URL, opts.EnableOSC8))
	}
	if len(links) == 0 {
		return "-"
	}
	return strings.Join(links, " | ")
}

func sanitizeRenderedURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	parsed.User = nil
	query := parsed.Query()
	for key := range query {
		if key != "auth_token" && isCredentialQueryKey(key) {
			query.Del(key)
		}
	}
	parsed.RawQuery = query.Encode()
	parsed.ForceQuery = false
	return parsed.String()
}

func isCredentialQueryKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.NewReplacer("-", "_", ".", "_").Replace(normalized)
	switch normalized {
	case "token", "password", "signature", "sig", "x_amz_credential":
		return true
	}
	return strings.HasSuffix(normalized, "_token") ||
		strings.HasSuffix(normalized, "_credential") ||
		strings.HasSuffix(normalized, "_signature")
}

func renderStepName(displayName string, jobType string) string {
	return lipgloss.NewStyle().Bold(true).Render(FormatStepName(displayName, jobType))
}

func FormatStepName(displayName string, jobType string) string {
	step := strings.TrimSpace(displayName)
	if step == "" {
		step = normalizeStatus(jobType)
	}
	if step == "" {
		step = "-"
	}
	return step
}

func firstRunRepo(repos []RunEntry) RunEntry {
	if len(repos) == 0 {
		return RunEntry{}
	}
	return repos[0]
}

func renderRepoHeaderValue(repo RunEntry, opts TextRenderOptions) string {
	repoLabel := renderOptionalOSC8Link(renderRepoPathLabel(repo), sanitizeRenderedURL(repo.RepoURL), opts.EnableOSC8)
	shortSHA := formatShortSHA(strings.TrimSpace(repo.SourceCommitSHA))
	if repoLabel == "-" && shortSHA == "-" {
		return "-"
	}

	return fmt.Sprintf("%s:%s", repoLabel, colorizeNeutralText(shortSHA))
}

func renderSpecHeaderValue(report RunStatusReport, opts TextRenderOptions) string {
	if displayName := strings.TrimSpace(opts.SpecDisplayName); displayName != "" {
		return displayName
	}
	return valueOrDash(report.SpecID.String())
}

func renderRepoPathLabel(repo RunEntry) string {
	label := strings.TrimSpace(repo.RepoURL)
	if label != "" {
		label = domaintypes.NormalizeRepoURLSchemless(label)
		label = strings.TrimSuffix(label, ".git")
		if slash := strings.Index(label, "/"); slash >= 0 && slash+1 < len(label) {
			label = label[slash+1:]
		}
	}
	if label == "" {
		label = repo.RepoID.String()
	}
	return valueOrDash(label)
}

func repoNodeID(repo RunEntry) string {
	for _, job := range repo.Jobs {
		nodeID := FormatNodeID(job.NodeID)
		if nodeID != "-" {
			return nodeID
		}
	}
	return "-"
}

func formatShortSHA(raw string) string {
	if len(raw) != 40 {
		return "-"
	}
	for _, r := range raw {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return "-"
		}
	}
	return raw[:8]
}

func renderExitOneLiner(job RunJobEntry, repoLastError *string, useRepoLastError bool) string {
	if !isFailedOrCrashedStatus(job.Status.String()) {
		return ""
	}

	msg := strings.Join(strings.Fields(strings.TrimSpace(job.BugSummary)), " ")
	if isGateJobType(job.JobType.String()) {
		if !useRepoLastError {
			return ""
		}
		msg = FormatErrorOneLiner(repoLastError)
		if msg == "" {
			return ""
		}
		return renderWrappedExitOneLiner(renderExitCode(job.ExitCode), msg, true)
	}
	if msg == "" && useRepoLastError {
		msg = FormatErrorOneLiner(repoLastError)
	}
	if msg == "" {
		msg = normalizeStatus(job.Status.String())
	}

	return renderWrappedExitOneLiner(renderExitCode(job.ExitCode), msg, true)
}

func lastFailedOrCrashedJobIndex(jobs []RunJobEntry) int {
	ownerIdx := -1
	for i := range jobs {
		if isFailedOrCrashedStatus(jobs[i].Status.String()) {
			ownerIdx = i
		}
	}
	return ownerIdx
}

func renderJobIOPreviewLines(job RunJobEntry, opts TextRenderOptions) []string {
	status := normalizeStatus(job.Status.String())
	if status != "running" && status != "started" {
		return nil
	}

	preview := RunJobIOPreview{}
	if opts.JobIOPreviews != nil {
		if got, ok := opts.JobIOPreviews[job.JobID]; ok {
			preview = got
		}
	}

	expandStdout := opts.ExpandStdout
	expandStderr := opts.ExpandStderr
	return renderStreamPreviewLines(preview, expandStdout, expandStderr)
}

func filterRunningRepos(repos []RunEntry) []RunEntry {
	filtered := make([]RunEntry, 0, len(repos))
	for _, repo := range repos {
		if repoHasRunningJob(repo) {
			filtered = append(filtered, repo)
		}
	}
	return filtered
}

func repoHasRunningJob(repo RunEntry) bool {
	for _, job := range repo.Jobs {
		if isRunningStatus(job.Status.String()) {
			return true
		}
	}
	return false
}

func waitingRunCount(report RunStatusReport) int {
	if report.WaitingRuns > 0 {
		return report.WaitingRuns
	}

	count := 0
	for _, repo := range report.Repos {
		if runIsWaiting(repo) {
			count++
		}
	}
	return count
}

func runIsWaiting(repo RunEntry) bool {
	switch normalizeStatus(repo.Status.String()) {
	case "queued", "pending":
		return true
	case "success", "succeeded", "finished", "completed", "fail", "failed", "crash", "crashed", "error", "cancelled", "canceled":
		return false
	}
	for _, job := range repo.Jobs {
		switch normalizeStatus(job.Status.String()) {
		case "created", "queued", "pending":
			return true
		}
	}
	return false
}

func renderStreamPreviewLines(preview RunJobIOPreview, expandStdout, expandStderr bool) []string {
	const width = 80
	lines := []string{""}
	appendStream := func(label string, stream streamPreview, expanded bool) {
		header := "    " + colorizeNeutralText(label)
		if !expanded {
			summary := "(none yet)"
			if n := len(stream.summaries); n > 0 {
				rows := stream.summaries[n-1].Render(width)
				summary = rows[0]
				if len(rows) > 1 {
					summary = ansi.Truncate(summary+"...", width, "...")
				}
			}
			lines = append(lines, header+" "+summary)
			return
		}
		lines = append(lines, header, "")
		if len(stream.details) == 0 {
			lines = append(lines, "     (none yet)")
		}
		for _, entry := range stream.details[max(0, len(stream.details)-previewDepth):] {
			for _, row := range collapsedWrappedPreviewRows(entry.Render(width)) {
				lines = append(lines, "     "+row)
			}
		}
		lines = append(lines, "")
	}
	appendStream("STD[O]UT", preview.stdout, expandStdout)
	appendStream("STD[E]RR", preview.stderr, expandStderr)
	if !expandStderr {
		lines = append(lines, "")
	}
	return lines
}

func collapsedWrappedPreviewRows(rows []string) []string {
	const maxRowsBeforeCollapse = 7
	if len(rows) <= maxRowsBeforeCollapse {
		return rows
	}
	hidden := len(rows) - 6
	out := make([]string, 0, 7)
	out = append(out, rows[:3]...)
	out = append(out, fmt.Sprintf("... +%d rows", hidden))
	out = append(out, rows[len(rows)-3:]...)
	return out
}

func wrapRunesFixed(value string, width int) []string {
	if width <= 0 {
		return []string{value}
	}
	runes := []rune(value)
	if len(runes) == 0 {
		return []string{""}
	}
	lines := make([]string, 0, (len(runes)+width-1)/width)
	for len(runes) > 0 {
		chunk := width
		if len(runes) < width {
			chunk = len(runes)
		}
		lines = append(lines, string(runes[:chunk]))
		runes = runes[chunk:]
	}
	return lines
}

func renderWrappedExitOneLiner(exitCode, content string, colorizeContent bool) string {
	const wrapWidth = 100

	if exitCode == "0" {
		return ""
	}
	content = strings.Join(strings.Fields(strings.TrimSpace(content)), " ")
	if content == "" {
		return ""
	}
	prefix := "└  Exit " + exitCode + ": "
	indent := strings.Repeat(" ", len(prefix))
	wrapped := wrapRunesFixed(content, wrapWidth)
	lines := make([]string, 0, len(wrapped))
	for i, line := range wrapped {
		if colorizeContent {
			line = colorizeErrorText(line)
		}
		if i == 0 {
			lines = append(lines, prefix+line)
			continue
		}
		lines = append(lines, indent+line)
	}
	return strings.Join(lines, "\n")
}

func isGateJobType(jobType string) bool {
	switch normalizeStatus(jobType) {
	case "pre_gate", "post_gate":
		return true
	default:
		return false
	}
}

func renderExitCode(exitCode *int32) string {
	if exitCode == nil {
		return "?"
	}
	return strconv.FormatInt(int64(*exitCode), 10)
}

func buildSpecDownloadURL(report RunStatusReport, baseURL *url.URL) string {
	if baseURL == nil || report.MigID.IsZero() {
		return ""
	}
	return baseURL.JoinPath("v1", "migs", report.MigID.String(), "specs", "latest").String()
}

func valueOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
