package desktop

import "testing"

func TestSnapshotReportsReleaseVersion(t *testing.T) {
	ctrl := prepareController(t)
	if got := ctrl.Snapshot().AppVersion; got != "1.0.0" {
		t.Fatalf("app version %q", got)
	}
}
