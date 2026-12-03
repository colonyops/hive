package driveapi

import (
	"bytes"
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
	"strings"
	"time"

	"github.com/hay-kot/appkit/httpclient"

	"github.com/colonyops/hive/internal/domain/drive"
)

const (
	requestTimeout  = 60 * time.Second
	maxResponseSize = 64 << 20
)

// APIError is a non-2xx response. Body is zero when the server sent no JSON
// error body, for example from a proxy in front of it.
type APIError struct {
	Status int
	Body   ErrorBody
}

func (e *APIError) Error() string {
	if e.Body.Message == "" {
		return fmt.Sprintf("drive server: %s", http.StatusText(e.Status))
	}
	return fmt.Sprintf("drive server: %s (%s)", e.Body.Message, e.Body.Kind)
}

// Client calls the drive server API as one token holder.
type Client struct {
	http *httpclient.Client
}

// NewClient returns a client for server, a URL or host[:port]. token is read
// on every request, so a rotated credential applies without a new client.
func NewClient(server string, token func() string) (*Client, error) {
	base, err := baseURL(server)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{Timeout: requestTimeout}
	return &Client{http: httpclient.New(hc, base, httpclient.BearerAuth(token))}, nil
}

// Host is the normalized host[:port] of server. It names the stored
// credential and the upload records, so one server has one spelling.
func Host(server string) (string, error) {
	u, err := parseServer(server)
	if err != nil {
		return "", err
	}
	return u.Host, nil
}

func baseURL(server string) (string, error) {
	u, err := parseServer(server)
	if err != nil {
		return "", err
	}
	scheme := "https"
	if isLoopback(u.Hostname()) {
		scheme = "http"
	}
	return scheme + "://" + u.Host, nil
}

// parseServer accepts "host[:port]" or a URL. Any scheme is dropped: the
// scheme follows from the host, so a token can never be sent over plain
// http to a remote server.
func parseServer(server string) (*url.URL, error) {
	raw := strings.TrimSpace(server)
	if raw == "" {
		return nil, errors.New("drive server is empty")
	}
	if scheme, _, found := strings.Cut(raw, "://"); found {
		if s := strings.ToLower(scheme); s != "http" && s != "https" {
			return nil, fmt.Errorf("drive server %q: scheme must be http or https", server)
		}
	} else {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("drive server %q: %w", server, err)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("drive server %q has no host", server)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("drive server %q must be a host, with no path, user, or query", server)
	}
	if strings.EqualFold(u.Scheme, "http") && !isLoopback(u.Hostname()) {
		return nil, fmt.Errorf("drive server %q: plain http is only allowed for localhost", server)
	}
	u.Host = strings.ToLower(u.Host)
	return u, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *Client) Me(ctx context.Context) (Me, error) {
	resp, err := c.http.Get(ctx, "/api/v1/me")
	if err != nil {
		return Me{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Me](resp)
}

// Put stores body at path, replacing any document there.
func (c *Client) Put(ctx context.Context, space drive.Space, path string, body []byte) (Document, error) {
	resp, err := c.http.Put(ctx, DocPath(space, path), bytes.NewReader(body))
	if err != nil {
		return Document{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Document](resp)
}

// Get returns the document body. The server sends the body alone, so the
// returned Document holds what the client can know: space, path, kind, size,
// and the body's sha256.
func (c *Client) Get(ctx context.Context, space drive.Space, path string) (Document, []byte, error) {
	resp, err := c.http.Get(ctx, DocPath(space, path))
	if err != nil {
		return Document{}, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return Document{}, nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return Document{}, nil, fmt.Errorf("read document: %w", err)
	}
	sum := sha256.Sum256(body)
	return Document{
		Space:  space.Key,
		Path:   path,
		Kind:   drive.KindOf(path),
		SHA256: hex.EncodeToString(sum[:]),
		Size:   int64(len(body)),
	}, body, nil
}

func (c *Client) List(ctx context.Context, space drive.Space) ([]Document, error) {
	resp, err := c.http.Get(ctx, SpacePrefix(space))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[[]Document](resp)
}

// Share creates the document's public link, or returns the existing one.
// expiresIn is "", "1d", "7d", "30d", or "none". "" leaves an existing link's expiry
// unchanged and gives a new link none. "none" clears the expiry.
func (c *Client) Share(ctx context.Context, space drive.Space, path, expiresIn string) (Share, error) {
	resp, err := c.http.Post(ctx, SpacePrefix(space)+"/shares/"+escapePath(path),
		httpclient.JSONBody(ShareRequest{ExpiresIn: expiresIn}), httpclient.JSONContent())
	if err != nil {
		return Share{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Share](resp)
}

// Threads lists the document's threads, general ones first.
func (c *Client) Threads(ctx context.Context, space drive.Space, path string) (ThreadList, error) {
	resp, err := c.http.Get(ctx, SpacePrefix(space)+"/threads/"+escapePath(path))
	if err != nil {
		return ThreadList{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[ThreadList](resp)
}

// Reply adds a comment to a thread on one of the caller's own documents.
func (c *Client) Reply(ctx context.Context, threadID, body string) (Comment, error) {
	resp, err := c.http.Post(ctx, "/api/v1/threads/"+url.PathEscape(threadID)+"/comments",
		httpclient.JSONBody(CommentBody{Body: body}), httpclient.JSONContent())
	if err != nil {
		return Comment{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Comment](resp)
}

// SetResolved resolves or reopens a thread on one of the caller's own documents.
func (c *Client) SetResolved(ctx context.Context, threadID string, resolved bool) (Thread, error) {
	resp, err := c.http.Patch(ctx, "/api/v1/threads/"+url.PathEscape(threadID),
		httpclient.JSONBody(ThreadStateUpdate{Resolved: resolved}), httpclient.JSONContent())
	if err != nil {
		return Thread{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Thread](resp)
}

// ParseShareURL splits a share link, <server>/s/<slug>, into the server URL
// and the link's slug. It also takes the link's /raw form.
func ParseShareURL(raw string) (server, slug string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("share link %q is not a URL", raw)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "s" || parts[1] == "" || (len(parts) == 3 && parts[2] != "raw") {
		return "", "", fmt.Errorf("share link %q: want <server>/s/<token>", raw)
	}
	server = u.Scheme + "://" + u.Host
	if _, err := parseServer(server); err != nil {
		return "", "", err
	}
	return server, parts[1], nil
}

// Shared reads the document a share link names. It needs no token.
func (c *Client) Shared(ctx context.Context, slug string) (PublicDocument, error) {
	resp, err := c.http.Get(ctx, "/api/v1/public/"+url.PathEscape(slug))
	if err != nil {
		return PublicDocument{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[PublicDocument](resp)
}

// LinkThreads lists the threads on the document a share link names. It needs
// no token.
func (c *Client) LinkThreads(ctx context.Context, slug string) (ThreadList, error) {
	resp, err := c.http.Get(ctx, "/api/v1/public/"+url.PathEscape(slug)+"/threads")
	if err != nil {
		return ThreadList{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[ThreadList](resp)
}

// LinkReply adds a comment to a thread on the document a share link names.
func (c *Client) LinkReply(ctx context.Context, slug, threadID, body string) (Comment, error) {
	resp, err := c.http.Post(ctx, linkThreadPath(slug, threadID)+"/comments",
		httpclient.JSONBody(CommentBody{Body: body}), httpclient.JSONContent())
	if err != nil {
		return Comment{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Comment](resp)
}

// LinkSetResolved resolves or reopens a thread on the document a share link
// names. The server allows it for the document's owner and the thread's author.
func (c *Client) LinkSetResolved(ctx context.Context, slug, threadID string, resolved bool) (Thread, error) {
	resp, err := c.http.Patch(ctx, linkThreadPath(slug, threadID),
		httpclient.JSONBody(ThreadStateUpdate{Resolved: resolved}), httpclient.JSONContent())
	if err != nil {
		return Thread{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode[Thread](resp)
}

func linkThreadPath(slug, threadID string) string {
	return "/api/v1/links/" + url.PathEscape(slug) + "/threads/" + url.PathEscape(threadID)
}

// The caller closes the body.
func decode[T any](resp *http.Response) (T, error) {
	var zero T
	if err := checkStatus(resp); err != nil {
		return zero, err
	}
	var out T
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize)).Decode(&out); err != nil {
		return zero, fmt.Errorf("decode drive server response: %w", err)
	}
	return out, nil
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	apiErr := &APIError{Status: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if json.Unmarshal(data, &apiErr.Body) != nil {
		apiErr.Body = ErrorBody{}
	}
	return apiErr
}
