package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"openxmaker/internal/printer"
)

func runDiag(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, diagUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "snapshot" {
		fmt.Fprintf(stderr, "unknown diag command %q\n%s", args[0], diagUsage)
		return 2
	}
	fs := flag.NewFlagSet("diag snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	timeout := fs.Duration("timeout", printer.DefaultTimeout, "deadline for each HTTP request")
	asJSON := fs.Bool("json", false, "write the redacted snapshot as JSON")
	output := fs.String("output", "", "append one redacted JSON line to this file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, diagUsage)
		return 2
	}
	client, err := printer.New(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	snap := client.Snapshot(context.Background(), time.Now())
	if *output != "" {
		if err := appendSnapshot(*output, snap); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	}
	if *asJSON {
		if err := writeSnapshotJSON(stdout, snap); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	} else {
		writeSnapshotText(stdout, snap)
	}
	for _, call := range snap.Calls {
		if call.Err != nil {
			return 1
		}
	}
	return 0
}

func writeSnapshotText(stdout io.Writer, snap printer.Snapshot) {
	fmt.Fprintf(stdout, "time: %s\n", snap.At.Format(time.RFC3339Nano))
	for _, call := range snap.Calls {
		fmt.Fprintf(stdout, "%s: %s\n", call.Name, call.Class)
		if call.Err != nil {
			fmt.Fprintf(stdout, "  error: %s\n", call.Err.Error())
		}
		writeRedactedFields(stdout, call.Raw)
	}
}

func writeRedactedFields(stdout io.Writer, raw []byte) {
	if len(raw) == 0 {
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		fmt.Fprintf(stdout, "  body: %s\n", string(raw))
		return
	}
	fields := body
	if result, ok := body["result"].(map[string]any); ok {
		fields = result
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(stdout, "  %s: %s\n", key, formatField(fields[key]))
	}
}

func formatField(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(b)
}

func writeSnapshotJSON(stdout io.Writer, snap printer.Snapshot) error {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(snapshotPayload(snap))
}

func appendSnapshot(path string, snap printer.Snapshot) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	enc := json.NewEncoder(file)
	enc.SetEscapeHTML(false)
	return enc.Encode(snapshotPayload(snap))
}

func snapshotPayload(snap printer.Snapshot) any {
	type call struct {
		Name  string          `json:"name"`
		Class string          `json:"class"`
		Error string          `json:"error,omitempty"`
		Body  json.RawMessage `json:"body"`
	}
	payload := struct {
		Time  string `json:"time"`
		Calls []call `json:"calls"`
	}{Time: snap.At.Format(time.RFC3339Nano)}
	for _, item := range snap.Calls {
		body := json.RawMessage("null")
		if len(item.Raw) > 0 {
			body = json.RawMessage(item.Raw)
		}
		next := call{Name: item.Name, Class: item.Class, Body: body}
		if item.Err != nil {
			next.Error = item.Err.Error()
		}
		payload.Calls = append(payload.Calls, next)
	}
	return payload
}

const diagUsage = `openxmaker diag snapshot --host HOST [--port 8000] [--timeout 5s] [--json] [--output FILE]

diag snapshot reads getState, getPrintInfo, getPrintTemp, and getPrintProgress.
A timeout or network failure is class communication.
An HTTP or JSON failure is class response.
A decoded body is class printer state, including result 5.
The IP field is redacted. --output appends one JSON line and does not remove earlier lines.
The command does not upload or change printer state.
`
