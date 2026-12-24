package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func runUpload(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, uploadUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "plan" && args[0] != "send" {
		fmt.Fprintf(stderr, "unknown upload command %q\n%s", args[0], uploadUsage)
		return 2
	}
	if args[0] == "send" {
		return runUploadSend(args[1:], stdout, stderr)
	}

	fs := flag.NewFlagSet("upload plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("file", "", "local file to describe")
	name := fs.String("name", "", "basename that would be declared")
	maxLen := fs.Int64("max-len", 1048576, "maximum chunk length")
	asJSON := fs.Bool("json", false, "write the plan as JSON")
	experimental := fs.Bool("experimental-gcode", false,
		"allow an exact authorized experimental G-code file")
	translated := fs.Bool("translated-gcode", false,
		"plan an independently validated translated Xcode file")

	var existing stringList
	fs.Var(&existing, "existing", "basename already present; repeat the flag to list more than one")

	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *path == "" || *name == "" {
		fmt.Fprint(stderr, uploadUsage)
		return 2
	}
	if *experimental && *translated {
		fmt.Fprintln(stderr, "--translated-gcode and --experimental-gcode cannot be combined")
		return 2
	}
	if err := storeName(*name); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	if *translated {
		return writeTranslatedUploadPlan(*path, *name, []string(existing), *maxLen, *asJSON, stdout, stderr)
	}
	if err := validateUploadFile(*path, *experimental); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}

	plan, err := printer.PlanUpload(*path, *name, []string(existing), *maxLen)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(plan); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "size: %d\n", plan.Size)
	fmt.Fprintf(stdout, "sha256: %s\n", plan.SHA256)
	fmt.Fprintf(stdout, "init: %s\n", plan.Init)
	fmt.Fprintf(stdout, "declare: %s\n", plan.Declare)

	for i, n := range plan.Chunks {
		fmt.Fprintf(stdout, "chunk %d: %d\n", i+1, n)
	}

	return 0
}

func writeTranslatedUploadPlan(path, name string, existing []string, maxLen int64, asJSON bool, stdout, stderr io.Writer) int {
	planned, err := app.PlanTranslatedUpload(path, name, existing, maxLen)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(planned); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "authorization: %s\n", planned.Authorization)
	fmt.Fprintf(stdout, "source: %s\n", planned.Source)
	fmt.Fprintf(stdout, "name: %s\n", planned.Name)
	fmt.Fprintf(stdout, "size: %d\n", planned.Size)
	fmt.Fprintf(stdout, "sha256: %s\n", planned.SHA256)
	fmt.Fprintf(stdout, "validation: %s\n", planned.Validation)
	fmt.Fprintf(stdout, "layers: %d\n", planned.Layers)
	if planned.MotionObserved {
		fmt.Fprintf(stdout, "motion_x: %g %g\n", planned.MinX, planned.MaxX)
		fmt.Fprintf(stdout, "motion_y: %g %g\n", planned.MinY, planned.MaxY)
		fmt.Fprintf(stdout, "motion_z: %g %g\n", planned.MinZ, planned.MaxZ)
		fmt.Fprintf(stdout, "max_path_feed: %g\n", planned.MaxPathFeed)
		fmt.Fprintf(stdout, "max_z_feed: %g\n", planned.MaxZFeed)
		fmt.Fprintf(stdout, "max_e_feed: %g\n", planned.MaxEOnlyFeed)
		fmt.Fprintf(stdout, "max_cross_section: %g\n", planned.MaxCrossSection)
		fmt.Fprintf(stdout, "max_flow: %g\n", planned.MaxFlow)
	}
	for _, warning := range planned.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	fmt.Fprintf(stdout, "init: %s\n", planned.Init)
	fmt.Fprintf(stdout, "declare: %s\n", planned.Declare)
	for i, n := range planned.Chunks {
		fmt.Fprintf(stdout, "chunk %d: %d\n", i+1, n)
	}
	fmt.Fprintln(stdout, "no upload or print start occurred")
	return 0
}

func runUploadSend(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("upload send", flag.ContinueOnError)
	fs.SetOutput(stderr)

	host := fs.String("host", "", "printer hostname or IP address")
	port := fs.Int("port", printer.DefaultPort, "printer HTTP API port")
	filePort := fs.Int("file-port", printer.DefaultWSPort, "printer file and WebSocket port")
	timeout := fs.Duration("timeout", printer.DefaultDownloadTimeout, "limit for the list, upload, and status check")
	path := fs.String("file", "", "local .xcode file to store")
	name := fs.String("name", "", "basename to declare")
	approve := fs.Bool("approve", false, "required; without it the command does not dial")
	experimental := fs.Bool("experimental-gcode", false,
		"allow an exact authorized experimental G-code file")
	translated := fs.Bool("translated-gcode", false,
		"store an independently validated translated Xcode file")
	asJSON := fs.Bool("json", false, "write the translated upload result as JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" || *path == "" || *name == "" {
		fmt.Fprint(stderr, uploadUsage)
		return 2
	}
	if *experimental && *translated {
		fmt.Fprintln(stderr, "--translated-gcode and --experimental-gcode cannot be combined")
		return 2
	}
	if !*approve {
		fmt.Fprintln(stderr, "upload was not approved")
		return 2
	}
	if *translated {
		return runTranslatedUploadSend(*host, *port, *filePort, *timeout, *path, *name, true, false, *asJSON, stdout, stderr)
	}

	body, err := printer.ReadUploadFile(*path)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	if *experimental {
		if err := gcode.ValidateExperimentalFile(body); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 2
		}
	} else {
		if err := refuseUnreadyFile(*path); err != nil {
			fmt.Fprintf(stderr, "%s\n", err.Error())
			return 2
		}
	}

	if err := storeName(*name); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	names, err := uploadList(ctx, *host, *port, *filePort, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	conn, err := uploadDial(ctx, *host, *filePort, *timeout)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	if err := printer.ExchangeUpload(ctx, true, conn, *name, body, names); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	fmt.Fprintf(stdout, "stored %s\nbytes: %d\n", *name, len(body))
	fmt.Fprintln(stdout, "no print start requested")

	if err := uploadState(ctx, *host, *port, *timeout); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}

	return 0
}

var uploadList = func(ctx context.Context, host string, apiPort, filePort int, timeout time.Duration) ([]string, error) {
	client, err := printer.NewFiles(host, apiPort, filePort, timeout, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
	if err != nil {
		return nil, err
	}

	report := client.List(ctx)
	var names []string

	for _, dir := range report.Directories {
		if dir.Err != nil {
			return nil, dir.Err
		}
		for _, file := range dir.Files {
			names = append(names, file.Name)
		}
	}

	return names, nil
}

var uploadDial = func(ctx context.Context, host string, port int, timeout time.Duration) (printer.TextSocket, error) {
	return printer.DialUpload(ctx, host, port, timeout)
}

var uploadState = func(ctx context.Context, host string, port int, timeout time.Duration) error {
	client, err := printer.New(host, port, timeout)
	if err != nil {
		return err
	}

	_, stateEx, err := client.GetState(ctx)
	if err != nil {
		return err
	}

	_, infoEx, err := client.GetPrintInfo(ctx)
	if err != nil {
		return err
	}

	return printer.UploadStateFromJSON(stateEx.Raw, infoEx.Raw)
}

func validateUploadFile(path string, experimental bool) error {
	if !experimental {
		return refuseUnreadyFile(path)
	}

	body, err := printer.ReadUploadFile(path)
	if err != nil {
		return err
	}

	return gcode.ValidateExperimentalFile(body)
}

const uploadUsage = `openxmaker upload plan --file PATH --name NAME [--max-len 1048576] [--existing NAME] [--json] [--experimental-gcode] [--translated-gcode]
openxmaker upload send --host HOST --file PATH --name NAME --approve [--port 8000] [--file-port 8001] [--timeout 2m] [--experimental-gcode] [--translated-gcode] [--json]

upload plan reads a local file and prints the count-0 description.
It does not take a host and does not contact a printer.
upload send stores a file using fileUpload,-1,0 without explicitly requesting a print.
It dials only when --approve is present.
Status 5 asks for a power cycle before another upload.
Both commands require a valid .xcode destination name.
The --experimental-gcode option permits only the original approved cube, the authorized Phase 5A translator cube, and the exact reviewed Phase 5B.2 calibration plate, each identified by size and SHA256 hash.
The --translated-gcode option independently validates translated Xcode.
On upload send it stores the owned validated payload, verifies the stored file, and does not start a print.
It cannot be combined with --experimental-gcode.
The configured --timeout bounds the complete translated upload operation, including acknowledgement reads.
The original approved cube, the exact Phase 5A translator cube, and the exact Phase 5B.2 calibration plate were printed under supervision. Other experimental files are not approved.
The init text is fileUpload,-1,0.
`
