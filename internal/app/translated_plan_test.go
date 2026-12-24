package app

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"openxmaker/internal/printer"
)

func TestTranslatedUploadPlanBindsExactBytes(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	planned, err := PlanTranslatedUpload(path, "cube.xcode", nil, 4096)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if planned.Init != "fileUpload,-1,0" || planned.Plan.Init != printer.UploadInitText {
		t.Fatalf("init %q", planned.Init)
	}
	if planned.Size != int64(len(payload)) || planned.SHA256 != PayloadSHA256(payload) {
		t.Fatalf("identity %+v", planned)
	}
	if planned.validatedSize != planned.Size || planned.validatedSHA256 != planned.SHA256 {
		t.Fatal("retained identity does not match the displayed plan identity")
	}
	if planned.Report.SHA256 != planned.validatedSHA256 || planned.Plan.SHA256 != planned.validatedSHA256 {
		t.Fatal("validation report and upload plan hashes differ")
	}
	if planned.Report.Size != planned.validatedSize || planned.Plan.Size != planned.validatedSize {
		t.Fatal("validation report and upload plan sizes differ")
	}
	wantChunks, err := printer.ChunkLengths(int64(len(payload)), 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(planned.Chunks) != len(wantChunks) {
		t.Fatalf("chunks %v want %v", planned.Chunks, wantChunks)
	}
	for i := range wantChunks {
		if planned.Chunks[i] != wantChunks[i] {
			t.Fatalf("chunk %d = %d want %d", i, planned.Chunks[i], wantChunks[i])
		}
	}

	if err := os.WriteFile(path, []byte("replaced-after-read"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(held, cube) {
		t.Fatal("planned payload changed after the source file was replaced")
	}
	again, err := printer.PlanUploadBytes(held, "cube.xcode", nil, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if again.SHA256 != planned.validatedSHA256 || again.Size != planned.validatedSize {
		t.Fatal("replanning the held bytes changed identity")
	}
}

func TestTranslatedUploadPlanOwnsPayload(t *testing.T) {
	cube := convertPublicValidBar(t)
	caller := append([]byte(nil), cube...)
	planned, err := BindTranslatedUpload("caller.xcode", "caller.xcode", nil, 4096, caller)
	if err != nil {
		t.Fatal(err)
	}
	caller[0] ^= 0xff
	held, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(held, cube) {
		t.Fatal("mutating the caller slice changed the retained payload")
	}

	returned, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	returned[0] ^= 0xff
	again, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, cube) {
		t.Fatal("mutating a returned payload copy changed the retained payload")
	}
	if planned.validatedSize != int64(len(cube)) || planned.validatedSHA256 != PayloadSHA256(cube) {
		t.Fatal("retained identity changed")
	}
	if planned.Report.Size != planned.validatedSize || planned.Plan.Size != planned.validatedSize {
		t.Fatal("validation, plan, and retained payload sizes differ")
	}
	if planned.Report.SHA256 != planned.validatedSHA256 || planned.Plan.SHA256 != planned.validatedSHA256 {
		t.Fatal("validation, plan, and retained payload hashes differ")
	}
}

func TestTranslatedUploadPlanRejectsPayloadIntegrityMismatch(t *testing.T) {
	cube := convertPublicValidBar(t)
	planned, err := BindTranslatedUpload("cube.xcode", "cube.xcode", nil, 4096, cube)
	if err != nil {
		t.Fatal(err)
	}
	planned.payload[0] ^= 0xff
	if _, err := planned.TransmissionPayload(); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("mutated retained payload accepted: %v", err)
	}
	planned.payload = append([]byte(nil), cube...)
	planned.validatedSHA256 = "00"
	if _, err := planned.TransmissionPayload(); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("mismatched identity accepted: %v", err)
	}
}

func TestSharedServiceEntryPointsPreservePlanAndClassification(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	planned, err := PlanTranslatedUpload(path, "cube.xcode", nil, TranslatedUploadDefaultMaxLen)
	if err != nil {
		t.Fatal(err)
	}
	if planned.Authorization != AuthorizationTranslated || planned.Init != printer.UploadInitText || planned.UploadOccurred || planned.PrintStartOccurred {
		t.Fatalf("plan %+v", planned)
	}
	class, err := ClassifyPrintContent(cube)
	if err != nil || class != PrintClassTranslated {
		t.Fatalf("class %s %v", class, err)
	}
	if err := StoreName("cube.xcode"); err != nil {
		t.Fatal(err)
	}
}
