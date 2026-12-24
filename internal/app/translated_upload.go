package app

import (
	"context"
	"encoding/json"
	"fmt"

	"openxmaker/internal/printer"
)

const (
	TranslatedUploadNotAttempted      = "upload not attempted"
	TranslatedUploadUncertain         = "upload failed or outcome uncertain"
	TranslatedUploadStoredUnverified  = "stored but not verified"
	TranslatedUploadStoredVerified    = "stored and verified"
	TranslatedUploadDefaultMaxLen     = 1048576
	TranslatedUploadStatus5Recovery   = "printer status 5 remains after upload; operator recovery may be required; do not resend the file automatically"
	TranslatedUploadNoPrintStart      = "no print start requested"
	TranslatedUploadVerificationAlone = "upload verification is not print-start authorization"

	translatedPostReady         = "recognized idle or completed state"
	translatedPostStatus5       = "status 5 detected"
	translatedPostNonReady      = "other recognized non-ready state"
	translatedPostUnknown       = "unknown or malformed state"
	translatedPostRequestFailed = "status request failure"
)

// TranslatedUploadResult records one internal translated store attempt.
// No outcome authorizes automatic print start.
type TranslatedUploadResult struct {
	Outcome             string
	Name                string
	Size                int64
	SHA256              string
	Verified            bool
	Status5             bool
	PostStatus          string
	PrintStartRequested bool
	UploadAttempted     bool
	Message             string
	NegotiatedMaxLen    int64
	NegotiatedChunks    []int64
}

type TranslatedUploadDeps struct {
	// Status must fail closed on any GetState or GetPrintInfo error.
	// A nonempty raw body must not override a request error.
	Status   func(context.Context) (stateRaw, infoRaw []byte, err error)
	List     func(context.Context) ([]string, error)
	Dial     func(context.Context) (printer.TextSocket, error)
	Download func(context.Context, string, int64) ([]byte, error)
	Start    func(context.Context, string) error
	// AuthorizeInventory, when set, accepts or rejects the inventory read
	// immediately before the upload socket opens. The CLI leaves it nil.
	// A rejection returns before Dial. It does not close the race with another
	// client that changes storage after this request.
	AuthorizeInventory func([]string) error
}

func (p TranslatedUploadPlan) authoritativeIdentity() (int64, string) {
	return p.validatedSize, p.validatedSHA256
}

// ExecuteTranslatedUpload stores one independently validated translated payload.
// Production CLI translated upload calls this path. The web UI does not.
// The source path is read once. Transmission uses TransmissionPayload and
// does not reread the path.
func ExecuteTranslatedUpload(ctx context.Context, deps TranslatedUploadDeps, path, name string, approved bool, maxLen int64) TranslatedUploadResult {
	result := TranslatedUploadResult{
		Outcome:             TranslatedUploadNotAttempted,
		Name:                name,
		PrintStartRequested: false,
		Message:             TranslatedUploadNoPrintStart,
	}
	if !approved {
		result.Message = "upload was not approved; " + TranslatedUploadNoPrintStart
		return result
	}
	if err := StoreName(name); err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	if maxLen <= 0 {
		maxLen = TranslatedUploadDefaultMaxLen
	}

	planned, err := PlanTranslatedUpload(path, name, nil, maxLen)
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	return runPreparedTranslatedUpload(ctx, deps, planned, name, maxLen, result)
}

// ExecuteBoundTranslatedUpload stores one already owned translated payload.
// It does not reread a filesystem path. The CLI path remains ExecuteTranslatedUpload.
func ExecuteBoundTranslatedUpload(ctx context.Context, deps TranslatedUploadDeps, body []byte, name string, approved bool, maxLen int64) TranslatedUploadResult {
	result := TranslatedUploadResult{
		Outcome:             TranslatedUploadNotAttempted,
		Name:                name,
		PrintStartRequested: false,
		Message:             TranslatedUploadNoPrintStart,
	}
	if !approved {
		result.Message = "upload was not approved; " + TranslatedUploadNoPrintStart
		return result
	}
	if err := StoreName(name); err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	if maxLen <= 0 {
		maxLen = TranslatedUploadDefaultMaxLen
	}
	planned, err := BindTranslatedUpload("", name, nil, maxLen, body)
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	return runPreparedTranslatedUpload(ctx, deps, planned, name, maxLen, result)
}

func runPreparedTranslatedUpload(ctx context.Context, deps TranslatedUploadDeps, planned TranslatedUploadPlan, name string, maxLen int64, result TranslatedUploadResult) TranslatedUploadResult {
	payload, err := planned.TransmissionPayload()
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	if err := verifyTranslatedTransmission(planned, payload, name, maxLen); err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	size, sum := planned.authoritativeIdentity()
	result.Size = size
	result.SHA256 = sum

	if deps.Status == nil || deps.List == nil || deps.Dial == nil || deps.Download == nil {
		result.Message = "translated upload transport is incomplete; " + TranslatedUploadNoPrintStart
		return result
	}
	stateRaw, infoRaw, err := deps.Status(ctx)
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	if err := TranslatedUploadReadiness(stateRaw, infoRaw); err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	names, err := deps.List(ctx)
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	for _, have := range names {
		if have == name {
			result.Message = fmt.Sprintf("name %q is already present; %s", name, TranslatedUploadNoPrintStart)
			return result
		}
	}
	if err := ctx.Err(); err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	if deps.AuthorizeInventory != nil {
		if err := deps.AuthorizeInventory(append([]string(nil), names...)); err != nil {
			result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
			return result
		}
	}

	conn, err := deps.Dial(ctx)
	if err != nil {
		result.Message = err.Error() + "; " + TranslatedUploadNoPrintStart
		return result
	}
	socketClosed := false
	defer func() {
		if !socketClosed {
			closeTranslatedSocket(ctx, conn, false)
			socketClosed = true
		}
	}()

	result.UploadAttempted = true
	negotiatedMaxLen, negotiatedChunks, err := exchangeTranslatedUpload(ctx, conn, name, payload, names)
	result.NegotiatedMaxLen = negotiatedMaxLen
	result.NegotiatedChunks = append([]int64(nil), negotiatedChunks...)
	if err != nil {
		result.Outcome = TranslatedUploadUncertain
		result.Message = err.Error() + "; upload outcome uncertain; do not retry automatically; " + TranslatedUploadNoPrintStart
		return result
	}

	// Close the upload socket after the final acknowledgement and before HTTP
	// verification. Download and status use separate connections. A close
	// handshake result is not stored-file proof and does not authorize a retry.
	closeTranslatedSocket(ctx, conn, true)
	socketClosed = true

	downloaded, err := deps.Download(ctx, name, size+1)
	if err != nil {
		result.Outcome = TranslatedUploadStoredUnverified
		result.Message = err.Error() + "; stored but not verified; " + TranslatedUploadNoPrintStart
		return finishTranslatedStore(ctx, deps, result)
	}
	if int64(len(downloaded)) != size || PayloadSHA256(downloaded) != sum {
		result.Outcome = TranslatedUploadStoredUnverified
		result.Message = "stored file identity mismatch; stored but not verified; " + TranslatedUploadNoPrintStart
		return finishTranslatedStore(ctx, deps, result)
	}

	result.Outcome = TranslatedUploadStoredVerified
	result.Verified = true
	result.Message = TranslatedUploadNoPrintStart + "; " + TranslatedUploadVerificationAlone
	return finishTranslatedStore(ctx, deps, result)
}

func closeTranslatedSocket(ctx context.Context, conn printer.TextSocket, graceful bool) {
	if conn != nil {
		_ = printer.CloseUploadSocket(ctx, conn, graceful)
	}
}

func finishTranslatedStore(ctx context.Context, deps TranslatedUploadDeps, result TranslatedUploadResult) TranslatedUploadResult {
	stateRaw, infoRaw, err := deps.Status(ctx)
	if err != nil {
		result.PostStatus = translatedPostRequestFailed
		result.Message += "; post-upload status request failure"
		return result
	}
	post, status5 := classifyPostUploadStatus(stateRaw, infoRaw)
	result.PostStatus = post
	if status5 {
		result.Status5 = true
		result.Message += "; " + TranslatedUploadStatus5Recovery
		return result
	}
	if post != translatedPostReady {
		result.Message += "; post-upload " + post
	}
	return result
}

func verifyTranslatedTransmission(planned TranslatedUploadPlan, payload []byte, name string, maxLen int64) error {
	size, sum := planned.authoritativeIdentity()
	if planned.Name != name {
		return fmt.Errorf("destination name %q does not match planned name %q", name, planned.Name)
	}
	if int64(len(payload)) != size || PayloadSHA256(payload) != sum {
		return fmt.Errorf("transmission payload does not match the authoritative identity")
	}
	if planned.Init != printer.UploadInitText {
		return fmt.Errorf("upload initialization is not %s", printer.UploadInitText)
	}
	declare, err := printer.DeclareText(name, size)
	if err != nil {
		return err
	}
	if planned.Declare != declare || planned.Plan.Declare != declare {
		return fmt.Errorf("upload declaration does not match the verified payload")
	}
	chunks, err := printer.ChunkLengths(size, maxLen)
	if err != nil {
		return err
	}
	if !sameChunkLengths(planned.Chunks, chunks) || !sameChunkLengths(planned.Plan.Chunks, chunks) {
		return fmt.Errorf("planned chunk lengths do not match the verified payload")
	}
	if planned.Plan.Size != size || planned.Plan.SHA256 != sum || planned.Plan.Init != printer.UploadInitText {
		return fmt.Errorf("upload plan identity does not match the verified payload")
	}
	return nil
}

func sameChunkLengths(got, want []int64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TranslatedUploadReadiness accepts only positively recognized idle or completed
// tuples. It uses getState result, getPrintInfo Status, Print_Status, and
// RecoveryPrint. Human-readable Message text is ignored.
func TranslatedUploadReadiness(stateRaw, infoRaw []byte) error {
	result, status, printStatus, recovery, recoverySeen, err := parseTranslatedUploadState(stateRaw, infoRaw)
	if err != nil {
		return err
	}
	if result == 5 || status == 5 || printStatus == 5 {
		return fmt.Errorf("printer status 5 remains; power-cycle the printer before another upload")
	}
	if recoverySeen && recovery {
		return fmt.Errorf("printer reports recovery; upload refused")
	}
	if result != status {
		return fmt.Errorf("inconsistent readiness: getState result %d status %d", result, status)
	}
	if result == 1 && status == 1 && (printStatus == 1 || printStatus == 7) {
		return nil
	}
	return fmt.Errorf("state result %d status %d print_status %d is not an accepted idle or completed tuple", result, status, printStatus)
}

func classifyPostUploadStatus(stateRaw, infoRaw []byte) (string, bool) {
	if status5Evidence(stateRaw, infoRaw) {
		return translatedPostStatus5, true
	}
	result, status, printStatus, recovery, recoverySeen, err := parseTranslatedUploadState(stateRaw, infoRaw)
	if err != nil {
		return translatedPostUnknown, false
	}
	if recoverySeen && recovery {
		return translatedPostNonReady, false
	}
	if result == status && result == 1 && (printStatus == 1 || printStatus == 7) {
		return translatedPostReady, false
	}
	return translatedPostNonReady, false
}

func status5Evidence(stateRaw, infoRaw []byte) bool {
	if state, err := strictJSONObject(stateRaw); err == nil {
		if n, err := optionalStatusInt(state, "result"); err == nil && n == 5 {
			return true
		}
	}
	info, err := strictJSONObject(infoRaw)
	if err != nil {
		return false
	}
	result, err := requiredJSONObject(info, "result")
	if err != nil {
		return false
	}
	if n, err := optionalStatusInt(result, "Status"); err == nil && n == 5 {
		return true
	}
	if n, err := optionalStatusInt(result, "Print_Status"); err == nil && n == 5 {
		return true
	}
	return false
}

func optionalStatusInt(obj map[string]json.RawMessage, name string) (int64, error) {
	raw, ok, err := exactJSONField(obj, name)
	if err != nil || !ok {
		return 0, fmt.Errorf("%s is missing", name)
	}
	return parseJSONInt(raw, name)
}

func exchangeTranslatedUpload(ctx context.Context, conn printer.TextSocket, name string, payload []byte, existing []string) (int64, []int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	for _, have := range existing {
		if have == name {
			return 0, nil, fmt.Errorf("name %q is already present", name)
		}
	}
	if err := conn.WriteMessage(1, []byte(printer.UploadInitText)); err != nil {
		return 0, nil, err
	}
	if _, err := readTranslatedUploadAck(ctx, conn, -1, false); err != nil {
		return 0, nil, err
	}
	declare, err := printer.DeclareText(name, int64(len(payload)))
	if err != nil {
		return 0, nil, err
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	if err := conn.WriteMessage(1, []byte(declare)); err != nil {
		return 0, nil, err
	}
	ack, err := readTranslatedUploadAck(ctx, conn, -2, true)
	if err != nil {
		return 0, nil, err
	}
	if ack.TotalSeq == nil || ack.MaxLen == nil {
		return 0, nil, fmt.Errorf("declaration ack missing totalSeq or maxLen")
	}
	lengths, err := printer.NegotiatedChunkLengths(int64(len(payload)), *ack.MaxLen, *ack.TotalSeq)
	if err != nil {
		return *ack.MaxLen, nil, err
	}
	offset := 0
	for i, n := range lengths {
		msg, err := printer.ChunkMessage(i+1, payload[offset:offset+int(n)])
		if err != nil {
			return *ack.MaxLen, lengths, err
		}
		if err := ctx.Err(); err != nil {
			return *ack.MaxLen, lengths, err
		}
		if err := conn.WriteMessage(1, msg); err != nil {
			return *ack.MaxLen, lengths, err
		}
		chunk, err := readTranslatedUploadAck(ctx, conn, i+1, true)
		if err != nil {
			return *ack.MaxLen, lengths, err
		}
		if chunk.TotalSeq == nil || *chunk.TotalSeq != *ack.TotalSeq {
			return *ack.MaxLen, lengths, fmt.Errorf("chunk %d totalSeq", i+1)
		}
		offset += int(n)
	}
	if offset != len(payload) {
		return *ack.MaxLen, lengths, fmt.Errorf("sent %d of %d", offset, len(payload))
	}
	return *ack.MaxLen, lengths, nil
}

func readTranslatedUploadAck(ctx context.Context, conn printer.TextSocket, wantSeq int, wantTotal bool) (printer.UploadAck, error) {
	if err := ctx.Err(); err != nil {
		return printer.UploadAck{}, err
	}
	kind, raw, err := conn.ReadMessage()
	if err != nil {
		return printer.UploadAck{}, err
	}
	if kind != 1 {
		return printer.UploadAck{}, fmt.Errorf("ack is not a text message")
	}
	ack, err := printer.ParseUploadAck(raw, wantSeq)
	if err != nil {
		return printer.UploadAck{}, err
	}
	if wantTotal && ack.TotalSeq == nil {
		return printer.UploadAck{}, fmt.Errorf("seq %d missing totalSeq", wantSeq)
	}
	return ack, nil
}

func parseTranslatedUploadState(stateRaw, infoRaw []byte) (result, status, printStatus int64, recovery, recoverySeen bool, err error) {
	state, err := strictJSONObject(stateRaw)
	if err != nil {
		return 0, 0, 0, false, false, fmt.Errorf("status response is not JSON")
	}
	if err := requiredJSONString(state, "func", "getState"); err != nil {
		return 0, 0, 0, false, false, err
	}
	result, err = requiredJSONInt(state, "result")
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	info, err := strictJSONObject(infoRaw)
	if err != nil {
		return 0, 0, 0, false, false, fmt.Errorf("print info response is not JSON")
	}
	if err := requiredJSONString(info, "func", "getPrintInfo"); err != nil {
		return 0, 0, 0, false, false, err
	}
	fields, err := requiredJSONObject(info, "result")
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	status, err = requiredJSONInt(fields, "Status")
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	printStatus, err = requiredJSONInt(fields, "Print_Status")
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	recovery, recoverySeen, err = optionalJSONBool(fields, "RecoveryPrint")
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	return result, status, printStatus, recovery, recoverySeen, nil
}
