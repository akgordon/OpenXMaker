package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFrontendCameraSourceContract is a static source check. It does not execute
// the frontend. Executable camera presentation tests live in
// frontend/src/camera_present.test.ts and run with Node.
func TestFrontendCameraSourceContract(t *testing.T) {
	mainTS, err := os.ReadFile(filepath.Join("frontend", "src", "main.ts"))
	if err != nil {
		t.Fatal(err)
	}
	presentTS, err := os.ReadFile(filepath.Join("frontend", "src", "camera_present.ts"))
	if err != nil {
		t.Fatal(err)
	}
	mainText := string(mainTS)
	presentText := string(presentTS)

	refreshStart := strings.Index(mainText, "async function refreshCameraFrame()")
	if refreshStart < 0 {
		t.Fatal("refreshCameraFrame is missing")
	}
	refreshEnd := strings.Index(mainText[refreshStart:], "window.runtime?.EventsOn")
	if refreshEnd < 0 {
		t.Fatal("refreshCameraFrame boundary is missing")
	}
	refreshBody := mainText[refreshStart : refreshStart+refreshEnd]
	if strings.Contains(refreshBody, "GetSnapshot") {
		t.Fatal("frame retrieval still calls GetSnapshot")
	}
	if strings.Contains(refreshBody, "frame.live") {
		t.Fatal("frame retrieval still labels Live from the earlier frame")
	}
	if !strings.Contains(refreshBody, "decideFrame") || !strings.Contains(refreshBody, "latestCameraView") {
		t.Fatal("frame retrieval does not check the latest camera view")
	}
	if !strings.Contains(refreshBody, "URL.revokeObjectURL") {
		t.Fatal("frame retrieval does not revoke the previous object URL")
	}

	intervalStart := strings.LastIndex(mainText, "window.setInterval")
	if intervalStart < 0 {
		t.Fatal("status refresh interval is missing")
	}
	intervalBody := mainText[intervalStart:]
	if strings.Contains(intervalBody, "refreshCameraFrame") || strings.Contains(intervalBody, "GetCameraFrame") {
		t.Fatal("the status interval still retrieves camera frames")
	}
	if !strings.Contains(mainText, "EventsOn(\"desktop:update\", render)") {
		t.Fatal("camera rendering is not driven by desktop update events")
	}
	if !strings.Contains(mainText, "view.generation < appliedGeneration") {
		t.Fatal("general desktop generation guard is missing")
	}
	if !strings.Contains(presentText, "latest.cameraActivation !== frame.activation") {
		t.Fatal("frontend does not reject frames from a previous camera activation")
	}
	if !strings.Contains(presentText, "latest.cameraState === \"live\" ? \"Live\"") {
		t.Fatal("frontend can label a stale frame Live")
	}
}
