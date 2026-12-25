# Verification evidence

Verification date: **21 December 2026 (Asia/Kolkata)**.

Windows environment: **Go 1.25.0, windows/amd64**, Windows NT 10.0.26300.0. Subsequent authorized Linux verification used **Go 1.25.5, linux/amd64**, Ubuntu 22.04.5, Linux 5.15.0-191-generic and GCC 11.4.0 with cgo enabled. Source is an extracted workspace with no Git metadata or commit ID. This is execution evidence, not a hosted CI result or a tagged release. The original `InfraDoctor.zip` was retained unchanged.

## Original baseline

Before refactoring, `go vet ./...`, `go test ./...` and `go build -trimpath -o bin/infradoctor.exe ./cmd/infradoctor` passed. Both original packages passed their tests. Initial sandbox execution could not access the default Go cache; the checks were rerun with approved cache access. The baseline was formatted and `go mod tidy` completed without adding dependencies.

## Earlier schema-1.0 local checks (historical)

| Command/check | Actual result |
| --- | --- |
| `gofmt -l cmd internal` | No unformatted files |
| `go mod tidy` | Passed; no third-party modules |
| `go vet ./...` | Passed |
| `go test '-coverprofile=coverage.out' ./...` | Passed on Windows |
| CLI package coverage | 96.9% of statements |
| Doctor package coverage | 82.6% of statements |
| `go tool cover '-func=coverage.out'` | 84.4% total statement coverage |
| Windows amd64 build | Passed; local `bin/infradoctor.exe` |
| Linux amd64 cross-build | Passed; local `bin/infradoctor-linux-amd64` |
| Linux arm64 cross-build | Passed; local `bin/infradoctor-linux-arm64` |
| Linux doctor test executable compilation | Passed; compilation only, not execution |
| `--version` | `InfraDoctor dev` and report schema `1.0` |
| `--config config.example.json --check-config` | Valid; no checks executed |
| Synthetic CLI report | 10 results: PASS 7, WARN 1, FAIL 1, UNKNOWN 1 |
| Public HTML/JSON examples | Generated with the Go executable; byte-for-byte renderer comparison is tested |
| Windows default local capture, redacted | Four UNKNOWN results as expected for Linux-only counters/filesystem; report kept in ignored `reports/` |
| Screenshot review | Local synthetic report inspected at 1440x1800 and 540x1800 in headless Edge; readable labels and stacked narrow-screen fields |
| PowerShell regeneration script | Syntax parsed successfully; file execution blocked by host execution policy; no policy change made |

The detailed final Go command transcript is local-only at `.review/final-checks.txt`, and coverage data is in ignored `coverage.out`. These are not included in the public source package. Coverage varies by platform; this Windows result does not demonstrate the Linux runtime paths.

Tests use deterministic parsers, fake command runners and loopback HTTP/TCP endpoints. They cover strict JSON/field validation, endpoint ports/authorities, label uniqueness and bounds, CPU/memory/load counter edge cases, df-style reserved capacity, worker concurrency/order/cancellation, HTTP redirects, untrusted TLS, timeouts, command states, escaped dynamic HTML, redaction without mutating the original, exit policies, output refusal and write errors. The Linux-specific host smoke test subsequently executed successfully on the authorized Linux host.

## Earlier schema-1.0 authorized Linux verification (historical)

The user authorized a Linux host for testing. Source and a private harness were staged under a unique, owner-only `/tmp` directory. The existing newer Go installation was selected for those processes; the host's default Go installation was not changed. Builds used two-way concurrency, separate temporary caches, cgo, `GOTOOLCHAIN=local`, and disabled module download/sum-service access. No software was installed.

Tested source archive SHA-256: `2a1399056cb014109447b8751cc2c6cacc5754aaa0a91834705ba9deef704502`. It matched before and after transfer. This identifies the pre-test source snapshot; subsequent local changes only update documentation to reflect these results. No product Go source or report fixtures were changed for this Linux verification.

| Command/check | Actual Linux result |
| --- | --- |
| `sh scripts/verify.sh` with isolated test networking | Passed: formatting, tidy, vet, race/coverage tests, native build, version, config validation, demo and live host capture |
| `go test -count=1 ./...` | Both packages passed without test-result caching |
| `go test -race -coverprofile=coverage.out ./...` | Both packages passed; no race reports |
| CLI package coverage | 96.9% of statements |
| Doctor package coverage | 89.8% of statements |
| Combined statement coverage | 90.7% |
| Native Linux executable | Built and executed successfully |
| Demo HTML/JSON | Exactly matched committed Go-rendered samples |
| Real default host report | Four PASS, zero WARN/FAIL/UNKNOWN; non-demo and label-redacted |
| Memory reference | Report agreed with independently read MemTotal/MemAvailable within rounding and sampling tolerance |
| Filesystem reference | Report agreed with independent statvfs calculation and df's integer rounding |
| CPU/load | Real counters readable, CPU percentage bounded, load explicitly informational; CPU arithmetic has fixture evidence, not a simultaneous reference sample |
| Loopback TCP | Open listener PASS; closed listener FAIL |
| Loopback HTTP | 200 PASS, 302 WARN without following redirect, 503 FAIL, per-check timeout FAIL |
| SIGTERM and parent deadline | Unfinished HTTP checks UNKNOWN; warn policy exited 1 |
| Active systemd unit | PASS using existing permissions; no restart or configuration changes |
| Missing Docker object | UNKNOWN |
| Missing systemctl/Docker CLIs | UNKNOWN using a process-only PATH fixture |
| Docker permission failure | A private test socket denied access; actual Docker stderr confirmed permission denied; report returned UNKNOWN without raw path/error leakage |
| Running Docker container | Not available: the authorized Docker daemon reported zero running containers. No containers/images were created or pulled; healthy/unhealthy/running/stopped integration still has only fake-runner unit evidence |

The private integration harness ran its loopback servers outside the node's NodePort range, and it inspected only the agreed host and local runtime interfaces. Expected FAIL results in deliberately closed/503/timeout fixtures are successful test outcomes, not findings against production workloads.

### Initial loopback anomaly and isolation

The first race-enabled host-network run failed `TestRedirectIsNotFollowed`: the intended temporary redirect server yielded an unexpected HTTP 200 while its redirect destination recorded no request. The same focused test then passed 15 consecutive race-enabled repetitions. The host's ephemeral-port range was 10240-65535, its reserved-port list was empty, and Kubernetes had NodePorts within that range. Port-forwarding interference is a plausible explanation, not a proven root cause; the initial test did not record its allocated port.

The complete verification suite subsequently passed inside an unprivileged user/network namespace with only that namespace's loopback interface enabled. Host networking rules and port ranges were not changed. Live host/runtime checks then passed in the original host environment, with private loopback fixtures avoiding the NodePort range. The initial failure remains in the evidence; a successful isolated run is not a claim that the original anomaly was reproduced or fixed in product code.

Private evidence is under `.review/linux-run/evidence/`, including `initial-host-network.txt`, `release-checks.txt`, `environment.txt`, `coverage-summary.txt`, `integration-summary.json`, and label-redacted live HTML/JSON. The downloaded evidence archive is `.review/linux-evidence-20261221.tar.gz`. These files and all credentials/host identifiers are excluded from the public source package. Public report examples and screenshots remain synthetic.

After evidence retrieval and review, the exact remote staging directory was checked for its resolved path, owner and completion marker, then removed. Temporary network namespaces and test servers exited. No cluster workloads, services, host network settings, installed toolchains or runtime privileges were changed.

## Windows limitations and remaining gates

On Windows, `go test -race ./...` could not run: the default environment has `CGO_ENABLED=0`. Retrying with `CGO_ENABLED=1` failed with:

```text
cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%
```

No C compiler, WSL distribution, Docker runtime or other system package was installed on Windows. WSL reports that it is not installed. The authorized Linux run above supplies the native execution and race evidence that Windows could not provide. Real Docker container health/state integration remains unverified because no running Docker containers were available; missing-object, CLI and permission cases were verified.

No hosted GitHub Actions workflow ran, no Git repository was initialized, and nothing was pushed, tagged, published or submitted to a freelance platform. Only the user-authorized Linux host was inspected for this verification. No license was selected and no money was spent.

The PowerShell script could not run under this host's script policy. The committed samples were instead generated directly through the CLI's `--demo --format ... --out .review/...` options and copied to the synthetic example paths. The same sample-rendering behavior is exercised by Go tests.

## Report redesign and release tooling (Windows, 21 December 2026)

| Command/check | Actual result |
| --- | --- |
| `gofmt -l cmd internal`, `go vet ./...` | Clean on Go 1.25.0 windows/amd64 |
| `go test -count=1 ./...` on Go 1.25.0 | Both packages passed; CLI 89.6%, doctor 86.0%, 86.1% total statement coverage (Windows; Linux-only paths not counted) |
| `go test -count=1 ./...` with `GOTOOLCHAIN=go1.22.12` | Both packages passed and vet was clean, supporting the declared Go 1.22 minimum |
| Fuzzing (`FuzzParseConfig` 15 s, `FuzzHostParsers` 15 s, `FuzzStorageArithmetic` 10 s) | About 520,000 executions in total; no failures |
| Shipped configurations | `config.example.json` and every `examples/config.*.json` pass `LoadConfig` in tests |
| Synthetic HTML/JSON samples | Regenerated with the Go executable; byte-for-byte test passes |
| Headless Edge review | Desktop light and dark at 1440 px, 540 px narrow layout, and a status-filtered state inspected; demo screenshots refreshed. Print/PDF layout generated but not visually inspected |
| Linux amd64/arm64 cross-builds | Rebuilt; checksums in local `bin/SHA256SUMS` |
| `scripts/package-source.ps1` | `dist/infradoctor-source.zip` with forward-slash entries and no `.review`, `bin`, `dist`, `reports` or coverage files |

The source delivery archive is refreshed separately with forward-slash entry names. `govulncheck` and the Go 1.22 CI job are configured but have not yet run in hosted CI. The report redesign changes no check logic; post-edit Linux evidence is described below.

## Post-edit schema-1.1 Linux recheck

The updated source was tested on the same authorized Linux host, using Go 1.25.5, cgo/GCC, process-local caches and disabled dependency downloads. Full tests ran inside a temporary unprivileged network namespace; live host/systemd checks ran against the host using existing permissions. No workloads, services or host network settings were changed.

Initial schema-1.1 source archive SHA-256: `3fdabb3b917908cdf11d780c69d1bf88119873aa1a26e9b69924a8bb52258ede` (`latest-review.tar.gz`). The final source snapshot, including the subsequent logo/favicon assets and tests, is `2c6df6aac4a8732c716e09d994d0e41b9fad991806e8be85d2f4f333872727dd` (`delivery-review.tar.gz`). Both snapshots passed. Subsequent delivery edits only update documentation. These results supersede the historical schema-1.0 coverage above.

| Check | Actual result |
| --- | --- |
| Formatting and `go vet ./...` | Passed |
| Final `sh scripts/verify.sh` | Passed in isolated test networking: formatting, tidy, vet, race tests, native build, config validation, demo and five-result host capture |
| `go test -race -count=1 -coverprofile=coverage.out ./...` | Both packages passed; no race reports |
| `go test -count=1 ./...` | Both packages passed |
| Linux statement coverage | CLI 89.6%, doctor 91.3%, total 90.9% |
| Native executable and synthetic samples | Schema 1.1; generated JSON/HTML exactly matched shipped samples |
| Default real host capture | Five PASS results, including capacity and inodes; four typed percentage measurements |
| Updated systemd implementation | Existing active unit PASS; deliberately misspelled unit UNKNOWN with “confirm the unit name” guidance |
| Service/container subprocess deadlines | UNKNOWN with “per-check deadline” wording, using private process fixtures |
| Existing output path | Refused and preserved; automated test also confirms collection does not start |
| Second SIGINT and SIGTERM | Automated subprocess tests passed; each signal case also passed five focused repetitions on the four-fix candidate |

The initial signal-context implementation had a real data race: its goroutine read the same `ctx` variable that the timeout setup reassigned. Linux race detection reproduced this before the fix. A separate immutable signal-context reference removed the race. Second-signal tests deliberately block output through a pipe; they do not simulate an NFS mount or guarantee immediate exit from uninterruptible kernel I/O.

Masked active units and unrecognized load states have additional parser tests. The current suite also covers inode arithmetic, certificate-expiry warnings with local TLS fixtures, completed-result preservation on cancellation and per-check panic isolation. These tests do not imply live Docker health-state integration or external certificate validation against production endpoints.

Private evidence: `.review/recheck-final/evidence/` and `.review/recheck-final-evidence-20261221.tar.gz`, including the original race report, passing full-suite output, coverage, targeted runtime checks and redacted host reports. Final-snapshot files have the `delivery-` prefix. These remain excluded from source delivery. Windows post-edit coverage is 86.1% total (CLI 89.6%, doctor 86.0%); final Windows vet/tests and Windows/Linux amd64/Linux arm64 builds also passed. Windows race testing remains unavailable without a C compiler.

## Environment-robustness changes (Windows, 21 December 2026)

These changes postdate the Linux recheck above. The Linux results are in the next section.

| Change | Windows evidence |
| --- | --- |
| Stalled-mount bound: one shared `statfs` per mount, waited on only until the per-check deadline | A test `statfs` that never returns ends both mount checks at a 50 ms deadline with "may be stalled" guidance, with one call; under a parent deadline the result is the run-deadline UNKNOWN |
| `Execution environment` check | Fixture tests for host (cgroup v1 and v2), `/.dockerenv`, `/run/.containerenv`, systemd-nspawn, LXC, WSL (host), Kubernetes environment and cgroup v1 Docker/kubepods; raw marker content is not echoed |
| `Docker daemon` check | Fixture tests for matching, FQDN-matching and different hostnames, `DOCKER_HOST` notes, empty/malformed output, CLI failure and deadline; the daemon's name and endpoint never appear in results |
| `--html-out` / `--json-out` | A configured HTTP endpoint is contacted once for both files, with matching capture times; duplicate paths are rejected (exit 64), and an existing path refuses the run without leaving a partial file (exit 74) |
| `gofmt`, `go vet` (Windows and `GOOS=linux`) | Clean |
| `go test -count=1 ./...` on Go 1.25.0 and on `GOTOOLCHAIN=go1.22.12` | Both packages passed; 90.1% total statement coverage on Windows |
| `FuzzHostParsers` 8 s | No failures |

## Environment-robustness Linux recheck (21 December 2026)

Run on the same authorized host as above: Ubuntu 22.04.5 LTS, kernel 5.15.0-191-generic, x86_64, Go 1.25.5 with cgo/GCC, as an unprivileged user with existing Docker group access. The source was the packaged `dist/infradoctor-source.zip`, SHA-256 `80a7b455fdf55e93bd351e9933b5d321c0fbe5f92a6d679251cb69181d0d6771`, matching on both ends. Work ran in a fresh `/tmp/infradoctor-recheck.*` directory, which was removed afterwards. No containers were created, started or stopped, and no host settings were changed. Container markers and the alternate hostname existed only inside throwaway unprivileged user/mount/UTS namespaces.

| Check | Actual result |
| --- | --- |
| `sh scripts/verify.sh` in an isolated network namespace | Passed: formatting, tidy, vet, race tests (no race reports), native build, config validation, demo and host capture |
| Linux statement coverage | CLI 91.1%, doctor 93.0%, total 92.6%; every new stalled-mount, environment and Docker-daemon function covered |
| `go test -count=1 ./...` | Both packages passed |
| Synthetic samples | Linux-rendered HTML/JSON, written with `--html-out`/`--json-out`, matched the shipped samples byte for byte |
| Default real host capture | Six results, all PASS; `Execution environment` PASS (host) |
| `--html-out` + `--json-out` on the real host | Both files from one capture with matching capture time; text summary on stdout |
| Real marker files in a namespace with tmpfs over `/run` | `/run/.containerenv`: WARN (Podman); `/run/systemd/container` = lxc: WARN; = wsl: PASS |
| `KUBERNETES_SERVICE_HOST` set | WARN; the address is not recorded |
| `Docker daemon` against the real local daemon | PASS (this host); an absent container name is UNKNOWN |
| Explicit `DOCKER_HOST` to the local socket | PASS, noting that DOCKER_HOST is set, without its value |
| Real daemon answering while InfraDoctor runs under another hostname (UTS namespace) | WARN (other host); the daemon's hostname is not recorded |
| `DOCKER_HOST` pointing at a port with no daemon | UNKNOWN (could not be queried) |

Not verified live: the host had no Docker containers, so healthy/unhealthy/stopped states remain unit-tested only. The different-hostname case used the local daemon seen from another UTS namespace, not a daemon on a second machine. A stalled NFS/CIFS mount could not be reproduced without privileges; that bound is covered by the unit tests above.

Private evidence: `.review/env-recheck/evidence/` and `.review/env-recheck-evidence-20261221.tar.gz` (SHA-256 `3efc648a059c8c5fddeb61e5cd52ee6544e6464a124cec308e557e89b420674c`). Reports in it are redacted, and the live script asserts that no hostname or container name appears. Excluded from source delivery.

## Docker target gating and rounding (Windows and Linux, 21 December 2026)

Changes:
- `Docker daemon` PASS now also requires a local Docker target, from the default, `DOCKER_HOST` or the active Docker context.
- Containers are inspected only after that PASS.
- Utilization status is judged on the displayed one-decimal value.
- README documents that an abandoned `statfs` call holds one goroutine and OS thread.

| Check | Actual result |
| --- | --- |
| Windows `gofmt`, `go vet` (Windows and `GOOS=linux`), tests on Go 1.25.0 and `GOTOOLCHAIN=go1.22.12` | Clean and passing; 90.7% total coverage |
| New unit tests | 20 Docker target cases (DOCKER_HOST unix/loopback/remote/ssh, DOCKER_CONTEXT, config.json and DOCKER_CONFIG contexts, invalid names, inspect failure), endpoint classification, gate sharing/blocking/deadline, and rounding at 79.94/79.95/79.96/94.96/99.99 |
| Linux `sh scripts/verify.sh` (same host and isolation as above; source SHA-256 `8c2cd057097043840785e934675d1bc27ac265e0485a7b057620b58158fcf521`) | Passed, including race tests with no race reports; CLI 91.1%, doctor 93.4%, total 93.0% |
| Earlier live checks, rerun | All passed again (default capture, single-capture outputs, real marker files, Kubernetes environment, local daemon PASS) |
| Real daemon under another hostname; unreachable loopback `DOCKER_HOST` | WARN and UNKNOWN respectively; containers reported "not inspected" |
| `DOCKER_HOST` to a network address (TEST-NET, never contacted) | WARN "remote target" before any daemon query; containers not inspected; endpoint not recorded |
| Real `docker context create` contexts in a throwaway `DOCKER_CONFIG` | Network context selected by config.json: WARN; local-socket context: PASS; `DOCKER_CONTEXT` overriding config.json: WARN. Context names not recorded; the user's `~/.docker` was not touched |
| Rounding on the real host | Every utilization value displayed equals the measure that was judged |

The remote directory was removed afterwards. Private evidence: `.review/gate-recheck/evidence/` and `.review/gate-recheck-evidence-20261221.tar.gz` (SHA-256 `402b8b9d40b02b749eea9ccbb6bf8348d44aadbfdc00ab2e06c0781bc671fd60`).

Still not live-verified: real healthy/unhealthy/stopped containers (the host has none), a daemon on a second machine, and a real unresponsive NFS mount.

## v0.2 checks, incident replays and performance (Windows and Linux, 25 December 2026)

Changes, merged as pull requests #5 to #9:
- the check registry with stable IDs;
- fifteen new automatic checks, including pressure stall information, discovery of every local filesystem and the Docker container inventory;
- Start here, and a coverage reason on every UNKNOWN;
- at most two `statfs` calls in flight per run.

Each pull request was verified on its exact commit, exported with `git archive`, on the same Ubuntu 22.04 host as above (Linux 5.15.0-191-generic, Go 1.25.5, 8 vCPUs). The script ran in a fresh `/tmp/infradoctor-recheck.*` directory that was removed afterwards.

| Check | Actual result |
| --- | --- |
| Windows `gofmt`, `go vet` (Windows and `GOOS=linux`), tests on Go 1.25.0 | Clean and passing for every pull request |
| Hosted CI (Linux and Windows, latest Go and Go 1.22, `govulncheck`, Linux builds) | Green for every pull request before merge |
| Linux race tests in an unprivileged network namespace | Passed with no race reports; latest commit: CLI 92.4%, doctor 96.1%, total 95.8% |
| Linux host smoke test (real systemd, real mounts) | Passed; every result has an ID and a reason exactly when it is UNKNOWN |
| Committed demo samples | Byte-for-byte identical to the samples rebuilt on Linux |
| Live default run, existing permissions | 21 results, all established; Start here pointed at a pending reboot for 18 updated packages. Pressure read real PSI values (CPU some 5.5–6.1%). Discovery found `/boot`, `/dev/shm` and `/run` and skipped the root disk's three kubelet volume bind mounts, `ramfs` and `rpc_pipefs`. The inventory listed 4 running containers through the confirmed local daemon (Docker 29.1.5). No container was created or changed |
| Incident replays (`TestIncidents`, every OS) | All 12 pass; see below |
| Fuzzing (`FuzzAutomaticParsers`, 20 s) | Passed, about 100,000 executions, including mount discovery and the Docker parsers |

Incident replays: each one is a whole system state replayed through a full collection. The pinned conclusions are every status, the Start here area, status and headline, the exit code for each `--fail-on` policy, and that no private name survives `--redact`. The fixtures are reconstructed in kernel formats, not copied from a real host.

| Incident | Conclusion pinned by the replay |
| --- | --- |
| Healthy VM | All 21 results PASS, no Start here, exit 0 under every policy |
| Database volume full (not configured) | FAIL Local filesystems; "1 failure in storage." |
| Mail spool out of inodes, capacity fine | FAIL Local filesystems on inodes 99.4% |
| Root remounted read-only (superblock only) | FAIL Read-only filesystems, WARN I/O pressure, WARN Failed units; "1 failure and 1 warning in storage. Next, 1 warning in services." |
| Memory exhausted, 14 OOM kills | FAIL memory and swap, WARN memory pressure and OOM kills; "2 failures and 2 warnings in memory." |
| RAID 1 degraded and rebuilding | FAIL Software RAID |
| Crash-looping and OOM-killed containers | WARN Docker containers and OOM kills; memory first, containers next |
| NFS backup mount stalled | Its capacity and inode results UNKNOWN (timeout) after 1 s; discovery skipped it; "Nothing failed, but 2 checks could not be established…"; `--fail-on warn` exits 1 |
| Connection-tracking table full | FAIL Connection tracking; "1 failure in system limits." |
| Kernel oops and newer kernel installed | WARN Kernel taint and Reboot required; "2 warnings in the kernel." |
| Clock not synchronized | WARN Time synchronization |
| Run inside a container | WARN Execution environment; Read-only filesystems and Failed units UNKNOWN, not PASS |

Performance, from `.review/perf.sh`: 50 runs of each default report on the host above (Intel Xeon Gold 6230R, 8 vCPUs). The static binary was built with `-trimpath -ldflags='-s -w'` (8.4 MB). Peak memory is `ru_maxrss` from `wait4`, which counts the largest of the process and the commands it runs.

| Run | Wall time p50 / p95 / max | Peak memory p50 / max |
| --- | --- | --- |
| Default, text | 385 / 414 / 437 ms | 44.7 / 45.7 MiB |
| Default, JSON | 384 / 428 / 562 ms | 44.7 / 45.6 MiB |
| Default, HTML | 393 / 444 / 456 ms | 44.9 / 45.9 MiB |
| Docker inventory and failed units disabled (no subprocesses) | 264 / 267 / 268 ms | 9.9 / 9.9 MiB |

The budget of p95 under 3 s and peak memory under 50 MiB holds. InfraDoctor itself uses under 10 MiB; the 45 MiB peak of the default run is the `docker` command's, and the fixed 250 ms CPU sample is most of the wall time.

Still not live-verified: configured containers in every state (issue #4 needs a disposable Docker host), and a real unresponsive NFS server (covered by the replay and the statfs tests).

## Release decision

**v0.2.0: release.** The merged `main` (7f26417) has the same tree as the last commit verified above (4de08d2), and hosted CI passed on that commit before merge. Container states other than healthy and running are not live-tested (issue #4), so do not advertise them as live-tested.

**v0.1.0 (historical):** released after RELEASE_CHECKLIST.md was finished, the committed source was reviewed and hosted CI was green. Do not describe the initial host-network anomaly as a proven or fixed product bug.
