# v0.1.0 release checklist

This is a development candidate. Cross-compiling Linux binaries is not evidence of Linux runtime correctness.

## Local evidence

- [x] Original Windows baseline: vet, unit tests and build passed before refactoring.
- [x] Expanded Windows tests and coverage recorded; see VALIDATION.md.
- [x] Windows build and Linux amd64/arm64 cross-compilation completed.
- [x] Go-generated synthetic HTML/JSON examples replace the preview renderer's output.
- [x] Configuration-only validation and version output verified using the executable.
- [x] Strict configuration parsing, cancellation, ordering/concurrency, network/TLS behavior, command states, escaping and redaction tested.
- [x] Delivery scope, acceptance, support limits and licensing decisions documented.
- [x] Authorized Linux native build, unit tests and race tests passed; post-edit schema-1.1 coverage is 90.9% total. See VALIDATION.md for snapshot identifiers.
- [x] Real Linux procfs/filesystem values reviewed against independent readings; SIGTERM, parent deadline, loopback HTTP/TCP and active systemd checks verified.
- [x] Real Docker missing-object, unavailable-CLI and denied-socket behavior verified; no runtime privileges added.
- [x] Updated systemd check tested against a real active unit and a deliberately misspelled unit; per-check deadline wording verified.
- [x] Signal-context data race reproduced and fixed; automated Linux second-SIGINT/SIGTERM blocked-output tests pass.
- [x] Initial host-network HTTP anomaly retained in evidence; isolated test networking used for the passing full suite.
- [x] Private evidence downloaded and the isolated remote test directory removed.

## Remaining gates before release/client delivery

- [x] Run `sh scripts/verify.sh` on an owned/authorized Linux host; save output, OS, architecture, Go version and tested source checksum. Source is not yet committed.
- [x] Linux race tests pass with cgo and GCC.
- [x] Review actual Linux CPU/memory/filesystem observations against local tools, including df's rounding difference. CPU sample windows differ; fixture tests validate its arithmetic.
- [ ] Verify real Docker healthy/unhealthy/running/stopped states if advertising that integration as live-tested. The authorized daemon had zero running containers, and no test containers were created; those states currently have fake-runner unit evidence only. Real active systemd and Docker access/error cases passed.
- [x] Review desktop/mobile synthetic report screenshots and confirm readability.
- [x] Declared Go 1.22 minimum tested locally with go1.22.12 (vet and tests passed); CI has a Go 1.22 job.
- [x] Fuzz targets for configuration, procfs/systemd parsers and storage arithmetic ran locally without failures.
- [x] Redesigned report reviewed in light, dark, narrow and filtered states; demo screenshots refreshed.
- [x] Portable source ZIP produced by `scripts/package-source.ps1` (forward-slash paths, private files excluded).
- [x] Run `sh scripts/verify.sh` on Linux against the final source, including the redesigned report, logo assets and new fuzz seeds/inode/certificate tests. Full race tests and uncached unit tests passed; snapshot checksum is in VALIDATION.md.
- [x] Re-run `sh scripts/verify.sh` on Linux against the environment-robustness changes (stalled-mount bound, `Execution environment`, `Docker daemon`, `--html-out`/`--json-out`). Race tests passed; the default capture has six results with `Execution environment` PASS on the host; real marker files give WARN. See VALIDATION.md.
- [x] With the real local Docker daemon, `Docker daemon` is PASS; seen from another hostname it is WARN; an unreachable `DOCKER_HOST` is UNKNOWN.
- [x] Docker target gating: network `DOCKER_HOST` and real network Docker contexts give WARN before any daemon query; containers are not inspected unless `Docker daemon` passes. Utilization status matches the displayed value. Verified on Linux; see VALIDATION.md.
- [ ] Optional: confirm the stalled-mount UNKNOWN against a real unresponsive NFS mount.
- [ ] Visually check the print/PDF layout of a real report.
- [ ] Observe `govulncheck` and the Go 1.22 job passing in hosted CI.
- [x] License chosen: MIT (`LICENSE`). Client-specific configurations and reports are governed by each client agreement.
- [x] Release workflow (`.github/workflows/release.yml`): a `v*` tag re-runs vet and race tests, builds version-stamped static Linux binaries with `make build`, and publishes them with SHA256SUMS via the runner's `gh` CLI.
- [ ] Initialize/review Git history, check the exact staged source for private data and review action references/permissions.
- [ ] With explicit publication instruction, create/push the repository and observe hosted CI passing on the committed revision.
- [ ] Record the final tested revision, limitations and environment in release notes.
- [ ] With explicit instruction, tag/publish v0.1.0 and update portfolio claims to the verified state.

Do not mark CI, race detection, production usage or a Linux live run as passed based on compilation or synthetic samples. No account eligibility, hosted workflow execution or publication is implied by local changes.
