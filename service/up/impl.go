package up

import (
	"context"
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
	var header = make(http.Header)
	header.Set("X-Content-Sha256", req.Sha256)
	if req.ContentType == "" {
		header.Set(textproto.CanonicalMIMEHeaderKey("Content-Type"), "application/octet-stream")
	} else {
		header.Set(textproto.CanonicalMIMEHeaderKey("Content-Type"), req.ContentType)
	}
	var respBody io.Reader
	var code int
	if respBody, code, err = c.requester.MakeRequestRaw(ctx, u, http.MethodPost, reader, header); err != nil {
		return
	}
	var data []byte
	if data, err = io.ReadAll(respBody); err != nil {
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
	_, commResp, code, err := c.requester.MakeRequestWithContext(ctx, u, http.MethodPost, req)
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
	var u = c.actionURL(downPath, "Download", url.Values{"Path": {path}, "Key": {key}})
	var code int
	if body, code, err = c.requester.MakeRequestRaw(ctx, u, http.MethodGet, nil); err != nil {
		return
	}
	if code != 200 {
		var data []byte
		if data, err = io.ReadAll(body); err != nil {
			return
		}
		var resultCommonResponse types.CommonResponse
		if err = sonic.Unmarshal(data, &resultCommonResponse); err != nil {
			return
		}
		if resultCommonResponse.ResponseMetadata.Error == nil {
			resultCommonResponse.ResponseMetadata.Error = &types.ErrorObj{CodeN: code}
		}
		err = utils.HandleError(resultCommonResponse)
		return
	}
	return
}

// DownloadKey ...
func (c Client) DownloadKey(ctx context.Context, path string) (resp DownloadKeyResponse, err error) {
	var u = c.actionURL(upPath, "DownloadKey", url.Values{"Path": {path}})
	headers := make(http.Header)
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
