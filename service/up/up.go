package up

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/volcengine/hiagent-go-sdk/types"
	"github.com/volcengine/hiagent-go-sdk/utils"

	"github.com/volcengine/volc-sdk-golang/base"
)

// Client ...
type Client struct {
	host        string
	requester   *utils.Requester
	productCode string
}

// New returns the legacy UP provider.
func New(host, ak, sk string) Provider {
	return NewClient(host, ak, sk, Options{})
}

// Options configures optional request headers.
type Options struct {
	ProductCode string
}

// NewClient also exposes hash lookup, ranged downloads and LongLive.
func NewClient(host, ak, sk string, opts Options) Client {
	requester := utils.New(base.Credentials{
		AccessKeyID: ak, SecretAccessKey: sk,
		Region:  types.DefaultRegion,
		Service: string(types.Service_UP),
	})
	return Client{requester: requester, host: host, productCode: strings.TrimSpace(opts.ProductCode)}
}

func (c Client) headers() http.Header {
	h := make(http.Header)
	if c.productCode != "" {
		h.Set("X-Trace-Product-Code", c.productCode)
	}
	return h
}

// Provider up provider
type Provider interface {
	// UploadRaw ...
	UploadRaw(ctx context.Context, req UploadRawRequest, reader io.Reader) (resp UploadRawResponse, err error)
	// Delete ...
	Delete(ctx context.Context, req DeleteRequest) (err error)
	// Download ...
	Download(ctx context.Context, path, key string) (body io.Reader, err error)
	// DownloadKey ...
	DownloadKey(ctx context.Context, path string) (resp DownloadKeyResponse, err error)
}
