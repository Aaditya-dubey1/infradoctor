# Changelog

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
