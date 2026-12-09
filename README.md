# pgflight

A PostgreSQL migration and failover laboratory: Go + goose, a C lock telemetry
extension, Patroni synchronous replication, HAProxy, Docker, Kubernetes,
Terraform, and Salt.

This project targets migrations with bounded lock waits and recoverable primary
failure. “Zero downtime” is a design objective, not a promise that arbitrary DDL
or primary loss is invisible to clients. Connections break during failover;
applications must reconnect and handle uncertain commit outcomes.

Measured locally on 2026-12-09 UTC: **20/20 primary-kill trials passed**, with
**28.635 seconds** worst write recovery and **zero loss of 2,856 acknowledged
rows**. Each trial also verified transactional rollback and explicit migration
resumption. See the [validation record](docs/VALIDATION.md) and
[per-run evidence](docs/benchmarks/local-compose.json) for scope and environment.

## Start locally

Requirements: Docker Desktop with Linux containers and PowerShell 7 (`pwsh`,
also available on Linux/macOS). Allow several GB of Docker memory and disk space.
Go 1.25 is required only for native development. All application builds also run
inside Docker.

```powershell
./scripts/start.ps1
```

This builds the extension and CLI, starts an isolated `pgflight` Compose project,
installs the extension, applies sample migrations, and tests actual lock contention.
The database is exposed only at `127.0.0.1:55432`.

```powershell
$env:DATABASE_URL = 'postgresql://postgres:pgflight-local-only@localhost:55432/postgres?sslmode=disable'
go run ./cmd/pgflight check
go run ./cmd/pgflight status
go run ./cmd/pgflight locks
go run ./cmd/pgflight up
```

Without native Go:

```powershell
docker compose run --rm cli check
docker compose run --rm cli status
docker compose run --rm cli locks
docker compose run --rm cli up
```

The sample credentials are for this isolated lab. Override `PGFLIGHT_PASSWORD`
and `PGFLIGHT_REPLICATION_PASSWORD` before first initialization. Existing volumes
retain their initialized credentials. Never use these defaults on a public host.

## Architecture

```mermaid
flowchart LR
    CLI[Go CLI / goose] --> HA[HAProxy :55432]
    APP[Test writer] --> HA
    HA --> P[Patroni primary]
    P -->|synchronous WAL| R1[Standby]
    P -->|streaming WAL| R2[Standby]
    P --- D[etcd leader election]
    R1 --- D
    R2 --- D
    CLI --> C[C extension: pg_locks + blockers]
```

Three PostgreSQL nodes allow one primary failure while retaining a primary and
a synchronous standby. Patroni's strict synchronous mode blocks commits when no
eligible synchronous standby exists; it does not silently downgrade durability.
HAProxy routes only to a Patroni `/primary` endpoint and closes obsolete sessions.

The lab has one etcd node, so it tests PostgreSQL process failures, not DCS
quorum failures. Docker and kind also share one physical machine. Production
requires an independently failure-isolated DCS quorum, fencing, TLS, backups,
access controls, resource sizing, and restore exercises.

## Migration safety

| Guard | Behavior |
|---|---|
| Static lint | Flags ALTER TABLE, destructive SQL, blocking indexes, procedural SQL, and session-setting changes |
| Live preflight | Requires the C extension and refuses existing lock waits |
| Server lock timeout | Default 500 ms on every migration connection; bounds races after preflight |
| Statement deadline | Default two minutes, configurable with `--timeout` |
| Serialization | PostgreSQL session advisory lock through goose |
| Primary check | Refuses a recovery/standby connection |
| Transactional DDL | Goose commits schema change and version together |
| Error handling | Returns nonzero; does not automatically retry unknown commit outcomes |

`check` is offline and checks all SQL files; `up` lints only pending migrations.
Both print structured JSON on success. `--allow-risk` acknowledges lint findings;
it does not bypass live telemetry checks or configured timeouts. Migration SQL
is trusted code: an author can override session settings. Lint is conservative
pattern matching, not a PostgreSQL parser, and cannot prove an operation safe.
Test real SQL under representative traffic before release.

```powershell
go run ./cmd/pgflight up --dir ./migrations --lock-timeout 250ms --timeout 3m
# Only after reviewing flagged SQL and testing its lock behavior:
go run ./cmd/pgflight up --dir ./migrations --allow-risk
```

Use expand/contract releases: add nullable fields, deploy compatible code,
backfill in small batches, validate constraints, then remove obsolete fields in
a later release. `CREATE INDEX CONCURRENTLY` needs a separate goose
`NO TRANSACTION` migration. An interrupted concurrent index build can leave an
invalid index; inspect `pg_index.indisvalid`, clean up deliberately, then retry.
The CLI deliberately has no automatic destructive rollback command.

The extension exposes `public.pgflight_lock_waits()` with PID, relation, lock
mode, wait duration, and blocking PIDs. It uses PostgreSQL's SPI API in C and
does not require `shared_preload_libraries`. Only superusers and `pg_monitor`
members can execute it by default. Install once as an administrator:

```sql
CREATE EXTENSION pgflight;
```

## Real failover evidence

```powershell
./scripts/test-failover.ps1 -Runs 20
Get-Content reports/summary.json
```

Run against this disposable lab only. The harness SIGKILLs the selected Compose
primary, then restarts it. It does not target unrelated Docker containers.
For every run it:

1. Records 100 committed rows, then continues writes during the experiment.
2. Starts a transactional goose migration and waits for a server-observed
   `PgSleep` inside that transaction.
3. Kills the current primary and times recovery to a newly acknowledged write.
4. Compares every client-acknowledged key and payload after promotion.
5. Confirms interrupted DDL and its goose version rolled back atomically.
6. Explicitly resumes the migration and verifies the resulting row.

The delay is a test fixture for deterministic fault timing, not a production
migration. The harness shortens that delay when testing explicit resumption.
Production migration files must remain immutable after release.

Reports contain measured recovery seconds, acknowledged row counts, loss counts,
rollback/resumption results, and failures. A failed run exits nonzero. Do not
claim “20/20 under 45 seconds with zero acknowledged data loss” until a complete
report demonstrates it on the named environment. Unacknowledged/ambiguous writes
may or may not have committed and are not counted as lost acknowledged data.

## Kubernetes with Terraform and Salt

Install `kind`, `kubectl`, and Terraform >=1.6, and keep Docker running. The
script creates a dedicated four-node kind cluster, loads the extension image,
uses Salt's local `file.managed` state to render HAProxy configuration, and
uses Terraform's Kubernetes provider to provision the namespace, secrets,
services, PVC-backed PostgreSQL/etcd StatefulSets, and HAProxy Deployment.

```powershell
$env:TF_VAR_password = 'choose-a-local-lab-password'
$env:TF_VAR_replication_password = 'choose-a-different-password'
./scripts/kubernetes.ps1
kubectl --context kind-pgflight -n pgflight port-forward service/haproxy 55432:5432
```

Use `./scripts/kubernetes.ps1 -Compact` on smaller machines to put all three
PostgreSQL pods on one kind node. This exercises replication and migrations,
but does not provide node-level fault isolation. The script also runs the real
lock-safety test as a Kubernetes Job and fails if it does not complete.

Stop the Compose lab first if using the same local port. Terraform state contains
secrets and is excluded from Git. Protect it. Salt rendering is repeatable:

```powershell
docker run --rm -v "${PWD}:/work" pgflight-salt:local state.apply
terraform -chdir=infra/terraform plan
```

Connect via the forwarded port, install the extension, and run the same CLI
migrations. The automated SIGKILL benchmark currently targets Compose; the
Kubernetes deployment is a separate reproducible environment, not an implied
Kubernetes chaos-test result.

## Development and cleanup

```powershell
go test ./...
go vet ./...
go build -o bin/pgflight.exe ./cmd/pgflight
docker compose logs --tail 100
docker compose down
```

`down` preserves data volumes. To permanently discard this lab's data, explicitly
run `docker compose down -v`. Remove the dedicated Kubernetes lab with
`kind delete cluster --name pgflight`. GitHub Actions runs unit checks, real lock
tests, twenty Compose failover trials, and a separately provisioned kind cluster
with the Kubernetes safety Job. It uploads reports even on failure.

Code is MIT licensed. Repository: [AkhileshTandur/pgflight](https://github.com/AkhileshTandur/pgflight).

Design references: [goose provider/session locking](https://pressly.github.io/goose/documentation/provider/),
[Patroni synchronous settings](https://patroni.readthedocs.io/en/latest/dynamic_configuration.html).
