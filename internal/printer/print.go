package printer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// StartAllowed allows the idle tuple 1,1,1 and the finished tuple observed on
// 18 December 2026: getState result 1, Status 1, Print_Status 7, with the
// ready message. Status 2 is already printing. Status 5 still needs a power cycle.
func StartAllowed(result, status, printStatus int) error {
	if result == 1 && status == 1 && (printStatus == 1 || printStatus == 7) {
		return nil
	}
	if result == 5 || status == 5 || printStatus == 5 {
		return &Error{Kind: KindProtocol, Op: "startPrint", Err: fmt.Errorf("printer status 5 remains; power-cycle the printer before another start")}
	}
	if result == 2 || status == 2 || printStatus == 2 {
		return &Error{Kind: KindProtocol, Op: "startPrint", Err: fmt.Errorf("printer status 2 is already printing")}
	}
	return &Error{Kind: KindProtocol, Op: "startPrint", Err: fmt.Errorf("state result %d status %d print_status %d is not ready to start", result, status, printStatus)}
}

// StartPrintWhenIdle reads getState and getPrintInfo and sends StartPrint only
// when StartAllowed accepts the tuple.
func (c *Client) StartPrintWhenIdle(ctx context.Context, name string) (Exchange, error) {
	_, stateEx, err := c.GetState(ctx)
	if err != nil {
		return stateEx, err
	}
	_, infoEx, err := c.GetPrintInfo(ctx)
	if err != nil {
		return infoEx, err
	}
	if err := startAllowedJSON(stateEx.Raw, infoEx.Raw); err != nil {
		return infoEx, err
	}
	return c.StartPrint(ctx, name)
}

func startAllowedJSON(stateRaw, infoRaw []byte) error {
	var state struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		return &Error{Kind: KindJSON, Op: "startPrint", Raw: stateRaw, Err: err}
	}
	result, err := jsonInt(state.Result)
	if err != nil {
		return err
	}
	var info struct {
		Result struct {
			Status      json.RawMessage `json:"Status"`
			PrintStatus json.RawMessage `json:"Print_Status"`
		} `json:"result"`
	}
	if err := json.Unmarshal(infoRaw, &info); err != nil {
		return &Error{Kind: KindJSON, Op: "startPrint", Raw: infoRaw, Err: err}
	}
	status, err := jsonInt(info.Result.Status)
	if err != nil {
		return err
	}
	printStatus, err := jsonInt(info.Result.PrintStatus)
	if err != nil {
		return err
	}
	return StartAllowed(result, status, printStatus)
}

// StartPrint sends the 18 December 2026 request:
// GET /api/startPrint?Name=<basename>. The printer returned HTTP 200,
// RetCode 0, and RetMessage "Start print done." That job then ran.
// This does not send stop, pause, or resume.
func (c *Client) StartPrint(ctx context.Context, name string) (Exchange, error) {
	if err := ctx.Err(); err != nil {
		return Exchange{}, &Error{Kind: KindCanceled, Op: "startPrint", Err: err}
	}
	if err := printFileName(name); err != nil {
		return Exchange{}, err
	}
	query := url.Values{}
	query.Set("Name", name)
	ex, err := c.getOnce(ctx, "startPrint", "/api/startPrint?"+query.Encode())
	if err != nil {
		return ex, err
	}
	ack := ParseStartPrintAck(ex.Raw)
	switch ack.Outcome {
	case StartAckAcknowledged:
		return ex, nil
	case StartAckRejected:
		return ex, &Error{Kind: KindProtocol, Op: "startPrint", URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw, Err: fmt.Errorf("start print outcome uncertain: unrecognized rejection classification")}
	default:
		return ex, &Error{Kind: KindProtocol, Op: "startPrint", URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw, Err: fmt.Errorf("start print outcome uncertain: %s", ack.Message)}
	}
}

// PausePrint, ResumePrint, and StopPrint are the 18 December 2026 vendor
// requests: POST with an empty body and no query. Each returned RetCode 0 and
// RetMessage "Command done."
func (c *Client) PausePrint(ctx context.Context) (Exchange, error) {
	return c.controlPrint(ctx, "pausePrint", "/api/pausePrint")
}

func (c *Client) ResumePrint(ctx context.Context) (Exchange, error) {
	return c.controlPrint(ctx, "resumePrint", "/api/resumePrint")
}

func (c *Client) StopPrint(ctx context.Context) (Exchange, error) {
	return c.controlPrint(ctx, "stopPrint", "/api/stopPrint")
}

func (c *Client) controlPrint(ctx context.Context, op, path string) (Exchange, error) {
	ex, err := c.postEmpty(ctx, op, path)
	if err != nil {
		return ex, err
	}
	var body struct {
		Func   string `json:"func"`
		Result struct {
			RetCode    *int   `json:"RetCode"`
			RetMessage string `json:"RetMessage"`
		} `json:"result"`
	}
	if err := json.Unmarshal(ex.Raw, &body); err != nil {
		return ex, &Error{Kind: KindJSON, Op: op, URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw, Err: err}
	}
	if body.Func != op || body.Result.RetCode == nil || *body.Result.RetCode != 0 || body.Result.RetMessage != "Command done." {
		return ex, &Error{Kind: KindProtocol, Op: op, URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw, Err: fmt.Errorf("%s reply was not RetCode 0 and Command done", op)}
	}
	return ex, nil
}

// ProgressSummary is the progress object from GET /api/getPrintProgress.
// On 18 December 2026 TimeUsed increased in step with wall-clock seconds.
type ProgressSummary struct {
	Status     int
	Progress   int
	TimeLeft   int
	TimeUsed   int
	Z          string
	ExtTarget  string
	ExtCurrent string
}

// ParseProgress reads Status, Progress, TimeLeft, and TimeUsed from a getPrintProgress body.
func ParseProgress(raw []byte) (ProgressSummary, error) {
	var body struct {
		Result struct {
			Status     json.RawMessage `json:"Status"`
			Progress   json.RawMessage `json:"Progress"`
			TimeLeft   json.RawMessage `json:"TimeLeft"`
			TimeUsed   json.RawMessage `json:"TimeUsed"`
			Z          json.RawMessage `json:"Z"`
			ExtTarget  json.RawMessage `json:"ExtTarget"`
			ExtCurrent json.RawMessage `json:"ExtCurrent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ProgressSummary{}, &Error{Kind: KindJSON, Op: "getPrintProgress", Raw: raw, Err: err}
	}
	var summary ProgressSummary
	var err error
	if summary.Status, err = jsonInt(body.Result.Status); err != nil {
		return ProgressSummary{}, err
	}
	if summary.Progress, err = jsonInt(body.Result.Progress); err != nil {
		return ProgressSummary{}, err
	}
	if summary.TimeLeft, err = jsonInt(body.Result.TimeLeft); err != nil {
		return ProgressSummary{}, err
	}
	if summary.TimeUsed, err = jsonInt(body.Result.TimeUsed); err != nil {
		return ProgressSummary{}, err
	}
	if summary.Z, err = jsonNumberText(body.Result.Z); err != nil {
		return ProgressSummary{}, err
	}
	if summary.ExtTarget, err = jsonNumberText(body.Result.ExtTarget); err != nil {
		return ProgressSummary{}, err
	}
	if summary.ExtCurrent, err = jsonNumberText(body.Result.ExtCurrent); err != nil {
		return ProgressSummary{}, err
	}
	return summary, nil
}

func jsonNumberText(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return "", &Error{Kind: KindJSON, Op: "getPrintProgress", Raw: raw, Err: err}
	}
	return number.String(), nil
}

// ProgressLabel names the progress Status values seen on 18 December 2026.
// 1 was ready after the job, 2 was printing, and 5 was the stuck upload state.
// Any other value is unclassified.
func ProgressLabel(status int) string {
	switch status {
	case 1:
		return "ready"
	case 2:
		return "printing"
	case 5:
		return "power-cycle the printer before another upload"
	default:
		return "unclassified"
	}
}

// FormatSeconds writes a non-negative counter as minutes and seconds.
// The 18 December 2026 print showed TimeUsed advancing with wall-clock seconds.
func FormatSeconds(n int) string {
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}
	return fmt.Sprintf("%s%dm%02ds", sign, n/60, n%60)
}

// Progress fetches GET /api/getPrintProgress and returns the four counters.
func (c *Client) Progress(ctx context.Context) (ProgressSummary, error) {
	raw, err := c.GetPrintProgress(ctx)
	if err != nil {
		return ProgressSummary{}, err
	}
	return ParseProgress(raw)
}

func printFileName(name string) error {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, ",") || name != strings.TrimSpace(name) {
		return &Error{Kind: KindConfig, Op: "startPrint", Err: fmt.Errorf("print name %q is not a single basename", name)}
	}
	if !strings.HasSuffix(strings.ToLower(name), ".xcode") {
		return &Error{Kind: KindConfig, Op: "startPrint", Err: fmt.Errorf("print name %q is not a .xcode file", name)}
	}
	return nil
}
