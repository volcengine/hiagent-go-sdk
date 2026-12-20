package utils

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/textproto"
	"time"

	"github.com/bytedance/sonic"

	"github.com/volcengine/hiagent-go-sdk/types"
	"github.com/volcengine/volc-sdk-golang/base"
)

// Requester ...
type Requester struct {
	credentials base.Credentials
}

// New ...
func New(credentials base.Credentials) *Requester {
	return &Requester{
		credentials: credentials,
	}
}

// MakeRequest sign request with ak, sk and send request to iam host
// Note: public cloud send request to top host
func (r *Requester) MakeRequest(u string, method string, reqBody any, headers ...http.Header) (respBody []byte, resultCommonResponse types.CommonResponse, code int, err error) {
	return r.MakeRequestWithContext(context.Background(), u, method, reqBody, headers...)
}

// MakeRequestWithContext sign request with ak, sk and send request to iam host
// Note: public cloud send request to top host
func (r *Requester) MakeRequestWithContext(ctx context.Context, u string, method string, reqBody any, headers ...http.Header) (respBody []byte, resultCommonResponse types.CommonResponse, code int, err error) {
	var reqBodyBytes = []byte{}
	if reqBody != nil {
		if reqBodyBytes, err = sonic.Marshal(reqBody); err != nil {
			return
		}
	}

	resp, err := r.DoRaw(ctx, u, method, bytes.NewBuffer(reqBodyBytes), headers...)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	code = resp.StatusCode
	var rawRespBody []byte
	if rawRespBody, err = io.ReadAll(resp.Body); err != nil {
		return
	}

	if err = sonic.Unmarshal(rawRespBody, &resultCommonResponse); err != nil {
		return
	}
	if code != 200 {
		if resultCommonResponse.ResponseMetadata.Error == nil {
			resultCommonResponse.ResponseMetadata.Error = &types.ErrorObj{}
		}
		resultCommonResponse.ResponseMetadata.Error.CodeN = code
	}
	respBody = resultCommonResponse.Result
	return
}

// MakeRequestRaw sign request with ak, sk and send request to iam host
// Note: public cloud send request to top host
func (r *Requester) MakeRequestRaw(ctx context.Context, u string, method string, reqBody io.Reader, headers ...http.Header) (body io.Reader, code int, err error) {
	resp, err := r.DoRaw(ctx, u, method, reqBody, headers...)
	if err != nil {
		return nil, 0, err
	}
	return resp.Body, resp.StatusCode, nil
}

// DoRaw signs and sends a request. The caller must close the response body.
func (r *Requester) DoRaw(ctx context.Context, u string, method string, reqBody io.Reader, headers ...http.Header) (*http.Response, error) {
	var req *http.Request
	var err error
	if method == http.MethodGet {
		if req, err = http.NewRequestWithContext(ctx, method, u, nil); err != nil {
			return nil, err
		}
	} else {
		if req, err = http.NewRequestWithContext(ctx, method, u, reqBody); err != nil {
			return nil, err
		}
	}
	if req.Header.Get(textproto.CanonicalMIMEHeaderKey("Content-Type")) == "" {
		req.Header.Set(textproto.CanonicalMIMEHeaderKey("Content-Type"), "application/json")
	}
	if len(headers) == 1 {
		for k, v := range headers[0] {
			req.Header.Set(k, v[0])
		}
	}
	req = r.credentials.Sign(req)

	var transport = &http.Transport{
		MaxIdleConns:        1000,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     10 * time.Second,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
	}

	var c = http.Client{Transport: transport}
	return c.Do(req)
}
