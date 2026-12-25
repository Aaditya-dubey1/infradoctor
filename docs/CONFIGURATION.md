# Configuration reference

`--check-config` validates without executing diagnostics. An omitted config uses defaults. An object overrides only supplied fields; use `[]` to disable an optional group. The automatic checks run unless their IDs are listed in `disable`; run `infradoctor --list-checks` for the IDs.

| Field | Default | Accepted values |
| --- | --- | --- |
| `timeout_seconds` | 5 | Integer 1-60 per check |
| `workers` | 4 | Integer 1-32 |
| `warn_percent` | 80 | Number greater than 0 and less than fail_percent |
| `fail_percent` | 95 | Number greater than warn_percent and at most 100 |
| `cert_warn_days` | 14 | Integer 0-365; 0 disables expiry warnings while keeping TLS verification enabled |
| `mounts` | `["/"]` | Unique, clean absolute Linux paths; no trailing slash except `/`; maximum 4096 bytes each |
| `tcp` | Empty | Objects with `name` and `target` |
| `http` | Empty | Objects with `name` and `target` |
| `services` | Empty | Explicit systemd unit names |
| `containers` | Empty | Explicit Docker container names/IDs |
| `disable` | Empty | Distinct IDs of automatic checks to skip, such as `"service.failed_units"`. Configured checks (`storage.capacity`, `network.tcp` and so on) are removed by removing their targets instead |

Configuration is at most 1 MiB and contains at most 200 configured targets in addition to the automatic checks. Each mount generates two results (capacity and inodes); every other configured target generates one, and configuring any container adds one `Docker daemon` result, so 200 mounts produce 419 results with all 19 automatic checks. Labels are globally unique and cannot reuse a built-in check's label (`Execution environment`, `CPU utilization`, `Memory utilization`, `Swap utilization`, `Load average`, `CPU pressure`, `Memory pressure`, `I/O pressure`, `OOM kills`, `Time synchronization`, `Reboot required`, `Kernel taint`, `File handles`, `Local filesystems`, `Read-only filesystems`, `Software RAID`, `Connection tracking`, `Failed units`, `Docker containers`, `Docker daemon`) or a generated `Inodes /path` label. Other than mount-derived labels, labels are at most 128 UTF-8 bytes. Labels cannot be empty, contain control characters or have surrounding whitespace. Service/container names cannot start with `-` or contain spaces, path separators, or wildcard characters.

JSON must be one object. Keys are case sensitive and lowercase. Unknown fields, duplicate keys (including escaped equivalents), `null` anywhere, extra JSON values, malformed values and invalid field types are rejected before diagnostics run. Nested structures are limited to 16 levels.

TCP targets require a hostname or IP and numeric port 1-65535. IPv6 must be bracketed: `[::1]:8080`. Hostnames use ASCII DNS labels; use an ASCII/Punycode hostname if necessary. Named ports, an empty host, invalid labels and bracketed non-IPv6 hosts are rejected.

HTTP targets require `http://` or `https://`, a valid host, and a port in 1-65535 if supplied. Credentials and non-empty URL fragments are rejected. Targets are limited to 8192 bytes. Query strings are allowed, but avoid credentials in configuration. TLS verification remains enabled. Redirects are reported as WARN without following them. Plain HTTP is allowed only through your explicit configuration; use a safe dedicated health endpoint.

```json
{
  "timeout_seconds": 5,
  "workers": 4,
  "warn_percent": 80,
  "fail_percent": 95,
  "mounts": ["/"],
  "tcp": [{"name": "Local application TCP", "target": "127.0.0.1:8080"}],
  "http": [{"name": "Local application readiness", "target": "http://127.0.0.1:8080/health"}],
  "services": [],
  "containers": [],
  "disable": []
}
```

A host that runs no systemd-managed workloads, or whose failed units are known and accepted, can skip that check while keeping the rest:

```json
{"disable": ["service.failed_units"]}
```

Disabling hides a source of evidence. Prefer fixing or resetting a known failed unit, so that a new failure is still reported.

The example assumes a listener you have started and authorized locally. Validation checks syntax and bounds; it does not resolve DNS, verify mount existence, contact endpoints or establish runtime permissions.
