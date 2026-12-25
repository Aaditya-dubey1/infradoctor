<p align="center"><img src="assets/logo.svg" alt="InfraDoctor logo" width="72"></p>

<h1 align="center">InfraDoctor</h1>

<p align="center">A safe first look at an unfamiliar Linux server: run one static binary, change nothing, and get a health report you can share.</p>

<p align="center">
  <a href="https://github.com/Aaditya-dubey1/infradoctor/actions/workflows/ci.yml"><img src="https://github.com/Aaditya-dubey1/infradoctor/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/Aaditya-dubey1/infradoctor" alt="Go version">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT license"></a>
</p>

With no configuration, InfraDoctor checks a Linux server's CPU, memory, swap, load, CPU/memory/I/O pressure stalls, capacity and inodes of every local filesystem, OOM kills, clock synchronization, pending reboots, kernel faults, file handles, read-only remounts, software RAID, connection tracking, failed systemd units and crash-looping, unhealthy or OOM-killed Docker containers. Add the TCP ports, HTTP endpoints (with TLS-expiry warnings), systemd units and Docker containers you care about. It tells you where to start, explains every result with the threshold applied and a safe next step, and writes it as text, versioned JSON or a self-contained HTML report.

[![InfraDoctor HTML report (synthetic demo data)](examples/demo-desktop.png)](https://aaditya-dubey1.github.io/infradoctor/)

<p align="center"><b><a href="https://aaditya-dubey1.github.io/infradoctor/">Open the live demo report</a></b> · <a href="examples/demo-mobile.png">mobile layout</a> · <a href="https://aaditya-dubey1.github.io/infradoctor/demo-report.json">same capture as JSON</a></p>

<sub>Synthetic demo data, rendered from the current source on every push to <code>main</code>.</sub>

## Features

- **Tells you where to start.** The report opens with the area to investigate first (storage, memory, services and so on), its evidence, and what could not be checked and why.
- **Useful before you configure anything.** 19 automatic checks need no root and no config file; `--list-checks` shows each one with its stable ID, and any of them can be disabled.
- **Read-only and dependency-free.** Pure Go standard library; a single static binary for amd64 and arm64. It never restarts, cleans up or escalates privileges.
- **Honest statuses.** PASS / WARN / FAIL / UNKNOWN, where UNKNOWN is never reported as healthy: a missing unit, denied socket or stalled mount is UNKNOWN with the reason.
- **Built for pipelines.** `--fail-on` exit codes, a versioned JSON schema, and HTML plus JSON from one capture.
- **Knows where it is running.** It warns when it runs inside a container, and refuses to report containers from a Docker daemon on another machine.
- **Safe to share.** `--redact` replaces the hostname and configured labels and drops discovered names; reports contain no endpoints or raw runtime errors.
- **Accessible report.** Priority findings first, threshold meters, script-free status filters, light/dark/print styles, and status shown by icon and text, never color alone.

## How it differs

InfraDoctor is for the moment you get SSH access to a server and need to know, within minutes and without installing anything, what is wrong and what to do next. It complements monitoring rather than replacing it.

| Tool | Best at | InfraDoctor instead |
| --- | --- | --- |
| [goss](https://github.com/goss-org/goss) | Validating a server against the state you declare in YAML | Triages health with no expectations written in advance, and explains each finding with its threshold and a next step |
| [Netdata](https://github.com/netdata/netdata), [Glances](https://github.com/nicolargo/glances) | Watching live metrics with an agent or an interactive dashboard | Runs once, leaves nothing behind, and produces a report you can attach to a ticket or send to a client |
| [node_exporter](https://github.com/prometheus/node_exporter) + Prometheus | Long-term metrics, trends and alerting across a fleet | Needs no metrics stack, and checks service, endpoint, TLS and container state as well as host counters |

Use InfraDoctor before an incident handoff, a maintenance window or an audit, or on a server that has no monitoring yet.

## Install

Download a release binary and verify its checksum:

```sh
curl -fsSLO https://github.com/Aaditya-dubey1/infradoctor/releases/latest/download/infradoctor-linux-amd64
curl -fsSLO https://github.com/Aaditya-dubey1/infradoctor/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
sudo install -m 0755 infradoctor-linux-amd64 /usr/local/bin/infradoctor
```

Use `infradoctor-linux-arm64` on ARM servers. Releases after v0.1.0 also carry [build-provenance attestations](SECURITY.md#verifying-release-binaries): `gh attestation verify infradoctor-linux-amd64 --repo Aaditya-dubey1/infradoctor`.

Alternatively, with Go 1.22 or newer:

```sh
go install github.com/Aaditya-dubey1/infradoctor/cmd/infradoctor@latest
```

## Quick start

```sh
infradoctor                                        # automatic checks, text output
infradoctor --list-checks                          # every check and its ID; runs no checks
infradoctor --demo --html-out demo.html            # synthetic report; runs no checks
infradoctor --config config.json --check-config    # validate a configuration only
infradoctor --config config.json --html-out report.html --json-out report.json
```

Text output, abridged from the synthetic demo:

```text
$ infradoctor --demo --fail-on warn
InfraDoctor | demo-node-01 | 2026-12-21T05:30:00Z
DEMO — synthetic results, not an actual audit
Failures detected. Review findings and unknown checks before deciding on action.
Capture: 263 ms | PASS 23 | WARN 5 | FAIL 1 | UNKNOWN 1
Start here: 1 failure in storage. Next, 3 warnings in memory; then 2 more findings in 2 other areas.
  Evidence: FAIL /var/lib: 97.1%
  Uncertainty: Not established elsewhere: worker (source unavailable or unexpected).
Coverage: 29 of 30 checks established a state; 1 not established: 1 source unavailable or unexpected.
PASS    Host         CPU utilization          18.4% — 250 ms CPU sample; iowait is idle, guest time is not counted twice. …
  Threshold: WARN >= 80%; FAIL >= 95%
WARN    Host         Memory utilization       83.2% — Used memory based on MemAvailable, including reclaimable memory as available.
  Threshold: WARN >= 80%; FAIL >= 95%
  Next: Review memory trends and workload demand before changing resource limits.
WARN    Host         Memory pressure          some 24.6% · full 7.9% — Share of the last minute in which some tasks, or all non-idle tasks (full), …
  Threshold: WARN when some >= 20% of the last minute or full >= 5%; pressure never FAILs on its own
WARN    Host         OOM kills                2 — 2 processes killed by the kernel out-of-memory killer since boot (up 12 days).
  Next: Find which processes were killed in the kernel log (journalctl -k | grep -i 'out of memory'), then review …
FAIL    Storage      /var/lib                 97.1% — Used / (used + available) capacity; reserved blocks excluded from denominator. …
  Threshold: WARN >= 80%; FAIL >= 95%
  Next: Review df and identify growing data or logs. Agree on retention or capacity changes before deleting anything.
WARN    HTTP         Public website           200 · 41 ms — … TLS certificate chain expires in 9 days (2026-12-30).
  Next: Renew the TLS certificate before it expires and confirm automated renewal; do not disable certificate verification.
WARN    Service      Failed units             1 failed — systemd reports 1 unit(s) in the failed state. …
  Found: backup-nightly.service
  Next: Review each unit with systemctl status and journalctl -u; run systemctl reset-failed only after the cause is understood.
UNKNOWN Container    worker                   — — Docker inspect failed; check runtime, container name and existing access.
  Not established: source unavailable or unexpected
  Next: Ask the operator to verify the container and existing Docker access. Do not grant privileges solely for this report.
$ echo $?
2
```

A configuration names exactly what to check:

```json
{
  "mounts": ["/", "/var/log"],
  "tcp": [{"name": "HTTPS listener", "target": "127.0.0.1:443"}],
  "http": [{"name": "Public site", "target": "https://www.example.com/healthz"}],
  "services": ["nginx.service"],
  "containers": []
}
```

Starter configurations for a [web server](examples/config.web-server.json), [database](examples/config.database.json) and [Docker host](examples/config.docker-host.json) are in `examples/`. Every field is documented in [docs/CONFIGURATION.md](docs/CONFIGURATION.md).

## Use in CI or cron

```sh
infradoctor --config /etc/infradoctor.json --fail-on warn --json-out "health-$(date +%F).json"
```

| Exit | Meaning |
| --- | --- |
| 0 | Nothing triggered the `--fail-on` policy |
| 1 | `--fail-on warn`: a WARN or UNKNOWN result, no FAIL |
| 2 | A FAIL result (with `--fail-on fail` or `warn`) |
| 64 / 74 | Invalid arguments or configuration / output could not be written |

## How it works

```text
strict JSON config -> ordered jobs -> bounded worker pool (1-32) -> results in config order
                                            |
                 procfs / statfs / TCP / HTTP+TLS / systemctl / docker
                                            |
                      optional redaction -> text / JSON / HTML
```

- **Bounded concurrency with deterministic output.** A fixed worker pool runs every check under its own deadline; results keep configuration order regardless of completion order.
- **Cancellation that keeps evidence.** SIGINT/SIGTERM or `--run-timeout` marks unfinished checks UNKNOWN but keeps completed observations. A second signal restores default termination.
- **No hangs on stalled mounts.** `statfs` can block in the kernel on a dead NFS server and ignores cancellation, so each mount is probed once in its own goroutine. The checks stop waiting at their deadline; at most two calls are in flight per run, so stalled mounts can never pile up blocked threads. Discovery skips network and automount filesystems entirely.
- **Isolated failures.** A panicking check, including one inside a background probe, becomes UNKNOWN without the panic value; subprocess output is capped at 16 KiB and stderr is discarded.
- **Tested without a Linux box.** Checks read the system through an injected filesystem, clock, `statfs` and command runner, so every source is tested with healthy, failing, malformed and permission-denied fixtures on any OS. Twelve [incident replays](internal/doctor/testdata/incidents/README.md) then check whole reports end to end, including a full volume nobody configured, inode exhaustion, an ext4 remount, an OOM storm, a degraded RAID, crash-looping containers and a dead NFS server. Each replay pins every status, where Start here points and the exit codes, and proves that redaction removes every private name.
- **Fast and small.** On an 8-vCPU VM, the default run takes 385 ms median and 414 ms at p95; most of that is the fixed 250 ms CPU sample. InfraDoctor itself peaks at 9.9 MiB of memory; on a Docker host, the `docker` command it runs peaks at about 45 MiB.
- **Precise state mapping.** systemd uses `systemctl show`, because `is-active` reports a mistyped unit as "inactive". Docker containers are inspected only after the daemon is confirmed to be local.

Full behavior of each check, flag and limit: [docs/REFERENCE.md](docs/REFERENCE.md).

## Supported environments

| Environment | Support |
| --- | --- |
| systemd distributions (Ubuntu, Debian, RHEL, Rocky, Alma, Amazon Linux) on amd64/arm64 | Supported; static binaries also run on Alpine and other musl systems |
| VMs and cloud instances | Supported; readings describe the VM |
| NFS/CIFS mounts | Not discovered automatically; configure one under `mounts` to check it. A stalled mount is UNKNOWN at its deadline |
| No systemd (OpenRC, Devuan, WSL without systemd) | Service checks report UNKNOWN; everything else works (disable `service.failed_units` to drop that result) |
| Inside a container | Reported as WARN: CPU and memory would describe the whole host, not the container |
| Docker Engine on the same host | Supported; a remote `DOCKER_HOST` or Docker context is WARN and containers are not inspected |
| Podman, containerd, CRI-O, Kubernetes nodes | Not supported for container checks (Docker CLI only) |

Kernels older than 3.14 lack `MemAvailable`, so memory reports UNKNOWN; kernels older than 4.13 do not count OOM kills. Other architectures can be built from source.

## Development

```sh
make check     # gofmt, vet, tests
make race      # race detector (needs cgo and a C compiler)
make fuzz      # short fuzzing of the config and counter parsers
make build     # static Linux amd64/arm64 binaries with SHA256SUMS in dist/
```

CI runs tests on Linux and Windows with the latest Go and with Go 1.22, plus race detection, fuzzing, `govulncheck` and a host smoke run. Pushing a `v*` tag runs the tests again, then publishes the Linux binaries with checksums, build-provenance attestations and the tag's CHANGELOG section as release notes. Every push to `main` redeploys the live demo. Workflow actions are pinned to commit SHAs and kept current by Dependabot.

**Status:** v0.1.1 (the v0.1.0 program with attested release binaries). The v0.2 changes (19 automatic checks, Start here, coverage reasons, check IDs, `--list-checks` and `disable`) are on `main` and not yet released; see the [CHANGELOG](CHANGELOG.md). Linux behavior, including the race tests, is verified on Ubuntu 22.04. Docker container health states are unit-tested but not yet verified against live containers. See [docs/VALIDATION.md](docs/VALIDATION.md) for the evidence and [docs/RELEASE_CHECKLIST.md](docs/RELEASE_CHECKLIST.md) for open items.

## Documentation

- [docs/REFERENCE.md](docs/REFERENCE.md): every check, flag, exit code and design limit
- [docs/CONFIGURATION.md](docs/CONFIGURATION.md): configuration fields and validation rules
- [docs/REPORT_SCHEMA.md](docs/REPORT_SCHEMA.md): JSON report contract (schema 1.2)
- [docs/VALIDATION.md](docs/VALIDATION.md): what was tested, where, and with what results
- [CHANGELOG.md](CHANGELOG.md)
- [SECURITY.md](SECURITY.md): reporting vulnerabilities and verifying release binaries

## License

[MIT](LICENSE)
