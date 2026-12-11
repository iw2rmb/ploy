# Environment Variables

**Note: Postgres/Bearer Token Pivot (November 2025)**

As of the server/node pivot, the following legacy systems have been removed:
- **etcd**: All `PLOY_ETCD_*` variables are no longer consumed by the codebase.
- **mTLS client authentication**: Replaced with bearer token authentication for CLI and nodes.
- **Node labels**: Removed in favor of resource-snapshot scheduling.

This document tracks the environment variables that the server, node, and CLI
use after the pivot. Update this file whenever a new variable is introduced,
defaults change, or components adopt additional configuration.

## Dependencies

- Runtime factory wiring and control-plane endpoint resolution are covered in
  [Migs lifecycle](../migs-lifecycle.md).

## CLI

- `PLOY_RUNTIME_ADAPTER` — Optional runtime adapter selector. Defaults to
  `local-step`. Other adapters (e.g., `k8s`) can plug in here; the CLI
  fails fast when an unknown adapter name is provided.
- `PLOY_DB_DSN` — Required by the server container.
  Non-loopback hosts must be reachable from inside containers.
  Example:
  `postgres://ploy:ploy@localhost:5432/ploy?sslmode=disable`.
- `PLOY_SERVER_PORT` — Optional host port mapped to the server container's internal
  port `8080` in the local compose stack. Default: `8080`. Use this when the
  host port `8080` is already occupied (example: `PLOY_SERVER_PORT=18080`).
- `PLOY_IMAGE_TAG` — Runtime compose tag for the `server` and `node` images in
  the external compose assets under `ploy-lib/images`. Defaults to `latest`.
- `WORKER_TOKEN_PATH` — Required host path mounted into the node container at
  `/etc/ploy/bearer-token`.
- `PLOY_CONTAINER_SOCKET_PATH` — Optional host socket path mounted into the local
  `node` container at `/var/run/docker.sock`.
  Docker script default: `/var/run/docker.sock`.
- `PLOY_SERVER_URL` — Required control-plane base URL for CLI commands that call
  the API. Values without a scheme default to `http` and port `8080`.
- `PLOY_AUTH_TOKEN` — Optional bearer token for CLI API authentication. When set,
  CLI HTTP requests send `Authorization: Bearer <token>`.
- (removed) `PLOY_CONTROL_PLANE_URL` — Legacy control-plane URL override. Use
  `PLOY_SERVER_URL`.
- `PLOY_BUILDGATE_TIMEOUT` — Optional maximum duration for Build Gate HTTP polling (e.g., `5m`). When the request
  context has no deadline, HTTP-based gate executors use this value as the polling timeout; defaults to `10m` when unset or invalid.
- `PLOY_CONFIG_HOME` — Optional override for local CLI overlay configuration.
  `config.yaml` is read from this directory. When unset, the CLI falls back to
  `~/.config/ploy`.

Role model (bearer token claims):

- `cli-admin` — administrative CLI role. Allowed to perform admin operations (e.g., token management, node bootstrap) and all
  standard client operations. For authorization, `cli-admin` is treated as a superset of `control-plane`.
- `control-plane` — standard CLI role. Allowed to run Migs workflows and use control-plane APIs that do not require
  administrative privileges. Not allowed to hit admin-only endpoints like token creation.
- `worker` — node agent role. Used by nodes after bootstrap to authenticate with the control plane.
- `bootstrap` — short-lived token type used during node provisioning to exchange for a node certificate.
- `USER` — Standard Unix environment variable indicating the current user. The CLI
  reads this to populate creator metadata when submitting runs.
- `PLOY_CONTAINER_REGISTRY` — Registry/repository prefix used by runner templates.
  Images resolve to `$PLOY_CONTAINER_REGISTRY/<name>:latest`. Runtime compose
  assets default to `docker-hosted.artifactory.tcsbank.ru/at-scale/ploy`. Local
  spec compilation reads the CLI process value. Named-spec compilation can read
  the server process value only when `PLOY_CONTAINER_REGISTRY` is in
  `PLOY_NAMED_SPECS_ENVS_ALLOWLIST`.
- `PLOY_OBJECTSTORE_ENDPOINT` — S3-compatible endpoint URL provided by environment.
- `PLOY_OBJECTSTORE_ACCESS_KEY` — S3 access key ID provided by environment.
- `PLOY_OBJECTSTORE_SECRET_KEY` — S3 secret access key provided by environment.

### Run Spec Files

`ploy run <spec-path>` accepts a YAML/JSON spec file, or a directory containing
`mig.yaml`, defining mig parameters, Build Gate settings, and file inputs. The
spec supports:
  - `envs` — Environment variables (key-value map, merged by key across precedence layers)
  - `in` — Read-only input files (`src:/in/dst`; CLI compiles local paths to `shortHash:/in/dst`)
  - `out` — Read-write output files (`src:/out/dst`; CLI compiles local paths to `shortHash:/out/dst`)
  - `home` — Home-relative files (`src:dst{:ro}`; CLI compiles to `shortHash:dst{:ro}`)
  - `tmp` — Per-job writable temporary files (`src:/tmp/dst` or `src:dst`; CLI compiles to `shortHash:/tmp/dst`)
  - `steps[]` — Multi-step spec steps (each with its own `image`/`command`/`envs`/`options`/`in`/`out`/`home`/`tmp`)
  - `steps[].ref` — CLI-only step reference (`path/to/mig.yaml:step-name`). A ref wrapper may include `image` and `envs`; `image` replaces the imported step image, and `envs` are merged into the imported step with wrapper values winning before submission.
  - `steps[].options.mount_docker_socket` — Optional boolean. When true and the host socket exists, the node exposes Docker through a per-job socket proxy at `/var/run/docker.sock`. See [Worker Nodes](#worker-nodes) for bind-mount behavior.
  - `build_gate.pre.stack` / `build_gate.post.stack` — Stack-detection policy for gate phases
  - `build_gate.images` — Build Gate image overrides selected by stack rules
  - See [mig.example.yaml](../schemas/mig.example.yaml) for the full schema.

### Hydra file-record compilation

The CLI compiles local file paths in `in`, `out`, `home`, and `tmp` fields into
canonical `shortHash:dst` records before spec submission:

1. Resolves each relative source path from the file that declares it, including
   included fragments and referenced steps.
2. Computes a content hash, uploads the archive when missing, and rewrites
   the entry to `shortHash:dst` form.
3. The node agent downloads bundles by hash and mounts or seeds them at the
   declared destination. `in` is read-only. `out` is read-write and uploaded as
   job output. The node seeds writable `home` entries into the job-owned home
   and keeps `home` entries with `:ro` as nested read-only mounts. `tmp` is a
   per-job writable `/tmp` mount. The node removes `home` and `tmp` after the
   job and excludes them from repo artifacts.

**Example spec fragment (before CLI compile):**
```yaml
steps:
  - image: docker.io/your-dh-user/migs-openrewrite:latest
    in:
      - ./recipe.yaml:/in/recipe.yaml
    tmp:
      - ./lib/ploy-java-tools.jar:/tmp/ploy/lib/ploy-java-tools.jar

build_gate:
  post:
    stack:
      mode: fallback
      language: java
      tool: maven
      release: "17"
```

**After CLI compile (canonical form submitted to server):**
```yaml
steps:
  - image: docker.io/your-dh-user/migs-openrewrite:latest
    in:
      - "a1b2c3d4e5f6:/in/recipe.yaml"
    tmp:
      - "abcdef123456:/tmp/ploy/lib/ploy-java-tools.jar"

build_gate:
  post:
    stack:
      mode: fallback
      language: java
      tool: maven
      release: "17"
```

- `--name` — Creates a mig project with `ploy mig add --name <name> [--spec <path|->]`.
  Use `ploy mig repo add` to attach repositories under a shared spec, then run them via
  `ploy mig run <mig-id|name> [namespace/repo:main] [--follow]`.
  Example: `ploy mig add --name my-wave --spec mig.yaml` followed by
  `ploy mig repo add my-wave namespace/repo:main`.
  See [Migs lifecycle](../migs-lifecycle.md) for full usage.
- Container cleanup model:
  - Containers are retained after step/gate completion.
  - The node attempts cleanup before job execution and after finalization.
    See [Node maintenance](../node-maintenance.md#job-boundary-cleanup).
  - Disk telemetry selects the lowest-free configured storage path from `/`,
    `DOCKER_ROOT_DIR`, `PLOYD_CACHE_HOME`, `PLOY_NODE_CACHE_ROOT`, and `TMPDIR`.
- `PLOY_NODE_CLEANUP_AGE` — Docker and Git-clone retention interval, using a positive
  integer with an `h` or `m` suffix. Default: `24h`. Images use their last
  Ploy-managed use; see [image retention](../node-maintenance.md#image-retention)
  for first-observation grace and tracking scope. Containers use creation time;
  build cache keeps its age filter, and Git clones use `.git` access time.
  Workspace retention follows the server's fixed six-hour and 24-hour policy.
- `PLOY_NODE_PRUNE_DOCKER_VOLUMES` — Set `true` to prune unused anonymous Docker
  volumes during cleanup. Default: `false`. Expired container removal includes
  its anonymous volumes independently of this option.
- Gate status visibility: Use `GET /v1/runs/{id}/status` to view gate results (format: `Gate: passed duration=1234ms` or `Gate: failed pre-gate duration=567ms`) via `Metadata["gate_summary"]`.
- SBOM persistence contract:
  - Updated Java gate images write both `/out/sbom.modules.json` and `/out/sbom.spdx.json` during `pre_gate` and `post_gate`.
  - The node reads `sbom.modules.json` to store each package and version under its module. The gate combines those rows into the repository-wide `sbom.spdx.json` for Grype and SBOM downloads.
  - Older gate images produce only the SPDX file. The node reads it when the module file is absent. Those package rows have a NULL `module_id` because the aggregate file does not identify the owning modules.
  - SBOM row persistence is independent from artifact bundle upload.
  - No dedicated SBOM environment variables exist in this slice; stack identity comes from gate metadata (`lang`, `release`, `tool`) and claim context.

- `PLOYD_HTTP_LISTEN` — Server HTTP listen address (default `:8080`).
- `PLOYD_METRICS_LISTEN` — Server metrics listen address (default `:9100`).
- `PLOYD_SCHEDULER_STALE_JOB_RECOVERY_INTERVAL` — Stale-job recovery interval
  (default `30s`; set `0` to disable recovery).
- `PLOYD_SCHEDULER_NODE_STALE_AFTER` — Node heartbeat stale cutoff (default `1m`).
  Recovery observability and troubleshooting:
  - Recovery emits structured logs (`stale-job-recovery: cycle completed`) with
    `stale_nodes`, `stale_attempts`, `repos_updated`, `jobs_cancelled`, and
    `runs_finalized` counters.
  - If a stale attempt is recovered to terminal, check `GET /v1/runs/{id}/status`
    to confirm final repo/run state.
  Node startup crash reconciliation policy (fixed, no knob):
  - Startup executes one reconciliation pass before the normal claim loop.
  - Terminal replay uses `finished_at >= now-120s` (terminal timestamp only;
    container create time is not used).
  - Completion replay uses canonical `POST /v1/jobs/{job_id}/complete`; startup
    replay treats `409 Conflict` as idempotent success.
  - There is currently no environment variable or scheduler key to tune the 120s window.
- `PLOYD_NODE_ID` — Node identifier for the ployd daemon. Set during bootstrap as a
  unique URL-safe string. Note: currently exported by bootstrap but not consumed at runtime;
  node identity is specified in the node YAML (`node_id`).
- `PLOYD_HOME_DIR` — Home directory for the ployd daemon. Exported by bootstrap as `/root` for
  systemd context; not currently read by the codebase.
- `PLOYD_CACHE_HOME` — Cache directory for working data. Defaults to `/var/cache/ploy` when set
  by bootstrap. Used at runtime by the node agent for ephemeral workspaces and git clone caching.
  When set, the node agent caches base git clones under `$PLOYD_CACHE_HOME/git-clones/` to avoid
  repeated network fetches for the same repo snapshot. Cache entries are pure shallow Git clones
  stored as `git-clones/<domain>/<namespace>/<repo>/<full_commit_sha>/`. The path is derived from
  the normalized repo URL and resolved full commit SHA; `base_ref` is only used to resolve or fetch
  the snapshot. Subsequent hydrations for the same repo commit reuse the cached clone, significantly
  reducing clone time and network bandwidth usage.
- `PLOYD_METRICS_LISTEN` — Read by `ployd` at runtime as the metrics listen address
  (default `:9100`).


## Worker Nodes

### Docker Engine v29 Environment Variables

The node agent uses the moby Engine v29 SDK (`github.com/moby/moby/client`) for all
container operations. The SDK's `client.FromEnv` function reads the following standard
Docker environment variables when constructing the client. These rarely need explicit
setting on typical deployments where Docker runs on the default Unix socket.

| Variable             | Default                          | Description                                                  |
|----------------------|----------------------------------|--------------------------------------------------------------|
| `DOCKER_HOST`        | `unix:///var/run/docker.sock`    | Docker daemon address (Unix socket or TCP endpoint)          |
| `DOCKER_TLS_VERIFY`  | (unset)                          | Set to `"1"` to enable TLS verification for TCP connections  |
| `DOCKER_CERT_PATH`   | (unset)                          | Directory containing `ca.pem`, `cert.pem`, `key.pem` for TLS |
| `DOCKER_API_VERSION` | (auto-negotiated)                | Override API version; normally unnecessary with v29+         |

Runtime behavior: the node's Docker client is created from standard Docker env vars with API version negotiation enabled.

Jobs with a Unix Docker socket use a proxy that translates bind-mount sources
from job paths, such as `/workspace/docker/init.sql`, to their actual host paths.
The proxy uses the job's mount table, so concurrent jobs use their own storage.
Sources under job mounts must exist; missing sources fail before container
creation. Named volumes and host paths outside job mounts retain their existing
behavior. Helper containers that mount the Docker socket receive the same job
proxy, including when they create further containers.

The proxy assigns run, job, and retry ownership labels to newly created
containers, networks, and volumes. Application labels are preserved; callers
cannot override Ploy ownership. Creation continues after caller disconnect and has no proxy deadline.
On completion or cancellation, the node closes Docker access and waits up to
30 seconds for active handlers. After they finish, the node removes owned
resources. If the wait expires, the node cancels creation requests and leaves
owned resources for reconciliation. The daemon can still finish a cancelled request. Main job containers retain their existing log-retention behavior.
Existing external resources are not adopted, and volumes in use are not forced
out. Startup recovery and idle reconciliation retry cleanup for terminal jobs;
unknown job status preserves resources. Resources created before ownership
labelling was introduced require separate inspection and cleanup.

- `PLOY_DOCKER_AUTH_CONFIG_FILE` — Optional path to a Docker auth config JSON
  file. Production nodes use `/etc/ploy/docker-auth-config/config.json`. When
  set, this file is read for each job image pull so host auth refreshes take
  effect without recreating the node container. If set and unreadable, image
  pulls fail explicitly instead of silently pulling without credentials.
  Job containers that mount `/var/run/docker.sock` also receive the containing
  auth directory read-only as `/root/.docker`, so Docker clients inside the job
  use the same refreshed registry credentials.
  Example:
  `{"auths":{"ghcr.io":{"auth":"<base64(username:token)>"}}}`.
- `PLOY_DOCKER_AUTH_REFRESH_SOCKET` — Optional Unix socket used only after
  Docker returns an auth error for a job image pull. The node asks the host to
  refresh registry auth, then retries the same pull once. The host owns the DP
  key and Docker auth file writes.

The node does not consume inline registry-auth environment variables for job
image pulls. Use `PLOY_DOCKER_AUTH_CONFIG_FILE` for private registries.

**When to set these variables:**
- **Remote Docker daemon**: Set `DOCKER_HOST=tcp://<host>:2376` and TLS variables when the
  daemon runs on a different host or requires TLS authentication.
- **Custom socket path**: Set `DOCKER_HOST=unix:///custom/path/docker.sock` if the daemon
  uses a non-standard socket location.
- **API version pinning**: Set `DOCKER_API_VERSION=1.44` only if auto-negotiation causes
  issues (rare; Engine v29+ handles this automatically).

**Cross-references:**
- Engine version requirements: Docker Engine v29+ (moby Engine v29 SDK)
- Migration status: complete (`github.com/docker/docker` removed)

- `PLOY_CA_CERT_PEM` — Cluster CA certificate presented to the node for mTLS trust (PEM-encoded).
  A worker uses this certificate to verify the control plane before it exchanges its
  bootstrap token and CSR at `/v1/pki/bootstrap`.
- `PLOY_CA_KEY_PEM` — Cluster CA private key (PEM-encoded). Primary-host provisioning
  writes this value to `/etc/ploy/pki/ca.key`. Do not set this variable on worker nodes.
  The active bootstrap endpoint signs node CSRs with `PLOY_SERVER_CA_CERT` and
  `PLOY_SERVER_CA_KEY`, as described in the PKI section below.
- `PLOY_SERVER_CERT_PEM` / `PLOY_SERVER_KEY_PEM` — The node's TLS certificate and key
  (CSR-signed by the control plane). Despite the name, bootstrap uses these variables
  for both server and node flows and writes to `/etc/ploy/pki/node.crt` and
  `/etc/ploy/pki/node.key` on worker nodes.
- `concurrency` (config YAML) — Maximum concurrent runs the node will execute. Set in the
  node YAML under `concurrency`; defaults to `1` if not set.
- ployd-node config path — The node agent reads its YAML config from
  `/etc/ploy/ployd-node.yaml` by default and accepts an override via the
  CLI flag `--config`. There is currently no environment variable override
  for this path.
- `PLOYD_LOG_LEVEL` — Optional server daemon minimum log level
  (`debug`, `info`, `warn`, or `error`). Defaults to `info`. Daemon process
  logs are always newline-delimited JSON on stdout/stderr; this variable only
  changes filtering.
- `PLOY_LOG_ENV` — Optional daemon log envelope environment value. Defaults to
  `prod`.
- `PLOY_LOG_SYSTEM` — Optional daemon log envelope system value. Defaults to
  `ploy-server`.
- `PLOY_LOG_INST` — Optional daemon log envelope instance value. Defaults to
  `ploy.t-tech.team`.
- (removed) `PLOYD_LOG_JSON`, `PLOYD_LOG_FILE`, `PLOYD_LOG_STATIC_FIELDS`,
  `PLOYD_LOG_MAX_SIZE_MB`, `PLOYD_LOG_MAX_BACKUPS`, and
  `PLOYD_LOG_MAX_AGE_DAYS` — Daemon process logs no longer support alternate
  formats, file output, or process-local rotation settings.
- (removed) `PLOY_BUILDGATE_MODE` — Previously controlled gate execution mode (`remote-http`
  vs local Docker). Removed in favor of local Docker-only execution. Gate jobs run as
  part of the unified jobs pipeline on the claiming node. This variable is no longer
  consumed by the codebase.

## E2E Harness

- `ploy run` executes Migs against the Ploy control plane; no tenant variable is required.
- `PLOY_E2E_CLUSTER=require` — Runs the live Hydra suite. Without this value,
  live tests skip and deterministic offline tests continue.
- `PLOY_E2E_REPO_OVERRIDE` — Optional Git repository override used by the Migs
  E2E scenarios.
- `PLOY_E2E_BASE_REF` — Optional source ref for the repository override.
- `PLOY_E2E_IMAGE` — Shell-capable runtime image available to the Ploy nodes.
  The live suite does not use a Docker Hub default. This image does not select
  the source stack.
- `GITLAB_TOKEN` — Optional GitLab token for a non-public E2E repository. The
  harness sends it as a run-scoped token through `--gitlab-token-env`.

Generic Hydra scenarios set `build_gate.disabled: true`. Stack-aware scenarios
use their separate Java repository and keep Build Gate enabled. See
[Migs E2E tests](../../tests/e2e/migs/README.md).

## GitLab Source Hydration

GitLab credentials are server-owned `ployd` environment only. They are used by
the control plane to resolve source SHAs and materialize repo snapshots that
workers download through the snapshot endpoint.

- `PLOY_GITLAB_DOMAIN` — GitLab base URL or host (for example `https://gitlab.com` or `gitlab.com`). Token auth is scoped to this host. Submit-time ephemeral GitLab tokens are rejected when this value is empty or the target repo URL is not HTTPS.
- `PLOY_GITLAB_TOKEN` — GitLab Personal Access Token used by `ployd` for default source resolution and snapshot materialization. It is not accepted in specs or node manifests. Submitters can provide a run-scoped ephemeral token with `ploy run --gitlab-token-env ENV_NAME`, `ploy run --gitlab-token-prompt`, `ploy run restart --gitlab-token-env ENV_NAME`, `ploy run restart --gitlab-token-prompt`, `ploy mig run --gitlab-token-env ENV_NAME`, or `ploy mig run --gitlab-token-prompt`; the server stores only its SHA-256 marker in run metadata.

## gapi

- No environment variables are active for gapi within this codebase.

## Control Plane

- (removed) `PLOY_CONTROL_PLANE_URL` — Legacy override removed. CLI commands use
  `PLOY_SERVER_URL`; nodes receive `PLOY_SERVER_URL` in their generated config
  during provisioning.

### Server (Control Plane)

- `PLOYD_HTTP_LISTEN` — Address the server listens on for API/SSE. Default `:8080`.
- `PLOYD_METRICS_LISTEN` — Address for Prometheus metrics endpoint. Default `:9100`.
- `PLOY_SERVER_CERT_PEM` / `PLOY_SERVER_KEY_PEM` — PEM-encoded server TLS certificate and key
  used by the bootstrap script to write files at `/etc/ploy/pki/server.crt` and
  `/etc/ploy/pki/server.key` for the HTTPS API. At runtime the server reads file paths from
  config: `http.tls.cert`, `http.tls.key`, and `http.tls.client_ca`.

TLS/mTLS (config YAML):
- `http.tls.enabled` — Enable TLS. When true, the server enforces mutual TLS (mTLS) for all HTTPS connections.
- `http.tls.cert` / `http.tls.key` — Server certificate/key paths.
- `http.tls.client_ca` — CA certificate used to verify client certificates.
- TLS version is pinned to 1.3.
- Schema change (Nov 2025): `http.tls.require_client_cert` was removed. mTLS is always required when `http.tls.enabled` is true; there is no opt-out flag.

GitLab source hydration:
- `PLOY_GITLAB_DOMAIN` — GitLab base URL or host. Optional; when set, token auth is scoped to that host.
- `PLOY_GITLAB_TOKEN` — GitLab Personal Access Token used by `ployd` for source resolution and snapshot materialization.
- `PLOY_SPECS_REPOS` — Optional comma-separated full Git repository URLs used by `ploy spec ls`. `ployd` reads the list at startup, rejects empty entries and normalized duplicates, and refreshes each repository's default branch beneath `PLOYD_CACHE_HOME`. The cache falls back to the system temporary directory when `PLOYD_CACHE_HOME` is unset.

Trino dependency lookup:

- `PLOY_TRINO_USER` — Trino user and HTTPS Basic authentication user for
  `https://trino.dlh.t-infra.ru`.
- `PLOY_TRINO_PASSWORD` — HTTPS Basic authentication password for that user.
- `ployd` reads both credentials after server-target environment projection at
  startup. Restart `ployd` after changing either credential.
- If either credential is missing, the
  [JVM versions endpoint](../api/paths/deployments_jvm_versions.yaml) returns
  `503`. Other routes remain available.
- Configure these credentials for the server only. Keep them out of agent
  environments and the named-spec environment allowlist.

Named-spec compilation:

- `PLOY_NAMED_SPECS_ENVS_ALLOWLIST` — Optional comma-separated names of server
  process environment variables that named specs can use in `$NAME` and
  `${NAME}` placeholders. The allowlist is empty by default and is read at
  server startup. Empty entries, duplicate names, and invalid environment
  variable names prevent startup.
- Each compilation reads every allowed value once. An unset or non-allowlisted
  placeholder causes the run request to fail. A server-target environment
  update affects later compilations.
- Expanded values are stored in the immutable canonical spec snapshot. Add only
  non-secret variables to the allowlist.

For example, this setting permits named specs to use
`$PLOY_CONTAINER_REGISTRY`:

```bash
PLOY_NAMED_SPECS_ENVS_ALLOWLIST=PLOY_CONTAINER_REGISTRY
```

### Authentication

- `PLOY_JOB_TOKEN` — The server issues this bearer token when a node claims a job. Migration and Build Gate containers can use it for JVM version lookups while the job runs.
- `PLOY_AUTH_SECRET` — JWT signing secret used by the server to generate and validate bearer tokens.
  Required when bearer token authentication is enabled. This should be a strong random string
  (e.g., generated via `openssl rand -hex 32`). The same secret must be used consistently across
  server restarts to maintain token validity. Never commit this secret to version control.

### PKI

- `PLOY_SERVER_CA_CERT` — Base64-encoded PEM CA certificate that `/v1/pki/bootstrap`
  uses to issue node certificates.
- `PLOY_SERVER_CA_KEY` — Base64-encoded PEM CA private key that `/v1/pki/bootstrap`
  uses with `PLOY_SERVER_CA_CERT`. If either value is empty, the endpoint responds with
  `503 PKI not configured`. If a value is not valid base64 or does not contain valid PEM,
  the endpoint responds with `500 Internal Server Error` and logs the cause.


## PostgreSQL

The control plane can use PostgreSQL via `pgx/v5` and `pgxpool`.

Precedence at server startup:
- `PLOY_DB_DSN` (preferred)
- `postgres.dsn` in the config file

- `PLOY_DB_DSN` — DSN the server reads at startup to open a PostgreSQL pool.
  Example: `postgres://user:pass@localhost:5432/ploy?sslmode=disable`.
- `PLOY_TEST_DB_DSN` — Optional Postgres DSN used by integration and database-backed tests. When unset, such tests skip automatically.

`ployd` reads `PLOY_DB_DSN` at startup; when unset, it falls back to `postgres.dsn` in the config file. Placeholders like `$PLOY_DB_DSN` in
the config file are treated as unset unless the environment variable is actually present.

- `PLOY_DOCKER_NETWORK` — Optional Docker network name to attach runtime containers (Build Gate
  and mig jobs) to. When set on the node, the node agent's Docker runtime uses this network
  so containers (e.g., `codex`) can reach the control-plane service by its Docker network
  hostname (e.g., `server:8080` in the local Docker stack). When unset, the default Docker
  network is used.

Alternatively, you can specify the DSN in the config file under `postgres.dsn`. Environment variables take
precedence over the config file when both are present.

## Object Store (Garage/S3)

The control plane uses an S3-compatible object store (e.g., Garage) for blob storage of logs, diffs,
and artifacts. Database tables store metadata with deterministic object keys; the blobs themselves
are stored in the object store.

| Variable | Description | Default |
|----------|-------------|---------|
| `PLOY_OBJECTSTORE_ENDPOINT` | S3-compatible endpoint URL (e.g., `http://garage:3900`) | - |
| `PLOY_OBJECTSTORE_BUCKET` | Bucket name for blob storage | `local` in runtime compose |
| `PLOY_OBJECTSTORE_ACCESS_KEY` | Access key ID | - |
| `PLOY_OBJECTSTORE_SECRET_KEY` | Secret access key | - |
| `PLOY_OBJECTSTORE_SECURE` | Use TLS (true/false) | `false` |
| `PLOY_OBJECTSTORE_REGION` | AWS region (optional; for local Garage use `garage`) | - |


## Global Env Configuration

The control plane supports centralized global environment variables that are automatically injected
into components based on target rules. This enables shared configuration of credentials,
and API keys without embedding them in every spec file.

### Configuration via CLI

Use the `ploy config env` subcommands to manage global environment variables:

```bash
# Set OpenAI API key (injected into gate and step jobs — default --on jobs)
ploy config env set --key OPENAI_API_KEY --value sk-...

# List configured variables (secret values redacted)
ploy config env list

# Show a specific variable (use --raw to reveal secret values)
ploy config env show --key OPENAI_API_KEY --raw

# Delete a variable (use --from when key exists for multiple targets)
ploy config env unset --key OLD_VAR
```

### Target Semantics

**Targets** control which components receive each variable:

| Target | Components | Use Case |
|--------|------------|----------|
| `server` | Server process | Server-side credentials and configuration |
| `nodes` | Node agent processes | Node-level configuration |
| `gates` | Gate jobs (`pre_gate`, `post_gate`) | Build gate credentials |
| `steps` | Step jobs (`mig`) | Mig execution credentials |

The `set` command uses **`--on` selectors** for convenience:

| Selector | Expands To | Notes |
|----------|------------|-------|
| `all` | server, nodes, gates, steps | All targets |
| `jobs` | gates, steps | Default when `--on` is omitted |
| `server` | server | Single target |
| `nodes` | nodes | Single target |
| `gates` | gates | Single target |
| `steps` | steps | Single target |

The `show` and `unset` commands use **`--from`** to specify the target:
- When omitted and the key exists for only one target, the target is inferred automatically.
- When the key exists for multiple targets, `--from` is required or the command returns an
  ambiguity error listing available targets.

### Injection Flow

1. **Storage**: Variables are persisted in the `config_env` table as one row per key-target
   pair and cached in the control-plane's `ConfigHolder` at startup.
2. **Claim-time merge**: When a node claims a job via `/v1/nodes/{id}/claim`, the server
   merges matching global env vars into the job's spec based on target-to-job-type mapping
   (gates → pre_gate/post_gate; steps → mig).
   The job spec must be a JSON object; invalid/non-object specs are rejected at submission
   time (400). If a persisted spec in the DB is invalid or non-object, claim fails with a 500.
3. **Precedence**: Per-run env vars (in spec or CLI flags) take precedence—existing keys
   in the spec are never overwritten by global env. Job-target env overrides nodes-target
   env on key collisions.
4. **Container injection**: The node agent propagates the merged `env` map to the
   container runtime, which sets them in the running container. For Build Gate jobs,
   the node agent mirrors job env into the gate spec env so gate build images
   receive the same injected variables.

### Common Variables Consumed by Official Images

| Variable | Consumer | Description |
|----------|----------|-------------|
| `home` (spec field) | `codex` | Per-job files relative to `$HOME`; `:ro` keeps a read-only nested mount |
| `in` (typed) | `codex` | Read-only input file mounts |
| `OPENAI_API_KEY` | Future OpenAI-integrated migs | API key for LLM operations |

### ORW CLI Contract (Typed)

The shared ORW runtime contract is consumed by runtime and node parsing code to keep ORW behavior deterministic.

Recipe coordinates are required for class-only/custom recipe-artifact mode:

| Variable | Description |
|----------|-------------|
| `RECIPE_GROUP` | Recipe artifact group ID |
| `RECIPE_ARTIFACT` | Recipe artifact ID |
| `RECIPE_CLASSNAME` | Fully qualified recipe class name |

YAML mode defaults (`/out/rewrite.yml` present):

| Variable | Default |
|----------|---------|
| `RECIPE_GROUP` | `org.openrewrite` |
| `RECIPE_ARTIFACT` | `rewrite-java` |
| `RECIPE_CLASSNAME` | `org.openrewrite.java.ChangeMethodName` |

Optional repository and execution controls:

| Variable | Description |
|----------|-------------|
| `ORW_REPOS` | Comma-separated Maven repository URLs |
| `RECIPE_VERSION` | Optional recipe artifact version (when unset, ORW resolves the latest available version from configured repositories) |
| `ORW_REPO_USERNAME` | Repository username (must be paired with `ORW_REPO_PASSWORD`) |
| `ORW_REPO_PASSWORD` | Repository password (must be paired with `ORW_REPO_USERNAME`) |
| `ORW_CONFIG_PATH` | Optional path to rewrite YAML config; when unset ORW uses `/out/rewrite.yml` |
| `ORW_ACTIVE_RECIPES` | Comma-separated override list of active recipes |
| `ORW_FAIL_ON_UNSUPPORTED` | Boolean flag, default `true` |
| `ORW_EXCLUDE_PATHS` | Comma-separated glob patterns excluded from ORW parsing (for example `**/*.proto`); `orw-cli` may append proto3/edition `.proto` paths during preflight |
| `ORW_CLI_BIN` | OpenRewrite CLI executable name/path (default: `rewrite`) |

Required typed file input:

| Path | Description |
|------|-------------|
| `/share/java.classpath` | Required newline-delimited absolute classpath entries produced by SBOM/build-gate and mounted into ORW jobs. The file can contain zero entries for metadata-only builds. Workspace entries stay below `/workspace`. Gradle and Maven materialize external entries below `/run-share/java-classpath/<content-sha256>/`. Recognized cache coordinate suffixes remain intact; other entries use the source file name. |

ORW wrapper behavior:
- `orw-cli` always passes `--classpath-file /share/java.classpath` to the OpenRewrite runner.
- Missing/invalid `/share/java.classpath` is treated as deterministic `input` failure. An existing zero-entry file is valid.
- `rewrite.yml` support:
  - Config resolution order is: `ORW_CONFIG_PATH` -> `/out/rewrite.yml`.
  - When a config file is found, ORW activates top-level `name:` by default.
  - Use `ORW_ACTIVE_RECIPES` to override active recipe names.
  - In YAML mode, runtime fills recipe coordinates with defaults when missing.
  - For custom recipe artifacts, set `RECIPE_GROUP`/`RECIPE_ARTIFACT`/`RECIPE_CLASSNAME` explicitly.
- Before the first ORW run, `orw-cli` pre-scans workspace `.proto` files and appends proto3/edition paths to `ORW_EXCLUDE_PATHS`.
- Failure artifacts are written to `/out/orw-task/report.json` and `/out/orw-task/transform.log`.

`report.json` contract (`/out/report.json`):

```json
{
  "success": false,
  "error_kind": "unsupported",
  "reason": "type-attribution-unavailable",
  "message": "Type attribution is unavailable for this repository"
}
```

Failure taxonomy (`error_kind`):
- `input` — Invalid or missing runtime input.
- `resolution` — Dependency or repository resolution failure.
- `execution` — OpenRewrite CLI execution failure.
- `unsupported` — Deterministic unsupported mode.
- `internal` — Unexpected runtime internal failure.

Unsupported reason contract:
- `error_kind=unsupported` requires `reason=type-attribution-unavailable`.

Run/API metadata propagation:
- When `report.json` contains `success=false`, node uploads:
  - `metadata.orw_error_kind = report.json.error_kind`
  - `metadata.orw_reason = report.json.reason` (when present)

### How Official Images Consume These Variables

**Amata image (`amata`)** ships OpenRewrite helpers:
- `orw-cli` — ORW contract wrapper producing deterministic `/out/report.json`.
- `rewrite` — bundled OpenRewrite CLI runner executable used by `orw-cli`.

Config files are delivered through Hydra `home` entries to their expected paths
under `$HOME`. Writable entries are copied into the job home. Entries with
`:ro` remain read-only nested mounts:

- `auth.json` → `$HOME/.codex/auth.json`
- `config.toml` → `$HOME/.codex/config.toml`
- `config.json` → `$HOME/.claude-code-router/config.json`
- `crush.json` → `$HOME/.config/crush/crush.json`

`amata` sets `CODEX_HOME=$HOME/.codex` by default. Configure delivery via
the run spec `home` field. The image installs its default Codex configuration
only when Hydra content has not already supplied that path.

If `$HOME/.claude-code-router/config.json` exists at startup, `amata` runs:
- `ccr start`
- `eval "$(ccr activate)"`

**Job storage**: Ploy mounts the same generic storage into each gate and
migration job. Ploy reserves these variables:

- `PLOY_JOB_CACHE_DIR=/ploy/cache/job`
- `PLOY_NODE_CACHE_DIR=/ploy/cache/node`
- `PLOY_JOB_HOME_DIR=<resolved-HOME>`
- `PLOY_RUN_SHARE_DIR=/share`
- `PLOY_RUN_RUNTIME_SHARE_DIR=/run-share`
- `PLOY_NODE_CONFIG_DIR=/ploy/config/common`
- `PLOY_JOB_CONFIG_DIR=/ploy/config/job`
- `PLOY_JOB_TYPE=<pre_gate|mig|post_gate>`

The job cache and job home are writable and private to one job. The node cache
and node configuration mounts are read-only. Node deployment supplies the host
roots through `PLOY_NODE_CACHE_ROOT` and `PLOY_NODE_JOB_CONFIG_ROOT`. Ploy does
not inspect tool-specific children below these roots.

Official Java gate images run Grype after collecting the SBOM. They read the
operator-provided database at `$PLOY_NODE_CACHE_DIR/grype/db` without updates
or age validation. Each gate saves `sbom.spdx.json` and `grype.json` in its
`/out` and in `/share/<PLOY_JOB_TYPE>/` (`pre_gate` or `post_gate`). The Java
CVE migration consumes only the pre-gate pair. Database distribution belongs
to the deploy repository's manual `scripts/copy-grype-db.sh` script.

**Build Gate Gradle images (`gate-gradle:*`)**: Store immutable Gradle defaults
outside `HOME`. At startup, the image installs the defaults into
`$PLOY_JOB_CACHE_DIR/gradle/user-home` and sets that path as
`GRADLE_USER_HOME`. The image also sets
`GRADLE_RO_DEP_CACHE=$PLOY_NODE_CACHE_DIR/gradle/dependencies/current`.

The Gradle init script reads the task-output cache endpoint from common node
configuration. Only a `pre_gate` job receives writer credentials through its
job-type configuration. Other Gradle jobs can read the remote cache but cannot
write to it. Gradle records cache-hit evidence in the job log and in
`/out/gradle-build-cache-hits.txt`.

**Maven-capable official images**: Install Maven settings into the mounted job
home. The image sets Maven's writable local repository to
`$PLOY_JOB_CACHE_DIR/maven/repository`. The configured artifact repository
provides cross-job dependency reuse.

Ploy injects node-owned repository metadata into every gate and migration
step:

- `PLOY_BUILD_DIR` — Absolute path to the selected build directory under the checkout mounted at `/workspace`.
- `PLOY_REPO_URL` — Source repository URL.
- `PLOY_REPO_REF` — Git ref selected for the run's source snapshot.
- `PLOY_REPO_SOURCE_SHA` — Pinned source commit used to hydrate the run. It stays
  fixed when successful migration steps advance the workspace HEAD. Run and
  step environment settings cannot override it.

Ploy injects `PLOY_STACK_LANGUAGE`, `PLOY_STACK_TOOL`, and
`PLOY_STACK_RELEASE` when the corresponding stack values are available. Ploy
does not derive or mount Gradle or Maven cache paths from these values.

`java.classpath` keeps workspace entries below `/workspace`. Gradle and Maven
materialize external entries below `/run-share/java-classpath/<content-sha256>/`.
They retain Gradle `modules-2/files-2.1/...` and Maven `repository/...` suffixes
so downstream tools can recover dependency coordinates when JAR metadata is
absent. Other external entries use the source file name.

**ORW images (`orw-cli-java-17-maven`, `orw-cli-java-17-gradle`)**: Use the
same job-private Maven or Gradle writable cache as other official images. ORW
execution remains isolated from Maven and Gradle project tasks.

Both images ship a bundled `rewrite` executable (`/usr/local/bin/rewrite`) backed
by an embedded standalone runner JAR. `ORW_CLI_BIN` defaults to this bundled
binary and should only be overridden for controlled debugging. Recipes are
resolved dynamically from `RECIPE_GROUP/RECIPE_ARTIFACT` and optional `RECIPE_VERSION`; no
per-recipe image rebuild is required.

### Security Considerations

- **Secrets flag**: Variables marked with `--secret=true` (the default) are redacted in
  `ploy config env list` output to prevent accidental exposure.
- **mTLS protection**: The `/v1/config/env` endpoints require mTLS with `cli-admin` role.
- **In-memory caching**: The control plane caches global env in memory; values are loaded
  from the database at startup and updated on each `set`/`unset` operation.

### API Reference

See `docs/api/OpenAPI.yaml` paths:
- `GET /v1/config/env` — List all global env entries (secrets redacted)
- `GET /v1/config/env/{key}` — Get single entry (full value for admins)
- `PUT /v1/config/env/{key}` — Create or update an entry
- `DELETE /v1/config/env/{key}` — Delete an entry


### Other
- `PLOY_ARTIFACT_ROOT` — Local artifact caching removed; nodes use ephemeral workspaces.

## Related Docs

- [Migs lifecycle](../migs-lifecycle.md) — Server/node execution and orchestration flow

## Build Gate Limits

The Build Gate executor supports optional resource limits via environment variables on worker nodes:

- `PLOY_BUILDGATE_LIMIT_MEMORY_BYTES` — Memory limit for the gate container. Supports human suffixes
  such as `768MiB`, `1G`, or plain bytes. Parsed with Docker's units parser.
- `PLOY_BUILDGATE_LIMIT_DISK_SPACE` — Disk/quota limit for the gate container's writable layer. Supports
  human suffixes (e.g., `2G`). Passed to Docker as the storage option `size` (driver dependent; requires
  overlay2 with xfs project quotas or equivalent). When unsupported by the driver, container creation may fail.
- `PLOY_BUILDGATE_LIMIT_CPU_MILLIS` — CPU limit in millicores (e.g., `500` = 0.5 CPU, `1500` = 1.5 CPU).

Notes:
- Memory and disk limits accept human‑friendly suffixes; CPU uses numeric millicores only.
