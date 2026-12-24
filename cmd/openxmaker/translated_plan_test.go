package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
	"openxmaker/internal/testutil"
)

func TestTranslatedUploadPlanPublicValidBar(t *testing.T) {
	fresh := convertPublicValidBar(t)
	assertTranslatedPlanAccepts(t, writeTempXcode(t, "public-valid-bar.xcode", fresh), "public-valid-bar.xcode", 2159, "2ded1e30129a0a964ba75b4b159e910717ec7a432c8e594906e5c839fb94e6af", 2)
}

func TestTranslatedUploadPlanSyntheticAndReencoded(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
	assertTranslatedPlanAccepts(t, writeTempXcode(t, "synthetic.xcode", synthetic), "synthetic.xcode", len(synthetic), fmt.Sprintf("%x", sha256.Sum256(synthetic)), 2)

	bar := convertPublicValidBar(t)
	reencoded := reencodeCLIThumbnails(t, bar)
	if bytes.Equal(bar, reencoded) {
		t.Fatal("thumbnail re-encode did not change bytes")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(reencoded))
	if hash == "6c8568e7178f6ffd8c46743c49c7e6c9045800dd2c1ad0126f3112e820795724" {
		t.Fatal("re-encoded file kept the original fingerprint")
	}
	if err := gcode.ValidateExperimentalFile(reencoded); err == nil {
		t.Fatal("re-encoded file must not keep fingerprint authorization")
	}
	assertTranslatedPlanAccepts(t, writeTempXcode(t, "reencoded.xcode", reencoded), "reencoded.xcode", len(reencoded), hash, 2)
}

func TestTranslatedUploadPlanRejectsUnsafeAndNative(t *testing.T) {
	cube := convertPublicValidBar(t)
	unsafe := bytes.Replace(cube, []byte("M104 S225\r\nM105\r\nG28"), []byte("M140 S1\r\nM105\r\nG28"), 1)
	if bytes.Equal(unsafe, cube) {
		t.Fatal("unsafe mutation did not apply")
	}
	path := writeTempXcode(t, "unsafe.xcode", unsafe)
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "unsafe.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code == 0 || strings.Contains(stdout.String(), "fileUpload") {
		t.Fatalf("unsafe plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	native := writeTempXcode(t, "native.xcode", []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"))
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", native, "--name", "native.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code == 0 || strings.Contains(stdout.String(), "fileUpload") {
		t.Fatalf("native translated plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", native, "--name", "native.xcode"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "init: fileUpload,-1,0") {
		t.Fatalf("native plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestTranslatedUploadPlanFlagsAndNames(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode", "--translated-gcode", "--experimental-gcode"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "cannot be combined") || strings.Contains(stdout.String(), "fileUpload") {
		t.Fatalf("combined flags exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode", "--translated-gcode", "--existing", "cube.xcode"}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "already present") {
		t.Fatalf("duplicate name exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "cube.gcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "not a .xcode file") {
		t.Fatalf("invalid name exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	dir := t.TempDir()
	huge := filepath.Join(dir, "huge.xcode")
	if err := os.WriteFile(huge, bytes.Repeat([]byte("A"), gcode.MaxInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", huge, "--name", "huge.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "exceeds") {
		t.Fatalf("oversized plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestTranslatedUploadPlanJSONAndSendRefusal(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode", "--translated-gcode", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("json plan exit %d %s", code, stderr.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["authorization"] != authorizationTranslated || payload["validation"] != "valid" || payload["init"] != "fileUpload,-1,0" {
		t.Fatalf("json %#v", payload)
	}
	if payload["upload_occurred"] != false || payload["print_start_occurred"] != false {
		t.Fatalf("json claimed an upload or start: %#v", payload)
	}
	if _, ok := payload["Body"]; ok {
		t.Fatal("json included the raw body")
	}

	listed := false
	prevList, prevDial := uploadList, uploadDial
	uploadList = func(ctx context.Context, host string, apiPort, filePort int, timeout time.Duration) ([]string, error) {
		listed = true
		t.Fatal("unexpected printer list request")
		return nil, nil
	}
	uploadDial = func(ctx context.Context, host string, port int, timeout time.Duration) (printer.TextSocket, error) {
		t.Fatal("unexpected printer connection")
		return nil, os.ErrClosed
	}
	t.Cleanup(func() {
		uploadList, uploadDial = prevList, prevDial
	})
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "send", "--host", "printer.local", "--file", path, "--name", "cube.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 2 || listed || strings.Contains(stdout.String(), "stored") {
		t.Fatalf("unapproved translated send exit %d listed %v\n%s\n%s", code, listed, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "not ready to store") {
		t.Fatalf("native path accepted translated file: exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "size: 2159") {
		t.Fatalf("translated plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func assertTranslatedPlanAccepts(t *testing.T, path, name string, size int, hash string, layers int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", name, "--translated-gcode"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("plan exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	want := []string{
		"authorization: translated-gcode",
		"source: " + path,
		"name: " + name,
		fmt.Sprintf("size: %d", size),
		"sha256: " + hash,
		"validation: valid",
		fmt.Sprintf("layers: %d", layers),
		"max_cross_section: ",
		"warning: independent validation is not upload authorization",
		"init: fileUpload,-1,0",
		fmt.Sprintf("declare: fileUpload,-2,%s,%d,1,1,", name, size),
		"no upload or print start occurred",
	}
	for _, item := range want {
		if !strings.Contains(text, item) {
			t.Fatalf("missing %q in:\n%s", item, text)
		}
	}
	if strings.Contains(text, "fileUpload,-1,1") {
		t.Fatalf("count 1 was planned:\n%s", text)
	}
}

func convertPublicValidBar(t *testing.T) []byte {
	t.Helper()
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := gcode.Convert(input, gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writeTempXcode(t *testing.T, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readReviewedPlanXcode(name string) ([]byte, string, error) {
	path, body, err := testutil.LookupPrivate(name)
	return body, path, err
}

func readHistoricalCubeXcode() ([]byte, string, error) {
	path, body, err := testutil.LookupPrivate("XMaker_Cube_Test_01_UNVALIDATED.xcode")
	return body, path, err
}

func convertSyntheticBar(t *testing.T) []byte {
	t.Helper()
	var b strings.Builder
	b.WriteString("; HEADER_BLOCK_START\n")
	b.WriteString("; generated by OrcaSlicer 2.5.4 on 2026-12-18 at 20:00:00\n")
	b.WriteString("; total layer number: 2\n")
	b.WriteString("; filament_density: 1.24\n")
	b.WriteString("; filament_diameter: 1.75\n")
	b.WriteString("; max_z_height: 0.50\n")
	b.WriteString("; HEADER_BLOCK_END\n\n")
	b.WriteString(cliThumbnailBlock(t, 48))
	b.WriteString(cliThumbnailBlock(t, 300))
	b.WriteString("; EXECUTABLE_BLOCK_START\n")
	b.WriteString(";TYPE:Custom\n")
	b.WriteString("M104 S225\nM105\nG28\nG0 X0 Y120 F6000\nG0 Z15 F500\nM109 S225\n")
	b.WriteString("G90\nM82\nG92 E0\nG0 F6000 X12 Y0 Z0.3\nG1 F1200 X108 E13.5\nG1 X12 E27\nG92 E0\n")
	b.WriteString("G90\nG21\nM82\nG92 E0\nM106 S0\n")
	writeCLISyntheticLayer(&b, 1, 0.3, 0.3)
	writeCLISyntheticLayer(&b, 2, 0.5, 0.2)
	b.WriteString("G1 E2.5 F2100\nG92 E0\nM106 S0\n;TYPE:Custom\nG92 E0\nG1 F2100 E-2\nG92 E0\nG90\n")
	b.WriteString("G0 X0 Y120 F6000\nG0 Z120 F500\nM107\nM104 S0\nM84 XYZE\nM82\n;End of Gcode\n")
	b.WriteString("; EXECUTABLE_BLOCK_END\n\n")
	b.WriteString("; filament used [mm] = 80.00\n")
	b.WriteString("; filament used [g] = 0.24\n")
	b.WriteString("; total layers count = 2\n")
	b.WriteString("; estimated printing time (normal mode) = 1m 5s\n")
	out, _, err := gcode.Convert([]byte(b.String()), gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writeCLISyntheticLayer(b *strings.Builder, layer int, z, height float64) {
	b.WriteString(";LAYER_CHANGE\n")
	b.WriteString(fmt.Sprintf(";Z:%g\n;HEIGHT:%g\n", z, height))
	b.WriteString(";BEFORE_LAYER_CHANGE\n")
	if layer == 1 {
		b.WriteString("G1 E-4.5 F2100\n")
	} else {
		b.WriteString("G1 E2.5 F2100\n")
	}
	b.WriteString("G92 E0\n;AFTER_LAYER_CHANGE\n")
	b.WriteString(fmt.Sprintf("SET_PRINT_STATS_INFO CURRENT_LAYER=%d\n", layer))
	b.WriteString("SET_VELOCITY_LIMIT ACCEL=1500\n")
	b.WriteString(fmt.Sprintf("G1 X40 Y50 Z%g F9000\n", z))
	b.WriteString("G1 E4.5 F2100\n")
	b.WriteString(";TYPE:Outer wall\n;WIDTH:0.4\nG1 F1200\n")
	b.WriteString("G1 X60 Y50 E5.5\nG1 X60 Y60 E6.0\nG1 X40 Y60 E6.5\nG1 X40 Y50 E7.0\n")
}

func cliThumbnailBlock(t *testing.T, size int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	payload := base64.StdEncoding.EncodeToString(buf.Bytes())
	var b strings.Builder
	b.WriteString("; THUMBNAIL_BLOCK_START\n;\n")
	b.WriteString("; thumbnail begin ")
	b.WriteString(fmt.Sprintf("%dx%d %d\n", size, size, len(payload)))
	for len(payload) > 0 {
		n := 76
		if n > len(payload) {
			n = len(payload)
		}
		b.WriteString("; ")
		b.WriteString(payload[:n])
		b.WriteString("\n")
		payload = payload[n:]
	}
	b.WriteString("; thumbnail end\n; THUMBNAIL_BLOCK_END\n\n")
	return b.String()
}

func reencodeCLIThumbnails(t *testing.T, body []byte) []byte {
	t.Helper()
	lines := bytes.Split(body, []byte("\r\n"))
	if len(lines) < 7 {
		t.Fatal("translated header is too short")
	}
	out := append([]byte(nil), body...)
	for _, index := range []int{5, 6} {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(lines[index]), ";"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		old := append(append([]byte{}, lines[index]...), '\r', '\n')
		repl := append([]byte(";"+base64.StdEncoding.EncodeToString(buf.Bytes())), '\r', '\n')
		out = bytes.Replace(out, old, repl, 1)
	}
	return out
}
