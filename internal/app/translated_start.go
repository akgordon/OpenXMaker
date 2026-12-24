package app

import (
	"context"
	"fmt"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

type TranslatedStartCall struct {
	Attempted bool
	Ack       printer.StartAck
	Err       error
}

const (
	TranslatedStartNotAttempted = "print start not attempted"
	TranslatedStartRejected     = "print start explicitly rejected"
	TranslatedStartUncertain    = "print start requested but outcome uncertain"
	TranslatedStartAcknowledged = "print start acknowledged"
	TranslatedStartNoRetry      = "do not retry automatically; inspect printer status before considering another start request"
	TranslatedStartRace         = "stored-file verification is not atomically bound to the start request"
	TranslatedStartAckNotDone   = "an acknowledged start is not proof that printing completed successfully"
)

type TranslatedStartResult struct {
	Outcome  string
	Name     string
	Size     int64
	SHA256   string
	Class    string
	Verified bool
	// StartRequests is the number of logical start-helper invocations classified
	// as attempted. It is not proof that the printer received request bytes.
	StartRequests int
	// PrintStartRequested is true when a logical start attempt was classified.
	// Actual printer receipt is established only by an observed startPrint request.
	PrintStartRequested bool
	Message             string
}

type TranslatedStartDeps struct {
	// Status must fail closed on any GetState or GetPrintInfo error.
	// A nonempty raw body must not override a request error.
	Status   func(context.Context) (stateRaw, infoRaw []byte, err error)
	List     func(context.Context) ([]string, error)
	Download func(context.Context, string, int64, string) ([]byte, error)
	Start    func(context.Context, string) TranslatedStartCall
	// RequireUniqueStored rejects a missing or duplicate stored filename.
	// The CLI leaves it false and still accepts the first matching name.
	RequireUniqueStored bool
}

type translatedPrintReference struct {
	path            string
	name            string
	payload         []byte
	validatedSize   int64
	validatedSHA256 string
}

func BindTranslatedPrintReference(path, name string, body []byte) (translatedPrintReference, error) {
	owned := append([]byte(nil), body...)
	report, err := gcode.ValidateTranslatedXcode(owned, gcode.DefaultMachineLimits())
	if err != nil {
		return translatedPrintReference{}, err
	}
	sum := PayloadSHA256(owned)
	size := int64(len(owned))
	if !report.Valid || report.Size != size || report.SHA256 != sum {
		return translatedPrintReference{}, fmt.Errorf("translated validation report does not match the reference bytes")
	}
	class, err := ClassifyPrintContent(owned)
	if err != nil {
		return translatedPrintReference{}, err
	}
	if class != PrintClassTranslated && class != PrintClassExperimental {
		return translatedPrintReference{}, fmt.Errorf("reference file is not independently validated translated Xcode")
	}
	return translatedPrintReference{
		path:            path,
		name:            name,
		payload:         owned,
		validatedSize:   size,
		validatedSHA256: sum,
	}, nil
}

func (r translatedPrintReference) identity() (int64, string) {
	return r.validatedSize, r.validatedSHA256
}

func (r translatedPrintReference) ownedCopy() ([]byte, error) {
	if r.payload == nil {
		return nil, fmt.Errorf("retained reference payload is missing")
	}
	out := append([]byte(nil), r.payload...)
	if int64(len(out)) != r.validatedSize || PayloadSHA256(out) != r.validatedSHA256 {
		return nil, fmt.Errorf("retained reference identity mismatch")
	}
	return out, nil
}

// ExecuteTranslatedPrintStart authorizes one translated start for mocked tests.
// Production CLI translated print start calls this path. The web UI does not.
// Earlier upload verification is not sufficient.
func ExecuteTranslatedPrintStart(ctx context.Context, deps TranslatedStartDeps, path, name string, approved bool) TranslatedStartResult {
	result := TranslatedStartResult{
		Outcome: TranslatedStartNotAttempted,
		Name:    name,
		Message: TranslatedStartRace,
	}
	if !approved {
		result.Message = "print start was not approved; " + TranslatedStartRace
		return result
	}
	if err := StoreName(name); err != nil {
		result.Message = err.Error()
		return result
	}
	if path == "" {
		result.Message = "local reference file is required"
		return result
	}
	body, err := gcode.ReadBoundedFile(path)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	ref, err := BindTranslatedPrintReference(path, name, body)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	return runBoundTranslatedPrint(ctx, deps, ref, result)
}

// ExecuteBoundTranslatedPrint starts one print from an already owned validated payload.
// It does not reread a filesystem path. The CLI path remains ExecuteTranslatedPrintStart.
func ExecuteBoundTranslatedPrint(ctx context.Context, deps TranslatedStartDeps, body []byte, name string, approved bool) TranslatedStartResult {
	result := TranslatedStartResult{
		Outcome: TranslatedStartNotAttempted,
		Name:    name,
		Message: TranslatedStartRace,
	}
	if !approved {
		result.Message = "print start was not approved; " + TranslatedStartRace
		return result
	}
	if err := StoreName(name); err != nil {
		result.Message = err.Error()
		return result
	}
	ref, err := BindTranslatedPrintReference("", name, body)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	return runBoundTranslatedPrint(ctx, deps, ref, result)
}

func runBoundTranslatedPrint(ctx context.Context, deps TranslatedStartDeps, ref translatedPrintReference, result TranslatedStartResult) TranslatedStartResult {
	owned, err := ref.ownedCopy()
	if err != nil {
		result.Message = err.Error()
		return result
	}
	size, sum := ref.identity()
	result.Size = size
	result.SHA256 = sum
	class, err := ClassifyPrintContent(owned)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	result.Class = class
	if class != PrintClassTranslated && class != PrintClassExperimental {
		result.Message = "reference classification is not authorized for translated print start"
		return result
	}
	if deps.Status == nil || deps.List == nil || deps.Download == nil || deps.Start == nil {
		result.Message = "translated print-start transport is incomplete"
		return result
	}
	stateRaw, infoRaw, err := deps.Status(ctx)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	if err := PrintStartReadiness(stateRaw, infoRaw); err != nil {
		result.Message = err.Error()
		return result
	}
	names, err := deps.List(ctx)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	matches := 0
	for _, have := range names {
		if have == result.Name {
			matches++
		}
	}
	if deps.RequireUniqueStored {
		if matches != 1 {
			result.Message = fmt.Sprintf("stored file %s was not found exactly once", result.Name)
			return result
		}
	} else if matches == 0 {
		result.Message = fmt.Sprintf("%s is not in the gcode directory", result.Name)
		return result
	}
	downloaded, err := deps.Download(ctx, result.Name, size, sum)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	stored := append([]byte(nil), downloaded...)
	if int64(len(stored)) != size || PayloadSHA256(stored) != sum {
		result.Message = "stored file identity mismatch"
		return result
	}
	result.Verified = true

	stateRaw, infoRaw, err = deps.Status(ctx)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	if err := PrintStartReadiness(stateRaw, infoRaw); err != nil {
		result.Message = err.Error()
		return result
	}

	call := deps.Start(ctx, result.Name)
	if !call.Attempted {
		result.Outcome = TranslatedStartNotAttempted
		if call.Err != nil {
			result.Message = call.Err.Error()
		}
		return result
	}
	result.StartRequests = 1
	result.PrintStartRequested = true
	switch call.Ack.Outcome {
	case printer.StartAckAcknowledged:
		if call.Err != nil {
			result.Outcome = TranslatedStartUncertain
			result.Message = call.Err.Error() + "; " + TranslatedStartNoRetry
			return result
		}
		result.Outcome = TranslatedStartAcknowledged
		result.Message = TranslatedStartAckNotDone + "; " + TranslatedStartRace
		return result
	case printer.StartAckRejected:
		result.Outcome = TranslatedStartRejected
		msg := "start print explicitly rejected"
		if call.Err != nil {
			msg = call.Err.Error()
		}
		result.Message = msg + "; " + TranslatedStartNoRetry
		return result
	default:
		result.Outcome = TranslatedStartUncertain
		msg := "start print outcome uncertain"
		if call.Err != nil {
			msg = call.Err.Error()
		} else if call.Ack.Message != "" {
			msg = call.Ack.Message
		}
		result.Message = msg + "; " + TranslatedStartNoRetry
		return result
	}
}

func DownloadStoredTranslatedStartFile(ctx context.Context, host string, apiPort, filePort int, timeout time.Duration, name string, expectedSize int64, expectedSHA256 string) ([]byte, error) {
	client, err := NewTranslatedDownloadClient(host, apiPort, filePort, timeout, expectedSize)
	if err != nil {
		return nil, err
	}
	return downloadStoredTranslatedFile(ctx, client, name, expectedSize, expectedSHA256)
}
