package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"openxmaker/internal/printer"
)

// downloadStoredTranslatedFile retrieves one stored translated file through the
// established FilesClient download path. Inventory metadata is not treated as
// proof of identity. Temporary files are removed on success and failure.
func downloadStoredTranslatedFile(ctx context.Context, client *printer.FilesClient, name string, expectedSize int64, expectedSHA256 string) ([]byte, error) {
	if client == nil {
		return nil, fmt.Errorf("download client is missing")
	}
	if expectedSize < 0 {
		return nil, fmt.Errorf("expected download size %d is negative", expectedSize)
	}
	return downloadStoredFileBytes(ctx, client, name, expectedSize, expectedSHA256, true)
}

func downloadStoredClassificationFile(ctx context.Context, client *printer.FilesClient, name string) ([]byte, error) {
	if client == nil {
		return nil, fmt.Errorf("download client is missing")
	}
	return downloadStoredFileBytes(ctx, client, name, 0, "", false)
}

func downloadStoredFileBytes(ctx context.Context, client *printer.FilesClient, name string, expectedSize int64, expectedSHA256 string, verifyIdentity bool) ([]byte, error) {
	dir, err := os.MkdirTemp("", "openxmaker-translated-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	dest := filepath.Join(dir, name)
	result, err := client.Download(ctx, "gcode", name, dest, false)
	if err != nil {
		return nil, err
	}
	if result.Name != name {
		return nil, fmt.Errorf("downloaded name %q does not match %q", result.Name, name)
	}
	body, err := os.ReadFile(dest)
	if err != nil {
		return nil, err
	}
	if !verifyIdentity {
		return body, nil
	}
	if int64(len(body)) != expectedSize || result.Bytes != expectedSize {
		return nil, fmt.Errorf("downloaded size %d does not match expected %d", len(body), expectedSize)
	}
	if PayloadSHA256(body) != expectedSHA256 {
		return nil, fmt.Errorf("downloaded SHA-256 does not match the authoritative identity")
	}
	return body, nil
}

func NewTranslatedDownloadClient(host string, apiPort, filePort int, timeout time.Duration, expectedSize int64) (*printer.FilesClient, error) {
	if expectedSize < 0 {
		return nil, fmt.Errorf("expected download size %d is negative", expectedSize)
	}
	return printer.NewFiles(host, apiPort, filePort, timeout, printer.DefaultInventoryLimit, expectedSize+1)
}
