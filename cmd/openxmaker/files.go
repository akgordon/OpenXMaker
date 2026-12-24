package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"openxmaker/internal/printer"
)

func runFiles(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, usageText)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list", "info", "download":
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", "files "+args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if len(args) > 1 && (args[1] == "-h" || args[1] == "--help") {
		fmt.Fprint(stderr, usageText)
		return 0
	}
	fs := flag.NewFlagSet("files "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "printer hostname or IP address")
	apiPort := fs.Int("api-port", printer.DefaultPort, "printer HTTP API port")
	filePort := fs.Int("file-port", printer.DefaultWSPort, "printer file-server port")
	timeoutDefault := printer.DefaultTimeout
	if args[0] == "download" {
		timeoutDefault = printer.DefaultDownloadTimeout
	}
	timeout := fs.Duration("timeout", timeoutDefault, "deadline for each file-management request")
	asJSON := fs.Bool("json", false, "write JSON to stdout")
	verbose := fs.Bool("verbose", false, "write request diagnostics to stderr")
	name := fs.String("name", "", ".xcode file name")
	output := fs.String("output", "", "destination file or existing directory")
	root := fs.String("root", "", "directory to use: root or gcode")
	overwrite := fs.Bool("overwrite", false, "replace an existing destination file")
	maxBytes := fs.Int64("max-bytes", printer.DefaultDownloadLimit, "maximum download size")
	inventoryMax := fs.Int64("inventory-max-bytes", printer.DefaultInventoryLimit, "maximum inventory response size")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *host == "" {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if *root != "" && *root != "root" && *root != "gcode" {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if (args[0] == "info" || args[0] == "download") && *name == "" {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if args[0] == "download" && *output == "" {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	client, err := printer.NewFiles(*host, *apiPort, *filePort, *timeout, *inventoryMax, *maxBytes)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 2
	}
	ctx := context.Background()
	switch args[0] {
	case "download":
		result, err := client.Download(ctx, *root, *name, *output, *overwrite)
		if *verbose {
			fmt.Fprintf(stderr, "download %s bytes=%d\n", result.URL, result.Bytes)
		}
		writeDownload(stdout, result, err, *asJSON)
		if err != nil {
			return 1
		}
		return 0
	default:
		report := client.List(ctx)
		if *verbose {
			writeFileVerbose(stderr, report)
		}
		if *asJSON {
			if err := writeFileJSON(stdout, report); err != nil {
				fmt.Fprintf(stderr, "%s\n", err.Error())
				return 1
			}
		} else if args[0] == "info" {
			writeFileInfo(stdout, report, *name)
		} else {
			writeFileList(stdout, report)
		}
		if report.InventoryErr != nil || report.PrintedErr != nil || directoryFailed(report) {
			return 1
		}
		if args[0] == "info" && !nameVisible(report, *name) {
			return 1
		}
		return 0
	}
}

func directoryFailed(report printer.FileReport) bool {
	for _, dir := range report.Directories {
		if dir.Err != nil {
			return true
		}
	}
	return false
}

func nameVisible(report printer.FileReport, name string) bool {
	if report.InventoryErr == nil && report.Inventory != nil {
		for _, file := range report.Inventory.Files {
			if file.Name == name {
				return true
			}
		}
	}
	if report.PrintedErr == nil && report.Printed != nil {
		for _, file := range report.Printed.Files {
			if file.Name == name {
				return true
			}
		}
	}
	for _, dir := range report.Directories {
		if dir.Err != nil {
			continue
		}
		for _, file := range dir.Files {
			if file.Name == name {
				return true
			}
		}
	}
	return false
}

func writeFileVerbose(stderr io.Writer, report printer.FileReport) {
	writeOne := func(name, url string, err error) {
		if err != nil {
			fmt.Fprintf(stderr, "%s %s error=%s\n", name, url, err.Error())
			return
		}
		fmt.Fprintf(stderr, "%s %s status=200\n", name, url)
	}
	writeOne("getFileList", "", report.InventoryErr)
	writeOne("getPrintedList", "", report.PrintedErr)
	for _, dir := range report.Directories {
		writeOne("directory "+dir.Root, dir.URL, dir.Err)
	}
}

func writeFileList(stdout io.Writer, report printer.FileReport) {
	for _, dir := range report.Directories {
		fmt.Fprintf(stdout, "directory %s %s\n", dir.Root, dir.URL)
		if dir.Err != nil {
			fmt.Fprintf(stdout, "  error: %s\n", dir.Err.Error())
			continue
		}
		if len(dir.Files) == 0 {
			fmt.Fprintln(stdout, "  (no .xcode files)")
			continue
		}
		for _, file := range dir.Files {
			if file.HasSize {
				fmt.Fprintf(stdout, "  %s %d\n", file.Name, file.Size)
			} else {
				fmt.Fprintf(stdout, "  %s\n", file.Name)
			}
		}
	}
	writeInventoryText(stdout, "inventory", report.Inventory, report.InventoryErr)
	writeInventoryText(stdout, "printed", report.Printed, report.PrintedErr)
	writeNotes(stdout, "discrepancies", report.Discrepancies)
	writeNotes(stdout, "history", report.History)
}

func writeFileInfo(stdout io.Writer, report printer.FileReport, name string) {
	fmt.Fprintf(stdout, "name: %s\n", name)
	for _, dir := range report.Directories {
		for _, file := range dir.Files {
			if file.Name != name || dir.Err != nil {
				continue
			}
			if file.HasSize {
				fmt.Fprintf(stdout, "physical %s: %d\n", dir.Root, file.Size)
			} else {
				fmt.Fprintf(stdout, "physical %s: size unknown\n", dir.Root)
			}
		}
	}
	writeMatched(stdout, "inventory", report.Inventory, report.InventoryErr, name)
	writeMatched(stdout, "printed", report.Printed, report.PrintedErr, name)
	writeNotes(stdout, "discrepancies", notesForName(name, report.Discrepancies))
	writeNotes(stdout, "history", notesForName(name, report.History))
}

func writeMatched(stdout io.Writer, label string, inv *printer.Inventory, err error, name string) {
	fmt.Fprintf(stdout, "%s:\n", label)
	if err != nil {
		fmt.Fprintf(stdout, "  error: %s\n", err.Error())
		return
	}
	if inv == nil {
		return
	}
	for _, file := range inv.Files {
		if file.Name != name {
			continue
		}
		writeRecord(stdout, file)
		return
	}
	fmt.Fprintln(stdout, "  (not present)")
}

func writeInventoryText(stdout io.Writer, label string, inv *printer.Inventory, err error) {
	fmt.Fprintf(stdout, "%s:\n", label)
	if err != nil {
		fmt.Fprintf(stdout, "  error: %s\n", err.Error())
		return
	}
	if inv == nil {
		return
	}
	if inv.Message != nil {
		fmt.Fprintf(stdout, "  message: %s\n", *inv.Message)
	}
	if len(inv.MessageCode) > 0 {
		fmt.Fprintf(stdout, "  messageCode: %s\n", string(inv.MessageCode))
	}
	for _, file := range inv.Files {
		fmt.Fprintf(stdout, "  %s\n", file.Name)
		writeRecord(stdout, file)
	}
}

func writeRecord(stdout io.Writer, file printer.InventoryFile) {
	if file.Size != nil {
		fmt.Fprintf(stdout, "    size: %d\n", *file.Size)
	}
	writeOpt(stdout, "width", file.Width)
	writeOpt(stdout, "depth", file.Depth)
	writeOpt(stdout, "height", file.Height)
	writeOpt(stdout, "weight", file.Weight)
	writeOpt(stdout, "time", file.Time)
	writeOpt(stdout, "status", file.Status)
	if file.HasVideo {
		fmt.Fprintf(stdout, "    video: %s\n", file.Video)
	}
	if file.VideoSize != nil {
		fmt.Fprintf(stdout, "    videoSize: %d\n", *file.VideoSize)
	}
	if file.HasImage {
		fmt.Fprintln(stdout, "    image: present")
	}
	for key, raw := range file.Extra {
		fmt.Fprintf(stdout, "    %s: %s\n", key, string(raw))
	}
}

func writeOpt(stdout io.Writer, label string, value *int64) {
	if value != nil {
		fmt.Fprintf(stdout, "    %s: %d\n", label, *value)
	}
}

func notesForName(name string, notes []string) []string {
	var matched []string
	prefix := name + ":"
	for _, note := range notes {
		if strings.HasPrefix(note, prefix) {
			matched = append(matched, note)
		}
	}
	return matched
}

func writeNotes(stdout io.Writer, label string, notes []string) {
	if len(notes) == 0 {
		return
	}
	fmt.Fprintf(stdout, "%s:\n", label)
	for _, note := range notes {
		fmt.Fprintf(stdout, "  %s\n", note)
	}
}

func writeDownload(stdout io.Writer, result printer.DownloadResult, err error, asJSON bool) {
	if asJSON {
		payload := map[string]any{
			"name":          result.Name,
			"path":          result.Path,
			"bytes":         result.Bytes,
			"sha256":        result.SHA256,
			"discrepancies": result.Discrepancies,
			"history":       result.History,
			"errors":        map[string]string{},
		}
		errorsMap := payload["errors"].(map[string]string)
		if err != nil {
			errorsMap["download"] = err.Error()
		}
		if result.InventoryErr != nil {
			errorsMap["getFileList"] = result.InventoryErr.Error()
		}
		if result.PrintedErr != nil {
			errorsMap["getPrintedList"] = result.PrintedErr.Error()
		}
		buf, _ := json.Marshal(payload)
		fmt.Fprintf(stdout, "%s\n", buf)
		return
	}
	if err != nil {
		fmt.Fprintf(stdout, "download:\n  error: %s\n", err.Error())
		return
	}
	fmt.Fprintf(stdout, "path: %s\nbytes: %d\nsha256: %s\n", result.Path, result.Bytes, result.SHA256)
	if result.InventoryErr != nil {
		fmt.Fprintf(stdout, "inventory: %s\n", result.InventoryErr.Error())
	}
	writeNotes(stdout, "discrepancies", result.Discrepancies)
	writeNotes(stdout, "history", result.History)
}

func writeFileJSON(stdout io.Writer, report printer.FileReport) error {
	dirs := make([]map[string]any, 0, len(report.Directories))
	errorsMap := map[string]string{}
	for _, dir := range report.Directories {
		item := map[string]any{"root": dir.Root, "url": dir.URL, "files": dir.Files}
		if dir.Err != nil {
			errorsMap["directory "+dir.Root] = dir.Err.Error()
			item["files"] = []printer.PhysicalFile{}
		}
		dirs = append(dirs, item)
	}
	payload := struct {
		Directories    []map[string]any  `json:"directories"`
		GetFileList    json.RawMessage   `json:"getFileList"`
		GetPrintedList json.RawMessage   `json:"getPrintedList"`
		Discrepancies  []string          `json:"discrepancies"`
		History        []string          `json:"history"`
		Errors         map[string]string `json:"errors"`
	}{
		Directories:    dirs,
		GetFileList:    rawInventory(report.Inventory, report.InventoryErr),
		GetPrintedList: rawInventory(report.Printed, report.PrintedErr),
		Discrepancies:  nonempty(report.Discrepancies),
		History:        nonempty(report.History),
		Errors:         errorsMap,
	}
	if report.InventoryErr != nil {
		payload.Errors["getFileList"] = report.InventoryErr.Error()
	}
	if report.PrintedErr != nil {
		payload.Errors["getPrintedList"] = report.PrintedErr.Error()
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

func nonempty(notes []string) []string {
	if notes == nil {
		return []string{}
	}
	return notes
}

func rawInventory(inv *printer.Inventory, err error) json.RawMessage {
	if err != nil || inv == nil || len(inv.Raw) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(inv.Raw)
}
