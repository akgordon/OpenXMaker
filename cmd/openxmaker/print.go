package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

func runPrint(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, printUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "start":
		return runPrintStart(args[1:], stdout, stderr)
	case "pause", "resume", "stop":
		return runPrintControl(args[0], args[1:], stdout, stderr)
	case "status":
		return runPrintStatus(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown print command %q\n%s", args[0], printUsage)
		return 2
	}
}

func runPrintStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("print status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	timeout := fs.Duration("timeout", 10*time.Second, "limit for the progress request")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, printUsage)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	client, err := printer.New(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	summary, err := client.Progress(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	_, stateRaw, err := client.GetState(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	_, infoRaw, err := client.GetPrintInfo(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	printStatus, lastName, err := printInfoFields(infoRaw.Raw)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "status: %d\nlabel: %s\nprogress: %d\ntime_left: %d\ntime_left_clock: %s\ntime_used: %d\ntime_used_clock: %s\n", summary.Status, printer.ProgressLabel(summary.Status), summary.Progress, summary.TimeLeft, printer.FormatSeconds(summary.TimeLeft), summary.TimeUsed, printer.FormatSeconds(summary.TimeUsed))
	if printStatus != "" {
		fmt.Fprintf(stdout, "print_status: %s\n", printStatus)
	}
	if summary.Status == 1 && printStatus == "7" {
		fmt.Fprintln(stdout, "The last job has finished.")
	}
	blocked, err := startBlocked(stateRaw.Raw, infoRaw.Raw)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	if blocked != "" {
		fmt.Fprintln(stdout, "Start will not be sent.")
		fmt.Fprintln(stdout, blocked)
	}
	if lastName != "" {
		fmt.Fprintf(stdout, "last_name: %s\n", lastName)
	}
	if summary.Z != "" {
		fmt.Fprintf(stdout, "z: %s\n", summary.Z)
	}
	if summary.ExtTarget != "" {
		fmt.Fprintf(stdout, "ext_target: %s\n", summary.ExtTarget)
	}
	if summary.ExtCurrent != "" {
		fmt.Fprintf(stdout, "ext_current: %s\n", summary.ExtCurrent)
	}
	return 0
}

func runPrintStart(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("print start", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	filePort := fs.Int("file-port", printer.DefaultWSPort, "printer file server port")
	timeout := fs.Duration("timeout", 10*time.Second, "limit for the start request")
	name := fs.String("name", "", "stored .xcode basename to start")
	path := fs.String("file", "", "local reference .xcode file required for translated start")
	approve := fs.Bool("approve", false, "required; without it the command does not dial")
	experimental := fs.Bool("experimental-gcode", false, "experimental start mode")
	translated := fs.Bool("translated-gcode", false, "start an independently validated translated Xcode file")
	asJSON := fs.Bool("json", false, "write the translated start result as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" || *name == "" {
		fmt.Fprint(stderr, printUsage)
		return 2
	}
	if *experimental && *translated {
		fmt.Fprintln(stderr, "--translated-gcode and --experimental-gcode cannot be combined")
		return 2
	}
	if *path != "" && !*translated {
		fmt.Fprintln(stderr, "--file is accepted only with --translated-gcode")
		return 2
	}
	if !*approve {
		fmt.Fprintln(stderr, "print start was not approved")
		return 2
	}
	if *translated {
		return runTranslatedPrintStart(*host, *port, *filePort, *timeout, *path, *name, true, false, *asJSON, stdout, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if err := app.AuthorizeProductionPrintStart(ctx, *host, *port, *filePort, *timeout, *name); err != nil {
		if strings.Contains(err.Error(), "is not in the gcode directory") {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 2
		}
		if startRefusal(err) {
			fmt.Fprintln(stderr, "Start will not be sent.")
		}
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "start sent for %s\n", *name)
	return 0
}

func runPrintControl(command string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("print "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	timeout := fs.Duration("timeout", 10*time.Second, "limit for the control request")
	approve := fs.Bool("approve", false, "required; without it the command does not dial")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, printUsage)
		return 2
	}
	if !*approve {
		fmt.Fprintf(stderr, "print %s was not approved\n", command)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	client, err := printer.New(*host, *port, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	var call func(context.Context) (printer.Exchange, error)
	switch command {
	case "pause":
		call = client.PausePrint
	case "resume":
		call = client.ResumePrint
	default:
		call = client.StopPrint
	}
	if _, err := call(ctx); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "%s sent\n", command)
	return 0
}

const printUsage = `openxmaker print status --host HOST [--port 8000] [--timeout 10s]
openxmaker print start --host HOST --name NAME --approve [--port 8000] [--file-port 8001] [--timeout 10s] [--file PATH --translated-gcode] [--json]
openxmaker print pause --host HOST --approve [--port 8000] [--timeout 10s]
openxmaker print resume --host HOST --approve [--port 8000] [--timeout 10s]
openxmaker print stop --host HOST --approve [--port 8000] [--timeout 10s]

print status reads GET /api/getPrintProgress and GET /api/getPrintInfo.
Start will not be sent unless the printer is idle or Print_Status is 7. The next line says why.
print start sends GET /api/startPrint?Name=NAME.
That request started OpenXMaker_Test_03.xcode on 18 December 2026.
It dials only when --approve is present, the name is in the gcode directory, and the printer is idle or Print_Status is 7. After that readiness check it downloads the stored file and classifies the bytes. Structurally classified native files and the three experimental fingerprints may start. Translated, unknown, and ambiguous content is refused on the native and experimental path. General-purpose translated print start requires --translated-gcode, --file, and --approve, independently validates the local reference, verifies the stored file, rechecks readiness, and sends at most one start request. The configured --timeout bounds the complete translated start operation. --file is rejected unless translated mode is selected. A refusal leads with Start will not be sent. Status 5 asks for a power cycle before another start. An uncertain translated start requires inspecting printer status before considering another start request. An acknowledged start is not proof that printing completed.
print pause, print resume, and print stop dial only when --approve is present. On 18 December 2026 those were POST /api/pausePrint, POST /api/resumePrint, and POST /api/stopPrint with an empty body. Each returned Command done.
Stop and pause dial only when --approve is present. They are the empty POSTs captured on 18 December 2026.
During that print, time_used increased in step with wall-clock seconds.
`
