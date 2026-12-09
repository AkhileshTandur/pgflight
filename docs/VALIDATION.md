# Validation record

This file records checks actually executed in the development workspace. CI
configuration is separate from evidence that a hosted CI run completed.

Verified so far:

- Go unit tests and `go vet` passed; native Windows CLI built successfully.
- The C extension compiled and loaded into PostgreSQL.
- Docker safety tests passed: replay, valid concurrent index, static refusal,
  enforced lock timeout, C lock telemetry, and refusal with existing waiters.
- Salt applied successfully, then reapplied with no changes.
- Terraform initialized and validated; formatting checks passed.
- PowerShell scripts passed syntax parsing.
- One initial failover trial passed: 26.529 seconds, 141 acknowledged rows,
  zero missing rows, atomic rollback, and verified resumption.

The full twenty-run Compose experiment passed **20/20**. The slowest recovery
was **28.635 seconds**. All **2,856 acknowledged rows** retained their expected
payloads; every run verified atomic rollback and migration resumption.
Measured results and image identifiers are saved in
[`benchmarks/local-compose.json`](benchmarks/local-compose.json).

Local Kubernetes provisioning also passed: Terraform created the resources on
kind/Kubernetes **v1.33.1**, Salt supplied HAProxy configuration, and all six
safety checks passed in the Kubernetes Job. Three PostgreSQL pods, one etcd pod,
and two HAProxy pods were running. This used compact mode (one kind node);
the four-node layout and Kubernetes-specific chaos tests were not exercised.
See [`benchmarks/local-kubernetes.json`](benchmarks/local-kubernetes.json).

Repository: [AkhileshTandur/pgflight](https://github.com/AkhileshTandur/pgflight).
The measurements above are local validation results; hosted Actions results
are reported separately in the repository's Actions tab.

Environment: Windows host with 8 GB physical RAM, Docker Desktop Linux engine,
PostgreSQL 17.12 (installed by the PostgreSQL image build), Patroni 4.0.6, etcd
3.5.21, HAProxy 3.0.11, Go 1.25.5. The machine experienced memory pressure during
initial builds; native builds succeeded after limiting Go parallelism/memory.
