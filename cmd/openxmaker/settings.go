package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"openxmaker/internal/printer"
)

func runSettings(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stderr, settingsUsage)
		return 0
	}
	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	timeout := fs.Duration("timeout", printer.DefaultTimeout, "deadline for the HTTP request")
	asJSON := fs.Bool("json", false, "write the redacted response JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, settingsUsage)
		return 2
	}
	client, err := printer.New(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	raw, err := client.GetPrinterSettings(context.Background())
	if *asJSON {
		body := json.RawMessage("null")
		if len(raw) > 0 {
			body = json.RawMessage(raw)
		}
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if writeErr := enc.Encode(body); writeErr != nil {
			fmt.Fprintf(stderr, "%s\n", writeErr.Error())
			return 1
		}
	} else {
		fmt.Fprintln(stdout, "getPrinterSettings:")
		if err != nil {
			fmt.Fprintf(stdout, "  error: %s\n", err.Error())
		} else {
			writeRedactedFields(stdout, raw)
		}
	}
	if err != nil {
		return 1
	}
	return 0
}

const settingsUsage = `openxmaker settings --host HOST [--port 8000] [--timeout 5s] [--json]

settings calls GET /api/getPrinterSettings.
It prints the returned fields and does not change them.
The IP field is redacted when present.
`
