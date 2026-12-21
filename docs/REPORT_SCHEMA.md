# JSON report schema 1.1

One UTF-8 JSON object is emitted. `schema_version` identifies the report contract, independently of the CLI build version. Consumers should tolerate additional fields within schema 1.x; breaking field or status meaning changes require a new major schema version. The synthetic canonical example is [examples/demo-report.json](../examples/demo-report.json).

| Report field | Type | Meaning |
| --- | --- | --- |
| `schema_version` | string | `1.1` |
| `host` | string | Captured hostname, or `redacted-host` |
| `captured_at` | RFC3339 string | UTC collection start; demo fixture time in demo mode |
| `duration_ms` | nonnegative integer | Collection wall time in milliseconds, excluding output rendering; synthetic in demo mode |
| `demo` | boolean | True only for synthetic observations |
| `redacted` | boolean | Hostname and configured check labels were replaced |
| `summary` | string | Human-readable aggregate finding; not a system-health guarantee |
| `status_counts` | object | Integer counts for PASS, WARN, FAIL and UNKNOWN |
| `checks` | array | Four host checks, two results per mount, one per other configured target, and one `Docker daemon` result when containers are configured |

| Check field | Type | Meaning |
| --- | --- | --- |
| `name` | string | Unique configured label, fixed host label, or redacted category ordinal |
| `category` | string | Host, Storage, Network, HTTP, Service or Container |
| `status` | string | PASS, WARN, FAIL or UNKNOWN |
| `value` | string | Display observation; not a machine-readable numeric metric |
| `measure` | optional object | Numeric utilization: `value` (rounded to one decimal; the status is judged on this same value), `unit` (percent), `warn_at`, `fail_at`; omitted when no valid fixed-capacity measurement is available |
| `detail` | string | Interpretation and limits of the check |
| `threshold` | optional string | Applied utilization or HTTP status rule; absent when not applicable or not evaluated |
| `next_step` | string | Safe suggested follow-up, without automatic action |
| `duration_ms` | nonnegative integer | Execution time excluding queue wait; 0 for a queued canceled check or submillisecond execution |

Check order: execution environment, CPU, memory, load, each mount's capacity then inode result, TCP endpoints, HTTP endpoints, services, the Docker daemon check (when containers are configured), then containers. The `Execution environment` (Host) and `Docker daemon` (Container) checks keep their fixed names under redaction. They were added within schema 1.1 without changing any field, so consumers that count rows must allow for them. Each configured group retains its configuration order. Names are identities only within the report/configuration; this version does not provide persistent IDs across configuration changes. Redaction uses category ordinals and must not be used to infer identity across reordered configurations. Schema 1.1 adds optional numeric measures; consumers should use them rather than parsing the display string when present.

PASS establishes only the described condition. WARN indicates an intermediate state, threshold warning or redirect. FAIL indicates a utilization/availability/state rule was violated. UNKNOWN means insufficient evidence, unavailable counters/runtime/access, cancellation or unexpected data. A network per-check timeout is FAIL; a parent cancellation/deadline makes unfinished checks UNKNOWN. Completed results remain intact.

Counts and summary are recalculated by the renderer from check statuses. Elapsed values and demo values are observations, not timing guarantees. Consumer automation should use `status` and the explicit CLI exit policy, rather than parsing prose.
