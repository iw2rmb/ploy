# Runs And Waves

`ploy run` submits one repository execution. A run is the execution boundary:
jobs, logs, diffs, artifacts, snapshots, apply, pull, status, and cancellation
are addressed by `run_id`.

A `wave` groups one launch. Single-repo submit creates one wave with one run.
Mig launches create one wave with one run per selected repo.

## Submit

```bash
ploy run <spec-path>|<named-spec> [<repo-path>|<namespace/repo[:ref]>] [--build-dir <path>] [--apply] [--pull[=path]] [--build-gate-forced <lang>@<release>[/<tool>]] [--gitlab-token-env ENV_NAME|--gitlab-token-prompt]
ploy mig run <mig-id|name> [<namespace/repo[:ref]> ... | --failed] [--follow] [--json] [--gitlab-token-env ENV_NAME|--gitlab-token-prompt]
```

Remote selectors accept a branch, tag, full commit SHA, or unique short SHA (4–39 hexadecimal digits).

```sh
ploy run ./spec.yaml team/repo:feature/login
ploy run ./spec.yaml team/repo:d72ec8f
```

The server pins the commit at submission. It matches an exact branch first, then an exact tag, then a short SHA.
For a short SHA in a private repository, the GitLab token needs access to the Commits API, such as the `read_api` scope.

- `--build-dir <path>` selects a build directory relative to the checkout. Use `.` for the checkout root.
  For a migration wave, set the directory with `ploy mig repo add ... --build-dir <path>` or the optional CSV column `build_dir`.
  Ploy copies the membership setting into each new run.
  With automatic selection, Ploy uses the checkout root when it recognizes a root build.
  Otherwise it selects the single nested Gradle settings directory, or the checkout root when none exists.
  Multiple candidates require an explicit directory. The run retains the selected directory across restarts.
- `ploy run` prints `run_id` and `mig_id`.
- `--gitlab-token-env ENV_NAME` reads a run-scoped ephemeral GitLab token from
  the named environment variable. `--gitlab-token-prompt` prompts for the token.
  The flags are mutually exclusive. The server stores only a SHA-256 marker in
  run metadata and keeps the token in memory while the run or wave is active.
  Ephemeral GitLab tokens require a configured GitLab domain and are accepted
  only for HTTPS repos on that host.
- `POST /v1/runs` returns `wave_id`, `run_id`, `mig_id`, and `spec_id`.
- Named-spec submissions pass `spec_selector`. The server refreshes the
  configured Git repositories, compiles the selected YAML, and stores an
  immutable spec snapshot with its repository URL, YAML path, and full source
  SHA. Local file and directory submissions remain client-compiled.
- `ploy run ... --env:<step> KEY=VALUE` overrides `steps[].envs` for exactly
  one step named `<step>`. The flag is repeatable, values may be empty, and
  later values win for the same step/key. For named specs, the CLI sends the
  ordered overrides to the server. The server applies them after spec
  composition and before it expands the remaining environment placeholders.
  An override therefore replaces the selected source value before that source
  value can cause an unresolved-placeholder error.
- Named-spec compilation can read only the server process variables named by
  `PLOY_NAMED_SPECS_ENVS_ALLOWLIST`. The server stores expanded values in the
  immutable canonical spec snapshot. See [Environment variables](envs/README.md#server-control-plane)
  for configuration and security constraints.
- `ploy run ... --build-gate-forced <lang>@<release>[/<tool>]` overrides both
  `build_gate.pre.stack` and `build_gate.post.stack` with `mode: forced`.
  Use `--build-gate-forced-pre` or `--build-gate-forced-post` to override one
  phase. The global flag cannot be combined with phase-specific flags. These
  overrides create missing `build_gate`, `pre`, or `post` objects, preserve
  `build_gate.images`, and set `build_gate.disabled: false`. For named specs,
  the server applies the structured phase overrides after compilation.
- `ploy mig run` prints `wave_id`; `--json` prints `wave_id`, `mig_id`,
  `spec_id`, and `run_count`.
- Remote selector expansion is server-owned through `POST /v1/repos/resolve`.
- `ploy mig run` resolves positional repo selectors to repo identity for
  explicit selection; the run source ref still comes from the mig repo's stored
  `base_ref`.
- Mig wave creation uses `POST /v1/migs/{mig_id}/waves`.

## Inspect And Control

```bash
ploy run ls [--all] [--limit N] [--offset N]
ploy run status <run-id> [--json|--follow]
ploy run sbom {pre|post|diff} <run-id>
ploy run cancel <run-id>
ploy run restart <run-id> [--from-failed] [--gitlab-token-env ENV_NAME|--gitlab-token-prompt]
ploy wave status <wave-id> [--follow]
ploy wave runs <wave-id>
ploy wave cancel <wave-id>
ploy job status <job-id>
ploy job log <job-id>
```

Text and terminal status output can include browser links. These links never
include bearer tokens or other URL credentials. The browser must have its own
authenticated session.

`ploy run ls` shows `ID STATUS SPEC REPO`. Without `--all`, the server filters
to the authenticated token username, falling back to the CLI user's `$USER`
when the token has no username. Named specs render as
`domain/namespace/repo:spec-name`; anonymous specs render as `spec_id`.

Run-scoped API surfaces:

- `GET /v1/runs/{run_id}`
- `GET /v1/runs/{run_id}/status`
- `POST /v1/runs/{run_id}/cancel`
- `POST /v1/runs/{run_id}/restart`
- `POST /v1/runs/{run_id}/pull`
- `GET /v1/runs/{run_id}/jobs`
- `GET /v1/runs/{run_id}/diffs`
- `GET /v1/runs/{run_id}/logs`
- `GET /v1/runs/{run_id}/artifacts`
- `GET /v1/runs/{run_id}/snapshot`
- `GET /v1/runs/{run_id}/sbom/{pre|post|diff}`

`ploy wave status` and `ploy wave cancel` print the full wave JSON summary.
`ploy wave status --follow` prints each summary until the wave is `Finished`
or `Cancelled`. Both terminal states are successful observations.

`ploy mig run --follow` prints `wave <id> <status>` for each summary.
`Finished` ends the command successfully even when some child runs failed.
`Cancelled` returns an error. Both follow commands fetch immediately, then poll
once per second. Request, response, and caller cancellation errors stop polling.

For `ploy mig run --follow`, `--cap <duration>` stops watching after the local
deadline and returns success. With `--cancel-on-cap`, the command also requests
wave cancellation and returns success only if that request succeeds. Caller
cancellation or a caller deadline returns an error and does not cancel the wave.

Wave-scoped API surfaces:

- `POST /v1/migs/{mig_id}/waves`
- `GET /v1/waves/{wave_id}`
- `GET /v1/waves/{wave_id}/runs`
- `POST /v1/waves/{wave_id}/cancel`

Job-scoped API surfaces:

- `GET /v1/jobs/{job_id}/status`
- `GET /v1/jobs/{job_id}/logs`
- `GET /v1/jobs/{job_id}/sbom` — full SPDX JSON for either gate.
- `GET /v1/jobs/{job_id}/cves` — original Grype JSON for either gate.
- `GET /v1/jobs/{job_id}/sbom-diff` — dependency changes for a post-gate.

Gate jobs publish `/out/sbom.spdx.json` and `/out/grype.json` as named `sbom`
and `cves` artifact bundles before terminal status. This contract is independent
of the stack. Available files are also published when a gate fails. Downloads
return JSON attachments, with a 64 MiB uncompressed limit. Missing reports return
404; an empty report or zero-change diff is a valid result.

The job diff uses the pre-gate from the requested job's run, repository, and
attempt. It returns `job_id`, `baseline_job_id`, and `packages`. Each change
identifies the module directory in `module_id`. The root module uses `.`.
If either gate has packages without module attribution, the diff compares
package versions across the repository and omits `module_id`. A retry cannot expose reports uploaded before
its new execution started. Historical bundles remain available through artifact APIs.

`ploy run ... --follow` and `ploy run status <run-id> [--follow]` display steps
as status, duration, step, job ID, and Outcome. The image column is omitted.
Pre-gates show `SBOM | CVEs`; post-gates show `DIFF | CVEs`. Migration jobs show
`Patch` when a patch is available. Only available outcomes have links; missing
outcomes use `-` when no link exists. Status JSON contains an `outcome` array
with `label` and `url` for each link. It retains job image metadata.

Outcome, Patch, and job-log links include the URL-encoded `PLOY_AUTH_TOKEN`
environment value as `auth_token`, preserving other query parameters. Both
terminal hyperlinks and plain-text URLs carry the token. Inline job reports
and inline status SBOM diffs are removed. In follow mode, `o` and `e` toggle
stdout and stderr previews.

Every job receives its authoritative `PLOY_JOB_ID`.

Run inspection, artifacts, diffs, jobs, logs, cancellation, restart, and pull
resolution are all addressed by `run_id`; `repo_id` is returned only as
attribution metadata.

`ploy run restart` locks the terminal run, increments the attempt, clears
previous run stats, and creates the new job chain in one transaction. The
returned run is `Running` and eligible for node execution.
When a new ephemeral GitLab token is provided, the restarted attempt receives a
new server-generated SHA-256 marker. Ephemeral GitLab tokens require a
configured GitLab domain and are accepted only when every target repo uses
HTTPS and its host matches that configured domain.

`ploy run restart <run-id> --from-failed` retries the failed step in the
current attempt. It preserves successful jobs and queues only the failed job.
Its cancelled, unexecuted successors return to `Created` and advance normally.
The server rejects active runs, cancelled waves, inconsistent job chains, and
another active run for the repository. A run with status `Cancelled` is eligible only when an actual failed step
caused cancellation of its successors. An explicitly cancelled chain is rejected.

The server rejects `--from-failed` at or beyond 24 hours after run completion,
even when the workspace still exists. Use a full restart after this deadline.

This mode requires the retained workspace on the original node. It preserves
partial edits left by the failed step; it does not restore the step's original
input. If the workspace is missing, the node fails the retry without downloading
the original source snapshot. Use a full restart in that case. Both the server
and node must support `from_failed` before using this mode.

A retry keeps job IDs and increments `resume_count` in run stats. It clears the
retried jobs' current logs, metrics, SBOM rows, and execution results. Existing
uploaded artifact bundles remain available. New log streams start a new
execution; nodes echo the resume count in log uploads and completion statistics.
The server rejects requests from an earlier execution.

`ploy run sbom pre|post|diff <run-id>` reads persisted package rows from the
current run attempt. The `diff` view compares each package within its module.
Moving a package between modules produces a removal in the source module
and an addition in the destination module. The CLI prints the module directory
in brackets after the version change. Historical aggregate diffs omit that label.

## Artifacts And Apply

```bash
ploy run pull <run-id> [artifacts-path]
ploy run apply <run-id> [path] [--force]
```

`run pull` downloads final artifacts into a directory. By default, `run apply`
applies the run patches only when the local git worktree is clean,
the local origin matches the run `repo_url`, and local `HEAD` matches the run
`source_commit_sha`. Repository matching ignores the SSH or HTTPS transport,
SSH user and port, and the trailing `.git` suffix. `--force` skips these local
checks. It does not suppress run lookup, patch download, patch replay, or
`git apply` errors.

`run apply` lists patches with `GET /v1/runs/<id>/diffs` and downloads each patch
with `?download=true&diff_id=<id>`. It replays them locally in the returned order
through a temporary Git index. The checkout receives the net changes only after
all downloads and patches succeed; the user's staging area stays unchanged.
This path does not clone the source on the server or download artifact bundles.

Direct accumulated downloads replay stored patches against the original source snapshot
and return one source-to-result patch. They include committed changes from prior
attempts when the node retained the workspace. Earlier failed uploads are excluded
because the successful retry patch already includes their retained edits. A fresh
attempt starts a new replay prefix. The server returns the combined changes from
these patches without verifying equality with the node's final repository tree.
Missing patch blobs and failed replay return errors. Export requires access to
the source snapshot through the existing Git credentials.

Jobs report the Git HEAD commit SHA as `repo_sha_out`. Successful migration
steps commit their changes before reporting. Gates report the current HEAD
without committing workspace changes. Uncommitted files do not affect this SHA.

Nodes upload final repo artifacts when a job fails or errors, when `post_gate`
succeeds, and when a terminal `mig` succeeds for a run with
`build_gate.disabled: true`.

## Storage

Node-local run state uses these paths:

```text
$PLOYD_CACHE_HOME/runs/{run_id}/workspace
$PLOYD_CACHE_HOME/runs/{run_id}/share
$PLOYD_CACHE_HOME/runs/{run_id}/runtime-share
$PLOYD_CACHE_HOME/runs/{run_id}/jobs/{job_id}/{cache,home,in,out,staging,tmp}
$PLOYD_CACHE_HOME/runs/{run_id}/jobs/{job_id}/{stdout.log,stderr.log,diff.patch,container.inspect.json}
```

The node removes `cache`, `home`, `staging`, and `tmp` after job execution.
The node retains the other job paths as durable artifacts. Artifact bundles map
the durable paths to `artifacts/{job_id}/...` and map `share` to
`artifacts/shared/...`. The bundle format does not expose the host layout.
The persisted `container.inspect.json` omits the container arguments,
environment, command, and entrypoint because these fields can contain
credentials.

The control plane stores launch grouping in `waves`, execution state in `runs`,
and work units in `jobs`.
