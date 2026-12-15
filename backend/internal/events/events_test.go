package events

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		typ, reason, msg string
		category         string
		sev              status.Status
	}{
		{"Warning", "OOMKilling", "container postgres OOMKilled", "Resources", status.Failed},
		{"Warning", "FailedScheduling", "0/3 nodes are available", "Scheduling", status.Warning},
		{"Warning", "ProvisioningFailed", "no capacity", "Storage", status.Failed},
		{"Warning", "BackupFailed", "Backup failed: snapshot timeout", "Backup", status.Failed},
		{"Normal", "BackupSchedule", "Scheduled backup completed", "Backup", status.Healthy},
		{"Normal", "Started", "Started container", "Lifecycle", status.Healthy},
		{"Warning", "Weird", "something", "Other", status.Warning},
	}
	for _, tc := range cases {
		cat, sev, _, _ := classify(corev1.Event{Type: tc.typ, Reason: tc.reason, Message: tc.msg})
		if cat != tc.category || sev != tc.sev {
			t.Errorf("%s/%s: got %s/%s, want %s/%s", tc.reason, tc.msg, cat, sev, tc.category, tc.sev)
		}
	}
}

func TestDatabaseOf(t *testing.T) {
	dbs := []string{"orders-archive", "orders"} // longest first, as databaseNames sorts
	for name, want := range map[string]string{
		"orders-1": "orders", "orders-archive-2": "orders-archive", "orders-rw": "orders", "other-1": "",
	} {
		if got := databaseOf(corev1.ObjectReference{Kind: "Pod", Name: name}, dbs); got != want {
			t.Errorf("databaseOf(%s) = %q, want %q", name, got, want)
		}
	}
}
