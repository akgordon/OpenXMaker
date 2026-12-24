package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"openxmaker/internal/app"
)

func runTranslatedUploadSend(host string, port, filePort int, timeout time.Duration, path, name string, approve, experimental, asJSON bool, stdout, stderr io.Writer) int {
	if experimental {
		fmt.Fprintln(stderr, "--translated-gcode and --experimental-gcode cannot be combined")
		return 2
	}
	if host == "" || path == "" || name == "" {
		fmt.Fprintln(stderr, "upload send requires --host, --file, and --name")
		return 2
	}
	if !approve {
		fmt.Fprintln(stderr, "upload was not approved")
		return 2
	}
	if timeout <= 0 {
		fmt.Fprintln(stderr, "timeout must be positive")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ep := app.TranslatedEndpoint{Host: host, APIPort: port, FilePort: filePort, Timeout: timeout}
	result := app.ExecuteTranslatedUpload(ctx, app.LiveTranslatedUploadDeps(ep), path, name, true, app.TranslatedUploadDefaultMaxLen)
	return writeTranslatedUploadResult(result, asJSON, stdout, stderr)
}

func runTranslatedPrintStart(host string, port, filePort int, timeout time.Duration, path, name string, approve, experimental, asJSON bool, stdout, stderr io.Writer) int {
	if experimental {
		fmt.Fprintln(stderr, "--translated-gcode and --experimental-gcode cannot be combined")
		return 2
	}
	if host == "" || name == "" {
		fmt.Fprintln(stderr, "print start requires --host and --name")
		return 2
	}
	if !approve {
		fmt.Fprintln(stderr, "print start was not approved")
		return 2
	}
	if path == "" {
		fmt.Fprintln(stderr, "local reference file is required")
		return 2
	}
	if timeout <= 0 {
		fmt.Fprintln(stderr, "timeout must be positive")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ep := app.TranslatedEndpoint{Host: host, APIPort: port, FilePort: filePort, Timeout: timeout}
	result := app.ExecuteTranslatedPrintStart(ctx, app.LiveTranslatedStartDeps(ep), path, name, true)
	return writeTranslatedStartResult(result, asJSON, stdout, stderr)
}

func writeTranslatedUploadResult(result app.TranslatedUploadResult, asJSON bool, stdout, stderr io.Writer) int {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "outcome: %s\n", result.Outcome)
		fmt.Fprintf(stdout, "name: %s\n", result.Name)
		fmt.Fprintf(stdout, "size: %d\n", result.Size)
		fmt.Fprintf(stdout, "sha256: %s\n", result.SHA256)
		fmt.Fprintf(stdout, "verified: %t\n", result.Verified)
		fmt.Fprintf(stdout, "status5: %t\n", result.Status5)
		fmt.Fprintf(stdout, "post_status: %s\n", result.PostStatus)
		fmt.Fprintf(stdout, "print_start_requested: %t\n", result.PrintStartRequested)
		fmt.Fprintf(stdout, "message: %s\n", result.Message)
	}
	if result.Outcome == app.TranslatedUploadStoredVerified && !result.PrintStartRequested {
		return 0
	}
	return 1
}

func writeTranslatedStartResult(result app.TranslatedStartResult, asJSON bool, stdout, stderr io.Writer) int {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "outcome: %s\n", result.Outcome)
		fmt.Fprintf(stdout, "name: %s\n", result.Name)
		fmt.Fprintf(stdout, "size: %d\n", result.Size)
		fmt.Fprintf(stdout, "sha256: %s\n", result.SHA256)
		fmt.Fprintf(stdout, "verified: %t\n", result.Verified)
		fmt.Fprintf(stdout, "start_requests: %d\n", result.StartRequests)
		fmt.Fprintf(stdout, "message: %s\n", result.Message)
	}
	if result.Outcome == app.TranslatedStartAcknowledged && result.StartRequests == 1 {
		return 0
	}
	return 1
}
