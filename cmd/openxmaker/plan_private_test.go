//go:build private

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/testutil"
)

func TestTranslatedUploadPlanHistoricalCubeExperimentalOnly(t *testing.T) {
	body := testutil.PrivateBytes(t, "XMaker_Cube_Test_01_UNVALIDATED.xcode")
	path := filepath.Join(t.TempDir(), "historical.xcode")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if len(body) != 102553 {
		t.Fatalf("historical cube size %d", len(body))
	}
	sum := sha256.Sum256(body)
	if fmt.Sprintf("%x", sum[:]) != "7a5d195af1207e0a0066d1838598653d5528af7217d9b7bb35aad012ba0d9d9e" {
		t.Fatalf("historical cube hash %x", sum[:])
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "historical.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code == 0 || strings.Contains(stdout.String(), "fileUpload") {
		t.Fatalf("historical translated plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "historical.xcode", "--experimental-gcode"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "size: 102553") || !strings.Contains(stdout.String(), "init: fileUpload,-1,0") {
		t.Fatalf("historical experimental plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}
