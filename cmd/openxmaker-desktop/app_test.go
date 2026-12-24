package main

import (
	"os"
	"strings"
	"testing"
)

func TestBoundMethodsAreReadOnly(t *testing.T) {
	raw, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, name := range []string{
		"ExecuteTranslatedUpload",
		"ExecuteTranslatedPrintStart",
		"StartPrint",
		"UploadApproved",
		"StartPrintApproved",
		"PauseApproved",
		"DeleteFile",
	} {
		if strings.Contains(text, name) {
			t.Fatalf("desktop App references %s", name)
		}
	}
	for _, method := range []string{
		"func (a *App) Connect(",
		"func (a *App) Disconnect(",
		"func (a *App) GetSnapshot(",
		"func (a *App) BrowseModel(",
		"func (a *App) ConvertAndValidate(",
		"func (a *App) ValidateSelected(",
		"func (a *App) ClearModel(",
		"func (a *App) SavePrepared(",
		"func (a *App) RefreshUpload(",
		"func (a *App) AuthorizeUpload(",
		"func (a *App) UploadPrepared(",
		"func (a *App) CheckUploadRecovery(",
		"func (a *App) CheckPrintReadiness(",
		"func (a *App) AuthorizePrint(",
		"func (a *App) ResolvePrintUncertainty(",
		"func (a *App) BeginAuthorizedPrint(",
	} {
		if !strings.Contains(text, method) {
			t.Fatalf("missing %s", method)
		}
	}
}
