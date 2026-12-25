# JSON report schema 1.2

One UTF-8 JSON object is emitted. `schema_version` identifies the report contract, independently of the CLI build version. Consumers should tolerate additional fields within schema 1.x; breaking field or status meaning changes require a new major schema version. The synthetic canonical example is [examples/demo-report.json](../examples/demo-report.json).

| Report field | Type | Meaning |
| --- | --- | --- |
| `schema_version` | string | `1.2` |
| `host` | string | Captured hostname, or `redacted-host` |
| `captured_at` | RFC3339 string | UTC collection start; demo fixture time in demo mode |
| `duration_ms` | nonnegative integer | Collection wall time in milliseconds, excluding output rendering; synthetic in demo mode |
| `demo` | boolean | True only for synthetic observations |
| `redacted` | boolean | Hostname and configured check labels were replaced, and discovered names removed |
| `summary` | string | Human-readable aggregate finding; not a system-health guarantee |
| `status_counts` | object | Integer counts for PASS, WARN, FAIL and UNKNOWN |
| `unknown_reasons` | optional object | UNKNOWN results counted by `reason`; omitted when every check established a state |
| `focus` | optional object | Where to start: `area` (such as `Storage`), `status` (the worst status in that area, or UNKNOWN when only gaps remain), `headline`, `evidence` (up to five strings), and optional `uncertainty`. Omitted when every check passed. See "Start here and coverage" in [REFERENCE.md](REFERENCE.md) |
| `checks` | array | The automatic checks that are not disabled, two results per mount, one per other configured target, and one `Docker daemon` result when containers are configured |

| Check field | Type | Meaning |
| --- | --- | --- |
| `id` | string | Stable check type ID, such as `host.memory` or `storage.capacity`; see `infradoctor --list-checks`. IDs are never renamed. Configured checks share their type's ID, so `id` plus `name` identifies a result within one report |
| `name` | string | Unique configured label, fixed built-in label, or redacted category ordinal |
| `category` | string | Host, Storage, Network, HTTP, Service or Container |
| `status` | string | PASS, WARN, FAIL or UNKNOWN |
| `value` | string | Display observation; not a machine-readable numeric metric |
| `measure` | optional object | Numeric utilization: `value` (rounded to one decimal; the status is judged on this same value), `unit` (percent), `warn_at`, `fail_at`; omitted when no valid fixed-capacity measurement is available |
| `detail` | string | Interpretation and limits of the check |
| `threshold` | optional string | Applied utilization or HTTP status rule; absent when not applicable or not evaluated |
| `next_step` | string | Safe suggested follow-up, without automatic action |
| `duration_ms` | nonnegative integer | Execution time excluding queue wait; 0 for a queued canceled check or submillisecond execution |
| `items` | optional array of strings | Names an automatic check discovered, such as failed units, read-only mount points or RAID arrays; at most 20. Omitted when there are none and always removed by redaction |
| `reason` | string on UNKNOWN only | Why the state was not established: `access`, `unsupported`, `timeout`, `dependency`, `unavailable`, `canceled` or `internal`. Absent for every other status |

Check order: execution environment, CPU, memory, swap, load, CPU pressure, memory pressure, I/O pressure, OOM kills, time synchronization, reboot required, kernel taint, file handles; each mount's capacity then inode result; local filesystems, read-only filesystems, software RAID; connection tracking, TCP endpoints; HTTP endpoints; failed units, services; the Docker daemon check (when containers are configured), then containers; the container inventory last. Disabled checks are absent. Built-in checks keep their fixed names under redaction. Each configured group retains its configuration order. Configured names are identities only within the report/configuration; redaction uses category ordinals and must not be used to infer identity across reordered configurations.

Schema 1.1 added optional numeric measures; consumers should use them rather than parsing the display string when present. Schema 1.2 adds `id`, `items`, `reason`, `unknown_reasons`, `focus` and fifteen automatic checks, without changing any existing field or status meaning. `focus` and `unknown_reasons` are derived from the checks, like `status_counts`; a report read without them can rebuild them. Consumers that count rows, or that matched checks by name, should match by `id` instead.

PASS establishes only the described condition. WARN indicates an intermediate state, threshold warning or redirect. FAIL indicates a utilization/availability/state rule was violated. UNKNOWN means insufficient evidence, unavailable counters/runtime/access, cancellation, unexpected data or an unsupported operating system. A network per-check timeout is FAIL; a parent cancellation/deadline makes unfinished checks UNKNOWN. Completed results remain intact.

Counts and summary are recalculated by the renderer from check statuses. Elapsed values and demo values are observations, not timing guarantees. Consumer automation should use `status` and the explicit CLI exit policy, rather than parsing prose.
