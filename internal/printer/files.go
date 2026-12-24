package printer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	// DefaultInventoryLimit bounds getFileList and getPrintedList. Thumbnails
	// make these bodies much larger than status responses.
	DefaultInventoryLimit int64 = 8 << 20
	// DefaultDownloadLimit bounds one .xcode download.
	DefaultDownloadLimit int64 = 64 << 20
	// DefaultDownloadTimeout bounds a print-file download.
	DefaultDownloadTimeout = 2 * time.Minute

	gcodeDirPath = "/mnt/extsd/xmaker/gcode/"
)

// FilesClient reads inventory JSON and the file server. It does not upload,
// delete, or rename printer files.
type FilesClient struct {
	apiBase        string
	fileBase       string
	http           Doer
	timeout        time.Duration
	inventoryLimit int64
	downloadLimit  int64
}

// NewFiles builds a client. apiPort and filePort are separate.
func NewFiles(host string, apiPort, filePort int, timeout time.Duration, inventoryLimit, downloadLimit int64) (*FilesClient, error) {
	transport := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return NewFilesWithDoer(host, apiPort, filePort, timeout, inventoryLimit, downloadLimit, transport)
}

// NewFilesWithDoer is NewFiles with an injected HTTP transport.
func NewFilesWithDoer(host string, apiPort, filePort int, timeout time.Duration, inventoryLimit, downloadLimit int64, doer Doer) (*FilesClient, error) {
	normalized, err := normalizeHost(host)
	if err != nil {
		return nil, err
	}
	if apiPort < 1 || apiPort > 65535 || filePort < 1 || filePort > 65535 {
		return nil, &Error{Kind: KindConfig, Err: errors.New("port is outside 1-65535")}
	}
	if timeout <= 0 || inventoryLimit <= 0 || downloadLimit <= 0 {
		return nil, &Error{Kind: KindConfig, Err: errors.New("timeout and size limits must be positive")}
	}
	if doer == nil {
		return nil, &Error{Kind: KindConfig, Err: errors.New("HTTP transport is nil")}
	}
	return &FilesClient{
		apiBase:        "http://" + net.JoinHostPort(normalized, strconv.Itoa(apiPort)),
		fileBase:       "http://" + net.JoinHostPort(normalized, strconv.Itoa(filePort)),
		http:           doer,
		timeout:        timeout,
		inventoryLimit: inventoryLimit,
		downloadLimit:  downloadLimit,
	}, nil
}

// InventoryFile is one result.Files record. Width, Depth, Height, Weight, and
// Time are copied as returned and do not have confirmed units. Status values
// are not interpreted. Image is kept for callers that already hold the record;
// human-readable output should not print it.
type InventoryFile struct {
	Name      string
	Size      *int64
	Width     *int64
	Depth     *int64
	Height    *int64
	Weight    *int64
	Time      *int64
	Status    *int64
	HasImage  bool
	Video     string
	HasVideo  bool
	VideoSize *int64
	Extra     map[string]json.RawMessage
}

// Inventory is a decoded getFileList or getPrintedList body.
type Inventory struct {
	Func        *string
	MessageCode json.RawMessage
	Message     *string
	Files       []InventoryFile
	ResultExtra map[string]json.RawMessage
	TopExtra    map[string]json.RawMessage
	Raw         []byte
}

// PhysicalFile is one .xcode row from a Mongoose directory table.
type PhysicalFile struct {
	Name    string
	Size    int64
	HasSize bool
	Root    string
	URL     string
}

// DirectoryList is one observed directory URL. An empty Files slice with a nil
// Err is a valid directory that contains no .xcode files.
type DirectoryList struct {
	Root       string
	URL        string
	Files      []PhysicalFile
	StatusCode int
	Err        error
}

// FileReport keeps inventory, print history, and physical directories separate.
type FileReport struct {
	Directories   []DirectoryList
	Inventory     *Inventory
	InventoryErr  error
	Printed       *Inventory
	PrintedErr    error
	Discrepancies []string
	History       []string
}

// DownloadResult is a completed .xcode download.
type DownloadResult struct {
	Name          string
	URL           string
	Path          string
	Bytes         int64
	SHA256        string
	ContentLength *int64
	ListingSize   *int64
	Discrepancies []string
	History       []string
	InventoryErr  error
	PrintedErr    error
}

// List reads both inventories and both directory URLs. A failed call is recorded
// and does not cancel the others.
func (c *FilesClient) List(ctx context.Context) FileReport {
	var report FileReport
	report.Inventory, report.InventoryErr = c.getInventory(ctx, "getFileList", "/api/getFileList")
	report.Printed, report.PrintedErr = c.getInventory(ctx, "getPrintedList", "/api/getPrintedList")
	report.Directories = []DirectoryList{
		c.listDirectory(ctx, "root", "/"),
		c.listDirectory(ctx, "gcode", gcodeDirPath),
	}
	report.Discrepancies, report.History = compareReports(report)
	return report
}

// Download copies one .xcode file to dest. Inventory errors are reported on the
// result and do not by themselves fail a physical download.
func (c *FilesClient) Download(ctx context.Context, root, name, dest string, overwrite bool) (DownloadResult, error) {
	var result DownloadResult
	if err := validateXcodeName(name); err != nil {
		return result, err
	}
	if err := validateLocalPath(dest); err != nil {
		return result, err
	}
	report := c.List(ctx)
	result.InventoryErr = report.InventoryErr
	result.PrintedErr = report.PrintedErr
	result.Discrepancies = notesFor(name, report.Discrepancies)
	result.History = notesFor(name, report.History)
	chosen, err := choosePhysical(report.Directories, root, name)
	if err != nil {
		return result, err
	}
	result.Name = chosen.Name
	result.URL = chosen.URL
	if chosen.HasSize {
		size := chosen.Size
		result.ListingSize = &size
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	body, headerLen, err := c.openDownload(callCtx, chosen.URL)
	if err != nil {
		return result, err
	}
	defer body.Close()
	result.ContentLength = headerLen

	finalPath, err := destinationPath(dest, chosen.Name)
	if err != nil {
		return result, err
	}
	if err := validateLocalPath(finalPath); err != nil {
		return result, err
	}
	tempPath, written, sum, err := streamToTemp(callCtx, body, filepath.Dir(finalPath), c.downloadLimit, headerLen, result.ListingSize)
	if err != nil {
		return result, err
	}
	if err := commitDownload(tempPath, finalPath, overwrite); err != nil {
		_ = os.Remove(tempPath)
		return result, err
	}
	result.Path = finalPath
	result.Bytes = written
	result.SHA256 = sum
	return result, nil
}

func (c *FilesClient) getInventory(ctx context.Context, op, path string) (*Inventory, error) {
	ex, err := c.get(ctx, op, c.apiBase+path, c.inventoryLimit)
	if err != nil {
		return nil, err
	}
	inv, err := decodeInventory(ex.Raw)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) {
			pe.Op = op
			pe.URL = ex.URL
			pe.Status = ex.StatusCode
			pe.Raw = ex.Raw
		}
		return nil, err
	}
	return inv, nil
}

func (c *FilesClient) listDirectory(ctx context.Context, root, path string) DirectoryList {
	full := c.fileBase + path
	out := DirectoryList{Root: root, URL: full}
	ex, err := c.get(ctx, "list "+root, full, MaxBody)
	out.StatusCode = ex.StatusCode
	if err != nil {
		out.Err = err
		return out
	}
	files, err := parseMongooseListing(ex.Raw)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) {
			pe.Op = "list " + root
			pe.URL = full
			pe.Status = ex.StatusCode
		}
		out.Err = err
		return out
	}
	for i := range files {
		files[i].Root = root
		files[i].URL = full + url.PathEscape(files[i].Name)
	}
	out.Files = files
	return out
}

func (c *FilesClient) get(ctx context.Context, op, full string, limit int64) (Exchange, error) {
	ex := Exchange{URL: full}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, full, nil)
	if err != nil {
		return ex, &Error{Kind: KindConfig, Op: op, URL: full, Err: err}
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	ex.Elapsed = time.Since(start)
	if err != nil {
		return ex, &Error{Kind: classifyTransport(callCtx, err), Op: op, URL: full, Err: err}
	}
	defer resp.Body.Close()
	ex.StatusCode = resp.StatusCode
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return ex, &Error{Kind: KindHTTPStatus, Op: op, URL: full, Status: resp.StatusCode, Err: errors.New("redirect rejected")}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return ex, &Error{Kind: classifyTransport(callCtx, err), Op: op, URL: full, Status: resp.StatusCode, Err: err}
	}
	if int64(len(body)) > limit {
		return ex, &Error{Kind: KindTooLarge, Op: op, URL: full, Status: resp.StatusCode}
	}
	ex.Raw = body
	if resp.StatusCode != http.StatusOK {
		return ex, &Error{Kind: KindHTTPStatus, Op: op, URL: full, Status: resp.StatusCode, Raw: body}
	}
	return ex, nil
}

func (c *FilesClient) openDownload(ctx context.Context, full string) (io.ReadCloser, *int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	if err != nil {
		return nil, nil, &Error{Kind: KindConfig, Op: "download", URL: full, Err: err}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, &Error{Kind: classifyTransport(ctx, err), Op: "download", URL: full, Err: err}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Body.Close()
		return nil, nil, &Error{Kind: KindHTTPStatus, Op: "download", URL: full, Status: resp.StatusCode, Err: errors.New("redirect rejected")}
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, nil, &Error{Kind: KindHTTPStatus, Op: "download", URL: full, Status: resp.StatusCode, Raw: snippet}
	}
	var length *int64
	if resp.ContentLength >= 0 {
		n := resp.ContentLength
		length = &n
	}
	return resp.Body, length, nil
}

func streamToTemp(ctx context.Context, body io.Reader, dir string, limit int64, contentLength, listingSize *int64) (string, int64, string, error) {
	tmp, err := os.CreateTemp(dir, ".openxmaker-*")
	if err != nil {
		return "", 0, "", &Error{Kind: KindLocal, Op: "download", Err: err}
	}
	ok := false
	defer func() {
		if !ok {
			name := tmp.Name()
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	hash := sha256.New()
	copied, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(body, limit+1))
	if err != nil {
		kind := KindLocal
		if errors.Is(ctx.Err(), context.Canceled) {
			kind = KindCanceled
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			kind = KindTimeout
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = fmt.Errorf("download ended before Content-Length: %w", err)
		}
		return "", 0, "", &Error{Kind: kind, Op: "download", Err: err}
	}
	if copied > limit {
		return "", 0, "", &Error{Kind: KindTooLarge, Op: "download", Err: fmt.Errorf("download exceeds %d bytes", limit)}
	}
	if contentLength != nil && *contentLength != copied {
		return "", 0, "", &Error{Kind: KindLocal, Op: "download", Err: fmt.Errorf("Content-Length %d does not match %d bytes", *contentLength, copied)}
	}
	if listingSize != nil && *listingSize != copied {
		return "", 0, "", &Error{Kind: KindLocal, Op: "download", Err: fmt.Errorf("directory size %d does not match %d bytes", *listingSize, copied)}
	}
	if err := tmp.Close(); err != nil {
		return "", 0, "", &Error{Kind: KindLocal, Op: "download", Err: err}
	}
	ok = true
	return tmp.Name(), copied, hex.EncodeToString(hash.Sum(nil)), nil
}

// commitDownload publishes a complete temporary file in the destination directory.
// No-overwrite uses a hard link, which fails if the name exists and does not
// replace it. Overwrite uses rename, which replaces the destination only after
// the temporary file is complete. Neither path copies bytes into an existing
// destination. The temporary file must stay on the same filesystem; this
// function does not fall back to a copy. Hard links require a filesystem that
// supports them, such as NTFS or a typical Linux volume. FAT and some network
// shares can reject the link. A successful Windows rename is not a guarantee
// of universal atomicity or crash durability.
func commitDownload(tempPath, dest string, overwrite bool) error {
	if overwrite {
		if err := os.Rename(tempPath, dest); err != nil {
			return &Error{Kind: KindLocal, Op: "download", Err: err}
		}
		return nil
	}
	if err := os.Link(tempPath, dest); err != nil {
		if errors.Is(err, os.ErrExist) {
			return &Error{Kind: KindLocal, Op: "download", Err: fmt.Errorf("destination exists: %s", dest)}
		}
		return &Error{Kind: KindLocal, Op: "download", Err: fmt.Errorf("could not link %s into place: %w", dest, err)}
	}
	_ = os.Remove(tempPath)
	return nil
}
