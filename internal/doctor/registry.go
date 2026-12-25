package doctor

// Stable check IDs. They appear in reports, in --list-checks and in the
// configuration's "disable" list, so they must never be renamed.
const (
	idEnvironment = "host.environment"
	idCPU         = "host.cpu"
	idMemory      = "host.memory"
	idSwap        = "host.swap"
	idLoad        = "host.load"

	idCPUPressure    = "host.cpu_pressure"
	idMemoryPressure = "host.memory_pressure"
	idIOPressure     = "host.io_pressure"

	idOOMKills    = "host.oom_kills"
	idTimeSync    = "host.time_sync"
	idReboot      = "host.reboot_required"
	idTaint       = "host.kernel_taint"
	idFileHandles = "host.file_descriptors"
	idCapacity    = "storage.capacity"
	idInodes      = "storage.inodes"
	idLocalFS     = "storage.local_filesystems"
	idReadOnly    = "storage.read_only"
	idRAID        = "storage.raid"
	idConntrack   = "network.conntrack"
	idTCP         = "network.tcp"
	idHTTP        = "http.endpoint"
	idFailedUnits = "service.failed_units"
	idUnit        = "service.unit"
	idDocker      = "container.daemon"
	idContainer   = "container.state"
	idInventory   = "container.inventory"
)

// Labels of the built-in checks. Configured checks use the configured label.
const (
	labelCPU    = "CPU utilization"
	labelMemory = "Memory utilization"
	labelSwap   = "Swap utilization"
	labelLoad   = "Load average"

	labelCPUPressure    = "CPU pressure"
	labelMemoryPressure = "Memory pressure"
	labelIOPressure     = "I/O pressure"

	labelOOMKills    = "OOM kills"
	labelTimeSync    = "Time synchronization"
	labelReboot      = "Reboot required"
	labelTaint       = "Kernel taint"
	labelFileHandles = "File handles"
	labelLocalFS     = "Local filesystems"
	labelReadOnly    = "Read-only filesystems"
	labelRAID        = "Software RAID"
	labelConntrack   = "Connection tracking"
	labelFailedUnits = "Failed units"
	labelContainers  = "Docker containers"
)

// CheckType describes one kind of check. Automatic checks run on every
// collection unless disabled; configured checks produce one result per
// configured mount, endpoint, unit or container.
type CheckType struct {
	ID         string `json:"id"`
	Category   string `json:"category"`
	Label      string `json:"label"`
	Automatic  bool   `json:"automatic"`
	Privileges string `json:"privileges"`
	Summary    string `json:"summary"`
}

// checkTypes is the registry, in report order.
var checkTypes = []CheckType{
	{idEnvironment, "Host", environmentLabel, true, "none", "Warns when container markers show the tool is not running on the host."},
	{idCPU, "Host", labelCPU, true, "none", "CPU utilization over a 250 ms sample."},
	{idMemory, "Host", labelMemory, true, "none", "Used memory, counting reclaimable memory (MemAvailable) as available."},
	{idSwap, "Host", labelSwap, true, "none", "Used swap space; PASS when no swap is configured."},
	{idLoad, "Host", labelLoad, true, "none", "1, 5 and 15 minute load averages (informational)."},
	{idCPUPressure, "Host", labelCPUPressure, true, "none", "Share of the last minute that tasks waited for CPU (pressure stall information)."},
	{idMemoryPressure, "Host", labelMemoryPressure, true, "none", "Share of the last minute that tasks stalled waiting for memory (pressure stall information)."},
	{idIOPressure, "Host", labelIOPressure, true, "none", "Share of the last minute that tasks stalled waiting for I/O (pressure stall information)."},
	{idOOMKills, "Host", labelOOMKills, true, "none", "Processes killed by the kernel out-of-memory killer since boot."},
	{idTimeSync, "Host", labelTimeSync, true, "none", "Whether a time service keeps the kernel clock synchronized, as timedatectl reports it."},
	{idReboot, "Host", labelReboot, true, "none", "A distribution reboot-required flag, or a newer installed kernel than the running one."},
	{idTaint, "Host", labelTaint, true, "none", "Kernel taint flags that indicate an oops, warning, soft lockup, bad page or machine check."},
	{idFileHandles, "Host", labelFileHandles, true, "none", "System-wide file handles in use against fs.file-max."},
	{idCapacity, "Storage", "", false, "none", "Capacity used per configured mount, as df reports it."},
	{idInodes, "Storage", "", false, "none", "Inodes used per configured mount, as df -i reports it."},
	{idLocalFS, "Storage", labelLocalFS, true, "none", "Capacity and inodes of every other local disk filesystem; network, pseudo and automount filesystems are skipped."},
	{idReadOnly, "Storage", labelReadOnly, true, "none", "/etc/fstab filesystems configured read-write but currently mounted read-only."},
	{idRAID, "Storage", labelRAID, true, "none", "Linux software RAID (md) arrays that are degraded, inactive or rebuilding."},
	{idConntrack, "Network", labelConntrack, true, "none", "Netfilter connection-tracking table usage; a full table drops new connections."},
	{idTCP, "Network", "", false, "none", "TCP connection to each configured target."},
	{idHTTP, "HTTP", "", false, "none", "HTTP status and TLS certificate expiry of each configured endpoint."},
	{idFailedUnits, "Service", labelFailedUnits, true, "none", "systemd units in the failed state."},
	{idUnit, "Service", "", false, "none", "State of each configured systemd unit."},
	{idDocker, "Container", dockerDaemonLabel, false, "docker group", "Whether Docker commands reach this host's daemon; added when containers are configured."},
	{idContainer, "Container", "", false, "docker group", "State and health of each configured Docker container."},
	{idInventory, "Container", labelContainers, true, "docker group", "Every other container of this host's Docker daemon that is restarting, dead, OOM-killed, unhealthy or exited with an error."},
}

// CheckTypes returns the registry: every check InfraDoctor can run.
func CheckTypes() []CheckType { return append([]CheckType(nil), checkTypes...) }

func checkType(id string) (CheckType, bool) {
	for _, t := range checkTypes {
		if t.ID == id {
			return t, true
		}
	}
	return CheckType{}, false
}

// builtInLabel reports whether a label belongs to a built-in check, so it can
// neither be claimed by configuration nor replaced by redaction.
func builtInLabel(name string) bool {
	for _, t := range checkTypes {
		if t.Label != "" && t.Label == name {
			return true
		}
	}
	return false
}
