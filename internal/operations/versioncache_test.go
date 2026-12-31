package operations

import (
	"testing"
	"time"
)

func TestLatestVersionSurvivesFailedRefresh(t *testing.T) {
	r := &Runner{versionCache: NewVersionCache()}
	r.versionCache.entries["__latest:app"] = versionEntry{version: "2.0", fetchedAt: time.Now().Add(-2 * versionCacheTTL)}
	if got := r.LatestAppVersion("app"); got != "2.0" {
		t.Errorf("LatestAppVersion = %q, want last known 2.0", got)
	}
	if got := r.LatestAppVersion("other"); got != "" {
		t.Errorf("unknown app = %q, want empty", got)
	}
}
