package app

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

const (
	PrintClassNative       = "native"
	PrintClassExperimental = "experimental"
	PrintClassTranslated   = "translated"
	PrintClassUnknown      = "unknown"
	PrintClassAmbiguous    = "ambiguous"
)

// ClassifyPrintContent fail-closes stored or local print bytes into one class.
// Filename, provenance comments, and inventory presence are not authorization.
// W0 or K1 alone is not treated as native origin. Absence of translated
// comments is not treated as native origin.
func ClassifyPrintContent(body []byte) (string, error) {
	if len(body) == 0 {
		return PrintClassUnknown, fmt.Errorf("print content is empty")
	}
	if err := gcode.ValidateExperimentalFile(body); err == nil {
		return PrintClassExperimental, nil
	}
	report, err := gcode.Inspect(bytes.NewReader(body))
	if err != nil {
		return PrintClassUnknown, err
	}
	report.Size = int64(len(body))
	_, storeReady := gcode.StoreNote(report)
	nativeErr := ClassifyNativeStructure(body)
	nativeValid := storeReady && nativeErr == nil
	translatedReport, translatedErr := gcode.ValidateTranslatedXcode(body, gcode.DefaultMachineLimits())
	translatedValid := translatedErr == nil && translatedReport.Valid
	hasNativeMotion := report.Commands["W0"] > 0 || report.Commands["K1"] > 0
	hasTranslatedMotion := report.Commands["G0"] > 0 || report.Commands["G1"] > 0 || report.Commands["G90"] > 0 || report.Commands["G21"] > 0 || report.Commands["SET_VELOCITY_LIMIT"] > 0

	switch {
	case nativeValid && translatedValid:
		return PrintClassAmbiguous, fmt.Errorf("print content matches more than one authorization class")
	case nativeValid:
		return PrintClassNative, nil
	case translatedValid && !storeReady && !hasNativeMotion:
		return PrintClassTranslated, nil
	case storeReady || hasNativeMotion || translatedValid || hasTranslatedMotion:
		return PrintClassUnknown, fmt.Errorf("print content is not an authorized native, experimental, or translated file")
	default:
		return PrintClassUnknown, fmt.Errorf("print content is not an authorized native, experimental, or translated file")
	}
}

func ProductionStartAllowed(class string) error {
	switch class {
	case PrintClassNative, PrintClassExperimental:
		return nil
	case PrintClassTranslated:
		return fmt.Errorf("translated print start is disabled in production")
	case PrintClassAmbiguous:
		return fmt.Errorf("print content classification is ambiguous")
	default:
		return fmt.Errorf("print content is not authorized")
	}
}

var DownloadStoredForStart = downloadStoredPrintBytes

var ListStoredForStart = ListGcodeOnPorts

func downloadStoredPrintBytes(ctx context.Context, host string, apiPort, filePort int, name string) ([]byte, error) {
	client, err := printer.NewFiles(host, apiPort, filePort, printer.DefaultDownloadTimeout, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
	if err != nil {
		return nil, err
	}
	return downloadStoredClassificationFile(ctx, client, name)
}

func ListGcodeOnPorts(ctx context.Context, host string, apiPort, filePort int) ([]StoredLine, error) {
	client, err := printer.NewFiles(host, apiPort, filePort, printer.DefaultDownloadTimeout, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
	if err != nil {
		return nil, err
	}
	report := client.List(ctx)
	var lines []StoredLine
	for _, dir := range report.Directories {
		if dir.Root != "gcode" {
			continue
		}
		if dir.Err != nil {
			return nil, dir.Err
		}
		for _, file := range dir.Files {
			lines = append(lines, StoredLine{Name: file.Name})
		}
	}
	return lines, nil
}

func RequireStoredNameOnPorts(ctx context.Context, host string, apiPort, filePort int, name string) error {
	lines, err := ListStoredForStart(ctx, host, apiPort, filePort)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if line.Name == name {
			return nil
		}
	}
	return fmt.Errorf("%s is not in the gcode directory", name)
}

func PrintStartReadiness(stateRaw, infoRaw []byte) error {
	result, status, printStatus, recovery, recoverySeen, err := parseTranslatedUploadState(stateRaw, infoRaw)
	if err != nil {
		return err
	}
	if result == 5 || status == 5 || printStatus == 5 {
		return fmt.Errorf("printer status 5 remains; power-cycle the printer before another start")
	}
	if recoverySeen && recovery {
		return fmt.Errorf("printer reports recovery; start refused")
	}
	if result != status {
		return fmt.Errorf("inconsistent readiness: getState result %d status %d", result, status)
	}
	if result == 1 && status == 1 && (printStatus == 1 || printStatus == 7) {
		return nil
	}
	if result == 2 || status == 2 || printStatus == 2 {
		return fmt.Errorf("printer status 2 is already printing")
	}
	return fmt.Errorf("state result %d status %d print_status %d is not an accepted idle or completed tuple", result, status, printStatus)
}

func ReadStrictStartStatus(ctx context.Context, client *printer.Client) ([]byte, []byte, error) {
	return ReadTranslatedHTTPStatus(ctx, client)
}

// ReadTranslatedHTTPStatus fails closed on any GetState or GetPrintInfo error.
// A nonempty raw body does not override a request error. Status 5 guidance is
// applied only after both requests succeed and the strict parser accepts the
// bodies.
func ReadTranslatedHTTPStatus(ctx context.Context, client *printer.Client) ([]byte, []byte, error) {
	_, stateEx, stateErr := client.GetState(ctx)
	if stateErr != nil {
		return nil, nil, stateErr
	}
	_, infoEx, infoErr := client.GetPrintInfo(ctx)
	if infoErr != nil {
		return nil, nil, infoErr
	}
	if len(stateEx.Raw) == 0 || len(infoEx.Raw) == 0 {
		return nil, nil, fmt.Errorf("status response is missing")
	}
	return stateEx.Raw, infoEx.Raw, nil
}

// AuthorizeProductionPrintStart is the shared CLI and UI start path.
// Inventory presence is not authorization. General-purpose translated start
// remains disabled. Native structural files and the three experimental
// fingerprints may start after stored-file classification and two strict
// readiness checks. StartPrint is the low-level protocol primitive used after
// that authorization. StartPrintWhenIdle is not used on this path.
func AuthorizeProductionPrintStart(ctx context.Context, host string, apiPort, filePort int, timeout time.Duration, name string) error {
	if err := StoreName(name); err != nil {
		return err
	}
	if err := RequireStoredNameOnPorts(ctx, host, apiPort, filePort, name); err != nil {
		return err
	}
	client, err := printer.New(host, apiPort, timeout)
	if err != nil {
		return err
	}
	stateRaw, infoRaw, err := ReadStrictStartStatus(ctx, client)
	if err != nil {
		return err
	}
	if err := PrintStartReadiness(stateRaw, infoRaw); err != nil {
		return err
	}
	body, err := DownloadStoredForStart(ctx, host, apiPort, filePort, name)
	if err != nil {
		return err
	}
	class, err := ClassifyPrintContent(body)
	if err != nil {
		return err
	}
	if err := ProductionStartAllowed(class); err != nil {
		return err
	}
	stateRaw, infoRaw, err = ReadStrictStartStatus(ctx, client)
	if err != nil {
		return err
	}
	if err := PrintStartReadiness(stateRaw, infoRaw); err != nil {
		return err
	}
	_, err = client.StartPrint(ctx, name)
	return err
}
