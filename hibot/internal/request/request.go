package request

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/volcengine/hiagent-go-sdk/hibot/internal/response"
	"github.com/volcengine/volc-sdk-golang/base"
)

const ProductCodeHeader = "X-Trace-Product-Code"

// Config configures the TOP request executor shared by all resource clients.
type Config struct {
	Endpoint    string
	AccessKey   string
	SecretKey   string
	WorkspaceID string
	Region      string
	ProductCode string
	HTTPClient  *http.Client
}

// workspaceHeader carries the WorkspaceID for requests whose body is not JSON
// (multipart uploads), where it cannot be injected into the body.
const workspaceHeader = "X-Top-Workspace-Id"

// Action describes a TOP Action request.
type Action struct {
	Service string
	Version string
	Action  string
	Body    any
	Stream  bool
	// Path is appended to the endpoint path, e.g. "/up" for the UP service or
	// "/v1/files/upload" for hibot-server file uploads. Empty means root.
	Path string
	// WorkspaceHeader sends the client WorkspaceID as X-Top-Workspace-Id.
	WorkspaceHeader bool
}

// Client signs, sends, and decodes TOP Action requests.
type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg}
}

func (c *Client) DoAction(ctx context.Context, req Action, out any) error {
	body, err := c.marshalActionBody(req.Body)
	if err != nil {
		return err
	}
	httpReq, err := c.newHTTPRequest(ctx, req, body, "application/json", nil)
	if err != nil {
		return err
	}
	resp, err := c.cfg.HTTPClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeResponse(resp, out)
}

func (c *Client) DoLongAction(ctx context.Context, req Action, out any) error {
	body, err := c.marshalActionBody(req.Body)
	if err != nil {
		return err
	}
	httpReq, err := c.newHTTPRequest(ctx, req, body, "application/json", nil)
	if err != nil {
		return err
	}
	resp, err := c.untimedClient().Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeResponse(resp, out)
}

// DoRawAction sends body as-is (uploads). Like DoLongAction it ignores the
// HTTPClient timeout, so ctx is the only bound: a fixed 30s would cut off
// large uploads on slow links.
func (c *Client) DoRawAction(ctx context.Context, req Action, body []byte, contentType string, query map[string]string, out any) error {
	httpReq, err := c.newHTTPRequest(ctx, req, body, contentType, query)
	if err != nil {
		return err
	}
	resp, err := c.untimedClient().Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeResponse(resp, out)
}

func (c *Client) NewStreamRequest(ctx context.Context, req Action) (*http.Request, error) {
	body, err := c.marshalActionBody(req.Body)
	if err != nil {
		return nil, err
	}
	req.Stream = true
	return c.newHTTPRequest(ctx, req, body, "application/json", nil)
}

func (c *Client) DoStream(ctx context.Context, req Action) (*http.Response, error) {
	httpReq, err := c.NewStreamRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	return c.untimedClient().Do(httpReq)
}

// untimedClient copies the configured HTTPClient without its Timeout, for
// calls bounded only by ctx (long actions, streams, uploads).
func (c *Client) untimedClient() *http.Client {
	client := *c.cfg.HTTPClient
	client.Timeout = 0
	return &client
}

// newHTTPRequest builds and signs the request. It signs body directly with
// base.GetSignRequest instead of Credentials.Sign, which would read the body
// into a second copy (and drop read errors) before hashing it.
func (c *Client) newHTTPRequest(ctx context.Context, req Action, body []byte, contentType string, query map[string]string) (*http.Request, error) {
	u, err := url.Parse(c.cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("hibot: parse endpoint: %w", err)
	}
	if req.Path != "" {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.TrimLeft(req.Path, "/")
	}
	if u.Path == "" {
		u.Path = "/"
	}
	q := u.Query()
	q.Set("Action", req.Action)
	q.Set("Version", req.Version)
	for k, v := range query {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("X-Top-Service", req.Service)
	if req.WorkspaceHeader && c.cfg.WorkspaceID != "" {
		httpReq.Header.Set(workspaceHeader, c.cfg.WorkspaceID)
	}
	if c.cfg.ProductCode != "" && httpReq.Header.Get(ProductCodeHeader) == "" {
		httpReq.Header.Set(ProductCodeHeader, c.cfg.ProductCode)
	}
	if req.Stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	}

	signed := base.GetSignRequest(base.RequestParam{
		Body:      body,
		Host:      httpReq.Host,
		Path:      httpReq.URL.Path,
		Method:    httpReq.Method,
		Date:      time.Now().UTC(),
		QueryList: q,
		Headers:   httpReq.Header,
	}, base.Credentials{
		AccessKeyID:     c.cfg.AccessKey,
		SecretAccessKey: c.cfg.SecretKey,
		Region:          c.cfg.Region,
		Service:         req.Service,
	})
	httpReq.Header.Set("Host", signed.Host)
	httpReq.Header.Set("Content-Type", signed.ContentType)
	httpReq.Header.Set("X-Date", signed.XDate)
	httpReq.Header.Set("X-Content-Sha256", signed.XContentSha256)
	httpReq.Header.Set("Authorization", signed.Authorization)
	if signed.XSecurityToken != "" {
		httpReq.Header.Set("X-Security-Token", signed.XSecurityToken)
	}
	return httpReq, nil
}

func (c *Client) marshalActionBody(v any) ([]byte, error) {
	body, err := toMap(v)
	if err != nil {
		return nil, err
	}
	injectWorkspace(body, c.cfg.WorkspaceID)
	return json.Marshal(body)
}

func decodeResponse(resp *http.Response, out any) error {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return response.DecodeTOP(resp.StatusCode, body, out)
}

func toMap(v any) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("hibot: encode request: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(b, &body); err != nil {
		return nil, fmt.Errorf("hibot: normalize request: %w", err)
	}
	return body, nil
}

func injectWorkspace(body map[string]any, workspaceID string) {
	if workspaceID == "" {
		return
	}
	if workspaceMissing(body["WorkspaceID"]) {
		body["WorkspaceID"] = workspaceID
	}
}

func workspaceMissing(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return s == ""
	}
	return false
}
