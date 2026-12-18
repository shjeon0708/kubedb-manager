package database

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

var (
	// The operators append suffixes such as "-rw" and "-mysql-primary" to the cluster name,
	// so names are kept shorter than the 63-character DNS label limit.
	nameRe       = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`)
	identRe      = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	dnsSubdomain = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
)

// SchedulePresets map the wizard's choices to CloudNativePG's six-field cron (seconds first).
var SchedulePresets = map[string]string{
	"hourly": "0 0 * * * *",
	"daily":  "0 0 3 * * *", // 03:00 every day
	"weekly": "0 0 3 * * 0", // 03:00 every Sunday
}

// Defaults fills in values the wizard may leave empty.
func (r *CreateRequest) Defaults() {
	if r.Engine == "" {
		r.Engine = EnginePostgreSQL
	}
	if r.Version == "" {
		r.Version = "16"
		if r.Engine == EngineMySQL {
			r.Version = "8.4"
		}
	}
	if r.Instances == 0 {
		r.Instances = 3
	}
	if r.Database == "" {
		r.Database = "app"
	}
	if r.Owner == "" {
		r.Owner = "app"
	}
	if r.Storage.Size == "" {
		r.Storage.Size = "10Gi"
	}
	if r.Resources.CPURequest == "" {
		r.Resources.CPURequest = "500m"
	}
	if r.Resources.MemoryRequest == "" {
		r.Resources.MemoryRequest = "1Gi"
		if r.Engine == EngineMySQL {
			r.Resources.MemoryRequest = mysql.minMemory
		}
	}
	if r.Resources.CPULimit == "" {
		r.Resources.CPULimit = r.Resources.CPURequest
	}
	if r.Resources.MemoryLimit == "" {
		// Guaranteed memory avoids the server being OOM-killed under node pressure.
		r.Resources.MemoryLimit = r.Resources.MemoryRequest
	}
	if r.Backup.Enabled {
		if r.Backup.Schedule == "" {
			r.Backup.Schedule = "daily"
		}
		if r.Backup.RetentionDays == 0 {
			r.Backup.RetentionDays = 7
		}
	}
}

// Validate checks the request and returns field errors keyed by JSON path.
func (r *CreateRequest) Validate(namespaceAllowed func(string) bool) error {
	f := map[string]string{}
	e := engineByID(r.Engine)
	if e == nil {
		return apperr.Validation(map[string]string{"engine": "Choose postgresql or mysql"})
	}

	if !nameRe.MatchString(r.Name) {
		f["name"] = "Use 1-40 lowercase letters, digits or hyphens, starting with a letter"
	} else if strings.HasSuffix(r.Name, "-mysql") {
		// "orders-mysql" would share Service and pod names with a MySQL database called "orders".
		f["name"] = "Names ending in -mysql are reserved"
	}
	if r.Namespace == "" {
		f["namespace"] = "Namespace is required"
	} else if !namespaceAllowed(r.Namespace) {
		f["namespace"] = "This namespace is not managed by KubeDB Manager"
	}
	if !slices.Contains(e.versions, r.Version) {
		f["version"] = fmt.Sprintf("Supported %s versions: %v", e.label, e.versions)
	}
	if msg := e.checkInstances(r.Instances); msg != "" {
		f["instances"] = msg
	}
	if !identRe.MatchString(r.Database) || slices.Contains(e.reservedDBs, r.Database) {
		f["database"] = "Use a lowercase identifier that is not a reserved database name"
	}
	if !identRe.MatchString(r.Owner) || slices.Contains(e.reservedUsers, r.Owner) {
		f["owner"] = "Use a lowercase identifier that is not a reserved role name"
	} else if e == mysql && len(r.Owner) > 32 {
		f["owner"] = "MySQL user names have at most 32 characters"
	}

	checkPair(f, "resources.cpu", r.Resources.CPURequest, r.Resources.CPULimit)
	checkPair(f, "resources.memory", r.Resources.MemoryRequest, r.Resources.MemoryLimit)
	e.checkMemory(f, r.Resources.MemoryRequest)

	if q, err := resource.ParseQuantity(r.Storage.Size); err != nil {
		f["storage.size"] = "Use a size such as 10Gi"
	} else if q.Cmp(resource.MustParse(e.minStorage)) < 0 {
		f["storage.size"] = "Storage must be at least " + e.minStorage
	}
	if r.Storage.StorageClass != "" && !dnsSubdomain.MatchString(r.Storage.StorageClass) {
		f["storage.storageClass"] = "Invalid StorageClass name"
	}

	if r.Backup.Enabled && e == mysql {
		f["backup.enabled"] = "Scheduled backups are not available for MySQL yet"
	} else if r.Backup.Enabled {
		if _, ok := SchedulePresets[r.Backup.Schedule]; !ok && len(strings.Fields(r.Backup.Schedule)) != 6 {
			f["backup.schedule"] = "Use hourly, daily, weekly or a six-field cron expression"
		}
		if r.Backup.RetentionDays < 1 || r.Backup.RetentionDays > 365 {
			f["backup.retentionDays"] = "Retention must be between 1 and 365 days"
		}
		if r.Backup.SnapshotClass != "" && !dnsSubdomain.MatchString(r.Backup.SnapshotClass) {
			f["backup.snapshotClass"] = "Invalid VolumeSnapshotClass name"
		}
	}
	return apperr.Validation(f)
}

// checkInstances returns a message when the engine cannot run this many instances.
func (e *engine) checkInstances(n int) string {
	if n < 1 || n > 9 {
		return "Instances must be between 1 and 9"
	}
	if e.quorum && n%2 == 0 {
		return e.label + " needs an odd number of instances (1, 3, 5, 7 or 9) to elect a primary"
	}
	return ""
}

func (e *engine) checkMemory(f map[string]string, request string) {
	if e.minMemory == "" || f["resources.memoryRequest"] != "" {
		return
	}
	if q, err := resource.ParseQuantity(request); err == nil && q.Cmp(resource.MustParse(e.minMemory)) < 0 {
		f["resources.memoryRequest"] = e.label + " needs at least " + e.minMemory
	}
}

func checkPair(f map[string]string, key, request, limit string) {
	req, err := resource.ParseQuantity(request)
	if err != nil {
		f[key+"Request"] = "Invalid quantity"
		return
	}
	lim, err := resource.ParseQuantity(limit)
	if err != nil {
		f[key+"Limit"] = "Invalid quantity"
		return
	}
	if req.Sign() <= 0 {
		f[key+"Request"] = "Must be greater than zero"
	}
	if lim.Cmp(req) < 0 {
		f[key+"Limit"] = "Limit must be greater than or equal to the request"
	}
}

// CronFor resolves a preset to its cron expression.
func CronFor(schedule string) string {
	if c, ok := SchedulePresets[schedule]; ok {
		return c
	}
	return schedule
}
