package version

import "testing"

func TestVersionIsRelease(t *testing.T) {
	if Version != "1.0.0" {
		t.Fatalf("version %q", Version)
	}
}
