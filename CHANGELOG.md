# Changelog

## Unreleased — v0.1.0 candidate

- Split configuration, host/network/service checks, execution and result types into focused files.
- Reject duplicate/null/unknown configuration fields, invalid endpoint authorities and ports, unsafe labels, ambiguous check names and out-of-bounds settings.
- Distinguish parent cancellation from endpoint failure, propagate Linux SIGTERM and add an optional overall cancellation deadline.
- Correct filesystem utilization to use df-style usable capacity and test reserved-block behavior.
- Validate CPU/memory/load counters, cap subprocess output and avoid publishing raw runtime errors.
- Add build/schema version output, configuration-only validation and copied label-redacted reports.
- Add report summary, status counts, thresholds, check/capture timing and safe next steps to versioned JSON, text and responsive self-contained HTML.
- Generate labeled synthetic examples with the Go renderer; retire the separate Python template approximation.
- Expand deterministic local-only tests and configure Windows/Linux CI, Linux race testing, host smoke checks and cross-compilation.
- Document configuration, report schema, commercial scope, actual validation evidence and remaining release gates.
- Query systemd with `systemctl show` so a mistyped or missing unit is UNKNOWN instead of FAIL; masked units are FAIL and maintenance/refreshing are WARN.
- Report subprocess per-check timeouts as per-check deadlines rather than run deadlines.
- Refuse an existing `--out` path before collecting, so a finished capture is never discarded.
- Restore default signal handling after the first interrupt/SIGTERM; a second signal requests normal OS termination. Separate the signal context from the timeout context to avoid a reproduced data race; automated Linux tests exercise second SIGINT/SIGTERM against blocked output. Uninterruptible kernel I/O remains an OS limit.
- Treat unexpected systemd load/active states as UNKNOWN, and apply the masked-unit FAIL policy even when the unit is active.
- Add inode observations, optional numeric utilization measures and report schema 1.1, plus verified-TLS certificate-expiry warnings.
- Preserve completed observations during cancellation and isolate individual check panics without leaking panic data.
- Redesign the HTML report: overall verdict, severity-sorted priority findings with next steps, utilization meters with threshold ticks, script-free status filters, light/dark themes, print styling, icon-plus-text status labels and forced-colors support.
- Add starter configurations for web-server, database and Docker hosts, validated by tests.
- Add fuzz targets for configuration parsing, procfs/systemd parsers and storage arithmetic.
- Add portable source packaging scripts (forward-slash ZIP paths) and extend CI with a Go 1.22 job, fuzz smoke runs, govulncheck and release checksums.
- Bound filesystem checks by the per-check deadline: each mount is queried once, and a stalled network mount reports UNKNOWN instead of holding the whole run.
- Add an `Execution environment` host check that reports WARN when container markers show the tool is not running on the host.
- Add a `Docker daemon` check, when containers are configured, that reports WARN if `DOCKER_HOST` or a Docker context points at another machine; the daemon's name is not recorded.
- Add `--html-out` and `--json-out` so HTML and JSON (and optionally `--out`) are rendered from one capture; if any file fails, all files of the run are removed.
- Document supported and unsupported Linux, container and Docker environments.
- Require a local Docker target (from the default, `DOCKER_HOST` or the active Docker context) as well as a matching daemon hostname for `Docker daemon` PASS. Inspect containers only after that PASS; otherwise report them as UNKNOWN "not inspected".
- Judge utilization status on the displayed one-decimal value, so a reading shown as 80.0% is never PASS against an 80% threshold.
- License the project under MIT.
- Add a tag-triggered release workflow that re-verifies, builds version-stamped static Linux binaries and publishes them with SHA-256 checksums; add a Makefile shared by CI and releases.
- Move reference documentation into `docs/` and shorten the README.

No release has been tagged or published. See [docs/VALIDATION.md](docs/VALIDATION.md) for what was actually executed.
