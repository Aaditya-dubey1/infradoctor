# Incident replays

Each directory is one incident, replayed end to end by `TestIncidents` in `incidents_test.go`. The test builds the whole system the checks read, runs a full collection and checks the conclusions. It needs no Linux host and no root.

## Layout

- `_base/root/` is a healthy Ubuntu 22.04 VM in the kernel's own file formats: `/proc`, `/etc/fstab`, `/lib/modules`. `/proc/stat` and `/proc/stat.2` are the two CPU samples taken 250 ms apart.
- `_base/incident.json` holds that VM's hostname, kernel clock state, `statfs` answers and recorded command output.
- `<incident>/incident.json` describes what went wrong and overrides only what changed:

| Field | Meaning |
| --- | --- |
| `description` | What happened and what the report must conclude |
| `files` | Files that replace base files; `null` removes one |
| `append` | Lines added to a base file, such as a new mount |
| `statfs` | `statfs` answers by mount point; `"stall": true` never returns, like a dead NFS server |
| `commands` | Output by exact command line; a command not listed is not installed, and `"fail": true` exits nonzero |
| `clock` | Kernel clock state (`synced`, `est_error_us`) |
| `config` | Configuration, as in a configuration file |
| `expect` | The conclusions below |

`expect` contains:

| Field | Meaning |
| --- | --- |
| `statuses` | Status by check ID, or by ID and result name. **Every other result must be PASS**, so an incident also proves that nothing else raised an alarm |
| `reasons` | UNKNOWN reasons by ID and result name |
| `focus` | Where Start here points: area, status and the exact headline; `null` when every check passed |
| `exit` | Exit code for each `--fail-on` policy |
| `private` | Names that must appear in the report and must not survive `--redact` in text, JSON or HTML |

## Incidents

| Incident | The report must conclude |
| --- | --- |
| `healthy-vm` | Every result PASS, no Start here: no false alarm |
| `database-volume-full` | FAIL on an unconfigured data volume at 97%, found by discovery |
| `mail-spool-inodes-exhausted` | FAIL on inodes (99.4%) while capacity is fine |
| `root-remounted-read-only` | FAIL on an ext4 `errors=remount-ro` remount visible only in the superblock flags; I/O pressure and the failed units follow |
| `memory-exhaustion-oom-kills` | FAIL on memory and swap, with memory pressure and 14 OOM kills as evidence |
| `raid1-degraded-rebuilding` | FAIL while a RAID 1 array rebuilds onto a replacement disk: a rebuild is not redundancy |
| `container-crash-loop` | WARN on a crash-looping and an OOM-killed container, and on the kernel's OOM kill |
| `nfs-backup-mount-stalled` | UNKNOWN (timed out) for a configured NFS mount whose server stopped answering, never PASS; discovery skips it; the run still finishes |
| `conntrack-table-full` | FAIL when the connection-tracking table is full, while CPU, memory and disks look normal |
| `kernel-oops-pending-reboot` | WARN on taint flags D and W and on an installed but not running kernel |
| `clock-not-synchronized` | WARN when no time service has synchronized the kernel clock |
| `run-inside-container` | WARN that results describe a container's view, with the checks that could not be established listed instead of passed |

The fixtures are reconstructed in the exact formats Linux produces; they are not copies of any real host, and every name and address in them is invented. To add an incident, copy the closest directory, change what the incident changed, and run `go test -run TestIncidents -v ./internal/doctor` to see the full report.
