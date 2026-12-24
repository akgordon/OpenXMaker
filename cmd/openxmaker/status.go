package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"openxmaker/internal/printer"
	"openxmaker/internal/version"
)

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, usageText)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "version", "--version", "-version":
		fmt.Fprintf(stdout, "OpenXMaker %s\n", version.Version)
		return 0
	case "status":
		return runStatus(args[1:], stdout, stderr)
	case "ws":
		return runWS(args[1:], stdout, stderr)
	case "files":
		return runFiles(args[1:], stdout, stderr)
	case "diag":
		return runDiag(args[1:], stdout, stderr)
	case "settings":
		return runSettings(args[1:], stdout, stderr)
	case "gcode":
		return runGcode(args[1:], stdout, stderr)
	case "upload":
		return runUpload(args[1:], stdout, stderr)
	case "print":
		return runPrint(args[1:], stdout, stderr)
	case "ui":
		return runUI(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
}

func runStatus(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stderr, usageText)
		return 0
	}
	statusArgs := args
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	timeout := fs.Duration("timeout", printer.DefaultTimeout, "deadline for each HTTP request")
	asJSON := fs.Bool("json", false, "write raw endpoint JSON to stdout")
	verbose := fs.Bool("verbose", false, "write request URL, HTTP status, and elapsed time to stderr")
	if err := fs.Parse(statusArgs); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, usageText)
		return 2
	}

	client, err := printer.New(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	report := client.Status(context.Background())
	if *verbose {
		writeVerbose(stderr, "getState", report.StateExchange, report.StateErr)
		writeVerbose(stderr, "getPrintInfo", report.InfoExchange, report.InfoErr)
	}
	if *asJSON {
		if err := writeJSON(stdout, report); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	} else {
		writeText(stdout, report)
	}
	if report.StateErr != nil || report.InfoErr != nil {
		return 1
	}
	return 0
}

func writeVerbose(stderr io.Writer, name string, ex printer.Exchange, err error) {
	status := "none"
	if ex.StatusCode != 0 {
		status = fmt.Sprintf("%d", ex.StatusCode)
	}
	elapsed := ex.Elapsed.Round(time.Millisecond)
	if err != nil && ex.StatusCode == 0 {
		fmt.Fprintf(stderr, "%s %s status=%s elapsed=%s error=%s\n", name, ex.URL, status, elapsed, err.Error())
		return
	}
	fmt.Fprintf(stderr, "%s %s status=%s elapsed=%s\n", name, ex.URL, status, elapsed)
}

func writeText(stdout io.Writer, report printer.StatusReport) {
	fmt.Fprintln(stdout, "getState:")
	if report.StateErr != nil {
		fmt.Fprintf(stdout, "  error: %s\n", report.StateErr.Error())
	} else {
		writeState(stdout, report.State)
	}
	fmt.Fprintln(stdout, "getPrintInfo:")
	if report.InfoErr != nil {
		fmt.Fprintf(stdout, "  error: %s\n", report.InfoErr.Error())
	} else {
		writePrintInfo(stdout, report.Info)
	}
	if report.StateErr == nil && report.InfoErr == nil {
		blocked, err := startBlocked(report.StateExchange.Raw, report.InfoExchange.Raw)
		if err == nil && blocked != "" {
			fmt.Fprintln(stdout, "Start will not be sent.")
			fmt.Fprintln(stdout, blocked)
		}
	}
}

func writeState(stdout io.Writer, state *printer.State) {
	if state.Func != nil {
		fmt.Fprintf(stdout, "  func: %s\n", jsonString(*state.Func))
	}
	if len(state.Result) > 0 {
		fmt.Fprintf(stdout, "  result: %s\n", string(state.Result))
	}
	writeRawMap(stdout, "extra", state.Extra)
}

func writePrintInfo(stdout io.Writer, info *printer.PrintInfo) {
	if info.Func != nil {
		fmt.Fprintf(stdout, "  func: %s\n", jsonString(*info.Func))
	}
	for _, name := range []string{
		"Model", "System", "Version", "SizeX", "SizeY", "SizeZ",
		"Status", "Print_Status", "RecoveryPrint", "LastName", "MessageCode",
	} {
		if raw, ok := info.Known[name]; ok {
			fmt.Fprintf(stdout, "  %s: %s\n", name, string(raw))
		}
	}
	writeRawMap(stdout, "extra", info.ResultExtra)
	writeRawMap(stdout, "top", info.TopExtra)
}

func writeRawMap(stdout io.Writer, label string, fields map[string]json.RawMessage) {
	if len(fields) == 0 {
		return
	}
	fmt.Fprintf(stdout, "  %s:\n", label)
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(stdout, "    %s: %s\n", key, string(fields[key]))
	}
}

func writeJSON(stdout io.Writer, report printer.StatusReport) error {
	payload := struct {
		GetState     json.RawMessage   `json:"getState"`
		GetPrintInfo json.RawMessage   `json:"getPrintInfo"`
		Errors       map[string]string `json:"errors"`
	}{
		GetState:     rawOrNull(report.StateErr, stateRaw(report)),
		GetPrintInfo: rawOrNull(report.InfoErr, infoRaw(report)),
		Errors:       map[string]string{},
	}
	if report.StateErr != nil {
		payload.Errors["getState"] = report.StateErr.Error()
	}
	if report.InfoErr != nil {
		payload.Errors["getPrintInfo"] = report.InfoErr.Error()
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return err
	}
	_, err := stdout.Write(buf.Bytes())
	return err
}

func stateRaw(report printer.StatusReport) []byte {
	if report.State != nil {
		return report.State.Raw
	}
	return nil
}

func infoRaw(report printer.StatusReport) []byte {
	if report.Info != nil {
		return report.Info.Raw
	}
	return nil
}

func rawOrNull(err error, raw []byte) json.RawMessage {
	if err != nil || len(raw) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(raw)
}

func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return strings.ReplaceAll(s, "\n", " ")
	}
	return string(b)
}

const usageText = `openxmaker version
openxmaker status --host HOST [--port 8000] [--timeout 5s] [--json] [--verbose]
openxmaker ws status --host HOST [--port 8001] [--timeout 5s] [--json] [--verbose]
openxmaker files list --host HOST [--api-port 8000] [--file-port 8001] [--timeout 5s] [--json] [--verbose]
openxmaker files info --host HOST --name NAME [--root root|gcode] [--api-port 8000] [--file-port 8001] [--timeout 5s] [--json] [--verbose]
openxmaker files download --host HOST --name NAME --output PATH [--root root|gcode] [--overwrite] [--timeout 2m] [--max-bytes 67108864] [--inventory-max-bytes 8388608] [--api-port 8000] [--file-port 8001] [--json] [--verbose]
openxmaker diag snapshot --host HOST [--port 8000] [--timeout 5s] [--json] [--output FILE]
openxmaker settings --host HOST [--port 8000] [--timeout 5s] [--json]
openxmaker gcode inspect --file PATH
openxmaker gcode convert --file PATH --output PATH [--overwrite]
openxmaker gcode validate-xcode --file PATH
openxmaker upload plan --file PATH --name NAME [--max-len 1048576] [--existing NAME] [--json] [--experimental-gcode] [--translated-gcode]
openxmaker upload send --host HOST --file PATH --name NAME --approve [--port 8000] [--file-port 8001] [--timeout 2m] [--experimental-gcode] [--translated-gcode] [--json]
openxmaker print status --host HOST [--port 8000] [--timeout 10s]
openxmaker print start --host HOST --name NAME --approve [--port 8000] [--file-port 8001] [--timeout 10s] [--file PATH --translated-gcode] [--json]
openxmaker ui [--listen 127.0.0.1:8787]

status calls GET /api/getState and GET /api/getPrintInfo.
status text says start will not be sent when the start check fails, and then says why. JSON stays the raw bodies.
ws status sends the plain-text WebSocket command getState to /ws_api.
files reads the print inventory and downloads .xcode files. It does not delete, rename, or upload.
upload send stores a ready file under a single .xcode name only when --approve is present. It does not start a print. Status 5 asks for a power cycle before another upload. --translated-gcode stores an independently validated translated file, verifies the stored bytes, and does not start a print.
print status says start will not be sent unless the printer is idle or Print_Status is 7, and then says why.
print start dials only when --approve is present, the name is in the gcode directory, and the printer is idle or Print_Status is 7. It then downloads the stored file and starts only structurally classified native content or one of the three experimental fingerprints. Translated, unknown, and ambiguous content is refused on that path. --translated-gcode with --file independently validates the local reference, verifies the stored file, and sends at most one start request. A refusal leads with start will not be sent. Status 5 asks for a power cycle before another start.
The page says a blocked start says why and leads with start will not be sent. A status-5 start asks for a power cycle before another start.
A failure of one HTTP status endpoint still prints the other and exits nonzero.
`
