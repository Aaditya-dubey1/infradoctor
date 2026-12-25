# Release checklist

Cross-compiling Linux binaries is not evidence of Linux runtime correctness. Do not mark CI, race detection, production usage or a Linux live run as passed based on compilation or synthetic samples.

## Open items

- [ ] Verify real Docker unhealthy, restarting, OOM-killed and failed container states, configured and discovered ([issue #4](https://github.com/Aaditya-dubey1/infradoctor/issues/4)). It needs a disposable Docker host; no test containers are created on shared servers.
- [ ] Optional: confirm the stalled-mount UNKNOWN against a real unresponsive NFS mount. The incident replay and the `statfs` tests cover it.
- [ ] Visually check the print/PDF layout of a real report.
- [ ] Update portfolio claims to the verified state.

## v0.2.0 (2026-12-25)

- [x] Every pull request (#5 to #9) verified on its exact commit on Ubuntu 22.04: native build, race tests, host smoke test, demo samples rebuilt and compared byte for byte, and a live default run with existing permissions. See VALIDATION.md.
- [x] Hosted CI green for every pull request before merge.
- [x] All twelve incident replays pass on Linux and Windows.
- [x] Performance within budget (p95 under 3 s, peak memory under 50 MiB): 414 ms p95 for a default run, 45.9 MiB worst peak including the `docker` command.
- [x] The merged `main` (7f26417) has the same tree as the last verified commit (4de08d2).
- [x] Tested revision, limitations and environment recorded in the v0.2.0 section of `CHANGELOG.md`, which is also the release notes.
- [x] Tagged and published v0.2.0 (release workflow run 51741684917, commit cfdc69f). The downloaded assets matched SHA256SUMS, and one build-provenance attestation, built from `refs/tags/v0.2.0` at cfdc69f, covers both binaries' digests. The published amd64 binary reported `v0.2.0`, schema 1.2, on the Ubuntu 22.04 host, and all 21 default checks established a state.

## v0.1.0 (2026-12-22)

Its open items are listed under Open items above.

### Local evidence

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

### Gates before release and client delivery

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
- [x] Hosted CI green on GitHub Actions (run 50848412348, commit 2343a9d): Linux and Windows tests on stable Go, the Go 1.22 job, Linux race tests, fuzz smoke, host smoke check, `govulncheck` and Linux cross-builds. The first hosted runs exposed two Windows-only CI issues, both fixed: CRLF checkouts (fixed with `.gitattributes`) and PowerShell splitting `-coverprofile=coverage.out` (test steps now run in bash).
- [x] License chosen: MIT (`LICENSE`). Client-specific configurations and reports are governed by each client agreement.
- [x] Release workflow (`.github/workflows/release.yml`): a `v*` tag re-runs vet and race tests, builds version-stamped static Linux binaries with `make build`, and publishes them with SHA256SUMS via the runner's `gh` CLI.
- [x] Git history initialized; the committed source (57 files) was checked for private paths, office hostnames, IPs, VPN names, passwords and tokens before the first push. Workflows use only first-party `actions/*` actions. Every workflow defaults to `contents: read`; `contents: write` and attestation permissions are granted only to the tag-triggered release job, and `pages: write` only to the Pages deploy job.
- [x] Repository published at github.com/Aaditya-dubey1/infradoctor on the owner's instruction; hosted CI passing on the pushed revision.
- [x] Tagged and published v0.1.0 on the owner's instruction (release workflow run 50983741937, commit 9ada7c7); the downloaded assets matched SHA256SUMS.
- [x] Tested revision, limitations and environment recorded in the v0.1.0 section of `CHANGELOG.md`, which is also the release notes. Later releases take their notes from their CHANGELOG section (`make release-notes`).
- [x] Supply chain: workflow actions pinned to commit SHAs on their Node 24 versions and updated by Dependabot; checkouts do not persist credentials; releases after v0.1.0 carry build-provenance attestations; `SECURITY.md` with private vulnerability reporting.
- [ ] Update portfolio claims to the verified state.

No account eligibility, hosted workflow execution or publication is implied by local changes.
