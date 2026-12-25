# Changelog

## [0.2.0] - 2026-12-25

Zero-configuration release. With no configuration file, a run now covers 19 automatic checks, opens with where to start, and gives a reason for every result it could not establish. A v0.1 configuration file works unchanged unless one of its checks uses a new built-in label; see Changed for what else can differ.

### Added

- **Start here:** every report with a finding opens with the area to investigate first, such as storage or memory. It gives the evidence, the next area and what the report could not establish. It is derived only from the results, with no guessed causes.
- **Coverage:** every UNKNOWN result now says why: access denied, not supported on this system, timed out, blocked by another check, source unavailable, run canceled or internal error. Reports count them in a coverage section.
- **Fifteen automatic checks** that need no configuration and no root. Each has healthy, failing, malformed and permission-denied fixture tests:
  - **Host:**
    - CPU, memory and I/O pressure from pressure stall information (PSI, Linux 4.20+). It catches contention that utilization hides, with WARN at 20% "some" or 5% "full" over the last minute. Kernels without PSI give UNKNOWN, never zeros;
    - swap utilization;
    - OOM kills since boot (`/proc/vmstat`; WARN when any occurred);
    - time synchronization (the kernel flag `timedatectl` reports);
    - reboot required (distribution flag or a newer installed kernel of the same flavor);
    - kernel taint (WARN for flags that record an oops, warning, soft lockup, bad page or machine check);
    - system-wide file handles.
  - **Storage:**
    - every local filesystem besides the configured mounts, found in the mount table: capacity and inodes, with the paths listed. Network, FUSE, autofs, overlay, squashfs and pseudo filesystems are skipped, so the check never triggers an automount or waits on a remote server; bind mounts are counted once;
    - filesystems configured read-write in `/etc/fstab` but mounted read-only (FAIL; judged on mount and superblock flags, so an ext4 `errors=remount-ro` remount is caught);
    - software RAID (FAIL when an md array is degraded or inactive, WARN while it resynchronizes).
  - **Network:** connection-tracking table usage.
  - **Service:** failed systemd units (WARN, listing the units).
  - **Container:** every Docker container on this host that is restarting, dead, OOM-killed, unhealthy or exited with an error code (WARN, listing the containers). Containers are listed only after the Docker daemon is confirmed to be this host's; without Docker the result is PASS "not installed".
- **Incident replays:** twelve incidents, from a full volume nobody configured to a dead NFS server, replayed end to end in CI. Each one pins every status, where Start here points and the exit codes, and checks that redaction removes every private name. A healthy host must produce no finding.
- **Stable check IDs** such as `host.memory` and `storage.raid`, shown in every report and listed by `infradoctor --list-checks` with the access each check needs.
- **`disable` configuration field** to skip automatic checks by ID.
- **Report schema 1.2**, additive: every check has an `id`, and automatic checks list the names they found in `items` (at most 20). Text and HTML reports show them; `--redact` removes them. UNKNOWN results carry a `reason`, and reports add `unknown_reasons` and `focus`.

### Changed

- The default run produces 21 results instead of 6. Results counted or matched by name should be matched by `id` instead.
- Outside Linux, CPU, memory and load now say they require Linux instead of reporting an unreadable source.
- The new built-in labels (for example `Failed units`) are reserved, so a configured check can no longer use them.
- A new FAIL from the read-only or RAID check can change the exit code of an existing `--fail-on` setup. Both report established faults; disable them by ID if needed.
- At most two `statfs` calls are in flight per run, so many stalled mounts can no longer pile up blocked threads; filesystems waiting behind them are UNKNOWN with reason `timeout`.

### Fixed

- A panic inside a background filesystem probe or the shared Docker daemon check now becomes UNKNOWN for the dependent results instead of ending the process.

### Known limitations

- Tested revision `7f26417`: hosted CI on Linux and Windows. The same source was run live on Ubuntu 22.04 (kernel 5.15, amd64) with race tests, a default run and the performance measurements. The release commit changes only documentation.
- The Docker inventory ran live against four healthy, running containers. Restarting, dead, OOM-killed, unhealthy and failed containers, and configured container health states, are covered by unit tests and incident replays only ([issue #4](https://github.com/Aaditya-dubey1/infradoctor/issues/4)).
- Container checks support the Docker CLI only, not Podman, containerd or CRI-O. Without systemd, service checks report UNKNOWN. Pressure checks need a kernel with PSI enabled, and the RAID check covers Linux software RAID (md) only.
- Run inside a container, host checks describe the whole host and are reported as WARN.
- Performance was measured on one 8-vCPU VM: 385 ms median and 414 ms p95 for a default run. InfraDoctor itself peaks under 10 MiB; with the `docker` command it runs, the peak is about 45 MiB.

What was actually executed, where and with what results: [docs/VALIDATION.md](https://github.com/Aaditya-dubey1/infradoctor/blob/main/docs/VALIDATION.md).

## [0.1.1] - 2026-12-22

Release-tooling and documentation release. The program's checks, flags and reports are unchanged from v0.1.0.

- Release binaries now carry GitHub build-provenance attestations. Verify one with `gh attestation verify infradoctor-linux-amd64 --repo Aaditya-dubey1/infradoctor`.
- Publish the synthetic demo report, rendered from the current source, to GitHub Pages.
- Take release notes from this file.
- Pin workflow actions to commit SHAs at their Node 24 versions, keep them current with Dependabot, and stop persisting checkout credentials.
- Add a security policy with private vulnerability reporting.
- Show a sample of the text output in the README.

## [0.1.0] - 2026-12-22

First public release: point-in-time Linux health reports from one static, read-only Go binary.

### Checks

- **Host:** execution environment (WARN when running inside a container), CPU utilization from a 250 ms sample, memory from `MemAvailable`, and load average.
- **Storage:** df-style capacity and inode utilization per mount. A stalled NFS/CIFS mount reports UNKNOWN at its deadline instead of holding the run.
- **Network:** TCP connect, and HTTP status with TLS certificate-expiry warnings. Redirects are not followed and bodies are not recorded.
- **Services:** systemd units through `systemctl show`. A missing or mistyped unit is UNKNOWN; a masked unit is FAIL.
- **Containers:** Docker health state, inspected only after a `Docker daemon` check confirms the Docker target is local and the daemon reports this host.

### Reports

- Text, versioned JSON (schema 1.1) and a self-contained, accessible HTML report with priority findings and next steps, threshold meters, script-free status filters, and light, dark and print styles.
- `--html-out` and `--json-out` render several formats from one capture; existing files are never overwritten.
- `--redact` replaces the hostname and configured labels; no report contains endpoints or raw runtime errors.
- Utilization status is judged on the displayed one-decimal value, so 80.0% is never PASS against an 80% threshold.

### Operation

- `--fail-on none|fail|warn` exit codes for CI and cron, `--check-config` and `--run-timeout`.
- Strict configuration: unknown or duplicate fields, unsafe labels and out-of-range settings are rejected.
- Cancellation by SIGINT, SIGTERM or `--run-timeout` keeps completed results and marks the rest UNKNOWN; a second signal terminates normally. A panicking check becomes UNKNOWN.
- Starter configurations for web-server, database and Docker hosts.

### Build and release

- Go standard library only. Static linux/amd64 and linux/arm64 binaries with SHA-256 checksums, published by a tag-triggered workflow.
- CI on Linux and Windows with the latest Go and Go 1.22, plus race detection, fuzzing, `govulncheck` and a host smoke run.
- MIT license.

### Known limitations

- Tested revision `9ada7c7`: hosted CI on Linux and Windows. The same Go source was also run live on Ubuntu 22.04 (kernel 5.15, amd64).
- Docker container health states are unit-tested only; the live Docker daemon checks ran against a host with no containers.
- Container checks support the Docker CLI only, not Podman, containerd or CRI-O. Without systemd, service checks report UNKNOWN.
- Run inside a container, host checks describe the whole host and are reported as WARN.

What was actually executed, where and with what results: [docs/VALIDATION.md](https://github.com/Aaditya-dubey1/infradoctor/blob/main/docs/VALIDATION.md).
