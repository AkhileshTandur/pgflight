# Operations and failure handling

## Pre-release procedure

1. Restore representative data into an isolated test database; this repository's
   fixtures are functional checks, not a model of your production workload.
2. Run `pgflight check --dir migrations` and review each finding. Keep migrations
   immutable once applied to a shared environment.
3. Reproduce active queries and transaction durations, including long readers.
   Run `pgflight locks` and inspect blockers before deploying DDL.
4. Apply through HAProxy using `pgflight up`. Choose lock/statement timeouts
   deliberately. A brief lock acquisition is not the same as a brief rewrite.
5. Inspect the result, goose version, index validity, application errors, and
   replication health. Run the failure harness against disposable infrastructure.

## Interrupted migrations

The CLI intentionally returns an error after a connection failure. It cannot
infer whether a transaction committed immediately before the connection broke.
After reconnecting to the new primary:

```sql
SELECT pg_is_in_recovery();
SELECT version_id, is_applied, tstamp FROM goose_db_version ORDER BY id DESC;
SELECT indexrelid::regclass, indisvalid, indisready
FROM pg_index WHERE NOT indisvalid OR NOT indisready;
```

Inspect the intended schema and data before rerunning `up`. Transactional DDL
and the goose version row commit together. `NO TRANSACTION` migrations can leave
partial effects, including invalid concurrent indexes; repair those deliberately.
Do not resolve an uncertain outcome by unconditionally running a destructive
Down migration or editing the version table.

Application writes need the same discipline: use stable idempotency keys and
query for the key when a commit acknowledgement is lost. Automatic retries with
new keys can duplicate business operations.

## Cluster diagnostics

```powershell
docker compose ps
docker compose logs --tail 100 pg1 pg2 pg3 haproxy
docker compose exec pg1 /opt/patroni/bin/patronictl -c /etc/patroni.yml list
```

Patroni REST ports are internal to the Compose network. The development
configuration does not enable REST authentication, SQL TLS, or etcd TLS. Keep
that network private. Only the SQL proxy port is published to host loopback.

For Kubernetes:

```powershell
kubectl --context kind-pgflight -n pgflight get pods,pvc,services
kubectl --context kind-pgflight -n pgflight logs postgres-0
kubectl --context kind-pgflight -n pgflight logs job/pgflight-safety
```

Both installations have a single etcd instance. Do not treat them as a tested
network-partition or quorum-loss design. Strict synchronous replication can
stop writes when the remaining eligible replicas are unavailable. This is the
intended durability tradeoff.

## Evidence boundaries

A successful chaos report means the test observed every acknowledged fixture
row after a single primary process failure. It does not prove no data loss under
correlated storage failures, asynchronous commit settings, DCS failure, or
arbitrary partitions. The clock-based recovery measurement includes kill-command
dispatch and reconnection; host and Docker VM clocks must be synchronized.

The harness runs one experiment at a time and is not intended for concurrent
invocations against the same lab. Save `reports/summary.json`, per-run JSON,
benchmark logs, image IDs, and environment specifications with performance claims.

## Resource-constrained hosts

Run builds serially, close unused applications, and use the compact kind setup.
For native Go commands, `GOMAXPROCS=1`, `GOMEMLIMIT=128MiB`, and `go build -p 1`
reduce memory pressure. Do not benchmark while changing machine resources;
record the conditions alongside the results.
