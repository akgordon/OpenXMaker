package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"openxmaker/internal/printer"
)

// TranslatedEndpoint is the configured printer address used by the production
// translated CLI adapters. The web UI does not call these adapters.
type TranslatedEndpoint struct {
	Host     string
	APIPort  int
	FilePort int
	Timeout  time.Duration
}

func LiveTranslatedUploadDeps(ep TranslatedEndpoint) TranslatedUploadDeps {
	return TranslatedUploadDeps{
		Status: func(ctx context.Context) ([]byte, []byte, error) {
			return readTranslatedEndpointStatus(ctx, ep)
		},
		List: func(ctx context.Context) ([]string, error) {
			return listTranslatedGcodeNames(ctx, ep)
		},
		Dial: func(ctx context.Context) (printer.TextSocket, error) {
			return printer.DialUpload(ctx, ep.Host, ep.FilePort, ep.Timeout)
		},
		Download: func(ctx context.Context, name string, bound int64) ([]byte, error) {
			return downloadTranslatedUploadFile(ctx, ep, name, bound)
		},
	}
}

func LiveTranslatedStartDeps(ep TranslatedEndpoint) TranslatedStartDeps {
	return TranslatedStartDeps{
		Status: func(ctx context.Context) ([]byte, []byte, error) {
			return readTranslatedEndpointStatus(ctx, ep)
		},
		List: func(ctx context.Context) ([]string, error) {
			return listTranslatedGcodeNames(ctx, ep)
		},
		Download: func(ctx context.Context, name string, expectedSize int64, expectedSHA256 string) ([]byte, error) {
			return DownloadStoredTranslatedStartFile(ctx, ep.Host, ep.APIPort, ep.FilePort, ep.Timeout, name, expectedSize, expectedSHA256)
		},
		Start: func(ctx context.Context, name string) TranslatedStartCall {
			return StartTranslatedPrint(ctx, ep, name)
		},
	}
}

func readTranslatedEndpointStatus(ctx context.Context, ep TranslatedEndpoint) ([]byte, []byte, error) {
	client, err := printer.New(ep.Host, ep.APIPort, ep.Timeout)
	if err != nil {
		return nil, nil, err
	}
	return ReadTranslatedHTTPStatus(ctx, client)
}

func listTranslatedGcodeNames(ctx context.Context, ep TranslatedEndpoint) ([]string, error) {
	client, err := printer.NewFiles(ep.Host, ep.APIPort, ep.FilePort, ep.Timeout, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
	if err != nil {
		return nil, err
	}
	report := client.List(ctx)
	if report.InventoryErr != nil {
		return nil, report.InventoryErr
	}
	if report.PrintedErr != nil {
		return nil, report.PrintedErr
	}
	for _, dir := range report.Directories {
		if dir.Root != "gcode" {
			continue
		}
		if dir.Err != nil {
			return nil, dir.Err
		}
		names := make([]string, 0, len(dir.Files))
		for _, file := range dir.Files {
			names = append(names, file.Name)
		}
		return names, nil
	}
	return nil, fmt.Errorf("gcode directory listing is missing")
}

func downloadTranslatedUploadFile(ctx context.Context, ep TranslatedEndpoint, name string, bound int64) ([]byte, error) {
	if bound <= 0 {
		return nil, fmt.Errorf("download bound %d is not positive", bound)
	}
	client, err := printer.NewFiles(ep.Host, ep.APIPort, ep.FilePort, ep.Timeout, printer.DefaultInventoryLimit, bound)
	if err != nil {
		return nil, err
	}
	return downloadStoredFileBytes(ctx, client, name, 0, "", false)
}

func StartTranslatedPrint(ctx context.Context, ep TranslatedEndpoint, name string) TranslatedStartCall {
	if err := ctx.Err(); err != nil {
		return TranslatedStartCall{Err: err}
	}
	client, err := printer.New(ep.Host, ep.APIPort, ep.Timeout)
	if err != nil {
		return TranslatedStartCall{Err: err}
	}
	ex, err := client.StartPrint(ctx, name)
	ack := printer.ParseStartPrintAck(ex.Raw)
	if startPrintNotAttempted(ex, err) {
		return TranslatedStartCall{Ack: ack, Err: err}
	}
	// A constructed Exchange.URL is not evidence that request bytes were sent
	// or that the printer received them. Ambiguous transport failures remain
	// logical attempts with an uncertain outcome.
	return TranslatedStartCall{Attempted: true, Ack: ack, Err: err}
}

func startPrintNotAttempted(ex printer.Exchange, err error) bool {
	if err == nil {
		return false
	}
	if ex.StatusCode != 0 || len(ex.Raw) > 0 {
		return false
	}
	var pe *printer.Error
	if !errors.As(err, &pe) {
		return false
	}
	return pe.Kind == printer.KindConfig
}
