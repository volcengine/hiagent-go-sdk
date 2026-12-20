package hibot

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/volcengine/hiagent-go-sdk/hibot/internal/request"
	"github.com/volcengine/hiagent-go-sdk/hibot/internal/version"
	v1 "github.com/volcengine/hiagent-go-sdk/hibot/v1"
)

const (
	// ProductCodeHeader is the TOP header used to select the product context.
	ProductCodeHeader = request.ProductCodeHeader

	defaultRegion        = version.DefaultRegion
	defaultServerService = version.ServerService
	defaultModelService  = version.AIGWService
	defaultUpService     = version.UPService
	defaultV1Version     = version.V1
	defaultModelVersion  = version.Model
	defaultServerVersion = version.Server
	defaultUpVersion     = version.UP
)

// Config configures the Hibot SDK client.
type Config struct {
	Endpoint    string
	AccessKey   string
	SecretKey   string
	WorkspaceID string
	Region      string
	ProductCode string

	HTTPClient *http.Client

	ServerService string
	ModelService  string
	UpService     string
}

// NewClient creates a Hibot SDK client.
func NewClient(cfg Config) (*Client, error) {
	cfg.Endpoint = cleanString(cfg.Endpoint)
	cfg.AccessKey = cleanString(cfg.AccessKey)
	cfg.SecretKey = cleanString(cfg.SecretKey)
	cfg.WorkspaceID = cleanString(cfg.WorkspaceID)
	cfg.Region = cleanString(cfg.Region)
	cfg.ProductCode = cleanString(cfg.ProductCode)
	cfg.ServerService = cleanString(cfg.ServerService)
	cfg.ModelService = cleanString(cfg.ModelService)
	cfg.UpService = cleanString(cfg.UpService)

	if cfg.Endpoint == "" {
		return nil, errors.New("hibot: endpoint is required")
	}
	if cfg.AccessKey == "" {
		return nil, errors.New("hibot: access key is required")
	}
	if cfg.SecretKey == "" {
		return nil, errors.New("hibot: secret key is required")
	}
	if cfg.WorkspaceID == "" {
		return nil, errors.New("hibot: workspace id is required")
	}
	if strings.IndexFunc(cfg.ProductCode, unicode.IsControl) >= 0 {
		return nil, errors.New("hibot: product code must not contain HTTP control characters")
	}
	if cfg.Region == "" {
		cfg.Region = defaultRegion
	}
	if cfg.ServerService == "" {
		cfg.ServerService = defaultServerService
	}
	if cfg.ModelService == "" {
		cfg.ModelService = defaultModelService
	}
	if cfg.UpService == "" {
		cfg.UpService = defaultUpService
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}

	requester := request.NewClient(request.Config{
		Endpoint:    cfg.Endpoint,
		AccessKey:   cfg.AccessKey,
		SecretKey:   cfg.SecretKey,
		WorkspaceID: cfg.WorkspaceID,
		Region:      cfg.Region,
		ProductCode: cfg.ProductCode,
		HTTPClient:  cfg.HTTPClient,
	})
	c := &Client{}
	c.V1 = v1.NewClient(requester, v1.Services{
		Server: cfg.ServerService,
		Model:  cfg.ModelService,
		UP:     cfg.UpService,
	})
	return c, nil
}

// String returns a pointer to v.
func String(v string) *string {
	return &v
}

func cleanString(v string) string {
	return strings.TrimSpace(v)
}
