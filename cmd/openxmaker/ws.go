package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"openxmaker/internal/printer"
)

func runWS(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, usageText)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "status" {
		fmt.Fprintf(stderr, "unknown command %q\n", "ws "+args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if len(args) > 1 && (args[1] == "-h" || args[1] == "--help") {
		fmt.Fprint(stderr, usageText)
		return 0
	}

	fs := flag.NewFlagSet("ws status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultWSPort, "printer WebSocket port")
	timeout := fs.Duration("timeout", printer.DefaultTimeout, "deadline for the whole WebSocket exchange")
	asJSON := fs.Bool("json", false, "write the raw getState JSON to stdout")
	verbose := fs.Bool("verbose", false, "write WebSocket diagnostics to stderr")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, usageText)
		return 2
	}

	session, err := printer.NewWS(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	state, ex, callErr := session.GetState(context.Background())
	if *verbose {
		writeWSVerbose(stderr, ex, callErr)
	}
	if *asJSON {
		if err := writeWSJSON(stdout, state, callErr); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	} else if callErr != nil {
		fmt.Fprintf(stdout, "getState:\n  error: %s\n", callErr.Error())
	} else {
		fmt.Fprintln(stdout, "getState:")
		writeState(stdout, state)
	}
	if callErr != nil {
		return 1
	}
	return 0
}

func writeWSVerbose(stderr io.Writer, ex printer.WSExchange, callErr error) {
	closeText := "ok"
	if ex.CloseErr != nil {
		closeText = ex.CloseErr.Error()
	}
	fmt.Fprintf(stderr, "ws %s sent=%s received=%d elapsed=%s close=%s\n", ex.URL, ex.Sent, ex.Received, ex.Elapsed.Round(time.Millisecond), closeText)
	if callErr != nil {
		fmt.Fprintf(stderr, "ws error=%s\n", callErr.Error())
	}
}

func writeWSJSON(stdout io.Writer, state *printer.State, callErr error) error {
	raw := json.RawMessage("null")
	if callErr == nil && state != nil && len(state.Raw) > 0 {
		raw = json.RawMessage(state.Raw)
	}
	payload := struct {
		GetState json.RawMessage   `json:"getState"`
		Errors   map[string]string `json:"errors"`
	}{
		GetState: raw,
		Errors:   map[string]string{},
	}
	if callErr != nil {
		payload.Errors["getState"] = callErr.Error()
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
