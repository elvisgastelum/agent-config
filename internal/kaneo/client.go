// Package kaneo is an HTTP API client for one or more Kaneo instances. Each instance has its own
// token, read from the credentials store (package credentials) on every request. Tokens are never
// stored in a Client, logged, or returned in an error or String output.
//
// Requests are relative to the instance base URL and redirects are refused, so a token is never
// sent to another host. Error values carry the instance and the status code, never a response body.
package kaneo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// ErrNoToken is wrapped by the error returned when no token is stored for an instance.
var ErrNoToken = errors.New("kaneo: no token stored")

// ErrUnauthorized matches an *Error whose status code is 401.
var ErrUnauthorized = errors.New("kaneo: token rejected")

const maxResponseBytes = 10 << 20

// Instance names one Kaneo instance.
type Instance struct {
	// Name is a human label such as "work". It defaults to the normalized URL.
	Name string
	// URL is the instance base URL.
	URL string
}

// Options tunes a Client. Both fields are optional.
type Options struct {
	// HTTPClient sends the requests. The default has a 30 second timeout. It is copied; its
	// CheckRedirect is replaced so redirects are never followed.
	HTTPClient *http.Client
	// Logger receives one Debug record per request, with the headers redacted. The default logs nothing.
	Logger *slog.Logger
}

// Client talks to one Kaneo instance.
type Client struct {
	name    string
	baseURL string
	store   credentials.Store
	http    *http.Client
	logger  *slog.Logger
}

// New returns a Client for inst, reading its token from the credentials store of p.
func New(p paths.Paths, inst Instance, opts Options) (*Client, error) {
	return NewWithStore(credentials.ForPaths(p), inst, opts)
}

// NewWithStore returns a Client for inst, reading its token from store.
func NewWithStore(store credentials.Store, inst Instance, opts Options) (*Client, error) {
	base, err := credentials.NormalizeURL(inst.URL)
	if err != nil {
		return nil, fmt.Errorf("kaneo: instance %q: %w", inst.Name, err)
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("kaneo: instance %q: invalid URL", inst.Name)
	}
	if err := checkScheme(u); err != nil {
		return nil, err
	}
	name := inst.Name
	if name == "" {
		name = base
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{name: name, baseURL: base, store: store, http: &cp, logger: opts.Logger}, nil
}

// Open returns one Client per instance, keyed by Name. It fails on a duplicate name.
func Open(p paths.Paths, instances []Instance, opts Options) (map[string]*Client, error) {
	clients := make(map[string]*Client, len(instances))
	for _, inst := range instances {
		c, err := New(p, inst, opts)
		if err != nil {
			return nil, err
		}
		if _, dup := clients[c.name]; dup {
			return nil, fmt.Errorf("kaneo: duplicate instance name %q", c.name)
		}
		clients[c.name] = c
	}
	return clients, nil
}

// checkScheme allows https, and http only for localhost and 127.0.0.1.
func checkScheme(u *url.URL) error {
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		return nil
	}
	return errors.New("kaneo: instance URL must use https (http is allowed only for localhost and 127.0.0.1)")
}

// Instance returns the instance with its normalized URL.
func (c *Client) Instance() Instance { return Instance{Name: c.name, URL: c.baseURL} }

// String describes the client without any token.
func (c *Client) String() string {
	return fmt.Sprintf("kaneo.Client{name=%s, url=%s}", c.name, c.baseURL)
}

// GoString is String, so %#v never prints a token.
func (c *Client) GoString() string { return c.String() }

func (c *Client) label() string { return fmt.Sprintf("%q (%s)", c.name, c.baseURL) }

// Get sends a GET request and decodes the JSON response into out when out is not nil.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.Do(ctx, http.MethodGet, path, nil, out)
}

// Do sends a request to path, relative to the instance. A non-nil in is sent as JSON; a non-nil
// out receives the JSON response. A non-2xx status returns an *Error.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	if err := checkPath(path); err != nil {
		return fmt.Errorf("kaneo: instance %s: %w", c.label(), err)
	}
	token, ok, err := c.store.Get(c.baseURL)
	if err != nil {
		return fmt.Errorf("kaneo: read token for instance %s: %w", c.label(), err)
	}
	if !ok {
		return fmt.Errorf("kaneo: no token stored for instance %s; add it in agent-config's Kaneo settings: %w", c.label(), ErrNoToken)
	}
	if strings.IndexFunc(token, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return fmt.Errorf("kaneo: token for instance %s contains control characters", c.label())
	}
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("kaneo: encode request body for instance %s: %w", c.label(), err)
		}
		body = bytes.NewReader(data)
	}
	full := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, full, body)
	if err != nil {
		return fmt.Errorf("kaneo: %s %s on instance %s: invalid request", method, path, c.label())
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.log(req, full, 0, err)
		return fmt.Errorf("kaneo: %s %s on instance %s: %w", method, path, c.label(), err)
	}
	defer resp.Body.Close()
	c.log(req, full, resp.StatusCode, nil)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
		return &Error{Instance: c.Instance(), Method: method, Path: path, StatusCode: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("kaneo: read response of %s %s on instance %s: %w", method, path, c.label(), err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("kaneo: response of %s %s on instance %s is larger than %d bytes", method, path, c.label(), maxResponseBytes)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(out); err != nil {
		return fmt.Errorf("kaneo: decode response of %s %s on instance %s: %w", method, path, c.label(), err)
	}
	return nil
}

func (c *Client) log(req *http.Request, full string, status int, err error) {
	if c.logger == nil {
		return
	}
	attrs := []any{
		slog.String("instance", c.name),
		slog.String("method", req.Method),
		slog.String("url", full),
	}
	if err != nil {
		attrs = append(attrs, slog.String("error", err.Error()))
	} else {
		attrs = append(attrs, slog.Int("status", status))
	}
	attrs = append(attrs, slog.String("headers", fmt.Sprint(RedactHeader(req.Header))))
	c.logger.Debug("kaneo request", attrs...)
}

// checkPath keeps a request on its instance.
func checkPath(path string) error {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, "://") {
		return errors.New("path must start with a single / and stay on the instance")
	}
	if strings.Contains(path, "#") {
		return errors.New("path must not contain a fragment")
	}
	p, _, _ := strings.Cut(path, "?")
	for _, seg := range strings.Split(p, "/") {
		u, err := url.PathUnescape(seg)
		if err != nil || u == ".." || u == "." || strings.ContainsAny(u, "/\\") {
			return errors.New("path must not contain . or .. segments or encoded separators")
		}
	}
	return nil
}

// Error is a non-2xx response. It never includes the response body.
type Error struct {
	Instance   Instance
	Method     string
	Path       string
	StatusCode int
}

func (e *Error) Error() string {
	label := fmt.Sprintf("%q (%s)", e.Instance.Name, e.Instance.URL)
	status := fmt.Sprintf("%d %s", e.StatusCode, http.StatusText(e.StatusCode))
	switch e.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Sprintf("kaneo: instance %s rejected the token (%s); update the token for this instance", label, status)
	case http.StatusForbidden:
		return fmt.Sprintf("kaneo: instance %s denied access to %s %s (%s)", label, e.Method, e.Path, status)
	}
	return fmt.Sprintf("kaneo: %s %s on instance %s failed: %s", e.Method, e.Path, label, status)
}

// Is reports true for ErrUnauthorized when the status is 401.
func (e *Error) Is(target error) bool {
	return target == ErrUnauthorized && e.StatusCode == http.StatusUnauthorized
}

// RedactHeader returns a copy of h with credential headers replaced by [REDACTED].
func RedactHeader(h http.Header) http.Header {
	out := h.Clone()
	if out == nil {
		return http.Header{}
	}
	for _, k := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie"} {
		if _, ok := out[k]; ok {
			out[k] = []string{"[REDACTED]"}
		}
	}
	return out
}
