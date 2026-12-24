//go:build private

package gcode

import (
	"testing"

	"openxmaker/internal/testutil"
)

func privateSampleBytes(t *testing.T, name string) []byte {
	t.Helper()
	return testutil.PrivateBytes(t, name)
}

func privateSamplePath(t *testing.T, name string) string {
	t.Helper()
	return testutil.PrivatePath(t, name)
}
