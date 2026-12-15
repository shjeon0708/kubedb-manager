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
	// CloudNativePG appends suffixes such as "-rw" and "-1" to the cluster name,
	// so names are kept shorter than the 63-character DNS label limit.
	nameRe       = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`)
	identRe      = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
	dnsSubdomain = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
	reservedDB   = []string{"postgres", "template0", "template1"}
	reservedRole = []string{"postgres", "streaming_replica"}
)

// SchedulePresets map the wizard's choices to CloudNativePG's six-field cron (seconds first).
var SchedulePresets = map[string]string{
	"hourly": "0 0 * * * *",
	"daily":  "0 0 3 * * *", // 03:00 every day
	"weekly": "0 0 3 * * 0", // 03:00 every Sunday
}

// Defaults fills in values the wizard may leave empty.
func (r *CreateRequest) Defaults() {
	if r.Version == 0 {
		r.Version = 16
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
	}
	if r.Resources.CPULimit == "" {
		r.Resources.CPULimit = r.Resources.CPURequest
	}
	if r.Resources.MemoryLimit == "" {
		// Guaranteed memory avoids PostgreSQL being OOM-killed under node pressure.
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

	if !nameRe.MatchString(r.Name) {
		f["name"] = "Use 1-40 lowercase letters, digits or hyphens, starting with a letter"
	}
	if r.Namespace == "" {
		f["namespace"] = "Namespace is required"
	} else if !namespaceAllowed(r.Namespace) {
		f["namespace"] = "This namespace is not managed by KubeDB Manager"
	}
	if !slices.Contains(SupportedVersions, r.Version) {
		f["version"] = fmt.Sprintf("Supported versions: %v", SupportedVersions)
	}
	if r.Instances < 1 || r.Instances > 9 {
		f["instances"] = "Instances must be between 1 and 9"
	}
	if !identRe.MatchString(r.Database) || slices.Contains(reservedDB, r.Database) {
		f["database"] = "Use a lowercase identifier that is not a reserved database name"
	}
	if !identRe.MatchString(r.Owner) || slices.Contains(reservedRole, r.Owner) {
		f["owner"] = "Use a lowercase identifier that is not a reserved role name"
	}

	checkPair(f, "resources.cpu", r.Resources.CPURequest, r.Resources.CPULimit)
	checkPair(f, "resources.memory", r.Resources.MemoryRequest, r.Resources.MemoryLimit)

	if q, err := resource.ParseQuantity(r.Storage.Size); err != nil {
		f["storage.size"] = "Use a size such as 10Gi"
	} else if q.Cmp(resource.MustParse("1Gi")) < 0 {
		f["storage.size"] = "Storage must be at least 1Gi"
	}
	if r.Storage.StorageClass != "" && !dnsSubdomain.MatchString(r.Storage.StorageClass) {
		f["storage.storageClass"] = "Invalid StorageClass name"
	}

	if r.Backup.Enabled {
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
