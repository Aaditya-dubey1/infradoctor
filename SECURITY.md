# Security policy

## Supported versions

Security fixes are made on the latest release only.

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub: open the repository's
**Security** tab and choose **Report a vulnerability**. Do not open a public
issue for a suspected vulnerability.

Include the InfraDoctor version (`infradoctor --version`), the configuration or
flags involved, and the steps to reproduce. You can expect an acknowledgement
within 7 days.

## Scope

InfraDoctor is designed to be read-only: it never restarts services, deletes
files or escalates privileges. Reports never contain configured endpoints or
raw runtime errors, and `--redact` also replaces the hostname and configured
labels. Reports of behavior that breaks these guarantees are in scope, for
example:

- a check that changes host state;
- a report that contains an endpoint or raw error text, or a redacted report
  that reveals the hostname or a configured label;
- a crafted configuration or command output that causes a crash or hang
  beyond the documented deadlines.

## Verifying release binaries

Releases after v0.1.0 carry GitHub build-provenance attestations. Verify a
downloaded binary with the GitHub CLI:

```sh
gh attestation verify infradoctor-linux-amd64 --repo Aaditya-dubey1/infradoctor
```
