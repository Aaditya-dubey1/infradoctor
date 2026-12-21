# InfraDoctor reference

Detailed behavior of every check, the CLI, exit codes and design limits. For configuration fields see [CONFIGURATION.md](CONFIGURATION.md); for the JSON contract see [REPORT_SCHEMA.md](REPORT_SCHEMA.md).

## Checks and guarantees

| Check | Meaning and limits |
| --- | --- |
| Execution environment | WARN when container markers (`/.dockerenv`, `/run/.containerenv`, `/run/systemd/container`, Kubernetes environment, `/proc/1/cgroup`) show the tool is not on the host; a heuristic, not proof |
| CPU | 250 ms procfs sample; guest time excluded from double counting, iowait treated as idle |
| Memory | Used percentage derived from MemTotal and MemAvailable |
| Load | 1/5/15-minute values; PASS means readable counters, with no load-health threshold |
| Storage | `used / (used + available)`; reserved blocks excluded from denominator; `df` rounds up while this tool shows one decimal |
| Inodes | Used/total inode percentage for each configured mount; filesystems reporting no fixed inode limit show informational n/a |
| TCP | Connection established to an explicitly configured host:port; no application protocol test |
| HTTP | GET to an explicit health URL; verified TLS, no proxy or redirect following; bodies are not recorded |
| Certificate expiry | HTTPS chains expiring within the configured warning window can turn a successful response into WARN; verification remains enabled |
| systemd | Explicit unit load and active state via `systemctl show`; an unknown unit name is UNKNOWN, not FAIL; no application-level guarantee |
| Docker daemon | Added when containers are configured. PASS requires both a local Docker target (Unix socket, named pipe or loopback TCP, whether set by default, `DOCKER_HOST` or the active Docker context) and a daemon reporting this host's hostname. A network target is WARN even when the hostnames match. Containers are inspected only after this check passes; otherwise they are UNKNOWN "not inspected". Neither the endpoint nor the daemon's name is recorded |
| Docker | Explicit container runtime state and existing health probe; running without a probe does not establish application health |

Four host checks always run: execution environment, CPU, memory and load. The default mount is `/`, with separate capacity and inode observations, giving six default results. Network, service and container checks are opt-in. systemd and Docker require their existing CLIs and existing permissions; do not grant new privileges for a report. A missing unit is UNKNOWN; masked units and load errors are FAIL. Unavailable runtime, uncertain object existence or inspection access produces UNKNOWN.

Statuses are **PASS**, **WARN**, **FAIL**, and **UNKNOWN**. Unknown is never a claim of health. Resource thresholds default to WARN at 80% and FAIL at 95%; agree on thresholds appropriate to the workload. Status is judged on the displayed one-decimal value, so a reading shown as 80.0% is WARN.

## CLI

| Flag | Purpose |
| --- | --- |
| `--config FILE` | Strict JSON configuration, merged with documented defaults |
| `--check-config` | Validate only; no procfs, network, service or container diagnostics |
| `--version` | Build version and report schema; no diagnostics |
| `--demo` | Embedded synthetic fixture; incompatible with `--config` |
| `--format text\|json\|html` | Output format; default text |
| `--out FILE` | Write the `--format` output to a new file instead of stdout; an existing path is refused before any checks run |
| `--html-out FILE` / `--json-out FILE` | Also write HTML / JSON to new files from the same capture; combinable with each other and with `--out`. If any file cannot be written, every file of the run is removed |
| `--redact` | Replace hostname and configured mount/endpoint/unit/container labels |
| `--run-timeout 30s` | Optional run cancellation deadline, from 0 (disabled) to 1h |
| `--fail-on none\|fail\|warn` | Status-to-exit policy; default none |

Output paths must not already exist. Files are requested with mode 0600 on Unix; Windows access is governed by the directory's ACLs. Review the results before sharing them.

| Exit | Meaning |
| --- | --- |
| 0 | No finding triggers the selected policy; with `none`, this does not imply health |
| 1 | `warn` policy: WARN or UNKNOWN exists, without a FAIL |
| 2 | `fail` or `warn` policy: FAIL exists |
| 64 | Invalid arguments, configuration or initialization |
| 74 | Output could not be created or written |

Cancellation marks unfinished/in-flight checks UNKNOWN, retaining completed observations. Individual network deadlines produce FAIL because the endpoint did not meet the configured response bound. Subprocess inspection timeouts produce UNKNOWN. A parent run deadline produces UNKNOWN for unfinished checks. Use `--fail-on warn` when incomplete collection should cause a nonzero exit.

## Design limits

Workers are bounded to 1-32; at most 200 configured targets supplement the four host checks. Each mount produces capacity and inode results, and configured containers add one Docker daemon check, so the maximum is 404 observations. Per-check deadlines are 1-60 seconds. Subprocess stdout retention is capped at 16 KiB; raw stderr is discarded.

Linux handles interrupt and SIGTERM; after the first signal, default handling is restored, so a second signal requests normal OS termination. This has an automated Linux regression test against blocked output.

Each mount is queried once with `statfs`. If that call blocks (for example on a stalled NFS mount), its checks report UNKNOWN at the deadline and the run continues, leaving the call behind in the background. Each abandoned call keeps one goroutine and its OS thread blocked until the kernel returns or the process exits. That is harmless for this short-lived CLI, but it would accumulate if the checks were ever reused in a long-running process. Local procfs reads are not cancellable, and uninterruptible kernel I/O can delay process exit, so neither deadline is a hard whole-process wall-clock bound.

The tool performs no remediation, restarts, SSH collection, multi-host scanning or privilege escalation. A GET or TCP connection still creates traffic and may cause server-side logging; use dedicated health endpoints that are safe to call. Plain HTTP is accepted for explicitly configured targets, including loopback examples, and has no TLS confidentiality.

## HTML report

The report opens with an overall verdict and status counts, then a **priority findings** section (FAIL, then WARN, then UNKNOWN) with each observation, threshold and safe next step. Utilization checks show a meter with WARN/FAIL threshold ticks. The full results table can be filtered by status without JavaScript. The report follows the reader's light or dark preference, prints on white, and stacks fields on small screens. It is self-contained (no scripts, fonts or network requests), uses Go's escaping template engine, and always pairs status color with an icon and text.

`--redact` replaces identifying labels; it retains measurements, status, timing and generated interpretations. It is not an arbitrary secret scrubber or a promise of anonymity. Endpoints and raw runtime errors are not included in generated reports.

## Development notes

On PowerShell, quote dotted Go flag arguments: `go test '-coverprofile=coverage.out' ./...`.

`sh scripts/verify.sh` runs the release checks on Linux/WSL, including race tests and a local host smoke run with no configured network targets. On a Kubernetes node, an ephemeral-port range that overlaps NodePorts can interfere with loopback test listeners; isolate the test network with `unshare -Urn sh -c 'ip link set lo up; sh scripts/verify.sh'`. This changes only the temporary namespace's loopback interface.

Regenerate the committed synthetic samples with `sh scripts/render-demo.sh` (or `scripts/render-demo.ps1` on Windows); both use the real Go renderer. `scripts/package-source.sh` (or `.ps1`) builds a source ZIP with forward-slash paths that excludes local evidence, binaries and reports.
