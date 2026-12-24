package printer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultPort is the observed LAN API port.
	DefaultPort = 8000
	// DefaultTimeout matches the documented curl --max-time 5 probe.
	DefaultTimeout = 5 * time.Second
	// MaxBody bounds a status response before JSON decoding.
	MaxBody int64 = 1 << 20
)

// Doer is the HTTP transport. Tests inject an httptest-backed client.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Exchange is one HTTP attempt, including failures that never returned a body.
type Exchange struct {
	URL        string
	StatusCode int
	Elapsed    time.Duration
	Raw        []byte
}

// Client calls the printer HTTP API. It has no CLI or GUI dependency.
type Client struct {
	baseURL string
	http    Doer
	timeout time.Duration
}

// New builds a client for a hostname or IP address. host must not include a
// scheme, path, space, or port. IPv6 addresses may be bracketed.
func New(host string, port int, timeout time.Duration) (*Client, error) {
	transport := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return NewWithDoer(host, port, timeout, transport)
}

// NewWithDoer is New with an injected HTTP transport.
func NewWithDoer(host string, port int, timeout time.Duration, doer Doer) (*Client, error) {
	normalized, err := normalizeHost(host)
	if err != nil {
		return nil, err
	}
	if port < 1 || port > 65535 {
		return nil, &Error{Kind: KindConfig, Err: fmt.Errorf("port %d is outside 1-65535", port)}
	}
	if timeout <= 0 {
		return nil, &Error{Kind: KindConfig, Err: errors.New("timeout must be positive")}
	}
	if doer == nil {
		return nil, &Error{Kind: KindConfig, Err: errors.New("HTTP transport is nil")}
	}
	return &Client{
		baseURL: "http://" + net.JoinHostPort(normalized, fmt.Sprintf("%d", port)),
		http:    doer,
		timeout: timeout,
	}, nil
}

// BaseURL is the normalized http://host:port root.
func (c *Client) BaseURL() string {
	return c.baseURL
}

func normalizeHost(host string) (string, error) {
	if host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, " \t\r\n") {
		return "", &Error{Kind: KindConfig, Err: errors.New("host must be a hostname or IP address")}
	}
	if strings.Contains(host, "://") || strings.Contains(host, "/") || strings.Contains(host, `\`) {
		return "", &Error{Kind: KindConfig, Err: errors.New("host must be a hostname or IP address without a scheme or path")}
	}
	bare := host
	if strings.HasPrefix(bare, "[") && strings.HasSuffix(bare, "]") && len(bare) > 2 {
		bare = bare[1 : len(bare)-1]
	}
	if ip := net.ParseIP(bare); ip != nil {
		return bare, nil
	}
	if strings.Contains(bare, ":") || strings.Contains(bare, "[") || strings.Contains(bare, "]") {
		return "", &Error{Kind: KindConfig, Err: errors.New("host must be a hostname or IP address")}
	}
	return bare, nil
}

// getOnce issues one GET and does not follow redirects or retry a reused
// connection. startPrint is a state-changing GET, so a silent second request
// is not allowed.
func (c *Client) getOnce(ctx context.Context, op, path string) (Exchange, error) {
	if hc, ok := c.http.(*http.Client); ok {
		clone := *hc
		clone.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		switch tr := clone.Transport.(type) {
		case nil:
			clone.Transport = &http.Transport{DisableKeepAlives: true}
		case *http.Transport:
			cloned := tr.Clone()
			cloned.DisableKeepAlives = true
			clone.Transport = cloned
		}
		once := *c
		once.http = &clone
		return once.get(ctx, op, path)
	}
	return c.get(ctx, op, path)
}

func (c *Client) get(ctx context.Context, op, path string) (Exchange, error) {
	full := c.baseURL + path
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
		kind := classifyTransport(callCtx, err)
		return ex, &Error{Kind: kind, Op: op, URL: full, Err: err}
	}
	defer resp.Body.Close()

	ex.StatusCode = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		kind := classifyTransport(callCtx, err)
		return ex, &Error{Kind: kind, Op: op, URL: full, Status: resp.StatusCode, Err: err}
	}
	if int64(len(body)) > MaxBody {
		return ex, &Error{Kind: KindTooLarge, Op: op, URL: full, Status: resp.StatusCode}
	}
	ex.Raw = body
	if resp.StatusCode != http.StatusOK {
		return ex, &Error{Kind: KindHTTPStatus, Op: op, URL: full, Status: resp.StatusCode, Raw: body}
	}
	return ex, nil
}

func (c *Client) postEmpty(ctx context.Context, op, path string) (Exchange, error) {
	full := c.baseURL + path
	ex := Exchange{URL: full}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, full, nil)
	if err != nil {
		return ex, &Error{Kind: KindConfig, Op: op, URL: full, Err: err}
	}
	req.ContentLength = 0
	start := time.Now()
	resp, err := c.http.Do(req)
	ex.Elapsed = time.Since(start)
	if err != nil {
		return ex, &Error{Kind: classifyTransport(callCtx, err), Op: op, URL: full, Err: err}
	}
	defer resp.Body.Close()
	ex.StatusCode = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return ex, &Error{Kind: classifyTransport(callCtx, err), Op: op, URL: full, Status: resp.StatusCode, Err: err}
	}
	if int64(len(body)) > MaxBody {
		return ex, &Error{Kind: KindTooLarge, Op: op, URL: full, Status: resp.StatusCode}
	}
	ex.Raw = body
	if resp.StatusCode != http.StatusOK {
		return ex, &Error{Kind: KindHTTPStatus, Op: op, URL: full, Status: resp.StatusCode, Raw: body}
	}
	return ex, nil
}

func classifyTransport(ctx context.Context, err error) Kind {
	if errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == context.Canceled {
		return KindCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return KindTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return KindTimeout
	}
	return KindNetwork
}
