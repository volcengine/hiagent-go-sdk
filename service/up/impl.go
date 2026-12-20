package up

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/textproto"
	"net/url"

	"github.com/bytedance/sonic"

	"github.com/volcengine/hiagent-go-sdk/types"
	"github.com/volcengine/hiagent-go-sdk/utils"
)

const (
	upPath   = "/up"
	downPath = "/down"
)

// actionURL builds {host}{path}?Action=...&Version=...&<params>, escaping
// every value so that '&', '+', '#' or spaces in IDs, paths, keys and file
// names cannot split or inject query parameters. It sets Action and Version
// on params itself, so params must be non-nil.
func (c Client) actionURL(path, action string, params url.Values) string {
	params.Set("Action", action)
	params.Set("Version", string(types.APIVersion_UP))
	return c.host + path + "?" + params.Encode()
}

// UploadRaw ...
func (c Client) UploadRaw(ctx context.Context, req UploadRawRequest, reader io.Reader) (resp UploadRawResponse, err error) {
	params := url.Values{"Id": {req.ID}}
	if req.Expire != "" {
		params.Set("Expire", req.Expire)
	}
	if req.Filename != nil {
		params.Set("Filename", *req.Filename)
	}
	var u = c.actionURL(upPath, "UploadRaw", params)
	var header = c.headers()
	header.Set("X-Content-Sha256", req.Sha256)
	if req.ContentType == "" {
		header.Set(textproto.CanonicalMIMEHeaderKey("Content-Type"), "application/octet-stream")
	} else {
		header.Set(textproto.CanonicalMIMEHeaderKey("Content-Type"), req.ContentType)
	}
	httpResp, err := c.requester.DoRaw(ctx, u, http.MethodPost, reader, header)
	if err != nil {
		return
	}
	defer httpResp.Body.Close()
	code := httpResp.StatusCode
	var data []byte
	if data, err = io.ReadAll(httpResp.Body); err != nil {
		return
	}
	var resultCommonResponse types.CommonResponse
	if err = sonic.Unmarshal(data, &resultCommonResponse); err != nil {
		return
	}
	if code != 200 {
		if resultCommonResponse.ResponseMetadata.Error == nil {
			resultCommonResponse.ResponseMetadata.Error = &types.ErrorObj{CodeN: code}
		}
		err = utils.HandleError(resultCommonResponse)
		return
	}
	if err = sonic.Unmarshal(resultCommonResponse.Result, &resp); err != nil {
		return
	}
	return
}

// Delete ...
func (c Client) Delete(ctx context.Context, req DeleteRequest) (err error) {
	var u = c.actionURL(upPath, "Delete", url.Values{})
	_, commResp, code, err := c.requester.MakeRequestWithContext(ctx, u, http.MethodPost, req, c.headers())
	if err != nil {
		return
	}
	if code != 200 {
		err = utils.HandleError(commResp)
		return
	}
	return
}

// Download ...
func (c Client) Download(ctx context.Context, path, key string) (body io.Reader, err error) {
	resp, err := c.DownloadWithOptions(ctx, DownloadRequest{Path: path, Key: key})
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// DownloadWithOptions returns the HTTP response so callers can distinguish a
// full download from partial content. Close Body after reading it.
func (c Client) DownloadWithOptions(ctx context.Context, req DownloadRequest) (*http.Response, error) {
	if req.Path == "" || req.Key == "" {
		return nil, errors.New("up: download requires both Path and Key")
	}
	params := url.Values{"Path": {req.Path}, "Key": {req.Key}}
	h := c.headers()
	if req.Range != "" {
		h.Set("Range", req.Range)
	}
	resp, err := c.requester.DoRaw(ctx, c.actionURL(downPath, "Download", params), http.MethodGet, nil, h)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK || (req.Range != "" && resp.StatusCode == http.StatusPartialContent) {
		return resp, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPartialContent {
		return nil, &utils.Error{HTTPCode: http.StatusPartialContent, Message: "unexpected partial response for full download"}
	}
	var failure types.CommonResponse
	// A gateway may send an empty or plain-text body, including for HTTP 416.
	if err := sonic.ConfigDefault.NewDecoder(resp.Body).Decode(&failure); err != nil || failure.ResponseMetadata.Error == nil {
		failure.ResponseMetadata.Error = &types.ErrorObj{Message: http.StatusText(resp.StatusCode)}
	}
	failure.ResponseMetadata.Error.CodeN = resp.StatusCode
	return nil, utils.HandleError(failure)
}

// DownloadKey ...
func (c Client) DownloadKey(ctx context.Context, path string) (resp DownloadKeyResponse, err error) {
	return c.downloadKey(ctx, url.Values{"Path": {path}})
}

// DownloadKeyBySHA256 requests a download key without requiring the file path.
func (c Client) DownloadKeyBySHA256(ctx context.Context, hash string) (DownloadKeyResponse, error) {
	return c.downloadKey(ctx, url.Values{"Sha256": {hash}})
}

func (c Client) downloadKey(ctx context.Context, params url.Values) (resp DownloadKeyResponse, err error) {
	var u = c.actionURL(upPath, "DownloadKey", params)
	headers := c.headers()
	headers.Add("Connection", "close")
	data, commResp, code, err := c.requester.MakeRequestWithContext(ctx, u, http.MethodPost, nil, headers)
	if err != nil {
		return
	}
	if code != 200 {
		err = utils.HandleError(commResp)
		return
	}
	if err = sonic.Unmarshal(data, &resp); err != nil {
		return
	}
	return
}

// LongLive creates a long-lived file association for the supplied ID.
func (c Client) LongLive(ctx context.Context, req LongLiveRequest) (resp LongLiveResponse, err error) {
	u := c.actionURL(upPath, "LongLive", url.Values{})
	data, common, code, err := c.requester.MakeRequestWithContext(ctx, u, http.MethodPost, req, c.headers())
	if err != nil {
		return resp, err
	}
	if code != http.StatusOK {
		return resp, utils.HandleError(common)
	}
	err = sonic.Unmarshal(data, &resp)
	return
}
