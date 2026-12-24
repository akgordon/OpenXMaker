package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8787", "local address for the status page")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, uiUsage)
		return 2
	}
	fmt.Fprintf(stdout, "openxmaker ui listening on http://%s\n", *listen)
	server := &http.Server{Addr: *listen, Handler: newUIHandler(readProgress, startStoredPrint, sendApprovedUpload)}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	return 0
}

type uiStatus struct {
	summary     printer.ProgressSummary
	printStatus string
	lastName    string
	blocked     string
}

func readProgress(ctx context.Context, host string, port int, timeout time.Duration) (uiStatus, error) {
	client, err := printer.New(host, port, timeout)
	if err != nil {
		return uiStatus{}, err
	}
	summary, err := client.Progress(ctx)
	if err != nil {
		return uiStatus{}, err
	}
	_, stateEx, err := client.GetState(ctx)
	if err != nil {
		return uiStatus{}, err
	}
	_, infoEx, err := client.GetPrintInfo(ctx)
	if err != nil {
		return uiStatus{}, err
	}
	printStatus, lastName, err := printInfoFields(infoEx.Raw)
	if err != nil {
		return uiStatus{}, err
	}
	blocked, err := startBlocked(stateEx.Raw, infoEx.Raw)
	if err != nil {
		return uiStatus{}, err
	}
	return uiStatus{summary: summary, printStatus: printStatus, lastName: lastName, blocked: blocked}, nil
}

func startBlocked(stateRaw, infoRaw []byte) (string, error) {
	var state struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		return "", err
	}
	var info struct {
		Result struct {
			Status      json.RawMessage `json:"Status"`
			PrintStatus json.RawMessage `json:"Print_Status"`
		} `json:"result"`
	}
	if err := json.Unmarshal(infoRaw, &info); err != nil {
		return "", err
	}
	result, resultOK, err := jsonNumberText(state.Result)
	if err != nil || !resultOK {
		return "", err
	}
	status, statusOK, err := jsonNumberText(info.Result.Status)
	if err != nil || !statusOK {
		return "", err
	}
	printStatus, printOK, err := jsonNumberText(info.Result.PrintStatus)
	if err != nil || !printOK {
		return "", err
	}
	resultN, err := strconv.Atoi(result)
	if err != nil {
		return "", err
	}
	statusN, err := strconv.Atoi(status)
	if err != nil {
		return "", err
	}
	printN, err := strconv.Atoi(printStatus)
	if err != nil {
		return "", err
	}
	if err := printer.StartAllowed(resultN, statusN, printN); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

func jsonNumberText(raw json.RawMessage) (string, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return "", false, err
	}
	return number.String(), true, nil
}

func printInfoFields(raw []byte) (string, string, error) {
	var body struct {
		Result struct {
			PrintStatus json.RawMessage `json:"Print_Status"`
			LastName    json.RawMessage `json:"LastName"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", "", err
	}
	var printStatus string
	if len(body.Result.PrintStatus) > 0 && string(body.Result.PrintStatus) != "null" {
		var number json.Number
		if err := json.Unmarshal(body.Result.PrintStatus, &number); err != nil {
			return "", "", err
		}
		printStatus = number.String()
	}
	var lastName string
	if len(body.Result.LastName) > 0 && string(body.Result.LastName) != "null" {
		if err := json.Unmarshal(body.Result.LastName, &lastName); err != nil {
			return "", "", err
		}
	}
	return printStatus, lastName, nil
}

var productionStartAPIPort = printer.DefaultPort
var productionStartFilePort = printer.DefaultWSPort

func startStoredPrint(ctx context.Context, host, name string) error {
	return app.AuthorizeProductionPrintStart(ctx, host, productionStartAPIPort, productionStartFilePort, 10*time.Second, name)
}

var sendPrintControl = func(ctx context.Context, host, action string) error {
	client, err := printer.New(host, printer.DefaultPort, 10*time.Second)
	if err != nil {
		return err
	}
	switch action {
	case "pause":
		_, err = client.PausePrint(ctx)
	case "resume":
		_, err = client.ResumePrint(ctx)
	case "stop":
		_, err = client.StopPrint(ctx)
	default:
		err = fmt.Errorf("unknown print control %s", action)
	}
	return err
}

func sendApprovedUpload(ctx context.Context, host, path, name string) (string, error) {
	if err := refuseUnreadyFile(path); err != nil {
		return "", err
	}
	if err := storeName(name); err != nil {
		return "", err
	}
	timeout := 3 * time.Minute
	names, err := uploadList(ctx, host, printer.DefaultPort, printer.DefaultWSPort, timeout)
	if err != nil {
		return "", err
	}
	conn, err := uploadDial(ctx, host, printer.DefaultWSPort, timeout)
	if err != nil {
		return "", err
	}
	body, err := printer.ReadUploadFile(path)
	if err != nil {
		return "", err
	}
	if err := printer.ExchangeUpload(ctx, true, conn, name, body, names); err != nil {
		return "", err
	}
	stored := fmt.Sprintf("stored %s, %d bytes, did not start a print", name, len(body))
	if err := uploadState(ctx, host, printer.DefaultPort, timeout); err != nil {
		return stored, err
	}
	return stored, nil
}

func newUIHandler(read func(context.Context, string, int, time.Duration) (uiStatus, error), start func(context.Context, string, string) error, upload func(context.Context, string, string, string) (string, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		host := r.Form.Get("host")
		name := r.Form.Get("name")
		var body string
		if r.Method == http.MethodPost && r.Form.Get("action") == "upload" {
			file := r.Form.Get("file")
			if host == "" || file == "" || name == "" || r.Form.Get("approve_upload") != "yes" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>Upload needs a host, a local file, a name, and approval.</p>"
			} else {
				ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
				defer cancel()
				stored, err := upload(ctx, host, file, name)
				if stored != "" {
					body = "<p>" + html.EscapeString(stored) + "</p>"
				}
				if err != nil {
					w.WriteHeader(http.StatusBadGateway)
					body += "<p>" + html.EscapeString(err.Error()) + "</p>"
				}
			}
		} else if r.Method == http.MethodPost && r.Form.Get("action") == "files" {
			if host == "" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>Files need a host.</p>"
			} else {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				lines, err := listStored(ctx, host)
				if err != nil {
					w.WriteHeader(http.StatusBadGateway)
					body = "<p>" + html.EscapeString(err.Error()) + "</p>"
				} else if len(lines) == 0 {
					body = "<p>No .xcode files in the gcode directory.</p>"
				} else {
					body = "<ul>"
					for _, line := range lines {
						body += "<li><button type=\"button\" data-fill=\"" + html.EscapeString(line.Name) + "\">" + html.EscapeString(line.Name) + "</button>"
						if line.Size != "" {
							body += " " + html.EscapeString(line.Size)
						}
						body += "</li>"
					}
					body += "</ul>"
				}
			}
		} else if r.Method == http.MethodPost && r.Form.Get("action") == "check" {
			file := r.Form.Get("check_file")
			if file == "" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>Check needs a local file.</p>"
			} else if note, ready, err := localFileNote(file); err != nil {
				w.WriteHeader(http.StatusBadGateway)
				body = "<p>" + html.EscapeString(err.Error()) + "</p>"
			} else {
				body = "<p>" + html.EscapeString(note) + "</p>"
				if ready {
					base := filepath.Base(file)
					body += "<p><button type=\"button\" data-store=\"" + html.EscapeString(file) + "\" data-store-name=\"" + html.EscapeString(base) + "\">Use this file</button></p>"
					if !strings.HasSuffix(strings.ToLower(base), ".xcode") {
						body += "<p>The store name is not a .xcode file. Change it before storing.</p>"
					}
				}
			}
		} else if r.Method == http.MethodPost && (r.Form.Get("action") == "pause" || r.Form.Get("action") == "resume" || r.Form.Get("action") == "stop") {
			action := r.Form.Get("action")
			if host == "" || r.Form.Get("at_printer") != "yes" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>" + html.EscapeString(action) + " needs a host and confirmation that you are at the printer.</p>"
			} else {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				if err := sendPrintControl(ctx, host, action); err != nil {
					w.WriteHeader(http.StatusBadGateway)
					body = "<p>" + html.EscapeString(err.Error()) + "</p>"
				} else {
					body = "<p>" + html.EscapeString(action) + " sent</p>"
				}
			}
		} else if r.Method == http.MethodPost && r.Form.Get("action") == "start" {
			if host == "" || name == "" || r.Form.Get("at_printer") != "yes" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>Start needs a host, a file name, and confirmation that you are at the printer.</p>"
			} else {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				if err := start(ctx, host, name); err != nil {
					w.WriteHeader(http.StatusBadGateway)
					body = "<p>" + html.EscapeString(err.Error()) + "</p>"
					if startRefusal(err) {
						body = "<p>Start will not be sent.</p>" + body
					}
				} else {
					body = "<p>start sent for " + html.EscapeString(name) + "</p>"
				}
			}
		} else if r.Method == http.MethodPost {
			if host == "" {
				w.WriteHeader(http.StatusBadRequest)
				body = "<p>Host is required.</p>"
			} else {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				status, err := read(ctx, host, printer.DefaultPort, 10*time.Second)
				if err != nil {
					w.WriteHeader(http.StatusBadGateway)
					body = "<p>" + html.EscapeString(err.Error()) + "</p>"
				} else {
					summary := status.summary
					body = fmt.Sprintf("<p>label: %s</p><p>progress: %d</p><p>time left: %s</p><p>time used: %s</p>",
						html.EscapeString(printer.ProgressLabel(summary.Status)),
						summary.Progress,
						html.EscapeString(printer.FormatSeconds(summary.TimeLeft)),
						html.EscapeString(printer.FormatSeconds(summary.TimeUsed)))
					if status.printStatus != "" {
						body += "<p>print_status: " + html.EscapeString(status.printStatus) + "</p>"
					}
					if summary.Status == 1 && status.printStatus == "7" {
						body += "<p>The last job has finished.</p>"
					}
					if status.blocked != "" {
						body += "<p>Start will not be sent.</p><p>" + html.EscapeString(status.blocked) + "</p>"
					}
					if status.lastName != "" {
						body += "<p>last_name: <button type=\"button\" data-fill=\"" + html.EscapeString(status.lastName) + "\">" + html.EscapeString(status.lastName) + "</button></p>"
					}
					if summary.Z != "" {
						body += "<p>z: " + html.EscapeString(summary.Z) + "</p>"
					}
					if summary.ExtTarget != "" {
						body += "<p>ext target: " + html.EscapeString(summary.ExtTarget) + "</p>"
					}
					if summary.ExtCurrent != "" {
						body += "<p>ext current: " + html.EscapeString(summary.ExtCurrent) + "</p>"
					}
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := "<!doctype html><title>OpenXMaker</title><style>body{background:#fff;color:#111;font-family:sans-serif;margin:2rem;max-width:40rem}form{margin:1.25rem 0;padding-top:0.75rem;border-top:1px solid #ccc}label{display:block;margin:0.35rem 0}input[type=text],input:not([type=checkbox]):not([type=hidden]){width:100%;max-width:28rem;box-sizing:border-box}button{margin-top:0.4rem}</style><h1>OpenXMaker</h1>" + body +
			"<form method=\"post\"><h2>Status</h2><label>Host <input id=\"host\" name=\"host\" value=\"" + html.EscapeString(host) + "\"></label><input type=\"hidden\" name=\"action\" value=\"status\"><button type=\"submit\">Read status</button></form>" +
			"<form method=\"post\"><h2>Files</h2><input type=\"hidden\" name=\"action\" value=\"files\"><input type=\"hidden\" name=\"host\" data-host><button type=\"submit\">List files</button></form>" +
			"<form method=\"post\"><h2>Check</h2><input type=\"hidden\" name=\"action\" value=\"check\"><label>Local file <input name=\"check_file\" value=\"" + html.EscapeString(r.Form.Get("check_file")) + "\"></label><button type=\"submit\">Check file</button></form>" +
			"<form method=\"post\"><h2>Store</h2><input type=\"hidden\" name=\"action\" value=\"upload\"><input type=\"hidden\" name=\"host\" data-host><label>Local file <input id=\"store-file\" name=\"file\" value=\"" + html.EscapeString(r.Form.Get("file")) + "\"></label> <label>Name <input id=\"store-name\" name=\"name\" value=\"" + html.EscapeString(name) + "\"></label> <label><input type=\"checkbox\" name=\"approve_upload\" value=\"yes\"> Approve upload</label> <button type=\"submit\">Store file</button></form>" +
			"<form method=\"post\"><h2>Start</h2><input type=\"hidden\" name=\"action\" value=\"start\"><input type=\"hidden\" name=\"host\" data-host><label>File <input id=\"start-name\" name=\"name\" value=\"" + html.EscapeString(name) + "\"></label> <label><input type=\"checkbox\" name=\"at_printer\" value=\"yes\"> I am at the printer</label> <button type=\"submit\">Start print</button></form>" +
			"<form method=\"post\"><h2>Control</h2><input type=\"hidden\" name=\"host\" data-host><label><input type=\"checkbox\" name=\"at_printer\" value=\"yes\"> I am at the printer</label> <button type=\"submit\" name=\"action\" value=\"pause\">Pause</button> <button type=\"submit\" name=\"action\" value=\"resume\">Resume</button> <button type=\"submit\" name=\"action\" value=\"stop\">Stop</button></form>" +
			"<p>Check file stays on this computer. Use this file fills the store path and name and does not store it. A listed name or the last name fills the start file and does not start a print. Store file uses fileUpload,-1,0 and does not start a print. Status 5 asks for a power cycle before another upload, and a status-5 start asks for one before another start. Start runs only when the box is checked, the name is in the gcode directory, and the printer is idle or Print_Status is 7. A blocked start says why and leads with Start will not be sent.</p>" +
			"<script>var host=document.getElementById('host');document.querySelectorAll('form').forEach(function(f){f.addEventListener('submit',function(){f.querySelectorAll('[data-host]').forEach(function(i){i.value=host.value})})});document.querySelectorAll('[data-fill]').forEach(function(b){b.addEventListener('click',function(){document.getElementById('start-name').value=b.getAttribute('data-fill')})});document.querySelectorAll('[data-store]').forEach(function(b){b.addEventListener('click',function(){document.getElementById('store-file').value=b.getAttribute('data-store');document.getElementById('store-name').value=b.getAttribute('data-store-name')})});</script>"
		fmt.Fprint(w, page)
	})
}

type storedLine struct {
	Name string
	Size string
}

var listStored = func(ctx context.Context, host string) ([]storedLine, error) {
	client, err := printer.NewFiles(host, printer.DefaultPort, printer.DefaultWSPort, 10*time.Second, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
	if err != nil {
		return nil, err
	}
	report := client.List(ctx)
	var lines []storedLine
	for _, dir := range report.Directories {
		if dir.Root != "gcode" {
			continue
		}
		if dir.Err != nil {
			return nil, dir.Err
		}
		for _, file := range dir.Files {
			line := storedLine{Name: file.Name}
			if file.HasSize {
				line.Size = strconv.FormatInt(file.Size, 10)
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func requireStoredName(ctx context.Context, host, name string) error {
	return app.RequireStoredNameOnPorts(ctx, host, printer.DefaultPort, printer.DefaultWSPort, name)
}

func startRefusal(err error) bool {
	text := err.Error()
	return strings.Contains(text, "already printing") || strings.Contains(text, "power-cycle the printer") || strings.Contains(text, "is not ready to start") || strings.Contains(text, "translated print start is disabled") || strings.Contains(text, "print content")
}

func localFileNote(path string) (string, bool, error) {
	report, err := gcode.InspectFile(path)
	if err != nil {
		return "", false, err
	}
	note, ready := gcode.StoreNote(report)
	return note, ready, nil
}

func storeName(name string) error {
	return app.StoreName(name)
}

func refuseUnreadyFile(path string) error {
	report, err := gcode.InspectFile(path)
	if err != nil {
		return err
	}
	note, ready := gcode.StoreNote(report)
	if !ready {
		return fmt.Errorf("%s", note)
	}
	return nil
}

const uiUsage = `openxmaker ui [--listen 127.0.0.1:8787]

ui serves a local page. It reads progress, lists the gcode directory, and checks a local file.
A ready check can fill the store path and basename. Store refuses a file that is not ready and a name that is not a single .xcode file.
It stores only when upload is approved. It starts only when the at-printer box is checked, the name is in the gcode directory, the printer is idle or Print_Status is 7, and the stored bytes classify as native or one of the three experimental fingerprints. Translated, unknown, and ambiguous content is refused. A blocked start says why and leads with Start will not be sent. A status-5 start asks for a power cycle before another start.
`
