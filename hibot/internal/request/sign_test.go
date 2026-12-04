package request

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/volcengine/volc-sdk-golang/base"
)

// newHTTPRequest signs the body bytes with base.GetSignRequest directly. Its
// headers must match what base.Credentials.Sign produces for the same request.
func TestNewHTTPRequestSignatureMatchesCredentialsSign(t *testing.T) {
	c := NewClient(Config{
		Endpoint:    "https://top.example.com",
		AccessKey:   "ak",
		SecretKey:   "sk",
		WorkspaceID: "ws",
		Region:      "cn-north-1",
		HTTPClient:  http.DefaultClient,
	})
	body := []byte("--b\r\nmultipart body\r\n--b--\r\n")
	action := Action{Service: "hibot-server", Version: "2026-04-23", Action: "UploadFile", Path: "/v1/files/upload", WorkspaceHeader: true}

	// Both sides stamp X-Date with the current second; retry across a tick.
	for attempt := 0; attempt < 5; attempt++ {
		got, err := c.newHTTPRequest(context.Background(), action, body, "multipart/form-data; boundary=b", map[string]string{"Filename": "a b&c.txt"})
		if err != nil {
			t.Fatalf("newHTTPRequest: %v", err)
		}
		sent, err := io.ReadAll(got.Body)
		if err != nil || string(sent) != string(body) {
			t.Fatalf("body = %q, %v; want %q", sent, err, body)
		}

		want, err := http.NewRequest(http.MethodPost, got.URL.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		want.Body = io.NopCloser(bytes.NewReader(body))
		for _, k := range []string{"Content-Type", "X-Top-Service", workspaceHeader} {
			want.Header.Set(k, got.Header.Get(k))
		}
		base.Credentials{AccessKeyID: "ak", SecretAccessKey: "sk", Region: "cn-north-1", Service: "hibot-server"}.Sign(want)

		if got.Header.Get("X-Date") != want.Header.Get("X-Date") {
			continue
		}
		for _, k := range []string{"Authorization", "X-Content-Sha256", "Content-Type", "Host"} {
			if got.Header.Get(k) != want.Header.Get(k) {
				t.Errorf("%s = %q, want %q", k, got.Header.Get(k), want.Header.Get(k))
			}
		}
		if got.URL.String() != want.URL.String() {
			t.Errorf("URL = %q, want %q", got.URL, want.URL)
		}
		return
	}
	t.Fatal("X-Date never matched across attempts")
}
